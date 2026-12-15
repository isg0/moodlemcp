// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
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
	var raw json.RawMessage
	if err := s.call(ctx, function, params, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(langRaw(raw, s.Info.Lang), out); err != nil {
		return unreadable(function, err)
	}
	return nil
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
// last. Only a refused token or the end of ctx ends the run early (ErrAuth
// or the context's error); every other failure stays with its answer. A
// function the site does not offer is turned off, and later requests of a
// function turned off are answered with that error without being sent. A
// request the gate refuses (see Call) is not sent; its answer is the
// error.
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
		if out[i].Err == nil && out[i].Raw != nil {
			// Names and texts in the user's language (multilang.go).
			out[i].Raw = langRaw(out[i].Raw, s.Info.Lang)
		}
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
// singleWorkers are left after a batch stopped early, when only risky
// requests are left after a batch stopped early (each would stop the next
// batch) and after maxEarlyStops early stops. The worst case of a run is
// maxEarlyStops batches one after another, then the rest four at a time.
// A batch holds at most maxHeavy requests of a heavy function (a course's
// contents: big answers that take Moodle long to build).
const (
	maxEarlyStops = 4
	singleWorkers = 4
	maxHeavy      = 8
)

// heavy are the functions of which a batch holds at most maxHeavy.
var heavy = map[string]bool{FnContents: true}

// run is Run for requests that passed the gate. pending are the positions
// still open, in sending order; each batch takes a prefix of them.
func (s *WS) run(ctx context.Context, reqs []Req) ([]Res, error) {
	out := make([]Res, len(reqs))
	pending := make([]int, len(reqs))
	for i, r := range reqs {
		out[i].Function = r.Function
		pending[i] = i
	}
	stops, limit, split := 0, batchSize, false
	for {
		pending = s.answerOff(reqs, out, pending)
		if len(pending) == 0 {
			return out, nil
		}
		if err := ctx.Err(); err != nil {
			fillAt(out, pending, err)
			return out, err
		}
		if s.oneByOne(reqs, pending, stops) {
			return out, s.parallel(ctx, reqs, out, pending)
		}
		chunk := s.chunk(reqs, pending, limit)
		done, untrusted, open, err := s.batch(ctx, reqs, out, chunk)
		if errors.Is(err, ErrAuth) {
			fillAt(out, pending[done:], err)
			return out, err
		}
		if done > 0 {
			if verr := s.verify(ctx, reqs, out, chunk[:done], untrusted, open); verr != nil {
				fillAt(out, pending[done:], verr)
				return out, verr
			}
		}
		switch {
		case err != nil && FeatureOff(err):
			// A site without batching, or a batch refused for a function
			// the site does not know: the rest goes one by one.
			s.noBatch = true
		case err != nil && timedOut(ctx, err) && !split && len(chunk) > 1:
			// Moodle took too long for the whole batch: once, try
			// batches of half the size.
			split, limit = true, (sentSize(reqs, chunk)+1)/2+openCanaries+1
		case err != nil && ctx.Err() == nil && lost(err):
			// The batch was lost on the way (no answer of Moodle's): its
			// requests go one by one, which reads nothing twice.
			stops++
			if perr := s.parallel(ctx, reqs, out, chunk); perr != nil {
				fillAt(out, pending[len(chunk):], perr)
				return out, perr
			}
			pending = pending[len(chunk):]
		case errors.Is(err, netguard.ErrTooLarge):
			// An answer over the size cap: the open requests of the batch
			// go one by one (on its own an answer is not escaped into a
			// batch, so it may fit; if not, the error stays with it).
			// Halving the batch would read the big answers again for
			// every half.
			if perr := s.parallel(ctx, reqs, out, chunk[done:]); perr != nil {
				fillAt(out, pending[len(chunk):], perr)
				return out, perr
			}
			pending = pending[len(chunk):]
		case err != nil:
			// The site failed the batch as a whole (a web page, an
			// outage, an unreadable answer): the open requests of the
			// batch carry the error; the site would fail them one by one
			// too.
			fillAt(out, chunk[done:], err)
			pending = pending[len(chunk):]
		case done == 0:
			s.noBatch = true
		default:
			if done < len(chunk) {
				stops++
			}
			pending = pending[done:]
		}
	}
}

// oneByOne tells whether the requests at pending go one by one (see the
// limits of a run).
func (s *WS) oneByOne(reqs []Req, pending []int, stops int) bool {
	switch {
	case !s.Batching(), len(pending) == 1, stops >= maxEarlyStops, stops > 0 && len(pending) <= singleWorkers:
		return true
	case stops > 0:
		for _, i := range pending {
			if !reqs[i].Risky {
				return false
			}
		}
		return true
	}
	return false
}

// chunk is the next batch: a prefix of pending that fills at most limit
// places of the batch, canaries included (see canary), with at most
// maxHeavy heavy requests.
func (s *WS) chunk(reqs []Req, pending []int, limit int) []int {
	n, heavies, used := 0, 0, openCanaries+1
	for n < len(pending) {
		r := reqs[pending[n]]
		need := 1
		if r.Risky {
			need = 2 // the canary before it
		}
		if used+need > limit && n > 0 {
			break
		}
		if heavy[r.Function] {
			if heavies == maxHeavy {
				break
			}
			heavies++
		}
		used += need
		n++
	}
	return pending[:n]
}

// sentSize is the number of places the requests at idx fill in a batch
// with their canaries before risky ones (the opening and closing ones not
// counted).
func sentSize(reqs []Req, idx []int) int {
	n := len(idx)
	for _, i := range idx {
		if reqs[i].Risky {
			n++
		}
	}
	return n
}

// answerOff answers the requests at pending whose function was turned off
// with that error, without sending them, and returns the others.
func (s *WS) answerOff(reqs []Req, out []Res, pending []int) []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.Off) == 0 {
		return pending
	}
	open := pending[:0:0]
	for _, i := range pending {
		if s.Off[reqs[i].Function] {
			out[i] = Res{Function: reqs[i].Function, Err: offError(reqs[i].Function)}
			continue
		}
		open = append(open, i)
	}
	return open
}

// offError is the answer to a request of a function turned off.
func offError(function string) error {
	return &Error{Msg: "this Moodle site does not offer " + function + " to this token", Code: "functionmissing"}
}

// timedOut tells whether a batch failed for taking too long while ctx
// still has time.
func timedOut(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var ne net.Error
	return (errors.As(err, &ne) && ne.Timeout()) || errors.Is(err, context.DeadlineExceeded)
}

// lost tells whether a batch failed on the way, with no answer of the
// site's: a transport error, not a page, an outage or an unreadable
// answer, which are the site's own (*Error) and fail every request alike.
func lost(err error) bool {
	var me *Error
	return !errors.As(err, &me) && !errors.Is(err, netguard.ErrTooLarge) && !errors.Is(err, context.Canceled)
}

// fillAt gives every answer still open (no answer, no error) at the
// positions idx the error.
func fillAt(out []Res, idx []int, err error) {
	for _, i := range idx {
		if out[i].Err == nil && out[i].Raw == nil {
			out[i].Err = err
		}
	}
}

// single runs one request on its own into res; an answer about another
// entity becomes an error, and a function turned off meanwhile is
// answered with that error without being sent. Only a refused token is
// returned.
func (s *WS) single(ctx context.Context, r Req, res *Res) error {
	s.mu.Lock()
	off := s.Off[r.Function]
	s.mu.Unlock()
	if off {
		*res = Res{Function: r.Function, Err: offError(r.Function)}
		return nil
	}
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

// parallel runs the requests at the positions idx one by one,
// singleWorkers at a time, each answer in its place. A refused token or
// the end of ctx stops it: the requests not sent carry that error, which
// parallel returns when an answer carries it.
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

// verify checks the answers at the positions idx of one batch against
// their requests. When one names another entity than asked for, or the
// canaries were not in place (untrusted), the batch is out of step:
// batching is turned off for the rest of the session, and every answer it
// holds that no id confirmed (failures too) is asked again on its own.
// Otherwise the answers no canary closes (open: after the last canary
// answered, in a batch that stopped early) that no id confirmed are asked
// again on their own, and the session keeps batching. A failure there
// stays: a refusal is no data to mix up.
func (s *WS) verify(ctx context.Context, reqs []Req, out []Res, idx []int, untrusted bool, open map[int]bool) error {
	got := make(map[int]verdict, len(idx))
	bad := untrusted
	for _, i := range idx {
		if out[i].Err == nil {
			got[i] = checkAnswer(reqs[i], out[i].Raw, s.Info.UserID)
			bad = bad || got[i] == mismatched
		}
	}
	if !bad && len(open) == 0 {
		return nil
	}
	if bad {
		s.noBatch = true
	}
	var again []int
	for _, i := range idx {
		if got[i] == matched || (!bad && (out[i].Err != nil || !open[i])) {
			continue
		}
		again = append(again, i)
		out[i] = Res{Function: reqs[i].Function}
	}
	if len(again) == 0 {
		return nil
	}
	s.mu.Lock()
	s.Rechecked += len(again)
	s.mu.Unlock()
	return s.parallel(ctx, reqs, out, again)
}

// canary brackets every batch of several requests: two open it, one
// stands before every risky request and one closes it. It is an action
// events read of a window in 1970, which finds nothing and answers in a
// shape no other request has ("firstid"). When the canary answers are not
// in their places, or a canary answer stands in the place of another
// request, Moodle answered out of step, also for answers that name no
// entity. Two open so that the bracket is not symmetric: a batch answered
// back to front is caught too. A Moodle that stops early (a failing
// request) answers no canary after it: the answers before the last canary
// answered are closed by it, those after it are trusted only where an id
// confirms them (verify). The canary before a risky request closes
// everything before it, so a refusal there, the common early stop, leaves
// nothing open. The canary is sent also from a view of Only: it reads
// nothing of the user's.
func canary() Req {
	return Req{Function: FnActionEvents, Params: url.Values{"timesortfrom": {"1"}, "timesortto": {"2"}, "limitnum": {"1"}}}
}

// openCanaries open every batch of several requests.
const openCanaries = 2

func isCanary(raw []byte) bool {
	if !bytes.Contains(raw, []byte(`"firstid"`)) {
		return false
	}
	var v map[string]present
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	_, events := v["events"]
	_, first := v["firstid"]
	return events && first
}

// batchAnswer is one answer of a batch.
type batchAnswer struct {
	Error     Bool      `json:"error"`
	Data      *jsonText `json:"data"`
	Exception *string   `json:"exception"`
}

// canaryIn tells whether a batch answer is the canary's.
func (a batchAnswer) canaryIn() bool {
	return !bool(a.Error) && a.Data != nil && isCanary(*a.Data)
}

// layout places the requests at idx and the canaries in a batch: sent are
// the requests in sending order, at[k] is the place of idx[k] in sent (-1
// marks a canary in place). Without canaries (one request, or no action
// events function) sent holds the requests only.
func layout(reqs []Req, idx []int, canaries bool) (sent []Req, at []int) {
	sent = make([]Req, 0, len(idx)+sentSize(reqs, idx)+openCanaries+1)
	at = make([]int, len(idx))
	if canaries {
		for range openCanaries {
			sent = append(sent, canary())
		}
	}
	for k, i := range idx {
		if canaries && reqs[i].Risky && sent[len(sent)-1].Function != FnActionEvents {
			sent = append(sent, canary())
		}
		at[k] = len(sent)
		sent = append(sent, reqs[i])
	}
	if canaries {
		sent = append(sent, canary())
	}
	return sent, at
}

// batch sends the requests at the positions idx as one batch; done is how
// many of them Moodle answered (it stops at the first failing one, so the
// rest go in the next batch). untrusted: a canary answer is not in its
// place or stands in another request's, or Moodle sent more answers than
// asked for. open are the answered positions no canary closes (none
// without canaries when every request was answered).
func (s *WS) batch(ctx context.Context, reqs []Req, out []Res, idx []int) (done int, untrusted bool, open map[int]bool, err error) {
	canaries := len(idx) > 1 && s.Has(FnActionEvents)
	sent, at := layout(reqs, idx, canaries)
	isReq := make(map[int]bool, len(at))
	for _, p := range at {
		isReq[p] = true
	}
	form := url.Values{}
	for i, r := range sent {
		args, err := nestParams(r.Params)
		if err != nil {
			return 0, false, nil, err
		}
		p := "requests[" + strconv.Itoa(i) + "]"
		form.Set(p+"[function]", r.Function)
		form.Set(p+"[arguments]", args)
	}
	var answer struct {
		Responses []batchAnswer `json:"responses"`
	}
	// Not noted: a batch refused as a whole for "function missing" names
	// an inner function the site does not know, not the batch function;
	// run turns batching off for the session.
	if err := s.send(ctx, BatchFunction, form, &answer); err != nil {
		return 0, false, nil, err
	}
	resp := answer.Responses
	untrusted = len(resp) > len(sent) || (canaries && len(resp) < openCanaries) // a canary never fails
	// Answers before closedTo are closed: all of a batch answered in
	// full (its closing canary is checked below), else those before the
	// last canary answered.
	complete := len(resp) >= len(sent)
	closedTo := -1
	if complete {
		closedTo = len(sent)
	}
	for p := range min(len(resp), len(sent)) {
		switch {
		case !isReq[p]:
			untrusted = untrusted || !resp[p].canaryIn()
			if !complete {
				closedTo = p
			}
		case canaries && sent[p].Function != FnActionEvents && resp[p].canaryIn():
			untrusted = true // a canary's answer in the place of another request
		}
	}
	open = map[int]bool{}
	var authErr error
	for k, i := range idx {
		p := at[k]
		if p >= len(resp) {
			break
		}
		done = k + 1
		if p > closedTo {
			open[i] = true
		}
		a := resp[p]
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
	return done, untrusted, open, authErr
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
