// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

package moodle

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/isg0/moodlemcp/netguard"
)

// WS is one view of a site with one token: the site info (the functions
// the token may call), the functions that turned out missing, batching
// through tool_mobile_call_external_functions and a count of the HTTP
// requests sent. A tool call opens one and drops it at the end; nothing of
// it is kept. String and GoString never print the token.
type WS struct {
	c     *Client
	Base  *url.URL
	token string
	Info  SiteInfo
	// Off are the functions an answer turned off (not offered by the site).
	Off map[string]bool
	// Requests counts the web service requests of the session.
	Requests int
	// Rechecked counts the answers of untrusted batches asked again one
	// by one (see checkAnswer).
	Rechecked int
	noBatch   bool
	// only, when set, limits the read path to these functions (Only).
	only map[string]bool
	// fns are the names of Info.Functions, for Has.
	fns map[string]bool
	// mu guards Off and the counts while single calls run at once; a view
	// of Only shares it with its session (they share Off).
	mu *sync.Mutex
}

// Errors of the read path's gate (Call, One, Run): a tool never reaches a
// write function there, and a session limited by Only nothing else.
var (
	// ErrWriteFunction: the function is on the write allowlist or its
	// name holds a write verb; only WS.Write sends writes. The read path
	// returns each refusal as its own *Error with this text (code
	// "writefunction") that wraps it; test for it with errors.Is.
	ErrWriteFunction = errors.New("this Moodle function changes data; only a confirmed write tool may call it")
	// ErrNotForTool: the function is not one the session was limited to.
	ErrNotForTool = &Error{Msg: "this tool may not call this Moodle function", Code: "notfortool"}
)

// writeVerbs are name parts of functions that change data; the read path
// refuses every function that holds one ("core_course_get_updates_since"
// holds "updates", not "update").
var writeVerbs = map[string]bool{
	"save": true, "submit": true, "add": true, "delete": true, "update": true, "create": true, "set": true,
	"send": true, "edit": true, "remove": true, "mark": true, "start": true, "process": true, "launch": true,
	"import": true, "upload": true, "toggle": true, "lock": true, "unlock": true, "copy": true, "move": true,
	"duplicate": true, "unenrol": true, "unassign": true,
}

// gate tells whether the read path may send function.
func (s *WS) gate(function string) error {
	if function != SiteInfoFunction && s.only != nil && !s.only[function] {
		return ErrNotForTool
	}
	if CheckWrite(function) == nil {
		return writeRefusal()
	}
	for part := range strings.SplitSeq(function, "_") {
		if writeVerbs[part] {
			return writeRefusal()
		}
	}
	return nil
}

// writeRefusal is a fresh public error for ErrWriteFunction.
func writeRefusal() error {
	return &Error{Msg: ErrWriteFunction.Error(), Code: "writefunction", err: ErrWriteFunction}
}

// Only returns a view of the session limited to the named functions and
// the site info: Call, One, Run and Write refuse every other function with
// ErrNotForTool, before anything is sent. Hosts give each tool the view of
// the functions it declares, so a tool cannot reach a function it does
// not name. The view shares the site info and the functions turned off;
// its request counts start at the session's and are its own. Only on a
// view narrows it further, never widens it. Has is not limited: a tool
// that asks for an undeclared function gets an error, not a quiet "the
// site does not offer it".
func (s *WS) Only(functions ...string) *WS {
	v := *s
	v.only = make(map[string]bool, len(functions))
	for _, fn := range functions {
		if s.only == nil || s.only[fn] {
			v.only[fn] = true
		}
	}
	return &v
}

// BatchFunction runs several web service functions in one request, as the
// Moodle app does.
const BatchFunction = "tool_mobile_call_external_functions"

// batchSize is the most functions in one batch request.
const batchSize = 25

// Open checks the token with the site info and starts a session.
func (c *Client) Open(ctx context.Context, base *url.URL, token string) (*WS, error) {
	info, err := c.SiteInfo(ctx, base, token)
	if err != nil {
		return nil, err
	}
	ws := c.NewWS(base, token, info)
	ws.Requests = 1
	return ws, nil
}

// NewWS starts a session with a known site info. Has reads the functions
// of info as they are here; change Info.Functions only before NewWS.
func (c *Client) NewWS(base *url.URL, token string, info SiteInfo) *WS {
	fns := make(map[string]bool, len(info.Functions))
	for _, f := range info.Functions {
		fns[f.Name] = true
	}
	return &WS{c: c, Base: base, token: token, Info: info, Off: map[string]bool{}, fns: fns, mu: &sync.Mutex{}}
}

func (s *WS) String() string {
	host := ""
	if s != nil && s.Base != nil {
		host = s.Base.Host
	}
	return "moodle.WS{" + host + "}"
}

// GoString keeps the token out of %#v.
func (s *WS) GoString() string { return s.String() }

// Token is the session's token, for redaction (Redact) only.
func (s *WS) Token() string { return s.token }

// Has tells whether the site lists a function for the token and no answer
// turned it off.
func (s *WS) Has(function string) bool {
	if !s.fns[function] {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.Off[function]
}

// Need returns an error unless the site offers a function to the token.
func (s *WS) Need(function string) error {
	if !s.Has(function) {
		return &Error{Msg: "this Moodle site does not offer " + function + " to this token", Code: "functionmissing"}
	}
	return nil
}

// Batching tells whether requests go in batches.
func (s *WS) Batching() bool { return !s.noBatch && s.Has(BatchFunction) }

// Req is one web service call: a function and its parameters in the form
// encoding of the REST protocol ("courseids[0]=5").
type Req struct {
	Function string
	Params   url.Values
	// Risky marks a request Moodle may well refuse (grades a course
	// hides, a course the user may not enter). A refusal ends a batch
	// early, so Run sends the risky requests of a run last; their
	// answers keep their places.
	Risky bool
}

// Res is the answer to one Req: the raw JSON or an error.
type Res struct {
	Function string
	Raw      json.RawMessage
	Err      error
}

// Decode reads an answer into out.
func Decode(r Res, out any) error {
	if r.Err != nil {
		return r.Err
	}
	if err := json.Unmarshal(r.Raw, out); err != nil {
		return unreadable(r.Function, err)
	}
	return nil
}

// note turns a function off when the site does not offer it.
func (s *WS) note(function string, err error) {
	if FeatureOff(err) {
		s.mu.Lock()
		s.Off[function] = true
		s.mu.Unlock()
	}
}

// Call runs one function on its own. A write function is refused
// (ErrWriteFunction; writes go through Write), and so is a function a
// view of Only does not name (ErrNotForTool).
func (s *WS) Call(ctx context.Context, function string, params url.Values, out any) error {
	if err := s.gate(function); err != nil {
		return err
	}
	return s.call(ctx, function, params, out)
}

// call sends one function without the gate.
func (s *WS) call(ctx context.Context, function string, params url.Values, out any) error {
	err := s.send(ctx, function, params, out)
	s.note(function, err)
	return err
}

// send sends one function and counts the request; it notes nothing.
func (s *WS) send(ctx context.Context, function string, params url.Values, out any) error {
	s.mu.Lock()
	s.Requests++
	s.mu.Unlock()
	return s.c.Call(ctx, s.Base, s.token, function, params, out)
}

// One runs one request and decodes its answer.
func (s *WS) One(ctx context.Context, r Req, out any) error {
	return s.Call(ctx, r.Function, r.Params, out)
}

// Run runs requests and returns their answers in order: in batches of up
// to batchSize when the site offers batching, else one by one (a single
// request is always sent on its own). Requests marked Risky are sent
// last. Only a refused token ends the run early (ErrAuth); every other
// failure stays with its answer. A function the site does not offer is
// turned off. A request the gate refuses (see Call) is not sent; its
// answer is the error.
func (s *WS) Run(ctx context.Context, reqs []Req) ([]Res, error) {
	out := make([]Res, len(reqs))
	idx := make([]int, 0, len(reqs))
	for i, r := range reqs {
		out[i].Function = r.Function
		if err := s.gate(r.Function); err != nil {
			out[i].Err = err
			continue
		}
		idx = append(idx, i)
	}
	// Risky requests last, the others in their order: a refusal ends a
	// batch, and the later it comes, the more the batch answered.
	slices.SortStableFunc(idx, func(a, b int) int { return riskRank(reqs[a]) - riskRank(reqs[b]) })
	pass := make([]Req, len(idx))
	for k, i := range idx {
		pass[k] = reqs[i]
	}
	res, err := s.run(ctx, pass)
	for j, i := range idx {
		out[i] = res[j]
	}
	return out, err
}

func riskRank(r Req) int {
	if r.Risky {
		return 1
	}
	return 0
}

// Limits of a run. A failing request ends a batch (Moodle stops there);
// the rest goes in the next batch. The rest goes one by one, singleWorkers
// at a time, when batching is off, when one request is left, when at most
// singleWorkers are left after a batch stopped early, and after
// maxEarlyStops early stops. The worst case of a run is maxEarlyStops
// batches one after another, then the rest four at a time.
const (
	maxEarlyStops = 4
	singleWorkers = 4
)

// run is Run for requests that passed the gate.
func (s *WS) run(ctx context.Context, reqs []Req) ([]Res, error) {
	out := make([]Res, len(reqs))
	for i, r := range reqs {
		out[i].Function = r.Function
	}
	next, stops := 0, 0
	for next < len(reqs) {
		if err := ctx.Err(); err != nil {
			fill(out[next:], err)
			return out, err
		}
		left := len(reqs) - next
		if !s.Batching() || left == 1 || stops >= maxEarlyStops || (stops > 0 && left <= singleWorkers) {
			return out, s.singles(ctx, reqs[next:], out[next:])
		}
		end := min(next+batchSize-1, len(reqs)) // one place for the canary
		done, untrusted, err := s.sendBatch(ctx, reqs[next:end], out[next:end])
		if errors.Is(err, ErrAuth) {
			fill(out[next+done:], err)
			return out, err
		}
		if done > 0 {
			if verr := s.verify(ctx, reqs[next:next+done], out[next:next+done], untrusted); verr != nil {
				fill(out[next+done:], verr)
				return out, verr
			}
		}
		switch {
		case err != nil && FeatureOff(err):
			// A site without batching: the rest goes one by one.
			s.noBatch = true
			next += done
		case err != nil:
			// The batch call itself failed: every answer still open
			// carries the error.
			fill(out[next+done:end], err)
			next = end
		case done == 0:
			s.noBatch = true
		default:
			if done < end-next {
				stops++
			}
			next += done
		}
	}
	return out, nil
}

// fill gives every answer still open (no answer, no error) the error.
func fill(out []Res, err error) {
	for i := range out {
		if out[i].Err == nil && out[i].Raw == nil {
			out[i].Err = err
		}
	}
}

// sendBatch sends one batch. An answer over the size cap sends the
// requests of the batch one by one (on its own an answer is not escaped
// into a batch, so it may fit; if not, the error stays with it): halving
// the batch would read the big answers again for every half. done counts
// the requests answered from the start (see batch).
func (s *WS) sendBatch(ctx context.Context, reqs []Req, out []Res) (done int, untrusted bool, err error) {
	done, untrusted, err = s.batch(ctx, reqs, out)
	if !errors.Is(err, netguard.ErrTooLarge) {
		return done, untrusted, err
	}
	for i := range out {
		out[i] = Res{Function: reqs[i].Function}
	}
	return len(reqs), false, s.singles(ctx, reqs, out)
}

// single runs one request on its own into res; an answer about another
// entity becomes an error. Only a refused token is returned.
func (s *WS) single(ctx context.Context, r Req, res *Res) error {
	var raw json.RawMessage
	err := s.call(ctx, r.Function, r.Params, &raw)
	res.Raw, res.Err = raw, err
	if err == nil && checkAnswer(r, raw, s.Info.UserID) == mismatched {
		res.Raw, res.Err = nil, mismatchError(r.Function)
	}
	if errors.Is(err, ErrAuth) {
		return err
	}
	return nil
}

// singles runs requests one by one, singleWorkers at a time, each answer
// in its place. A refused token or the end of ctx stops it: the requests
// not sent carry that error, which singles returns.
func (s *WS) singles(ctx context.Context, reqs []Req, out []Res) error {
	idx := make([]int, len(reqs))
	for i := range idx {
		idx[i] = i
	}
	return s.parallel(ctx, reqs, out, idx)
}

// parallel runs the requests at the positions idx (see singles).
func (s *WS) parallel(ctx context.Context, reqs []Req, out []Res, idx []int) error {
	run, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(singleWorkers, len(idx)) {
		wg.Go(func() {
			for {
				k := int(next.Add(1)) - 1
				if k >= len(idx) {
					return
				}
				i := idx[k]
				if run.Err() != nil {
					out[i] = Res{Function: reqs[i].Function, Err: context.Cause(run)}
					continue
				}
				if err := s.single(run, reqs[i], &out[i]); err != nil {
					stop(err)
				}
			}
		})
	}
	wg.Wait()
	// The end of ctx or a refused token counts only when an answer
	// carries it: requests that all got their answer return none.
	if cause := context.Cause(run); cause != nil {
		for _, i := range idx {
			if out[i].Err != nil && errors.Is(out[i].Err, cause) {
				return cause
			}
		}
	}
	return nil
}

// verify checks the answers of one batch against their requests. When
// one names another entity than asked for, the batch is out of step:
// batching is turned off for the rest of the session, and every answer
// it holds that no id confirmed (failures too) is asked again on its own.
func (s *WS) verify(ctx context.Context, reqs []Req, out []Res, untrusted bool) error {
	got := make([]verdict, len(reqs))
	bad := untrusted
	for i := range reqs {
		if out[i].Err == nil {
			got[i] = checkAnswer(reqs[i], out[i].Raw, s.Info.UserID)
			bad = bad || got[i] == mismatched
		}
	}
	if !bad {
		return nil
	}
	s.noBatch = true
	var again []int
	for i := range reqs {
		if got[i] != matched {
			again = append(again, i)
			out[i] = Res{Function: reqs[i].Function}
		}
	}
	s.mu.Lock()
	s.Rechecked += len(again)
	s.mu.Unlock()
	return s.parallel(ctx, reqs, out, again)
}

// canary is the last request of a batch of several: an action events
// read of a window in 1970, which finds nothing and answers in a shape no
// other request has ("firstid"). When its answer is not last, Moodle
// answered out of step, also for answers that name no entity.
func canary() Req {
	return Req{Function: FnActionEvents, Params: url.Values{"timesortfrom": {"1"}, "timesortto": {"2"}, "limitnum": {"1"}}}
}

func isCanary(raw json.RawMessage) bool {
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	_, events := v["events"]
	_, first := v["firstid"]
	return events && first
}

// batch sends one batch; done is how many requests Moodle answered (it
// stops at the first failing one, so the rest go in the next batch).
// untrusted: the canary came back in another place.
func (s *WS) batch(ctx context.Context, reqs []Req, out []Res) (done int, untrusted bool, err error) {
	sent := reqs
	if len(reqs) > 1 && s.Has(FnActionEvents) {
		sent = append(slices.Clip(reqs), canary())
	}
	form := url.Values{}
	for i, r := range sent {
		args, err := nestParams(r.Params)
		if err != nil {
			return 0, false, err
		}
		p := "requests[" + strconv.Itoa(i) + "]"
		form.Set(p+"[function]", r.Function)
		form.Set(p+"[arguments]", args)
	}
	var answer struct {
		Responses []struct {
			Error     Bool      `json:"error"`
			Data      *jsonText `json:"data"`
			Exception *string   `json:"exception"`
		} `json:"responses"`
	}
	// Not noted: a batch refused as a whole for "function missing" names
	// an inner function the site does not know, not the batch function;
	// run turns batching off for the session.
	if err := s.send(ctx, BatchFunction, form, &answer); err != nil {
		return 0, false, err
	}
	if len(sent) > len(reqs) && len(answer.Responses) == len(sent) {
		last := answer.Responses[len(reqs)]
		untrusted = bool(last.Error) || last.Data == nil || !isCanary(json.RawMessage(*last.Data))
	}
	n := min(len(answer.Responses), len(reqs))
	var authErr error
	for i := range n {
		a := answer.Responses[i]
		fn := reqs[i].Function
		if a.Error {
			var we wsError
			if a.Exception != nil {
				_ = json.Unmarshal([]byte(*a.Exception), &we)
			}
			if we.ErrorCode == "" {
				we.ErrorCode = "error"
			}
			out[i].Err = wsFailure(fn, we)
			s.note(fn, out[i].Err)
			if errors.Is(out[i].Err, ErrAuth) {
				authErr = ErrAuth
			}
			continue
		}
		if a.Data == nil {
			out[i].Raw = json.RawMessage("null")
			continue
		}
		out[i].Raw = json.RawMessage(*a.Data)
	}
	return n, untrusted, authErr
}

// nestParams turns REST form parameters ("options[0][name]=cmid") into the
// JSON object a batched call takes ({"options":[{"name":"cmid"}]}).
// Values stay strings; Moodle's parameter check takes them.
func nestParams(v url.Values) (string, error) {
	root := map[string]any{}
	for _, k := range slices.Sorted(maps.Keys(v)) {
		path := splitKey(k)
		cur := root
		for i, p := range path {
			if i == len(path)-1 {
				cur[p] = v.Get(k)
				break
			}
			next, ok := cur[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
	}
	// The arguments stay an object, even when their names are 0..n-1.
	for k, x := range root {
		root[k] = listify(x)
	}
	b, err := json.Marshal(root)
	return string(b), err
}

func splitKey(k string) []string {
	i := strings.IndexByte(k, '[')
	if i < 0 {
		return []string{k}
	}
	out := []string{k[:i]}
	for part := range strings.SplitSeq(k[i+1:], "[") {
		out = append(out, strings.TrimSuffix(part, "]"))
	}
	return out
}

// listify turns maps keyed 0..n-1 into lists, all the way down.
func listify(x any) any {
	m, ok := x.(map[string]any)
	if !ok {
		return x
	}
	for k, v := range m {
		m[k] = listify(v)
	}
	list := make([]any, len(m))
	for k, v := range m {
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || i >= len(m) || strconv.Itoa(i) != k {
			return m
		}
		list[i] = v
	}
	if len(m) == 0 {
		return m
	}
	return list
}

// jsonText is a JSON string decoded straight into bytes: the data of a
// batch answer, itself JSON, kept without a string in between (one copy
// of the data, not two).
type jsonText []byte

// UnmarshalJSON unquotes a JSON string as encoding/json does (invalid
// UTF-8 and lone surrogates become U+FFFD); anything else is left to
// encoding/json, which reports it.
func (t *jsonText) UnmarshalJSON(b []byte) error {
	if out, ok := unquote(b); ok {
		*t = out
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*t = jsonText(s)
	return nil
}

// unquote decodes a JSON string literal; ok is false for anything it
// does not handle.
func unquote(b []byte) (out []byte, ok bool) {
	if len(b) < 2 || b[0] != '"' || b[len(b)-1] != '"' {
		return nil, false
	}
	b = b[1 : len(b)-1]
	out = make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == '"' || c < ' ':
			return nil, false
		case c >= utf8.RuneSelf:
			r, size := utf8.DecodeRune(b[i:])
			if r == utf8.RuneError && size == 1 {
				out = utf8.AppendRune(out, utf8.RuneError)
			} else {
				out = append(out, b[i:i+size]...)
			}
			i += size
			continue
		case c != '\\':
			out = append(out, c)
			i++
			continue
		}
		if i+1 >= len(b) {
			return nil, false
		}
		switch b[i+1] {
		case '"', '\\', '/':
			out = append(out, b[i+1])
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			r := hex4(b[i+2:])
			if r < 0 {
				return nil, false
			}
			i += 6
			if utf16.IsSurrogate(r) {
				r2 := rune(-1)
				if i+1 < len(b) && b[i] == '\\' && b[i+1] == 'u' {
					r2 = hex4(b[i+2:])
				}
				if dec := utf16.DecodeRune(r, r2); dec != unicode.ReplacementChar {
					r = dec
					i += 6
				} else {
					r = unicode.ReplacementChar
				}
			}
			out = utf8.AppendRune(out, r)
			continue
		default:
			return nil, false
		}
		i += 2
	}
	return out, true
}

// hex4 reads four hex digits; -1 when there are none.
func hex4(b []byte) rune {
	if len(b) < 4 {
		return -1
	}
	var r rune
	for _, c := range b[:4] {
		switch {
		case '0' <= c && c <= '9':
			c -= '0'
		case 'a' <= c && c <= 'f':
			c = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			c = c - 'A' + 10
		default:
			return -1
		}
		r = r<<4 | rune(c)
	}
	return r
}
