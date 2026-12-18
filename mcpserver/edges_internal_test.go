// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/tools"
)

// The confirmation text is what the user agrees to: the summary, the
// warning when there is one, and the values that will be sent when
// there are any.
func TestConfirmMessageShowsWhatIsSent(t *testing.T) {
	t.Parallel()
	full := confirmMessage(tools.Preview{Summary: "Reply to X", Warning: "Everyone in the course sees it.", Details: map[string]any{"subject": "Re: X"}})
	for _, want := range []string{"Reply to X", "\n\nEveryone in the course sees it.", "\n\nThis will be sent:\n", `"subject": "Re: X"`} {
		if !strings.Contains(full, want) {
			t.Errorf("the message lacks %q:\n%s", want, full)
		}
	}
	if got := confirmMessage(tools.Preview{Summary: "Reply to X"}); got != "Reply to X" {
		t.Errorf("no warning, no details: %q", got)
	}
}

// Confirmation through MRTR needs protocol 2026-07-28 and a client that
// answers form elicitations; an empty elicitation object means form, a
// client that offers only URL elicitation does not get a form.
func TestMRTRNeedsFormElicitation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		version string
		elicit  any
		want    bool
	}{
		{"form", Version20260728, map[string]any{"form": map[string]any{}}, true},
		{"empty object", Version20260728, map[string]any{}, true},
		{"form and url", Version20260728, map[string]any{"form": map[string]any{}, "url": map[string]any{}}, true},
		{"url only", Version20260728, map[string]any{"url": map[string]any{}}, false},
		{"no elicitation", Version20260728, nil, false},
		{"older protocol", "2025-11-25", map[string]any{"form": map[string]any{}}, false},
	} {
		caps := map[string]any{}
		if c.elicit != nil {
			caps["elicitation"] = c.elicit
		}
		req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "x", Meta: mcp.Meta{
			mcp.MetaKeyProtocolVersion: c.version, mcp.MetaKeyClientCapabilities: caps}}}
		if got := mrtrMode(req); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The server cache keeps maxServers servers and evicts the one used
// longest ago: a server just used stays.
func TestServerCacheEvictsTheLeastRecentlyUsed(t *testing.T) {
	t.Parallel()
	reg, err := tools.New(nil, tools.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := newServerCache(false)
	o := Options{}
	o.defaults()
	read := &tools.StaticPolicy{}
	sess := func(i int) tools.Session {
		return &tools.StaticSession{SiteURL: &url.URL{Scheme: "https", Host: "s" + strconv.Itoa(i) + ".example.org"}}
	}
	first := c.get(t.Context(), reg, sess(0), read, o)
	second := c.get(t.Context(), reg, sess(1), read, o)
	for i := 2; i < maxServers; i++ {
		c.get(t.Context(), reg, sess(i), read, o)
	}
	if n := c.size(); n != maxServers {
		t.Fatalf("%d cached servers after %d callers", n, maxServers)
	}
	if c.get(t.Context(), reg, sess(0), read, o) != first { // used again: now the most recent
		t.Fatal("a cached server was built again")
	}
	c.get(t.Context(), reg, sess(maxServers), read, o)
	if n := c.size(); n != maxServers {
		t.Errorf("%d cached servers, want %d", n, maxServers)
	}
	if c.get(t.Context(), reg, sess(0), read, o) != first {
		t.Error("the server used last was evicted")
	}
	if c.get(t.Context(), reg, sess(1), read, o) == second {
		t.Error("the server used longest ago was kept")
	}
}

// missingTools names every tool the text uses that is not offered,
// each once, sorted.
func TestMissingToolsNamesEachOnce(t *testing.T) {
	t.Parallel()
	got := missingTools("moodle_zeta, then moodle_alpha, then moodle_zeta and moodle_here", map[string]bool{"moodle_here": true})
	if !slices.Equal(got, []string{"moodle_alpha", "moodle_zeta"}) {
		t.Errorf("missing: %v", got)
	}
}

// promptByName is the prompt definition of name.
func promptByName(t *testing.T, name string) promptDef {
	t.Helper()
	for _, d := range prompts() {
		if d.name == name {
			return d
		}
	}
	t.Fatalf("no prompt %s", name)
	return promptDef{}
}

// promptTextFor runs the prompt with args and the offered tools.
func promptTextFor(t *testing.T, d promptDef, args map[string]string, have map[string]bool) string {
	t.Helper()
	res, err := promptHandler(d, have)(t.Context(), &mcp.GetPromptRequest{Params: &mcp.GetPromptParams{Name: d.name, Arguments: args}})
	if err != nil {
		t.Fatal(err)
	}
	return res.Messages[0].Content.(*mcp.TextContent).Text
}

// The "Tools not offered here" line lists every missing tool and is
// absent when every tool the prompt names is offered.
func TestPromptMissingToolsLine(t *testing.T) {
	t.Parallel()
	d := promptByName(t, "exam_prep")
	args := map[string]string{"course": "Analysis I"}
	text := promptTextFor(t, d, args, map[string]bool{})
	_, line, ok := strings.Cut(text, "\nTools not offered here: ")
	if !ok {
		t.Fatalf("no tool offered, no missing line:\n%s", text)
	}
	line, _, _ = strings.Cut(line, ". Skip those steps")
	names := strings.Split(line, ", ")
	if len(names) < 2 {
		t.Fatalf("only %v named as missing", names)
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	if text := promptTextFor(t, d, args, have); strings.Contains(text, "Tools not offered here") {
		t.Errorf("every tool offered, still a missing line:\n%s", text)
	}
}

// The prompts that weigh topics carry the exam-signal rule; the others
// a short caution.
func TestExamSignalRulePerPrompt(t *testing.T) {
	t.Parallel()
	weigh := []string{"exam_prep", "exam_rules", "lecture_prep", "lecture_review", "exercise_create", "exam_patterns"}
	for _, d := range prompts() {
		args := map[string]string{}
		for _, a := range d.args {
			if a.required {
				args[a.name] = "Analysis I"
			}
		}
		text := promptTextFor(t, d, args, map[string]bool{})
		if got, want := strings.Contains(text, ruleSignals), slices.Contains(weigh, d.name); got != want {
			t.Errorf("%s: the exam-signal rule %v, want %v", d.name, got, want)
		}
		if !strings.Contains(text, ruleSignals) && !strings.Contains(text, "Never present a guess about what is exam-relevant as a fact.") {
			t.Errorf("%s: neither the rule nor the caution", d.name)
		}
	}
}

// A prompt argument of exactly the limit is accepted, one character more
// is refused.
func TestPromptArgumentLimit(t *testing.T) {
	t.Parallel()
	d := promptByName(t, "exam_rules")
	if _, err := promptArgs(d, map[string]string{"course": strings.Repeat("ä", maxPromptArg)}); err != nil {
		t.Errorf("%d characters refused: %v", maxPromptArg, err)
	}
	if _, err := promptArgs(d, map[string]string{"course": strings.Repeat("ä", maxPromptArg+1)}); err == nil {
		t.Errorf("%d characters accepted", maxPromptArg+1)
	}
}

// A workflow's steps are numbered from 1.
func TestStepsAreNumberedFromOne(t *testing.T) {
	t.Parallel()
	if got := steps("Read the rules.", "Plan the week."); got != "1. Read the rules.\n2. Plan the week." {
		t.Errorf("steps: %q", got)
	}
}
