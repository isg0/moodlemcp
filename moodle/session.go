// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

package moodle

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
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

// NewWS starts a session with a known site info.
func (c *Client) NewWS(base *url.URL, token string, info SiteInfo) *WS {
	return &WS{c: c, Base: base, token: token, Info: info, Off: map[string]bool{}}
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
func (s *WS) Has(function string) bool { return s.Info.Has(function) && !s.Off[function] }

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
		s.Off[function] = true
	}
}

// Call runs one function on its own.
func (s *WS) Call(ctx context.Context, function string, params url.Values, out any) error {
	s.Requests++
	err := s.c.Call(ctx, s.Base, s.token, function, params, out)
	s.note(function, err)
	return err
}

// One runs one request and decodes its answer.
func (s *WS) One(ctx context.Context, r Req, out any) error {
	return s.Call(ctx, r.Function, r.Params, out)
}

// Run runs requests and returns their answers in order: in batches of up
// to batchSize when the site offers batching, else one by one. Only a
// refused token ends the run early (ErrAuth); every other failure stays
// with its answer. A function the site does not offer is turned off.
func (s *WS) Run(ctx context.Context, reqs []Req) ([]Res, error) {
	out := make([]Res, len(reqs))
	for i, r := range reqs {
		out[i].Function = r.Function
	}
	next := 0
	for next < len(reqs) {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if !s.Batching() {
			if err := s.single(ctx, reqs[next], &out[next]); err != nil {
				return out, err
			}
			next++
			continue
		}
		end := min(next+batchSize-1, len(reqs)) // one place for the canary
		done, untrusted, err := s.batch(ctx, reqs[next:end], out[next:end])
		if errors.Is(err, ErrAuth) {
			return out, err
		}
		if err != nil {
			// The batch call itself failed: a site without it falls back
			// to single calls; any other failure is every answer's.
			if FeatureOff(err) {
				s.noBatch = true
				continue
			}
			for i := next; i < end; i++ {
				out[i].Err = err
			}
			next = end
			continue
		}
		if done == 0 {
			s.noBatch = true
			continue
		}
		if err := s.verify(ctx, reqs[next:next+done], out[next:next+done], untrusted); err != nil {
			return out, err
		}
		next += done
	}
	return out, nil
}

// single runs one request on its own into res; an answer about another
// entity becomes an error. Only a refused token is returned.
func (s *WS) single(ctx context.Context, r Req, res *Res) error {
	var raw json.RawMessage
	err := s.Call(ctx, r.Function, r.Params, &raw)
	res.Raw, res.Err = raw, err
	if err == nil && checkAnswer(r, raw, s.Info.UserID) == mismatched {
		res.Raw, res.Err = nil, mismatchError(r.Function)
	}
	if errors.Is(err, ErrAuth) {
		return err
	}
	return nil
}

// verify checks the answers of one batch against their requests. When
// one names another entity than asked for, the batch is out of step:
// every answer it holds that no id confirmed (failures too) is asked
// again on its own.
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
	for i := range reqs {
		if got[i] == matched {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		s.Rechecked++
		out[i] = Res{Function: reqs[i].Function}
		if err := s.single(ctx, reqs[i], &out[i]); err != nil {
			return err
		}
	}
	return nil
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
			Error     Bool    `json:"error"`
			Data      *string `json:"data"`
			Exception *string `json:"exception"`
		} `json:"responses"`
	}
	if err := s.Call(ctx, BatchFunction, form, &answer); err != nil {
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
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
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
	b, err := json.Marshal(listify(root))
	return string(b), err
}

func splitKey(k string) []string {
	i := strings.IndexByte(k, '[')
	if i < 0 {
		return []string{k}
	}
	out := []string{k[:i]}
	for _, part := range strings.Split(k[i+1:], "[") {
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
