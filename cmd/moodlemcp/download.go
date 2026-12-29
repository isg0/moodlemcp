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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/tools"
)

// cliDownloadTimeout bounds one download command: longer than a tool
// call, since nobody waits on a chat answer.
const cliDownloadTimeout = time.Hour

// dataFolder resolves the data folder setting: ~ expanded, absolute, an
// existing folder.
func dataFolder(dir string) (string, error) {
	abs, err := filepath.Abs(expandHome(dir))
	if err != nil {
		return "", fmt.Errorf("the data folder %s is not a valid path (--data-dir, MOODLEMCP_DATA_DIR, dataDir)", dir)
	}
	st, err := os.Stat(abs) //nolint:gosec // the folder the user names for moodlemcp to write to
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("the data folder %s does not exist or is not a folder; make it first (--data-dir, MOODLEMCP_DATA_DIR, dataDir)", abs)
	}
	return abs, nil
}

// downloadFlags are the download command's own flags: the selection of
// moodle_download.
type downloadFlags struct {
	to, term, termFrom, termTo, semester, teacher, subject, kinds, sections, due, since, into string
	course                                                                                    int64
	dryRun, full, noMarkdown                                                                  bool
}

func (d *downloadFlags) define(fs *flag.FlagSet) {
	fs.StringVar(&d.to, "to", "", "download: save into this folder (default: the data folder's downloads folder)")
	fs.Int64Var(&d.course, "course", 0, "download: only this course id")
	fs.StringVar(&d.term, "term", "", "download: current (default), past, future or all")
	fs.StringVar(&d.termFrom, "term-from", "", "download: courses starting from YYYY-MM-DD")
	fs.StringVar(&d.termTo, "term-to", "", "download: courses starting until YYYY-MM-DD")
	fs.StringVar(&d.semester, "semester", "", "download: a semester, such as \"WiSe 2026/27\"")
	fs.StringVar(&d.teacher, "teacher", "", "download: courses of this teacher")
	fs.StringVar(&d.subject, "subject", "", "download: words of the subject (course names, else file names)")
	fs.StringVar(&d.kinds, "kinds", "", "download: sheet, solution, script, slides, other (comma-separated)")
	fs.StringVar(&d.sections, "sections", "", "download: section numbers or parts of section names (comma-separated)")
	fs.StringVar(&d.due, "due", "", "download: week, the sections of assignments due in the next 7 days")
	fs.StringVar(&d.since, "since", "", "download: only files changed since YYYY-MM-DD")
	fs.StringVar(&d.into, "into", "", "download: a subfolder of the folder")
	fs.BoolVar(&d.dryRun, "dry-run", false, "download: list what would be saved, fetch nothing")
	fs.BoolVar(&d.full, "all", false, "download: list unchanged files too")
	fs.BoolVar(&d.noMarkdown, "no-markdown", false, "download: write no Markdown text (<file>.md) beside PDF, pptx and docx files")
}

// args is the moodle_download call of the flags.
func (d *downloadFlags) args() json.RawMessage {
	m := map[string]any{}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			m[k] = v
		}
	}
	list := func(k, v string) {
		var out []string
		for p := range strings.SplitSeq(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		if out != nil {
			m[k] = out
		}
	}
	set("term", d.term)
	set("termFrom", d.termFrom)
	set("termTo", d.termTo)
	set("semester", d.semester)
	set("teacher", d.teacher)
	set("subject", d.subject)
	set("due", d.due)
	set("since", d.since)
	set("into", d.into)
	list("kinds", d.kinds)
	list("sections", d.sections)
	if d.course > 0 {
		m["courseId"] = d.course
	}
	if d.dryRun {
		m["dryRun"] = true
	}
	if d.full {
		m["detail"] = "full"
	}
	if d.noMarkdown {
		m["markdown"] = false
	}
	raw, _ := json.Marshal(m)
	return raw
}

// downloadCommand runs moodle_download from the command line: "moodlemcp
// download --to DIR" saves into DIR itself, without --to into the data
// folder's downloads folder.
func downloadCommand(ctx context.Context, args []string, getenv env, stdout, stderr io.Writer) int {
	var d downloadFlags
	cfg, err := loadConfigWith(ctx, args, getenv, d.define)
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
	if d.to != "" {
		cfg.DataDir, cfg.downloadFolder = d.to, "."
	}
	if cfg.DataDir == "" {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: download needs a folder: --to DIR, or a data folder (--data-dir, MOODLEMCP_DATA_DIR, dataDir)")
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
	ans, err := a.reg.Call(ctx, a.sess, a.pol, tools.ToolDownload, d.args(), tools.Confirm{})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: moodle_download is not offered (check --tools and --deny-tools)")
		return 2
	}
	if ans.Err != "" {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: download failed:", ans.Err)
		return 1
	}
	base, _ := dataFolder(cfg.DataDir)
	return printDownload(stdout, stderr, ans.Value, base)
}

// printDownload prints a moodle_download answer: one line per file, the
// links, a summary with the folder (base, the data folder, joined with
// the answer's folder). It returns 1 when a file or a read failed.
func printDownload(stdout, stderr io.Writer, raw json.RawMessage, base string) int {
	var v struct {
		Folder   string         `json:"folder"`
		DryRun   bool           `json:"dryRun"`
		PlanOnly bool           `json:"planOnly"`
		Totals   map[string]int `json:"totals"`
		Bytes    struct {
			Planned, Written int64
		} `json:"bytes"`
		Files []struct {
			Path, Status, SavedAs, Reason string
			Bytes                         int64
		} `json:"files"`
		FilesOmitted int                          `json:"filesOmitted"`
		Links        []struct{ Name, URL string } `json:"links"`
		Errors       []string                     `json:"errors"`
		Note         string                       `json:"note"`
		Markdown     *struct {
			Written, Unchanged, Skipped int
		} `json:"markdown"`
		MarkdownSkipped []struct{ Path, Reason string } `json:"markdownSkipped"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		_, _ = fmt.Fprintln(stderr, "moodlemcp: the answer could not be read")
		return 1
	}
	for _, f := range v.Files {
		line := fmt.Sprintf("%-16s %s", f.Status, f.Path)
		if f.SavedAs != "" {
			line += " -> " + f.SavedAs
		}
		if f.Reason != "" {
			line += " (" + f.Reason + ")"
		}
		_, _ = fmt.Fprintln(stdout, line)
	}
	for _, l := range v.Links {
		_, _ = fmt.Fprintf(stdout, "%-16s %s %s\n", "link", l.Name, l.URL)
	}
	for _, m := range v.MarkdownSkipped {
		_, _ = fmt.Fprintf(stdout, "%-16s %s (%s)\n", "markdown-skipped", m.Path, m.Reason)
	}
	var parts []string
	for _, s := range []string{"new", "updated", "kept-local-edit", "unchanged", "too-large", "not-fetched", "failed"} {
		if n := v.Totals[s]; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+s)
		}
	}
	summary := "nothing to save"
	if len(parts) > 0 {
		summary = strings.Join(parts, ", ")
	}
	mode := fmt.Sprintf("%.1f MB written", float64(v.Bytes.Written)/(1<<20))
	switch {
	case v.DryRun:
		mode = fmt.Sprintf("dry run, %.1f MB to fetch", float64(v.Bytes.Planned)/(1<<20))
	case v.PlanOnly:
		mode = "nothing fetched"
	}
	_, _ = fmt.Fprintf(stdout, "%s (%s) in %s\n", summary, mode, filepath.Join(base, filepath.FromSlash(v.Folder)))
	for _, e := range v.Errors {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", e)
	}
	if m := v.Markdown; m != nil && m.Written+m.Unchanged+m.Skipped > 0 {
		_, _ = fmt.Fprintf(stdout, "Markdown files: %d written, %d unchanged, %d skipped\n", m.Written, m.Unchanged, m.Skipped)
	}
	if v.Note != "" {
		_, _ = fmt.Fprintln(stdout, v.Note)
	}
	if v.Totals["failed"] > 0 || len(v.Errors) > 0 {
		return 1
	}
	return 0
}
