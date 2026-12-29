// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/isg0/moodlemcp/tools"
)

// graphFlags are the graph command's own flags.
type graphFlags struct {
	term, termFrom, termTo, semester, teacher, format string
	course                                            int64
	noOutlines, stale                                 bool
}

func (g *graphFlags) define(fs *flag.FlagSet) {
	fs.Int64Var(&g.course, "course", 0, "graph: only this course id")
	fs.StringVar(&g.term, "term", "", "graph sync: current (default), past, future or all")
	fs.StringVar(&g.termFrom, "term-from", "", "graph sync: courses starting from YYYY-MM-DD")
	fs.StringVar(&g.termTo, "term-to", "", "graph sync: courses starting until YYYY-MM-DD")
	fs.StringVar(&g.semester, "semester", "", "graph sync: a semester, such as \"WiSe 2026/27\"")
	fs.StringVar(&g.teacher, "teacher", "", "graph sync: courses of this teacher")
	fs.BoolVar(&g.noOutlines, "no-outlines", false, "graph sync: do not read the files' headings")
	fs.StringVar(&g.format, "format", "", "graph export: obsidian, graphml, cytoscape, mermaid (comma-separated; default all)")
	fs.BoolVar(&g.stale, "stale", false, "graph export: also what Moodle no longer has")
}

// args is the tool call of the flags.
func (g *graphFlags) args(sub string) (string, json.RawMessage) {
	m := map[string]any{}
	if g.course > 0 {
		m["courseId"] = g.course
	}
	if sub == "export" {
		var fs []string
		for f := range strings.SplitSeq(g.format, ",") {
			if f = strings.TrimSpace(f); f != "" {
				fs = append(fs, f)
			}
		}
		if fs != nil {
			m["formats"] = fs
		}
		if g.stale {
			m["includeStale"] = true
		}
		raw, _ := json.Marshal(m)
		return tools.ToolGraphExport, raw
	}
	for k, v := range map[string]string{"term": g.term, "termFrom": g.termFrom, "termTo": g.termTo, "semester": g.semester, "teacher": g.teacher} {
		if v = strings.TrimSpace(v); v != "" {
			m[k] = v
		}
	}
	if g.noOutlines {
		m["outlines"] = false
	}
	raw, _ := json.Marshal(m)
	return tools.ToolGraphSync, raw
}

// graphCommand runs "moodlemcp graph sync" (moodle_graph_sync) or
// "moodlemcp graph export" (moodle_graph_export) on the data folder.
func graphCommand(ctx context.Context, args []string, getenv env, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		usage(stdout)
		return 0
	}
	if len(args) == 0 || args[0] != "sync" && args[0] != "export" {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: graph needs sync or export (run \"moodlemcp help\")")
		return 2
	}
	sub := args[0]
	var g graphFlags
	cfg, err := loadConfigWith(ctx, args[1:], getenv, g.define)
	if errors.Is(err, flag.ErrHelp) {
		usage(stdout)
		return 0
	}
	if err != nil {
		var perr *parseError
		if errors.As(err, &perr) {
			_, _ = fmt.Fprintf(stderr, "moodlemcp: %v (run \"moodlemcp help\")\n", perr.err)
		} else {
			_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
		}
		return 2
	}
	if cfg.DataDir == "" {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: the graph lives in the data folder: name one (--data-dir, MOODLEMCP_DATA_DIR, dataDir)")
		return 2
	}
	cfg.HTTP, cfg.downloadTimeout = "", cliDownloadTimeout
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.logLevel()}))
	a, err := newApp(ctx, cfg, log)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
		return 2
	}
	defer a.drift.Flush()
	name, raw := g.args(sub)
	ans, err := a.reg.Call(ctx, a.sess, a.pol, name, raw, tools.Confirm{})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", name, "is not offered (check --tools and --deny-tools)")
		return 2
	}
	if ans.Err != "" {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: graph", sub, "failed:", ans.Err)
		return 1
	}
	base, _ := dataFolder(cfg.DataDir)
	return printGraph(stdout, stderr, name, ans.Value, base)
}

// printGraph prints a graph tool's answer; 1 when a read failed.
func printGraph(stdout, stderr io.Writer, name string, raw json.RawMessage, base string) int {
	var v struct {
		File    string `json:"file"`
		Courses []struct {
			ID     int64  `json:"courseId"`
			Course string `json:"course"`
			Gone   bool   `json:"gone"`
		} `json:"courses"`
		Counts   struct{ Added, Seen, Stale int } `json:"counts"`
		Outlines struct{ Read, Unchanged, Later, Failed int }
		Folder   string   `json:"folder"`
		Written  int      `json:"written"`
		Unchange int      `json:"unchanged"`
		Removed  int      `json:"removed"`
		Kept     []string `json:"kept"`
		Errors   []string `json:"errors"`
		Note     string   `json:"note"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: the answer could not be read")
		return 1
	}
	if name == tools.ToolGraphSync {
		for _, c := range v.Courses {
			if c.Gone {
				_, _ = fmt.Fprintf(stdout, "gone: course %d (marked stale)\n", c.ID)
				continue
			}
			_, _ = fmt.Fprintf(stdout, "synced: %s (%d)\n", c.Course, c.ID)
		}
		_, _ = fmt.Fprintf(stdout, "%d added, %d seen, %d stale; outlines: %d read, %d unchanged, %d later, %d failed\n",
			v.Counts.Added, v.Counts.Seen, v.Counts.Stale, v.Outlines.Read, v.Outlines.Unchanged, v.Outlines.Later, v.Outlines.Failed)
		_, _ = fmt.Fprintln(stdout, "graph file:", filepath.Join(base, filepath.FromSlash(v.File)))
	} else {
		for _, k := range v.Kept {
			_, _ = fmt.Fprintln(stdout, "kept (changed by you):", k)
		}
		_, _ = fmt.Fprintf(stdout, "%d written, %d unchanged, %d removed in %s\n", v.Written, v.Unchange, v.Removed,
			filepath.Join(base, filepath.FromSlash(v.Folder)))
	}
	if v.Note != "" {
		_, _ = fmt.Fprintln(stdout, v.Note)
	}
	for _, e := range v.Errors {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", e)
	}
	if len(v.Errors) > 0 {
		return 1
	}
	return 0
}
