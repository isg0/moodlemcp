// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"maps"
	"slices"
	"strings"

	"github.com/isg0/moodlemcp/drift"
	"github.com/isg0/moodlemcp/moodle"
)

// SawSite tells the drift watch which version a site (its base address)
// runs and which functions of the tools it offers. Every tool call does.
func (r *Registry) SawSite(site string, info moodle.SiteInfo) {
	if r.opts.Drift == nil {
		return
	}
	var offered []string
	for fn := range r.toolFunctions() {
		if info.Has(fn) {
			offered = append(offered, fn)
		}
	}
	r.opts.Drift.Site(site, info.Release, info.Version, offered)
}

// toolFunctions are the functions of every tool.
func (r *Registry) toolFunctions() map[string]bool {
	out := map[string]bool{}
	for _, t := range r.all() {
		for _, f := range t.Functions {
			out[f] = true
		}
	}
	return out
}

// saw gives the answers of a run to the drift watch.
func (c *call) saw(res []moodle.Res) {
	if c.drift == nil {
		return
	}
	for _, r := range res {
		if r.Err == nil && len(r.Raw) > 0 {
			c.drift.Saw(c.ws.Base.String(), r.Function, r.Raw)
		}
	}
}

// DriftReport is what the drift watch knows of a site (its base address):
// ok is false without a watch, or before the site's first call. A function
// the site took away is left out where a tool uses its successor.
func (r *Registry) DriftReport(site string) (drift.Report, bool) {
	rep, ok := r.opts.Drift.Report(site)
	if len(rep.Lost) > 0 {
		used := r.toolFunctions()
		rep.Lost = slices.DeleteFunc(rep.Lost, func(f string) bool {
			for u := range used {
				if moodle.Fallback(u) == f {
					return true
				}
			}
			return !used[f]
		})
	}
	return rep, ok
}

// DriftText says in one line what an update of the site changed, of the
// functions named (nil: all); "" for nothing.
func DriftText(rep drift.Report, functions []string) string {
	var parts []string
	of := func(f string) bool { return functions == nil || slices.Contains(functions, f) }
	for _, f := range rep.Lost {
		if of(f) {
			parts = append(parts, "the function "+f+" is gone")
		}
	}
	for _, c := range rep.Changes {
		switch {
		case !of(c.Function):
		case c.Now == "":
			parts = append(parts, c.Function+" no longer sends "+c.Field)
		default:
			parts = append(parts, c.Function+" sends "+c.Field+" as "+c.Now+", before as "+c.Was)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Since the site's Moodle was updated from " + shortRelease(rep.Before) + " to " + shortRelease(rep.Release) + " (first seen " + rep.Since + "), " +
		strings.Join(parts, "; ") + ". Answers that need this may be incomplete; a newer moodlemcp may know the change."
}

func shortRelease(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), " (")
	return moodle.Clip(s, 40)
}

// driftNote is the field "drift" of a tool's answer.
func (r *Registry) driftNote(s Session, t *Tool) string {
	if r.opts.Drift == nil || s == nil || s.Site() == nil || len(t.Functions) == 0 {
		return ""
	}
	rep, _ := r.DriftReport(s.Site().String())
	return DriftText(rep, t.Functions)
}

// withDriftField adds the field to a tool's output schema.
func withDriftField(t *Tool) {
	props, ok := t.OutputSchema["properties"].(map[string]any)
	if !ok {
		return
	}
	props = maps.Clone(props)
	props["drift"] = map[string]any{"type": "string"}
	t.OutputSchema = maps.Clone(t.OutputSchema)
	t.OutputSchema["properties"] = props
}
