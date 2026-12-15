// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// approveEnv is a registry that may ask the user to approve a folder
// (stdio), without a data folder unless opts names one.
func approveEnv(t *testing.T, opts tools.Options) *env {
	t.Helper()
	f := testmoodle.New(t)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	opts.FolderApproval = true
	opts.Now = func() time.Time { return time.Unix(testmoodle.Now, 0) }
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, opts)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, f: f, reg: reg, sess: &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, pol: &recPolicy{}}
	seedDownload(e.f)
	return e
}

// newFolder is an empty folder by its real path.
func newFolder(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func toArgs(folder, more string) string {
	b, _ := json.Marshal(folder)
	return `{"courseId":13,"to":` + string(b) + more + `}`
}

func empty(t *testing.T, dir string) bool {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(es) == 0
}

// Over stdio the tool is offered without a data folder: it asks for each
// folder. Without that option (HTTP) and without a data folder it is
// not offered at all.
func TestDownloadOfferedForApprovedFolders(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	tl, ok := e.reg.Lookup(tools.ToolDownload)
	if !ok {
		t.Fatal("moodle_download is not offered with folder approval")
	}
	props := tl.InputSchema["properties"].(map[string]any)
	if props["to"] == nil || props["confirm"] == nil {
		t.Errorf("the schema lacks to or confirm: %v", props)
	}
	if !tl.AsksUser() || !strings.Contains(tl.Description, "confirm") {
		t.Errorf("the tool must ask and say how: %q", tl.Description)
	}
	if http := newEnv(t); func() bool { _, ok := http.reg.Lookup(tools.ToolDownload); return ok }() {
		t.Error("offered without a data folder and without folder approval (HTTP)")
	}
}

// The token flow (a client without elicitation): the first call names
// the exact folder, the file count and size and saves nothing; the
// call with the token saves; the approval then holds for that folder for
// any selection, and another folder asks again.
func TestDownloadToAFolderNeedsApproval(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	dir := newFolder(t)
	args := toArgs(dir, ``)
	a := e.call(tools.ToolDownload, args, tools.Confirm{})
	if a.Err != "" || a.Pending == nil || a.Pending.Token == "" {
		t.Fatalf("first call: %+v", a)
	}
	pv := a.Pending.Preview
	if !strings.Contains(pv.Summary, dir) || pv.Details["folder"] != dir || pv.Details["files"] == nil || pv.Details["bytes"] == nil {
		t.Errorf("the preview must name the folder, the count and the size: %+v", pv)
	}
	if !empty(t, dir) {
		t.Fatal("the first call wrote into the folder")
	}
	a = e.call(tools.ToolDownload, withConfirm(args, a.Pending.Token), tools.Confirm{})
	if a.Err != "" || a.Value == nil {
		t.Fatalf("confirmed call: %+v", a)
	}
	if readOn(t, dir, "DB/00 General/syllabus.pdf") != "syllabus" {
		t.Error("the approved download saved nothing")
	}
	if _, err := os.Stat(filepath.Join(dir, ".moodlemcp-download.json")); err != nil {
		t.Errorf("the manifest is not in the approved folder: %v", err)
	}
	// The same folder, another selection: no question.
	a = e.call(tools.ToolDownload, toArgs(dir, `,"kinds":["slides"],"into":"again"`), tools.Confirm{})
	if a.Err != "" || a.Pending != nil || readOn(t, dir, "again/DB/01 Week 1 Intro/kap1.pptx") != "slides" {
		t.Fatalf("a second call into the approved folder: %+v", a)
	}
	// Another folder asks again.
	other := newFolder(t)
	if a = e.call(tools.ToolDownload, toArgs(other, ``), tools.Confirm{}); a.Pending == nil || !empty(t, other) {
		t.Errorf("another folder: %+v", a)
	}
	// Another user of the same server is asked on their own.
	e2 := *e
	e2.sess = &tools.StaticSession{SiteURL: e.sess.SiteURL, TokenValue: testmoodle.Token + "x"}
	if a, err := e2.reg.Call(t.Context(), e2.sess, e2.pol, tools.ToolDownload, json.RawMessage(toArgs(dir, ``)), tools.Confirm{}); err != nil ||
		a.Pending == nil && !strings.Contains(a.Err, "token") {
		t.Errorf("another token: %+v %v", a, err)
	}
}

// A token is bound to its folder and its selection.
func TestDownloadApprovalTokenIsBound(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	dir, other := newFolder(t), newFolder(t)
	a := e.call(tools.ToolDownload, toArgs(dir, ``), tools.Confirm{})
	if a.Pending == nil {
		t.Fatalf("%+v", a)
	}
	if b := e.call(tools.ToolDownload, withConfirm(toArgs(other, ``), a.Pending.Token), tools.Confirm{}); b.Err == "" || !empty(t, other) {
		t.Errorf("a token for another folder: %+v", b)
	}
	a = e.call(tools.ToolDownload, toArgs(dir, ``), tools.Confirm{})
	if b := e.call(tools.ToolDownload, withConfirm(toArgs(dir, `,"kinds":["slides"]`), a.Pending.Token), tools.Confirm{}); b.Err == "" || !empty(t, dir) {
		t.Errorf("a token for another selection: %+v", b)
	}
	// The files changed on Moodle between the question and the answer:
	// the user approved something else.
	a = e.call(tools.ToolDownload, toArgs(dir, ``), tools.Confirm{})
	setFile(e, dlFile{ctx: 801, path: "/", name: "syllabus.pdf"}.filePath(), "a much longer syllabus", testmoodle.Now-60)
	if b := e.call(tools.ToolDownload, withConfirm(toArgs(dir, ``), a.Pending.Token), tools.Confirm{}); !strings.Contains(b.Err, "changed") || !empty(t, dir) {
		t.Errorf("a changed plan: %+v", b)
	}
}

// The elicitation flow of protocol 2026-07-28 (MRTR): declined saves
// nothing and says what to do; accepted saves.
func TestDownloadApprovalThroughMRTR(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	dir := newFolder(t)
	args := toArgs(dir, ``)
	a := e.call(tools.ToolDownload, args, tools.Confirm{Mode: tools.ModeMRTR})
	if a.Pending == nil || a.Pending.State == "" {
		t.Fatalf("%+v", a)
	}
	b := e.call(tools.ToolDownload, args, tools.Confirm{Mode: tools.ModeMRTR, State: a.Pending.State, Answered: true})
	if !strings.Contains(string(b.Value), tools.FolderNotApproved) || !empty(t, dir) {
		t.Errorf("declined: %+v", b)
	}
	a = e.call(tools.ToolDownload, args, tools.Confirm{Mode: tools.ModeMRTR})
	b = e.call(tools.ToolDownload, args, tools.Confirm{Mode: tools.ModeMRTR, State: a.Pending.State, Answered: true, Accepted: true})
	if b.Err != "" || readOn(t, dir, "DB/00 General/syllabus.pdf") != "syllabus" {
		t.Errorf("accepted: %+v", b)
	}
}

// Without to and without a data folder, the client's first root is
// proposed (and still asked for); without roots the answer says what
// to do.
func TestDownloadProposesTheFirstRoot(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	a := e.call(tools.ToolDownload, `{"courseId":13}`, tools.Confirm{})
	if !strings.Contains(a.Err, "--data-dir") || !strings.Contains(a.Err, "to") {
		t.Errorf("no folder: %+v", a)
	}
	dir := newFolder(t)
	roots := func(context.Context) ([]string, error) { return []string{"/", dir}, nil }
	a = e.call(tools.ToolDownload, `{"courseId":13}`, tools.Confirm{Roots: roots})
	if a.Pending == nil || a.Pending.Preview.Details["folder"] != dir || !empty(t, dir) {
		t.Errorf("the first usable root: %+v", a)
	}
	failing := func(context.Context) ([]string, error) { return nil, errors.New("no roots") }
	if a = e.call(tools.ToolDownload, `{"courseId":13}`, tools.Confirm{Roots: failing}); !strings.Contains(a.Err, "--data-dir") {
		t.Errorf("failing roots: %+v", a)
	}
}

// A folder the rules refuse is refused with their text; the data
// folder's downloads folder named in to needs no approval.
func TestDownloadToRules(t *testing.T) {
	t.Parallel()
	e := approveEnv(t, tools.Options{})
	for _, bad := range []string{"relative/dir", filepath.Join(newFolder(t), "missing")} {
		if a := e.call(tools.ToolDownload, toArgs(bad, ``), tools.Confirm{}); a.Err == "" || a.Pending != nil {
			t.Errorf("%s: %+v", bad, a)
		}
	}
	data := newFolder(t)
	d := approveEnv(t, tools.Options{DataDir: data})
	if err := os.Mkdir(filepath.Join(data, "downloads"), 0o750); err != nil {
		t.Fatal(err)
	}
	a := d.call(tools.ToolDownload, toArgs(filepath.Join(data, "downloads"), `,"sections":["0"]`), tools.Confirm{})
	if a.Err != "" || a.Pending != nil || readOn(t, data, "downloads/DB/00 General/syllabus.pdf") != "syllabus" {
		t.Errorf("the data folder's downloads: %+v", a)
	}
}

// A host without folder approval (the command line, a data folder only)
// has no to.
func TestDownloadToNeedsFolderApproval(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	if a := e.call(tools.ToolDownload, toArgs(newFolder(t), ``), tools.Confirm{}); !strings.Contains(a.Err, "unknown argument to") {
		t.Errorf("%+v", a)
	}
}
