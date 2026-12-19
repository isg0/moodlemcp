// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/isg0/moodlemcp/tools"
)

// toolGroups are the group names --tools and --deny-tools take besides
// tool names.
var toolGroups = []tools.Group{tools.GroupRead, tools.GroupDiscovery, tools.GroupTeach, tools.GroupWrite, tools.GroupLocal, tools.GroupGraph}

// errToolNames is the hint of a --tools or --deny-tools list that names
// no tool or group.
var errToolNames = errors.New("names a tool or group that does not exist; the groups are read, discovery, teach, write, local and graph, and \"moodlemcp tools\" lists the tools")

// errToolListEmpty is a --tools or --deny-tools list without a name.
var errToolListEmpty = errors.New("is empty: name tools or groups, such as moodle_due,discovery (\"moodlemcp tools\" lists them), or leave it out for every tool")

// toolList is the repeatable, comma-separated --tools and --deny-tools
// flag.
type toolList []string

func (l *toolList) String() string { return strings.Join(*l, ",") }

func (l *toolList) Set(v string) error {
	names := splitTools(v)
	if len(names) == 0 {
		return errToolListEmpty
	}
	*l = append(*l, names...)
	return nil
}

// splitTools splits a comma-separated list of tool or group names.
func splitTools(v string) []string {
	var out []string
	for part := range strings.SplitSeq(v, ",") {
		if part = strings.ToLower(strings.TrimSpace(part)); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// toolFilter narrows the tools the policy offers: only those Allow names
// (every tool when Allow is nil), never those Deny names. A name is a tool
// name or a group. It never widens the policy: a write tool still needs
// --allow-write.
type toolFilter struct {
	Allow, Deny []string
}

// matches tells whether a list names the tool or its group.
func matches(list []string, t *tools.Tool) bool {
	return slices.Contains(list, t.Name) || slices.Contains(list, string(t.Group))
}

func (f toolFilter) allows(t *tools.Tool) bool {
	if f.Allow != nil && !matches(f.Allow, t) {
		return false
	}
	return !matches(f.Deny, t)
}

// pluginToolHints name the plugin settings behind the variables.
var pluginToolHints = map[string]string{
	"MOODLEMCP_TOOLS":      "(plugin: the Tools setting)",
	"MOODLEMCP_DENY_TOOLS": "(plugin: the Denied tools setting)",
}

// toolSource is one setting's tool list and the setting's name.
type toolSource struct {
	names []string
	from  string
}

// check refuses a name that is neither a registered tool nor a group;
// each source names its setting in the error, plugin adds the plugin
// setting's name.
func (f toolFilter) check(reg *tools.Registry, sources []toolSource, plugin bool) error {
	known := map[string]bool{}
	for _, g := range toolGroups {
		known[string(g)] = true
	}
	for _, t := range reg.Tools() {
		known[t.Name] = true
	}
	// Registered only with a data folder, and deniable without one.
	for _, n := range []string{tools.ToolDownload, tools.ToolGraphSync, tools.ToolGraphQuery, tools.ToolGraphWrite, tools.ToolGraphExport} {
		known[n] = true
	}
	for _, l := range sources {
		for _, n := range l.names {
			if !known[n] {
				hint := ""
				if plugin {
					hint = pluginToolHints[l.from]
				}
				return withHint(fmt.Errorf("%s %w", l.from, errToolNames), hint)
			}
		}
	}
	return nil
}

// filteredPolicy is the StaticPolicy with a toolFilter on top. Embedding
// keeps the StaticPolicy's extensions (the unscoped reads).
type filteredPolicy struct {
	*tools.StaticPolicy
	filter toolFilter
}

// ToolAllowed implements tools.Policy.
func (p *filteredPolicy) ToolAllowed(t *tools.Tool) bool {
	// moodle_login is how a filtered server gets its token at all: only
	// denying it by name hides it, not an allow list or its group.
	if t.Name == toolLogin {
		return p.StaticPolicy.ToolAllowed(t) && !slices.Contains(p.filter.Deny, toolLogin)
	}
	return p.StaticPolicy.ToolAllowed(t) && p.filter.allows(t)
}

// listTools prints every tool with its group ("moodlemcp tools").
func listTools(w io.Writer) int {
	// A data folder lists moodle_download and the graph tools too; listing
	// never touches it.
	reg, err := tools.New(nil, tools.Options{DataDir: "."})
	if err != nil {
		_, _ = fmt.Fprintln(w, "moodlemcp:", err)
		return 1
	}
	for _, t := range reg.Tools() {
		_, _ = fmt.Fprintf(w, "%-10s %s\n", t.Group, t.Name)
	}
	return 0
}

// toolSettings resolves --tools and --deny-tools. The allow list: the
// flag wins over the environment (MOODLEMCP_TOOLS), the environment over
// the config file (tools); each replaces the one below it. The deny lists
// (--deny-tools, MOODLEMCP_DENY_TOOLS, denyTools) add up: a tool any of
// them names stays denied, so no later setting brings back a tool an
// earlier one took away.
func (c *config) toolSettings(set map[string]bool, v *flagValues, getenv env) error {
	sources := func(file []string, fileKey, envKey, flagName string, flagVal toolList) ([]toolSource, error) {
		var out []toolSource
		if file != nil {
			s := toolSource{splitTools(strings.Join(file, ",")), "the config file's \"" + fileKey + "\""}
			if len(s.names) == 0 {
				return nil, fmt.Errorf("%s %w", s.from, errToolListEmpty)
			}
			out = append(out, s)
		}
		if e := getenv(envKey); strings.TrimSpace(e) != "" {
			s := toolSource{splitTools(e), envKey}
			if len(s.names) == 0 {
				return nil, fmt.Errorf("%s %w", s.from, errToolListEmpty)
			}
			out = append(out, s)
		}
		if set[flagName] {
			out = append(out, toolSource{slices.Clone([]string(flagVal)), "--" + flagName})
		}
		return out, nil
	}
	allow, err := sources(c.ToolNames, "tools", "MOODLEMCP_TOOLS", "tools", v.tools)
	if err != nil {
		return err
	}
	deny, err := sources(c.DenyToolNames, "denyTools", "MOODLEMCP_DENY_TOOLS", "deny-tools", v.denyTools)
	if err != nil {
		return err
	}
	c.Tools, c.toolSources = toolFilter{}, nil
	if len(allow) > 0 {
		last := allow[len(allow)-1]
		c.Tools.Allow = last.names
		c.toolSources = append(c.toolSources, last)
	}
	for _, s := range deny {
		for _, n := range s.names {
			if !slices.Contains(c.Tools.Deny, n) {
				c.Tools.Deny = append(c.Tools.Deny, n)
			}
		}
		c.toolSources = append(c.toolSources, s)
	}
	return nil
}
