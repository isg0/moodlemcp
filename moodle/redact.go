// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FormParams turns JSON arguments into Moodle's REST form: nested objects
// and lists become name[key] and name[0]; booleans 1 and 0.
func FormParams(args map[string]any) (url.Values, error) {
	out := url.Values{}
	for i, k := range slices.Sorted(maps.Keys(args)) {
		if !reArgName.MatchString(k) {
			return nil, fmt.Errorf("argument %d (in name order) has an invalid name: use letters, digits and underscores, up to 60", i+1)
		}
		if err := flatten(out, k, args[k], 0); err != nil {
			if errors.Is(err, errInnerName) {
				return nil, fmt.Errorf("an argument name inside argument %d (in name order) is invalid: "+
					"use letters, digits and underscores, up to 60", i+1)
			}
			return nil, err
		}
	}
	if len(out) > 200 {
		return nil, errors.New("too many arguments")
	}
	return out, nil
}

var reArgName = regexp.MustCompile(`^[a-zA-Z0-9_]{1,60}$`)

// errInnerName: a name inside an argument is invalid; FormParams names the
// argument by its place, never by the text sent.
var errInnerName = errors.New("invalid inner argument name")

func flatten(out url.Values, name string, v any, depth int) error {
	if depth > 4 {
		return errors.New("arguments nest too deep")
	}
	switch x := v.(type) {
	case nil:
		return nil
	case map[string]any:
		for k, e := range x {
			if !reArgName.MatchString(k) {
				return errInnerName
			}
			if err := flatten(out, name+"["+k+"]", e, depth+1); err != nil {
				return err
			}
		}
	case []any:
		for i, e := range x {
			if err := flatten(out, name+"["+strconv.Itoa(i)+"]", e, depth+1); err != nil {
				return err
			}
		}
	case bool:
		if x {
			out.Set(name, "1")
		} else {
			out.Set(name, "0")
		}
	case string:
		if len(x) > 2000 {
			return errors.New("an argument is too long")
		}
		out.Set(name, x)
	case float64:
		out.Set(name, strconv.FormatFloat(x, 'f', -1, 64))
	case json.Number:
		out.Set(name, x.String())
	default:
		return fmt.Errorf("unsupported argument type %T", v)
	}
	return nil
}

// TokenParam tells whether a form parameter would carry a credential or
// steer the web service call itself; arguments must never name one. Every
// part of a nested name counts ("options[0][wstoken]"), and every name
// that starts with moodlews or wstoken (moodlewssettingfilter and the
// other settings of the call) is refused.
func TokenParam(k string) bool {
	k = strings.ToLower(k)
	for part := range strings.SplitSeq(k, "[") {
		part = strings.TrimSuffix(part, "]")
		switch {
		case part == "wsfunction", strings.HasPrefix(part, "moodlews"), strings.HasPrefix(part, "wstoken"), Credential(part):
			return true
		}
	}
	return false
}

// tokenKeys are JSON keys and URL parameters that carry a credential.
var tokenKeys = map[string]bool{
	"token": true, "wstoken": true, "privatetoken": true, "filestoken": true, "access_token": true, "accesstoken": true,
	"key": true, "sesskey": true, "autologinkey": true, "password": true, "secret": true,
	"userprivateaccesskey": true, "privatekey": true, "api_key": true, "apikey": true,
}

// credentialParts are parts of a key that name a credential wherever they
// stand ("mytokenvalue", "userPrivateAccessKey").
var credentialParts = []string{"token", "privatekey", "privateaccesskey", "accesskey", "password", "secret", "sesskey"}

// Credential tells whether a JSON key or URL parameter names a credential
// (case is ignored): one of the known names, or a name that holds "token",
// "privatekey", "accesskey", "password", "secret" or "sesskey". Such keys
// are dropped from every answer.
func Credential(k string) bool {
	k = strings.ToLower(k)
	if tokenKeys[k] {
		return true
	}
	for _, p := range credentialParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}

var reTokenFile = regexp.MustCompile(`/tokenpluginfile\.php/[^/?#]+/`)

// RedactURL removes credentials from a URL: token query parameters go,
// user information goes, and a tokenpluginfile.php path loses its token
// segment (the file keeps its path under pluginfile.php). A link without
// a query, a user part or a token file path is returned as it is.
//
// A meeting passcode (a parameter Passcode names, such as pwd) goes too:
// it lets anyone with the link join. RedactURLKeepPasscodes keeps it, for
// the answer to an explicit request.
func RedactURL(raw string) string { return redactURL(raw, false) }

// RedactURLKeepPasscodes is RedactURL without removing meeting passcodes.
func RedactURLKeepPasscodes(raw string) string { return redactURL(raw, true) }

// passcodeKeys are URL parameters and JSON keys that carry a meeting
// passcode (Zoom's pwd, Webex's and others' passcode).
var passcodeKeys = map[string]bool{"pwd": true, "passwd": true, "pw": true, "passcode": true, "kenncode": true}

// Passcode tells whether a URL parameter or JSON key names a meeting
// passcode (case is ignored): pwd, passwd, pw, or a name that holds
// "passcode" or "kenncode". Answers drop them unless the user asked for
// the passcode.
func Passcode(k string) bool {
	k = strings.ToLower(k)
	return passcodeKeys[k] || strings.Contains(k, "passcode") || strings.Contains(k, "kenncode")
}

func redactURL(raw string, keep bool) string {
	if !strings.ContainsAny(raw, "?@") && !strings.Contains(raw, "tokenpluginfile.php") {
		return raw
	}
	s := reTokenFile.ReplaceAllString(raw, "/pluginfile.php/")
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return s
	}
	u.User = nil
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if Credential(k) || !keep && Passcode(k) {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// Redact walks a JSON answer: keys that name a credential are dropped,
// URLs lose their tokens and every other occurrence of the secrets is
// replaced. Numbers keep their exact text.
func Redact(raw json.RawMessage, secrets ...string) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false) // "<" and "&" stay as they are
	if err := enc.Encode(RedactValue(v, secrets...)); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// RedactValue is Redact on a decoded value.
func RedactValue(v any, secrets ...string) any { return redactValue(v, false, secrets) }

// RedactValueKeepPasscodes is RedactValue that keeps meeting passcodes
// (in links, in text and under a key Passcode names): the answer to the
// user's explicit request for a meeting's link with its passcode. Tokens
// and every other credential still go.
func RedactValueKeepPasscodes(v any, secrets ...string) any { return redactValue(v, true, secrets) }

func redactValue(v any, keep bool, secrets []string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if Credential(k) || !keep && Passcode(k) {
				delete(x, k)
				continue
			}
			clean := redactString(k, keep, secrets)
			if clean != k {
				// A key that holds a secret is renamed; a clash keeps
				// the value already there.
				delete(x, k)
				if _, taken := x[clean]; taken {
					continue
				}
			}
			x[clean] = redactValue(e, keep, secrets)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = redactValue(e, keep, secrets)
		}
		return x
	case string:
		return redactString(x, keep, secrets)
	}
	return v
}

// RedactString removes tokens from URLs in s, the values of credentials
// written as name=value in plain text ("token=...", "key=...") and every
// occurrence of the secrets, also escaped for a URL (query or path) or
// for HTML. Text without a link that holds a query, a user part or a
// token file path, and without a name=value pair, costs a scan only.
// Meeting passcodes go too: in links (Passcode), as pwd=... and after a
// label such as "Passcode:" or "Kenncode:" in text.
func RedactString(s string, secrets ...string) string { return redactString(s, false, secrets) }

func redactString(s string, keep bool, secrets []string) string {
	if strings.Contains(s, "tokenpluginfile.php") || (strings.Contains(s, "://") && strings.ContainsAny(s, "?@")) {
		if !strings.ContainsAny(s, " \n\t\"<>") {
			s = redactURL(s, keep)
		} else {
			s = reURLInText.ReplaceAllStringFunc(s, func(u string) string { return redactURL(u, keep) })
			s = reTokenFile.ReplaceAllString(s, "/pluginfile.php/")
		}
	}
	if hasPair(s) {
		s = reCredentialInText.ReplaceAllStringFunc(s, func(m string) string { return redactPair(m, keep) })
	}
	if !keep && strings.ContainsAny(s, ":：") && passcodeLabel(s) {
		s = rePasscodeInText.ReplaceAllString(s, "${1}[redacted]")
	}
	for _, sec := range secrets {
		if len(sec) < 8 {
			continue
		}
		s = strings.ReplaceAll(s, sec, "[redacted]")
		for _, form := range [...]string{url.QueryEscape(sec), url.PathEscape(sec), html.EscapeString(sec)} {
			if form != sec {
				s = strings.ReplaceAll(s, form, "[redacted]")
			}
		}
	}
	return s
}

// hasPair tells whether s holds a name=value pair: an "=" right after a
// letter, digit or "_" (reCredentialInText's names).
func hasPair(s string) bool {
	for i := strings.IndexByte(s, '='); i >= 0; {
		if i > 0 {
			c := s[i-1]
			if c == '_' || ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') {
				return true
			}
		}
		j := strings.IndexByte(s[i+1:], '=')
		if j < 0 {
			return false
		}
		i += 1 + j
	}
	return false
}

// redactPair takes one match of reCredentialInText apart by hand (not
// with a second regex pass) and drops the value when the name is a
// credential (or, unless kept, a meeting passcode).
func redactPair(m string, keep bool) string {
	start := 0
	if c := m[0]; c != '_' && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
		_, start = utf8.DecodeRuneInString(m) // the character before the name ("=" or "é" too)
	}
	eq := start + strings.IndexByte(m[start:], '=')
	if name := m[start:eq]; !Credential(name) && (keep || !Passcode(name)) {
		return m
	}
	return m[:eq+1] + "[redacted]"
}

var reURLInText = regexp.MustCompile(`https?://[^\s"'<>]+`)

// passcodeLabel tells cheaply (no allocation) whether s may hold a
// label of rePasscodeInText: "pass", "kenn", "pwd" or "zugang" in any
// case.
func passcodeLabel(s string) bool {
	for i := 0; i+3 <= len(s); i++ {
		switch s[i] | 0x20 {
		case 'p', 'k', 'z':
		default:
			continue
		}
		for _, w := range [...]string{"pass", "kenn", "pwd", "zugang"} {
			if i+len(w) <= len(s) && strings.EqualFold(s[i:i+len(w)], w) {
				return true
			}
		}
	}
	return false
}

// rePasscodeInText finds a passcode after its label in text ("Passcode:
// 123", "Kenncode: 123", "Meeting-Passwort: abc"); group 1 is the label
// and what follows it up to the value. The value stops at a tag, quote
// or entity, so the markup after it in HTML stays whole, and never
// starts with "[", so "[redacted]" is left as it is on a second pass.
var rePasscodeInText = regexp.MustCompile(`(?i)(\b(?:pass(?:code|wort|word)|kenn(?:code|wort)|pwd|zugangscode)\s*[:：]\s*)` +
	`[^\s,;)\[\]<>"'&]+`)

// reCredentialInText finds name=value pairs in text: the name stands on
// its own (not after a letter, digit, "_" or "-"), the value runs to a
// space, quote, bracket or separator.
var reCredentialInText = regexp.MustCompile(`(^|[^A-Za-z0-9_\-])([A-Za-z0-9_]+)=([^\s&"'<>#;,()\[\]{}]+)`)

var (
	// reBlockTag: tags that start or end a line; reCellTag: table cells,
	// which keep a row on one line with a space between them.
	reBlockTag = regexp.MustCompile(`(?i)<\s*/?\s*(br|p|div|li|h[1-6]|tr|hr|table|ul|ol|blockquote|pre|dt|dd)\b[^>]*>`)
	reCellTag  = regexp.MustCompile(`(?i)<\s*/?\s*(td|th)\b[^>]*>`)
	reTag      = regexp.MustCompile(`<[^>]*>`)
	reSpaces   = regexp.MustCompile(`[ \t\f\v\x{00a0}]+`)
	reBlank    = regexp.MustCompile(`\n\s*\n+`)
)

// reImg is an image tag; reAlt and reSrc its alt text and address.
var (
	reImg = regexp.MustCompile(`(?i)<\s*img\b[^>]*>`)
	reAlt = regexp.MustCompile(`(?i)\balt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	reSrc = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// imageMark is the text of an image tag: "[image: alt text]", else
// "[image: file name]" (never the address, which may carry a token),
// else "[image]".
func imageMark(tag string) string {
	attr := func(re *regexp.Regexp) string {
		m := re.FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return strings.TrimSpace(m[1] + m[2])
	}
	name := attr(reAlt)
	if src := attr(reSrc); name == "" && !strings.HasPrefix(strings.ToLower(src), "data:") {
		if u, err := url.Parse(src); err == nil && strings.Trim(u.Path, "/") != "" {
			name = path.Base(u.Path)
		}
	}
	if name == "" {
		return " [image] "
	}
	return " [image: " + Clip(name, 100) + "] "
}

// HTMLText reduces Moodle HTML to plain text: block tags (paragraphs,
// lists, headings, rules, table rows) become line breaks, table cells
// spaces, an image a mark with its alt text or file name (imageMark),
// other tags go, entities are decoded, spaces collapse.
func HTMLText(s string) string {
	s = reImg.ReplaceAllStringFunc(s, imageMark)
	s = reBlockTag.ReplaceAllString(s, "\n")
	s = reCellTag.ReplaceAllString(s, " ")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.Map(func(r rune) rune {
		if r == '\n' || !unicode.IsControl(r) {
			return r
		}
		return ' '
	}, s)
	s = reSpaces.ReplaceAllString(s, " ")
	var b strings.Builder
	first := true
	for l := range strings.SplitSeq(s, "\n") {
		if !first {
			b.WriteByte('\n')
		}
		first = false
		b.WriteString(strings.TrimSpace(l))
	}
	s = b.String()
	return strings.TrimSpace(reBlank.ReplaceAllString(s, "\n"))
}

// Clip cuts s to at most n runes, without copying a text that fits.
func Clip(s string, n int) string {
	if len(s) <= n || utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := 0
	for i := range s {
		if runes == n {
			return s[:i]
		}
		runes++
	}
	return s
}

// httpURL tells whether raw is a plain web link.
func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && len(raw) <= 2000
}
