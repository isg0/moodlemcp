// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/moodle"
)

// moodle_download saves course files into the data folder the user
// allows (Options.DataDir): <folder>/<into>/<course>/<NN section>/
// <activity>/<folder path>/<file>, a resource with one file without its
// activity level. It reads the courses' contents live, as every tool
// does; the folder and its manifest (datadir.ManifestName: per path the
// Moodle file, its timemodified and size, and the SHA-256 of the bytes
// written) are the output the user asked for. A second run fetches only
// what changed on Moodle, and never overwrites a file the user changed:
// the new version goes next to it. Over the limits it fetches nothing and
// answers the plan.

// ToolDownload saves course files into the data folder.
const ToolDownload = "moodle_download"

// DownloadLimits bound one moodle_download call; a zero field takes its
// default.
type DownloadLimits struct {
	// FileBytes caps one file, also on the stream (default 100 MB).
	FileBytes int64 `json:"fileBytes"`
	// Files caps the files fetched in one call (default 200).
	Files int `json:"files"`
	// TotalBytes caps the bytes fetched in one call (default 500 MB).
	TotalBytes int64 `json:"totalBytes"`
}

// Defaults of the download options.
const (
	DefaultDownloadFileBytes  = 100 << 20
	DefaultDownloadFiles      = 200
	DefaultDownloadTotalBytes = 500 << 20
	DefaultDownloadTimeout    = 10 * time.Minute
	// DefaultDownloadFolder is the folder of the data folder downloads go
	// to.
	DefaultDownloadFolder = "downloads"
	// downloadTransfers is how many files a registry downloads at once.
	downloadTransfers = 2
	// maxManifestBytes caps the manifest read.
	maxManifestBytes = 32 << 20
	// maxDownloadLines caps the file and link lines of an answer with
	// detail full; maxDownloadLinesConcise and maxDownloadLinks without.
	maxDownloadLines        = 150
	maxDownloadLinesConcise = 30
	maxDownloadLinks        = 20
)

func (l DownloadLimits) withDefaults() DownloadLimits {
	l.FileBytes = cmp.Or(l.FileBytes, DefaultDownloadFileBytes)
	l.Files = cmp.Or(l.Files, DefaultDownloadFiles)
	l.TotalBytes = cmp.Or(l.TotalBytes, DefaultDownloadTotalBytes)
	return l
}

// Kinds of a course file (the kinds argument).
const (
	kindSheet    = "sheet"
	kindSolution = "solution"
	kindScript   = "script"
	kindSlides   = "slides"
	kindOther    = "other"
)

var downloadKinds = []string{kindSheet, kindSolution, kindScript, kindSlides, kindOther}

// kindRules mark a kind in a file, activity or section name, tried from
// the most specific to the weakest; the first match decides. A rule of
// kind other ends the search: code, exam practice, papers, books and
// videos are none of the kinds, whatever their activity or section says.
// fileOnly rules look at the file's own name (its extension).
var kindRules = []struct {
	kind     string
	re       *regexp.Regexp
	fileOnly bool
}{
	// Code, notebooks, archives and data files ("aufgabe3.py").
	{kindOther, regexp.MustCompile(`(?i)\.(` + codeExts + `)$`), true},
	// "Lösung zur Probeklausur" is a solution, "Übungsklausur" practice
	// for the exam, not an exercise sheet.
	{kindSolution, regexp.MustCompile(`(?i)(lösung|loesung|losung|solution|musterlös|(^|[^a-z])lsg([^a-z]|$))`), false},
	{kindOther, regexp.MustCompile(`(?i)(probeklausur|altklausur|übungsklausur|uebungsklausur|klausurvorbereitung|selbsttest|testfragen|mock.?exam|practice.?exam|old.?exam)`), false},
	// Information about the exam is reading; about the organization,
	// slides, even from the exercise part ("Übung Orga").
	{kindScript, regexp.MustCompile(`(?i)(klausurinfo|klausur-info|prüfungsinfo|pruefungsinfo|exam.?info)`), false},
	{kindSlides, regexp.MustCompile(`(?i)(organisatorisch|(^|[^a-z])orga([^a-z]|$))`), false},
	{kindSheet, regexp.MustCompile(`(?i)(übung|uebung|ubung|blatt|aufgabe|exercise|sheet|assignment|homework|problem.set)`), false},
	{kindSlides, regexp.MustCompile(`(?i)(folien|(^|[^a-z])slides?([^a-z]|$)|präsentation|praesentation|prasentation|presentation)`), false},
	{kindOther, regexp.MustCompile(`(?i)(paper|artikel|article|journal|proceedings|preprint|veröffentlichung|publication|\[(19|20)\d\d\])`), false},
	{kindOther, regexp.MustCompile(`(?i)(manual|user.?guide|handbuch|lehrbuch|textbook)`), false},
	// A tutorial (the English document) is reading; a Tutorium (the
	// German exercise session) a weak exercise hint below.
	{kindScript, regexp.MustCompile(`(?i)(skript|script|lecture notes|mitschrift|vorlesungsnotizen|tutorial|(^|[^a-z])(chapter|kapitel)([^a-z]|$))`), false},
	// Weak hints: a tutorial session, homework (HA), an exercise session
	// (UE); below slides, so "UE3 Folien" stays slides.
	{kindSheet, regexp.MustCompile(`(?i)(tutorium|(^|[^a-z])(ha|ue)([^a-z]|$))`), false},
	{kindOther, regexp.MustCompile(`(?i)\.(mov|mp4|m4v|webm|mkv)$`), true},
	{kindSlides, regexp.MustCompile(`(?i)\.(pptx?|odp|key)$`), true},
	// The weakest: the lecture itself, a dated version or a numbered
	// lecture file ("GdP-4-1").
	{kindSlides, regexp.MustCompile(`(?i)(vorlesung|lecture|\(stand \d|(^|\s)[a-z]{2,5}[-_]\d{1,2}[-_])`), false},
}

// codeExts are the extensions of code, notebook, archive and data files.
const codeExts = `java|py|ipynb|r|rmd|jl|m|c|cc|cpp|cxx|h|hh|hpp|hs|lhs|ml|mli|scala|kt|go|rs|swift|cs|js|mjs|ts|tsx|jsx|php|rb|pl|sh|bash|ps1|sql|asm|s|v|sv|vhd|vhdl|pro|lisp|scm|clj|erl|ex|exs|elm|fs|dart|lua|tex|jar|class|zip|tar|tgz|gz|bz2|xz|7z|rar|csv|tsv|json|xml|yaml|yml|dat|db|sqlite|parquet|arff`

// fileKind is the kind of a file by its name, then its activity's, then
// its section's (kindRules); other when none says.
func fileKind(file, activity, section string) string {
	for i, s := range []string{file, activity, section} {
		s = strings.TrimSpace(s)
		for _, r := range kindRules {
			if (!r.fileOnly || i == 0) && r.re.MatchString(s) {
				return r.kind
			}
		}
	}
	return kindOther
}

// Statuses of a file of a download.
const (
	dlNew       = "new"
	dlUpdated   = "updated"
	dlUnchanged = "unchanged"
	dlKept      = "kept-local-edit"
	dlTooLarge  = "too-large"
	dlFailed    = "failed"
	dlNotYet    = "not-fetched"
)

type downloadIn struct {
	termIn
	CourseID int64    `json:"courseId,omitempty"`
	Subject  string   `json:"subject,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	Sections []string `json:"sections,omitempty"`
	Due      string   `json:"due,omitempty"`
	Since    string   `json:"since,omitempty"`
	Into     string   `json:"into,omitempty"`
	To       string   `json:"to,omitempty"`
	DryRun   bool     `json:"dryRun,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	// Markdown false turns the sidecars off (nil: on).
	Markdown *bool `json:"markdown,omitempty"`
}

// downloadFile is one file of the answer.
type downloadFile struct {
	// Path is relative to the data folder.
	Path   string `json:"path"`
	Status string `json:"status"`
	Bytes  int64  `json:"bytes"`
	Kind   string `json:"kind"`
	// SavedAs is where a new version went when the user had changed the
	// file (status kept-local-edit).
	SavedAs string `json:"savedAs,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// downloadLink is a link the download lists and never fetches: a URL
// activity, or a file that is not on the site.
type downloadLink struct {
	CourseID int64  `json:"courseId"`
	Name     string `json:"name"`
	URL      string `json:"url"`
}

type downloadCourse struct {
	CourseID int64  `json:"courseId"`
	Course   string `json:"course"`
	Folder   string `json:"folder"`
	Files    int    `json:"files"`
	// Subject says how the subject picked the course: its name, or the
	// names of its files, activities and sections.
	Subject string `json:"subject,omitempty"`
	// dir is Folder's parts, and as older versions named them.
	dir dlDir
}

type downloadBytes struct {
	// Planned are the bytes to fetch (Moodle's sizes); Written the bytes
	// written.
	Planned int64 `json:"planned"`
	Written int64 `json:"written"`
}

type downloadOut struct {
	answerMeta
	dataFolderMeta
	readErrors
	// Folder is where the files go: relative to the data folder, or the
	// absolute folder the user approved.
	Folder string `json:"folder"`
	DryRun bool   `json:"dryRun,omitempty"`
	// PlanOnly: over the limits, nothing was fetched; Limits says which.
	PlanOnly bool             `json:"planOnly,omitempty"`
	Limits   *DownloadLimits  `json:"limits,omitempty"`
	Term     termView         `json:"term"`
	Courses  []downloadCourse `json:"courses"`
	Totals   map[string]int   `json:"totals"`
	Bytes    downloadBytes    `json:"bytes"`
	Files    []downloadFile   `json:"files"`
	// FilesOmitted counts the file lines left out (unchanged ones without
	// detail full, and those over the cap: 30, with detail full 150);
	// Totals counts them all.
	FilesOmitted int            `json:"filesOmitted,omitempty"`
	Links        []downloadLink `json:"links,omitempty"`
	// LinksOmitted counts the links left out (over 20, with detail full
	// 150).
	LinksOmitted int `json:"linksOmitted,omitempty"`
	// Markdown counts the sidecars (<file>.md) of PDF, pptx and docx
	// files; MarkdownSkipped lists those not written and why (10, with
	// detail full 150).
	Markdown        *markdownCounts `json:"markdown,omitempty"`
	MarkdownSkipped []markdownSkip  `json:"markdownSkipped,omitempty"`
	Note            string          `json:"note,omitempty"`
}

func (k *kit) downloadTool() *Tool {
	props := termProps(termCurrent, map[string]any{
		"courseId": optionalCourseProp,
		"subject":  strProp("words of the subject, matched against course names, else file, activity and section names", 2, 100),
		"kinds": map[string]any{"type": "array", "description": "only these kinds (by file, activity and section names)",
			"items": map[string]any{"type": "string", "enum": downloadKinds}},
		"sections": map[string]any{"type": "array", "description": "section numbers or parts of section names",
			"items": strProp("", 1, 100)},
		"due":      map[string]any{"type": "string", "enum": []string{"week"}, "description": "the sections of assignments due in the next 7 days"},
		"since":    map[string]any{"type": "string", "pattern": sincePattern, "description": "only files changed since (YYYY-MM-DD or a time with a zone)"},
		"into":     strProp("subfolder of the download folder, such as WS26/exam", 1, 200),
		"dryRun":   boolProp("plan only, fetch nothing"),
		"markdown": boolProp("write <file>.md text beside PDF, pptx, docx (default true)"),
		"detail":   detailProp(),
	})
	desc := "Save course files into the user's download folder: course/NN section/activity/file. Fetches only new or changed files, " +
		"never overwrites a file the user changed (the new version goes next to it). Over the limits (100 MB a file, 200 files, " +
		"500 MB a call) it answers the plan and fetches nothing. Paths are relative to the data folder."
	asks := k.reg != nil && k.reg.opts.FolderApproval
	if asks {
		props["to"] = strProp("absolute folder to save into (else the data folder, else the client's first root); the user approves it once", 2, 1000)
		desc += " Any other folder (to) needs the user's approval once per session: the client asks, or the answer is a preview with a " +
			"confirm token: show the user the folder, file count and size, and call again with the same arguments plus confirm only " +
			"after the user agreed."
	}
	t := readTool(k, ToolDownload, "Download course files", desc,
		obj(filterProps(props)),
		[]string{moodle.FnUsersCourses, moodle.FnContents, moodle.FnAssignments, moodle.FnCoursesByField},
		func(c *call, in downloadIn) (any, error) { return c.download(k, in) })
	t.Group = GroupLocal
	t.asks = asks
	// It writes to disk (not to Moodle): not read-only, never destructive
	// (it never overwrites a user's change), and a second call fetches
	// nothing new.
	t.Annotations = Annotations{Idempotent: true, OpenWorld: true}
	t.OutputSchema = outSchema[downloadOut]()
	return t
}

// Errors of moodle_download (fixed texts).
var (
	errInto        = inputError("into must be a folder below the download folder, such as WS26/exam: no absolute path, no .. and no drive")
	errSubject     = inputError("subject: one or more words of at least 2 letters")
	errSince       = inputError("since: YYYY-MM-DD or a date and time with a zone (2026-12-14T09:30+01:00)")
	errNoDataDir   = inputError("the data folder is missing or is not a folder; check --data-dir")
	errDataSymlink = inputError("the download folder is a symbolic link or not a folder; moodlemcp never follows one in the data folder")
	errNoFolder    = inputError("no download folder: name one in to (an absolute folder, which the user approves) or start moodlemcp " +
		"with --data-dir DIR (MOODLEMCP_DATA_DIR) to save into DIR/downloads without asking")
	errPlanChanged = inputError("the files changed on Moodle since the user approved the folder; call again without confirm " +
		"and ask the user again")
)

// FolderNotApproved is the answer when the user declined (or canceled)
// the approval of a download folder.
const FolderNotApproved = "Nothing was saved: the folder was not approved. Approve it when asked, name another folder in to, " +
	"or start moodlemcp with --data-dir DIR (MOODLEMCP_DATA_DIR) to save into DIR/downloads without asking."

// maxApprovals caps the folders a registry remembers as approved; past
// it, the user is asked again.
const maxApprovals = 1000

// dlTarget is where a download goes: the data folder's download folder,
// or a folder the user approves (abs).
type dlTarget struct {
	abs     string
	approve bool
}

// downloadTarget resolves the folder: to, else the data folder, else the
// client's first usable root.
func (c *call) downloadTarget(k *kit, in downloadIn) (dlTarget, error) {
	opts := k.reg.opts
	if in.To != "" {
		// to is in the schema only with FolderApproval.
		p, err := datadir.Folder(in.To)
		if err != nil {
			return dlTarget{}, inputError(err.Error())
		}
		if opts.DataDir != "" && p == filepath.Clean(filepath.Join(opts.DataDir, opts.DownloadFolder)) {
			return dlTarget{}, nil
		}
		return dlTarget{abs: p, approve: true}, nil
	}
	if opts.DataDir != "" {
		return dlTarget{}, nil
	}
	if c.req.roots != nil {
		if roots, err := c.req.roots(c.ctx); err == nil {
			for _, r := range roots {
				if p, err := datadir.Folder(r); err == nil {
					return dlTarget{abs: p, approve: true}, nil
				}
			}
		}
	}
	return dlTarget{}, errNoFolder
}

// approved checks the user's approval of the target folder: pv is the
// question when it is not approved yet; a confirmed call records it.
func (c *call) approved(k *kit, target dlTarget, pv *Preview) (*Preview, error) {
	key, err := c.approvalKey(k, target.abs)
	if err != nil {
		return nil, errNoToken
	}
	switch {
	case k.reg.isApproved(key):
		return nil, nil
	case !c.req.Confirmed:
		return pv, nil
	case !c.req.Matches(pv):
		return nil, errPlanChanged
	}
	k.reg.approve(key)
	return nil, nil
}

// openTarget opens the folder a download writes to and names it
// (folder: the data folder's download folder, or "." for an approved
// folder); closeAll closes what it opened.
func openTarget(k *kit, target dlTarget) (dl *datadir.Dir, folder string, closeAll func(), err error) {
	if target.approve {
		if dl, err = datadir.OpenFolder(target.abs); err != nil {
			return nil, "", nil, inputError(err.Error())
		}
		return dl, ".", func() { _ = dl.Close() }, nil
	}
	root, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return nil, "", nil, errNoDataDir
	}
	folder = k.reg.opts.DownloadFolder
	if folder == "." {
		return root, folder, func() { _ = root.Close() }, nil
	}
	if dl, err = root.Sub(folder); err != nil {
		_ = root.Close()
		return nil, "", nil, errDataSymlink
	}
	return dl, folder, func() { _ = dl.Close(); _ = root.Close() }, nil
}

// approvalKey is the keyed hash of a folder approval: the folder, the
// session and the user's token.
func (c *call) approvalKey(k *kit, folder string) (string, error) {
	token, err := c.s.Token(c.ctx)
	if err != nil {
		return "", err
	}
	return k.reg.confirm.binding("folder-approval", []byte(folder), c.s.ID(), token), nil
}

func (r *Registry) isApproved(key string) bool {
	r.approvedMu.Lock()
	defer r.approvedMu.Unlock()
	return r.approved[key]
}

func (r *Registry) approve(key string) {
	r.approvedMu.Lock()
	defer r.approvedMu.Unlock()
	if r.approved == nil {
		r.approved = map[string]bool{}
	}
	if len(r.approved) < maxApprovals {
		r.approved[key] = true
	}
}

// approvalPreview is what the user approves: the exact folder, and the
// files the selection would save there now (count and Moodle's sizes).
func approvalPreview(folder string, items []*dlItem, courses []downloadCourse, into []string) *Preview {
	files, bytes := 0, int64(0)
	for _, it := range items {
		if it.status == "" {
			files++
			bytes += it.size
		}
	}
	names := make([]string, 0, len(courses))
	for _, co := range courses {
		names = append(names, co.Course)
	}
	sub := folder
	if len(into) > 0 {
		sub = filepath.Join(append([]string{folder}, into...)...)
	}
	return &Preview{
		Summary: "Save " + plural(files, "file") + " (" + sizeText(bytes) + ") from Moodle into the folder " + folder +
			"? The approval holds for this folder until moodlemcp stops.",
		Details: map[string]any{"folder": folder, "savesInto": sub, "files": files, "bytes": bytes, "courses": names},
		Warning: "moodlemcp creates files and folders only inside this folder, never follows a symbolic link there and never " +
			"overwrites a file you changed.",
	}
}

// sizeText is a byte count for people (KB, MB).
func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// dlItem is one file of the plan.
type dlItem struct {
	course  int64
	rel     string // relative to the download folder
	source  string // the file's path on Moodle
	size    int64
	mod     int64 // timemodified
	kind    string
	status  string
	mode    datadir.Mode
	sibling string // the path of the new version beside a changed file
	legacy  string // the path older versions gave it, when it differs (plainName)
	parts   dlDir  // its folders and name, and as older versions named them
	local   string // the SHA-256 of the user's file (kept-local-edit)
	reason  string
	written int64
}

// fetches tells whether the plan fetches the item.
func (it *dlItem) fetches() bool {
	return it.status == dlNew || it.status == dlUpdated || it.status == dlKept
}

// manifestEntry is what the manifest keeps of a file it wrote.
type manifestEntry struct {
	Source   string `json:"source"`
	Modified int64  `json:"timemodified"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	// Markdown is the file's sidecar, if moodlemcp wrote one.
	Markdown *sidecarEntry `json:"markdown,omitempty"`
}

// manifest is the manifest file: entries by path relative to the
// download folder.
type manifest struct {
	Version int                      `json:"version"`
	Files   map[string]manifestEntry `json:"files"`
}

func (c *call) download(k *kit, in downloadIn) (any, error) {
	if k.reg == nil {
		return nil, errNoDataDir
	}
	target, err := c.downloadTarget(k, in)
	if err != nil {
		return nil, err
	}
	into, err := intoParts(in.Into)
	if err != nil {
		return nil, err
	}
	var since int64
	if in.Since != "" {
		if since, err = parseSinceAny(in.Since); err != nil {
			return nil, err
		}
	}
	var terms []searchTerm
	if in.Subject != "" {
		if terms = parseQuery(in.Subject); len(terms) == 0 {
			return nil, errSubject
		}
	}
	now := k.now().UTC()
	cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, wantsFull(in.Detail))
	if err != nil {
		return nil, err
	}
	out := downloadOut{Term: view, Totals: map[string]int{}, Files: []downloadFile{}, Courses: []downloadCourse{}, DryRun: in.DryRun}
	subjectBy := ""
	if terms != nil {
		var named []moodle.Course
		for _, co := range cs {
			if match(terms, co.ShortName+" "+co.FullName, "", 0).score > 0 {
				named = append(named, co)
			}
		}
		subjectBy = "names of files, activities and sections"
		if len(named) > 0 {
			cs, subjectBy, terms = named, "course name", nil
		}
	}
	var probs problems
	items, links := c.downloadPlan(cs, in, into, terms, since, now, &probs, &out)
	if target.approve {
		if pv, err := c.approved(k, target, approvalPreview(target.abs, items, out.Courses, into)); pv != nil || err != nil {
			return pv, err
		}
	}
	dl, folder, closeAll, err := openTarget(k, target)
	if err != nil {
		return nil, err
	}
	defer closeAll()
	shown := func(rel string) string {
		if folder == "." {
			return rel
		}
		return folder + "/" + rel
	}
	out.Folder = shown(strings.Join(into, "/"))
	if len(into) == 0 {
		out.Folder = cmp.Or(folder, ".")
	}
	if target.approve {
		out.Folder = filepath.Join(append([]string{target.abs}, into...)...)
	} else {
		out.DataFolder = k.dataFolder()
	}
	man, manNote := readManifest(dl)
	out.Note = manNote
	disk := legacyDirs(dl, man)
	for i := range out.Courses {
		out.Courses[i].Subject = subjectBy
		out.Courses[i].Folder = shown(strings.Join(disk.resolve(out.Courses[i].dir), "/"))
	}
	for _, it := range items {
		disk.place(it)
	}
	full := wantsFull(in.Detail)
	lines, linkCap := maxDownloadLinesConcise, maxDownloadLinks
	if full {
		lines, linkCap = maxDownloadLines, maxDownloadLines
	}
	out.Links = links[:min(len(links), linkCap)]
	out.LinksOmitted = len(links) - len(out.Links)
	limits := k.reg.opts.DownloadLimits.withDefaults()
	over := false
	files := 0
	for _, it := range items {
		decide(dl, man, it, limits)
		if it.status == dlTooLarge {
			over = true
		}
		if it.fetches() {
			files++
			out.Bytes.Planned += it.size
		}
	}
	if files > limits.Files || out.Bytes.Planned > limits.TotalBytes {
		over = true
	}
	written := false
	switch {
	case over:
		out.PlanOnly, out.Limits = true, &limits
		out.Note = joinNote(out.Note, "Over the limits: nothing was fetched. Narrow the download (courseId, kinds, sections, since, due) "+
			"or use the command line (moodlemcp download) for large ones.")
	case in.DryRun:
	default:
		figs := k.openFigures(c.ctx)
		defer figs.close()
		if files > 0 {
			written = c.fetchAll(k, dl, man, items)
			figs.versions(man, items)
		}
		if in.Markdown == nil || *in.Markdown {
			written = c.sidecars(k, dl, man, items, shown, full, &out, figs) || written
		}
	}
	if written {
		if err := writeManifest(dl, man); err != nil {
			probs.note("the manifest could not be written: " + diskReason(err) + "; the next download may fetch these files again")
		}
	}
	for _, it := range items {
		out.Totals[it.status]++
		out.Bytes.Written += it.written
		if it.status == dlUnchanged && !full || len(out.Files) >= lines {
			out.FilesOmitted++
			continue
		}
		f := downloadFile{Path: shown(it.rel), Status: it.status, Bytes: it.size, Kind: it.kind, Reason: it.reason}
		if it.status == dlKept && it.sibling != "" {
			f.SavedAs = shown(it.sibling)
		}
		out.Files = append(out.Files, f)
	}
	if len(links) > 0 {
		out.Totals["link"] = len(links)
	}
	out.failed(probs)
	return out, nil
}

// intoParts checks into: a relative folder below the download folder;
// each part is cleaned.
func intoParts(into string) ([]string, error) {
	into = strings.TrimSpace(into)
	if into == "" {
		return nil, nil
	}
	if strings.HasPrefix(into, "/") || strings.HasPrefix(into, `\`) || strings.Contains(into, ":") {
		return nil, errInto
	}
	var out []string
	for p := range strings.SplitSeq(strings.ReplaceAll(into, `\`, "/"), "/") {
		p = strings.TrimSpace(p)
		switch p {
		case "":
			continue
		case "..", ".":
			return nil, errInto
		}
		out = append(out, datadir.CleanName(p))
	}
	return out, nil
}

// parseSinceAny reads since: a date (from its earliest instant anywhere)
// or a time with a zone.
func parseSinceAny(s string) (int64, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix(), nil
		}
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return 0, errSince
	}
	return dayFrom(t).Unix(), nil
}

// downloadPlan reads the courses' contents (and with due, the
// assignments) in one batch and lists their files with paths.
func (c *call) downloadPlan(cs []moodle.Course, in downloadIn, into []string, terms []searchTerm, since int64, now time.Time,
	probs *problems, out *downloadOut,
) ([]*dlItem, []downloadLink) {
	var reqs []moodle.Req
	for _, co := range cs {
		reqs = append(reqs, moodle.ContentsReq(co.ID, 0))
	}
	due := map[int64]bool{}
	if in.Due != "" && len(cs) > 0 {
		reqs = append(reqs, moodle.AssignmentsReq(courseIDs(cs)))
	}
	res, err := c.batch(reqs)
	if err != nil {
		probs.add("course contents", err)
		return nil, nil
	}
	if in.Due != "" && len(cs) > 0 {
		r := res[len(res)-1]
		m, err := moodle.AssignmentsByCourse(r)
		if err != nil {
			probs.add("assignments", err)
		}
		end := now.Add(7 * 24 * time.Hour).Unix()
		for _, as := range m {
			for _, a := range as {
				if a.DueDate >= now.Unix() && a.DueDate <= end {
					due[a.CMID] = true
				}
			}
		}
	}
	names, old := datadir.NewNamer(), datadir.NewNamer()
	var items []*dlItem
	var links []downloadLink
	for i, co := range cs {
		p := planCourse{c: c, co: co, in: in, terms: terms, since: since, due: due, names: names, old: old, probs: probs}
		p.walk(res[i], into)
		items = append(items, p.items...)
		links = append(links, p.links...)
		if p.dir != "" {
			out.Courses = append(out.Courses, downloadCourse{CourseID: co.ID, Course: cmp.Or(co.ShortName, co.FullName), Folder: p.dir,
				Files: len(p.items), dir: p.parts})
		}
	}
	return items, links
}

// planCourse lists the files of one course.
type planCourse struct {
	c     *call
	co    moodle.Course
	in    downloadIn
	terms []searchTerm
	since int64
	due   map[int64]bool
	names *datadir.Namer
	// old names the parts as versions before plainName did, so a tree
	// saved then stays in use.
	old   *datadir.Namer
	probs *problems
	dir   string
	parts dlDir
	items []*dlItem
	links []downloadLink
}

// dlDir is a folder of the plan: its parts, and the parts older
// versions gave it.
type dlDir struct{ cur, old []string }

// sub is the folder (or file) called name below d, with a cleaned,
// collision-free name.
func (p *planCourse) sub(d dlDir, name, id string) dlDir {
	return dlDir{
		cur: append(slices.Clone(d.cur), p.names.Name(strings.Join(d.cur, "/"), datadir.CleanName(plainName(name)), id)),
		old: append(slices.Clone(d.old), p.old.Name(strings.Join(d.old, "/"), datadir.CleanName(name), id)),
	}
}

// plainName writes every Unicode space (no-break, narrow, em, ideographic
// and the like) as a plain space, drops invisible format characters
// (zero-width spaces and joiners, byte order marks, soft hyphens,
// direction marks) and folds runs of spaces into one: a folder's name
// reads as it is typed, so a path from an answer can be typed back.
func plainName(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.Is(unicode.Zs, r):
			return ' '
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)), " ")
}

func (p *planCourse) walk(r moodle.Res, into []string) {
	label := cmp.Or(p.co.ShortName, p.co.FullName)
	secs, err := moodle.DecodeSections(r)
	if err != nil {
		p.probs.add(label+" contents", err)
		return
	}
	// The activities' contexts (core_course_get_contents, modules
	// contextid, VALUE_OPTIONAL in 4.5 and 5.3): a file must be one of
	// its activity's.
	var raw []struct {
		Modules []struct {
			ID        int64 `json:"id"`
			ContextID int64 `json:"contextid"`
		} `json:"modules"`
	}
	_ = json.Unmarshal(r.Raw, &raw)
	contexts := map[int64]int64{}
	for _, s := range raw {
		for _, m := range s.Modules {
			contexts[m.ID] = m.ContextID
		}
	}
	courseDir := p.sub(dlDir{cur: into, old: into}, label, "course "+strconv.FormatInt(p.co.ID, 10))
	p.dir, p.parts = strings.Join(courseDir.cur, "/"), courseDir
	for _, s := range secs {
		secName := strings.TrimSpace(s.Name)
		if !p.wantSection(s, secName) {
			continue
		}
		if p.in.Due != "" && !slices.ContainsFunc(s.Modules, func(m moodle.Module) bool { return p.due[m.ID] }) {
			continue
		}
		secPart := strings.TrimSpace(twoDigits(s.Section) + " " + secName)
		secDir := p.sub(courseDir, secPart, "section "+strconv.Itoa(s.Section))
		for _, mod := range s.Modules {
			if !mod.Open() || mod.ModName == "label" || mod.ModName == "page" {
				continue
			}
			p.module(mod, contexts[mod.ID], secName, secDir)
		}
	}
}

// wantSection applies the sections argument: a number or a part of the
// name.
func (p *planCourse) wantSection(s moodle.Section, name string) bool {
	if len(p.in.Sections) == 0 {
		return true
	}
	low := strings.ToLower(name)
	for _, want := range p.in.Sections {
		want = strings.TrimSpace(want)
		if n, err := strconv.Atoi(want); err == nil {
			if n == s.Section {
				return true
			}
			continue
		}
		if want != "" && strings.Contains(low, strings.ToLower(want)) {
			return true
		}
	}
	return false
}

// module adds the files of one activity: course files only, links
// listed.
func (p *planCourse) module(mod moodle.Module, contextID int64, secName string, secDir dlDir) {
	var files []moodle.File
	for _, f := range mod.Contents {
		switch {
		case f.Type == "url" || mod.ModName == "url":
			if f.FileURL != "" {
				p.links = append(p.links, downloadLink{CourseID: p.co.ID, Name: mod.Name, URL: moodle.RedactURL(f.FileURL)})
			}
		case f.Type == "file" && f.FileURL != "":
			files = append(files, f)
		}
	}
	single := mod.ModName == "resource" && len(files) == 1
	dir := secDir
	if !single {
		dir = p.sub(secDir, mod.Name, "cm "+strconv.FormatInt(mod.ID, 10))
	}
	for _, f := range files {
		path, err := moodle.FilePath(p.c.ws.Base, f.FileURL)
		if err != nil {
			// Not a file of this site: listed, never fetched.
			p.links = append(p.links, downloadLink{CourseID: p.co.ID, Name: f.FileName, URL: moodle.RedactURL(f.FileURL)})
			continue
		}
		kind := fileKind(f.FileName, mod.Name, secName)
		switch {
		case len(p.in.Kinds) > 0 && !slices.Contains(p.in.Kinds, kind):
			continue
		case p.since > 0 && f.TimeModified < p.since:
			continue
		case p.terms != nil && match(p.terms, f.FileName+" "+mod.Name+" "+secName, "", 0).score == 0:
			continue
		}
		it := &dlItem{course: p.co.ID, source: path, size: f.FileSize, mod: f.TimeModified, kind: kind}
		if contextID > 0 && moodle.FileContext(path) != contextID {
			it.status, it.reason = dlFailed, "the file is not one of its activity's; not fetched"
		}
		parts := dir
		for sub := range strings.SplitSeq(strings.Trim(f.FilePath, "/"), "/") {
			if sub != "" {
				parts = p.sub(parts, sub, "dir")
			}
		}
		parts = p.sub(parts, datadir.WithExt(cmp.Or(f.FileName, "file"), f.MimeType), shortHash(path))
		rel, ok := datadir.Join(parts.cur...)
		if !ok {
			it.status, it.reason = dlFailed, "the path would be too long; use a shorter into"
			rel = strings.Join(parts.cur, "/")
		}
		it.rel, it.parts = rel, parts
		if old, ok := datadir.Join(parts.old...); ok && old != rel {
			it.legacy = old
		}
		p.items = append(p.items, it)
	}
}

// shortHash is a stable short id of a Moodle file path, the suffix of a
// name that differs from another only in case.
func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:4])
}

// readManifest reads the download folder's manifest; a missing one is
// empty, a broken one too, with a note.
func readManifest(dl *datadir.Dir) (*manifest, string) {
	m := &manifest{Version: 1, Files: map[string]manifestEntry{}}
	b, err := dl.ReadFile(datadir.ManifestName, maxManifestBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return m, ""
	}
	var got manifest
	if err != nil || json.Unmarshal(b, &got) != nil || got.Files == nil {
		return m, "The download manifest could not be read; files that exist are treated as the user's own and new versions are saved next to them."
	}
	got.Version = 1
	return &got, ""
}

// writeManifest writes the manifest in place (a temporary file, then a
// rename).
func writeManifest(dl *datadir.Dir, m *manifest) error {
	b, _ := json.MarshalIndent(m, "", "  ") // strings and numbers only: it cannot fail
	_, err := dl.Write(datadir.ManifestName, strings.NewReader(string(b)), maxManifestBytes, datadir.Replace)
	return err
}

// decide sets an item's status from the manifest and the folder: new
// (nothing there), unchanged (Moodle's time and size as written last),
// updated (changed on Moodle, the local file as written), kept-local-edit
// (changed on Moodle and by the user, or a file moodlemcp did not write:
// the new version goes next to it) or too-large.
func decide(dl *datadir.Dir, man *manifest, it *dlItem, limits DownloadLimits) {
	if it.status != "" {
		return
	}
	if it.size > limits.FileBytes {
		it.status, it.reason = dlTooLarge, "larger than the "+strconv.FormatInt(limits.FileBytes>>20, 10)+" MB a file may have"
		return
	}
	useLegacy(dl, man, it)
	e, known := man.Files[it.rel]
	exists, err := dl.Exists(it.rel)
	switch {
	case err != nil:
		it.status, it.reason = dlFailed, diskReason(err)
	case !exists:
		it.status, it.mode = dlNew, datadir.Create
	case known && e.Source == it.source && e.Modified == it.mod && e.Size == it.size:
		it.status = dlUnchanged
	default:
		h, _, err := dl.Hash(it.rel)
		switch {
		case err != nil:
			it.status, it.reason = dlFailed, diskReason(err)
		case known && h == e.SHA256:
			it.status, it.mode = dlUpdated, datadir.Replace
		default:
			keepBeside(dl, man, it, h)
		}
	}
}

// diskDirs names folders as they are on disk (legacyDirs).
type diskDirs struct {
	dl *datadir.Dir
	// below are the manifest's files below each folder of it.
	below map[string][]string
	kept  map[string]bool
}

// legacyDirs reads which folders of the manifest an older version named
// before plainName ("DB\u00a0W26"): such a folder stays in use when the
// manifest has files below its old name, one of them is there, and the
// manifest has none below the new name. New files of a course saved
// then go into that tree, and the answer names the folders that exist.
func legacyDirs(dl *datadir.Dir, man *manifest) *diskDirs {
	d := &diskDirs{dl: dl, below: map[string][]string{}, kept: map[string]bool{}}
	for rel := range man.Files {
		for i := range len(rel) {
			if rel[i] == '/' {
				d.below[rel[:i]] = append(d.below[rel[:i]], rel)
			}
		}
	}
	return d
}

// resolve names the parts of a folder as they are on disk: each by its
// new name, or by its old one where that tree is in use.
func (d *diskDirs) resolve(dir dlDir) []string {
	out := make([]string, 0, len(dir.cur))
	for i, name := range dir.cur {
		in := func(n string) string { return strings.Join(append(slices.Clone(out), n), "/") }
		if i < len(dir.old) && dir.old[i] != name && len(d.below[in(name)]) == 0 && d.inUse(in(dir.old[i])) {
			name = dir.old[i]
		}
		out = append(out, name)
	}
	return out
}

// inUse tells whether one of the manifest's files below a folder is on
// disk.
func (d *diskDirs) inUse(folder string) bool {
	v, seen := d.kept[folder]
	if !seen {
		for _, rel := range d.below[folder] {
			if ok, err := d.dl.Exists(rel); ok && err == nil {
				v = true
				break
			}
		}
		d.kept[folder] = v
	}
	return v
}

// place puts an item into the folders on disk (resolve).
func (d *diskDirs) place(it *dlItem) {
	n := len(it.parts.cur) - 1
	if it.status != "" || n < 0 {
		return
	}
	dirs := d.resolve(dlDir{cur: it.parts.cur[:n], old: it.parts.old[:min(n, len(it.parts.old))]})
	if rel, ok := datadir.Join(append(dirs, it.parts.cur[n])...); ok {
		it.rel = rel
	}
	if it.legacy == it.rel {
		it.legacy = ""
	}
}

// useLegacy keeps a file where an older version saved it under the
// name before plainName ("DB\u00a0W26"): the manifest has it there, it is
// there, and nothing is at the new path. The tree is used as it is, so
// nothing is fetched twice.
func useLegacy(dl *datadir.Dir, man *manifest, it *dlItem) {
	if _, known := man.Files[it.legacy]; it.legacy == "" || !known {
		return
	}
	cur, err := dl.Exists(it.rel)
	old, oldErr := dl.Exists(it.legacy)
	if err == nil && oldErr == nil && !cur && old {
		it.rel = it.legacy
	}
}

// keepBeside plans the new version of a file the user changed (or that
// moodlemcp did not write) next to it: "name (moodle 2026-12-15).pdf".
func keepBeside(dl *datadir.Dir, man *manifest, it *dlItem, local string) {
	dir, name := "", it.rel
	if i := strings.LastIndexByte(it.rel, '/'); i >= 0 {
		dir, name = it.rel[:i+1], it.rel[i+1:]
	}
	stem, ext := name, ""
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		stem, ext = name[:i], name[i:]
	}
	date := time.Unix(it.mod, 0).UTC().Format(time.DateOnly)
	sib, ok := datadir.Join(dir + datadir.CleanName(stem+" (moodle "+date+")"+ext))
	if !ok {
		it.status, it.reason = dlFailed, "the path would be too long; use a shorter into"
		return
	}
	it.sibling, it.local = sib, local
	e, known := man.Files[sib]
	exists, err := dl.Exists(sib)
	switch {
	case err != nil:
		it.status, it.reason = dlFailed, diskReason(err)
	case exists && known && e.Source == it.source && e.Modified == it.mod && e.Size == it.size:
		// Saved beside it on an earlier run.
		it.status, it.reason = dlUnchanged, "the new version was saved beside the changed file earlier"
	case exists:
		it.status, it.reason = dlFailed, "the file was changed here and the name for Moodle's new version is taken"
	default:
		it.status, it.mode = dlKept, datadir.Create
		it.reason = "changed here and on Moodle: the new version is saved beside it"
	}
}

// fetchAll downloads the planned files one after the other, each through
// the registry's transfer gate, and records them in the manifest. When
// the time runs out, the rest are not fetched (a new call goes on).
// written tells whether anything changed in the folder.
func (c *call) fetchAll(k *kit, dl *datadir.Dir, man *manifest, items []*dlItem) (written bool) {
	limit := k.reg.opts.DownloadLimits.withDefaults().FileBytes
	for _, it := range items {
		if !it.fetches() {
			continue
		}
		if c.ctx.Err() != nil || k.reg.transfers.acquire(c.ctx, 1) != nil {
			it.status, it.reason = dlNotYet, "time ran out; call again to fetch the rest"
			continue
		}
		target := it.rel
		if it.status == dlKept {
			target = it.sibling
		}
		w, err := c.fetchOne(dl, it.source, target, limit, it.mode)
		k.reg.transfers.release(1)
		switch {
		case isTimeout(err) || errors.Is(err, context.Canceled):
			it.status, it.reason = dlNotYet, "time ran out; call again to fetch the rest"
			continue
		case err != nil:
			it.status, it.reason = dlFailed, fetchReason(err)
			continue
		}
		written = true
		it.written = w.Bytes
		// The sidecar stays recorded: it is written again from the new
		// bytes (sidecars), and only while it is the one moodlemcp wrote.
		entry := manifestEntry{Source: it.source, Modified: it.mod, Size: it.size, SHA256: w.SHA256, Markdown: man.Files[target].Markdown}
		if it.status == dlKept && w.SHA256 == it.local {
			// The file here is Moodle's own: adopt it, drop the copy.
			_ = dl.Remove(target)
			it.status, it.reason, it.sibling, it.written = dlUnchanged, "", "", 0
			man.Files[it.rel] = entry
			continue
		}
		man.Files[target] = entry
	}
	return written
}

// fetchOne streams one file into the folder.
func (c *call) fetchOne(dl *datadir.Dir, source, target string, limit int64, mode datadir.Mode) (datadir.Written, error) {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := c.ws.StreamFile(c.ctx, source, limit, pw)
		_ = pw.CloseWithError(cmp.Or(err, io.EOF))
		done <- err
	}()
	w, err := dl.Write(target, pr, limit, mode)
	_ = pr.CloseWithError(errStopped)
	ferr := <-done
	if err != nil {
		// A failed stream reaches Write through the pipe as its own error.
		return datadir.Written{}, err
	}
	return w, ferr
}

// errStopped ends a transfer whose file could not be written.
var errStopped = errors.New("the download was stopped")

// fetchReason is the public text of a failed transfer.
func fetchReason(err error) string {
	var me *moodle.Error
	var pe *fs.PathError
	switch {
	case errors.As(err, &me):
		return me.Msg
	case errors.As(err, &pe), errors.Is(err, datadir.ErrSymlink), errors.Is(err, datadir.ErrPath), errors.Is(err, datadir.ErrExist),
		errors.Is(err, datadir.ErrTooLarge):
		return diskReason(err)
	}
	return PublicError(err)
}

// diskReason is the public text of an error of the folder.
func diskReason(err error) string {
	for _, known := range []error{datadir.ErrSymlink, datadir.ErrPath, datadir.ErrExist, datadir.ErrTooLarge} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return "the file could not be read or written in the data folder (" + pe.Op + ")"
	}
	return "the data folder could not be read or written"
}

// plural is a count with its noun ("1 file", "3 files").
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
