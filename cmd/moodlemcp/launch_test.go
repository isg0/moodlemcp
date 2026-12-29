// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The launcher is the plugin's MCP command (scripts/launch.sh).

func launcherOS(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the POSIX launcher")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// cleanEnv is the environment without the launcher's own settings. Its
// GitHub is an unreachable local address, so a test that forgets to name
// its own release server fails instead of downloading from the network.
func cleanEnv(extra ...string) []string {
	out := githubAt("https://127.0.0.1:9")
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "MOODLEMCP_") || strings.HasPrefix(kv, "CLAUDE_PLUGIN_") || strings.HasPrefix(kv, "GITHUB_TOKEN=") ||
			strings.HasPrefix(kv, "TMPDIR=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...) // a later entry wins (os/exec keeps the last)
}

// ownTemp is env with a temp directory of the test's own, unless env names
// one: the launcher removes its download folder itself, but where it
// cannot (a sandbox that blocks rm), the folder goes with the test.
func ownTemp(t *testing.T, env []string) []string {
	t.Helper()
	return append([]string{"TMPDIR=" + t.TempDir()}, env...)
}

func launch(t *testing.T, root string, env []string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{filepath.Join(root, "scripts", "launch.sh")}, args...)...) //nolint:gosec // test: runs the launcher under test
	cmd.Env = ownTemp(t, env)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// copySource copies what a plugin install holds: the Go source and the
// launcher, without dist/ or .git.
func copySource(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			if rel == ".git" || rel == "dist" || rel == "devtools" {
				return filepath.SkipDir
			}
			return nil
		}
		// The templates package embeds .typ and .tex files, the graph
		// package its alias list.
		embedded := strings.HasSuffix(p, ".typ") || strings.HasSuffix(p, ".tex") || rel == filepath.Join("graph", "aliases.txt")
		if !strings.HasSuffix(p, ".go") && !embedded && rel != "go.mod" && rel != "go.sum" && rel != filepath.Join("scripts", "launch.sh") {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // test fixture copy
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		return writeExecutable(dst, b, 0o755)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLauncherBuildsFromSource(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the binary")
	}
	launcherOS(t)
	root := filepath.Join(t.TempDir(), "plugin")
	copySource(t, repoRoot(t), root)
	data := t.TempDir()
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data)
	out, errs, err := launch(t, root, env, "version")
	if err != nil || !strings.HasPrefix(out, "moodlemcp src-") {
		t.Fatalf("first run: %v\nstdout %q\nstderr %s", err, out, errs)
	}
	if !strings.Contains(errs, "building moodlemcp from source") {
		t.Errorf("no build message: %s", errs)
	}
	bins, _ := filepath.Glob(filepath.Join(data, "bin", "src-*", "moodlemcp-*"))
	if len(bins) != 1 {
		t.Fatalf("cached binaries: %v", bins)
	}
	out, errs, err = launch(t, root, env, "version")
	if err != nil || !strings.HasPrefix(out, "moodlemcp src-") || strings.Contains(errs, "building") {
		t.Errorf("second run did not use the cache: %v %q %s", err, out, errs)
	}
}

// fakeBinary is a tiny shell script standing in for a prebuilt binary.
const fakeBinary = "#!/bin/sh\necho prebuilt \"$@\"\n"

func sumsFor(name, body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:]) + "  " + name + "\n"
}

func fakeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	script, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "launch.sh"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(root, "scripts"), 0o750)
	if err := writeExecutable(filepath.Join(root, "scripts", "launch.sh"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLauncherPrebuiltIsChecked(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	root := fakeRoot(t)
	name := "moodlemcp-" + plat
	_ = os.MkdirAll(filepath.Join(root, "dist"), 0o750)
	// The wanted version (launch_dist_test.go).
	prebuilt := distBinary("1.2.3")
	if err := writeExecutable(filepath.Join(root, "dist", name), []byte(prebuilt), 0o755); err != nil {
		t.Fatal(err)
	}
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "MOODLEMCP_VERSION=1.2.3")
	if _, errs, err := launch(t, root, env, "x"); err == nil || !strings.Contains(errs, "refusing") {
		t.Errorf("unchecked prebuilt ran: %v %s", err, errs)
	}
	_ = os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(sumsFor(name, "something else")), 0o644) //nolint:gosec // test file
	if _, errs, err := launch(t, root, env, "x"); err == nil || !strings.Contains(errs, "does not match") {
		t.Errorf("a wrong digest ran: %v %s", err, errs)
	}
	_ = os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte("0000  other\n"+sumsFor(name, prebuilt)), 0o644) //nolint:gosec // test file
	if out, errs, err := launch(t, root, env, "serve"); err != nil || out != "prebuilt serve\n" {
		t.Errorf("checked prebuilt: %v %q %s", err, out, errs)
	}
	// MOODLEMCP_BIN wins.
	env = append(env, "MOODLEMCP_BIN="+filepath.Join(root, "dist", name))
	if out, _, err := launch(t, root, env, "v"); err != nil || out != "prebuilt v\n" {
		t.Errorf("MOODLEMCP_BIN: %v %q", err, out)
	}
}

// release is a local GitHub for the launcher tests; no test ever downloads
// from the network. Its web host answers releases/download/v<version>/<asset>
// with a redirect to a second host (as github.com sends a release download
// to objects.githubusercontent.com). Its API answers the release by tag and
// each asset with Accept: application/octet-stream, again as a redirect to
// the second host; a private fork's API wants the token and its web host
// serves nothing.
type release struct {
	t       *testing.T
	srv     *httptest.Server // github.com and api.github.com
	cdn     *httptest.Server // the host downloads are redirected to
	ca      string
	version string
	repo    string // owner/name: isg0/moodlemcp, or fork/moodlemcp for a private fork
	token   string // the token a private fork wants; "" for a public repository
	mu      sync.Mutex
	files   map[string]string // by file name
	paths   []string          // every request on both hosts; the second host's start with /cdn/
	auths   []string          // the Authorization header of every request
	// redirect sends the API's release by tag through a redirect (a
	// renamed repository) when set.
	redirect bool
}

// forkRepo is the repository of a private fork in these tests.
const forkRepo = "fork/moodlemcp"

func newRelease(t *testing.T, version, token string) *release {
	t.Helper()
	r := &release{t: t, version: version, token: token, repo: "isg0/moodlemcp", files: map[string]string{}}
	if token != "" {
		r.repo = forkRepo
	}
	r.srv = httptest.NewTLSServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.srv.Close)
	r.cdn = httptest.NewTLSServer(http.HandlerFunc(r.serveCDN))
	t.Cleanup(r.cdn.Close)
	r.ca = filepath.Join(t.TempDir(), "ca.pem")
	var ca []byte
	for _, s := range []*httptest.Server{r.srv, r.cdn} {
		ca = append(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})...)
	}
	if err := os.WriteFile(r.ca, ca, 0o600); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *release) record(req *http.Request) {
	r.paths = append(r.paths, req.URL.EscapedPath())
	r.auths = append(r.auths, req.Header.Get("Authorization"))
}

// toCDN redirects to the second host, as GitHub does with a signed address.
func (r *release) toCDN(w http.ResponseWriter, req *http.Request, name string) {
	http.Redirect(w, req, r.cdn.URL+"/cdn/"+name+"?X-Amz-Signature=test", http.StatusFound) //nolint:gosec // test: the fake release server's own second host
}

func (r *release) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record(req)
	p := req.URL.EscapedPath()
	tag := "v" + r.version
	// The web host: public downloads only.
	if name, ok := strings.CutPrefix(p, "/"+r.repo+"/releases/download/"+tag+"/"); ok {
		if r.token != "" {
			http.NotFound(w, req)
			return
		}
		r.toCDN(w, req, name)
		return
	}
	api := "/repos/" + r.repo + "/releases/"
	if !strings.HasPrefix(p, api) {
		http.NotFound(w, req)
		return
	}
	// GitHub hides a private repository from a request without its token.
	if r.token != "" && req.Header.Get("Authorization") != "Bearer "+r.token {
		http.NotFound(w, req)
		return
	}
	names := slices.Sorted(maps.Keys(r.files))
	if p == api+"tags/"+tag {
		if r.redirect {
			http.Redirect(w, req, "/repos/moved/moodlemcp/releases/tags/"+tag, http.StatusMovedPermanently)
			return
		}
		// GitHub's shape: ids of the release, its author and each asset's
		// uploader around the asset ids the launcher wants.
		type person struct {
			Login string `json:"login"`
			ID    int    `json:"id"`
		}
		type asset struct {
			URL      string `json:"url"`
			Uploader person `json:"uploader"`
			ID       int    `json:"id"`
			Name     string `json:"name"`
			Download string `json:"browser_download_url"`
		}
		var assets []asset
		for i, n := range names {
			assets = append(assets, asset{URL: r.srv.URL + api + "assets/" + strconv.Itoa(1000+i), Uploader: person{"ci", 7},
				ID: 1000 + i, Name: n, Download: r.srv.URL + "/" + r.repo + "/releases/download/" + tag + "/" + n})
		}
		body, _ := json.Marshal(struct {
			ID     int     `json:"id"`
			Author person  `json:"author"`
			Name   string  `json:"name"`
			Tag    string  `json:"tag_name"`
			Assets []asset `json:"assets"`
		}{1, person{"isg0", 2}, "moodlemcp " + tag + " \"stable\" {x}", tag, assets})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
		return
	}
	if id, ok := strings.CutPrefix(p, api+"assets/"); ok {
		i, err := strconv.Atoi(id)
		if err != nil || i < 1000 || i-1000 >= len(names) {
			http.NotFound(w, req)
			return
		}
		if req.Header.Get("Accept") != "application/octet-stream" {
			_, _ = w.Write([]byte(`{"id":` + strconv.Itoa(i) + `}`)) // the asset's description, not its bytes
			return
		}
		r.toCDN(w, req, names[i-1000])
		return
	}
	http.NotFound(w, req)
}

func (r *release) serveCDN(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record(req)
	body, ok := r.files[strings.TrimPrefix(req.URL.EscapedPath(), "/cdn/")]
	if !ok || !strings.HasPrefix(req.URL.EscapedPath(), "/cdn/") || req.URL.Query().Get("X-Amz-Signature") == "" {
		http.NotFound(w, req)
		return
	}
	_, _ = w.Write([]byte(body))
}

// set serves body as file name; "" removes it.
func (r *release) set(name, body string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if body == "" {
		delete(r.files, name)
		return
	}
	r.files[name] = body
}

// setRedirect sends the API's release by tag through a redirect from now on.
func (r *release) setRedirect() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.redirect = true
}

// seen returns the request paths and the Authorization headers so far.
func (r *release) seen() ([]string, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.paths), slices.Clone(r.auths)
}

func (r *release) requests() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.paths)
}

// checkTokenPlaces fails the test when a request carried an Authorization
// header other than "Bearer "+tok, or carried it anywhere but the fork's API.
func (r *release) checkTokenPlaces(t *testing.T, tok string) {
	t.Helper()
	paths, auths := r.seen()
	for i, a := range auths {
		if a == "" {
			continue
		}
		if a != "Bearer "+tok {
			t.Errorf("%s got an unexpected Authorization header", paths[i])
		}
		if !strings.HasPrefix(paths[i], "/repos/"+forkRepo+"/") {
			t.Errorf("the token went to %s", paths[i])
		}
	}
}

// githubAt points the launcher's GitHub web and API hosts at url.
func githubAt(url string) []string {
	return []string{"MOODLEMCP_GITHUB_URL=" + url, "MOODLEMCP_GITHUB_API_URL=" + url}
}

// env is a launcher environment that downloads from this GitHub.
func (r *release) env(root, data string, extra ...string) []string {
	return cleanEnv(append(append([]string{"CLAUDE_PLUGIN_ROOT=" + root, "CLAUDE_PLUGIN_DATA=" + data,
		"CURL_CA_BUNDLE=" + r.ca}, githubAt(r.srv.URL)...), extra...)...)
}

func needCurl(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
}

func TestLauncherDownload(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	const ghToken = "ghp_test0123456789"
	rel := newRelease(t, "1.2.3", ghToken) // a private fork
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)

	root := fakeRoot(t) // no source: a failed download cannot fall back to a build
	data := t.TempDir()
	base := rel.env(root, data, "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITHUB_REPO="+forkRepo)

	// A private fork refuses a download without a token; the generic
	// GITHUB_TOKEN is never sent.
	if _, errs, err := launch(t, root, append(base, "GITHUB_TOKEN="+ghToken), "x"); err == nil || !strings.Contains(errs, "could not download") {
		t.Errorf("without a token: %v %s", err, errs)
	}
	_, auths := rel.seen()
	if len(auths) == 0 {
		t.Fatal("no request reached the release server")
	}
	for _, a := range auths {
		if a != "" {
			t.Errorf("GITHUB_TOKEN was sent")
		}
	}
	rel.set(name, "#!/bin/sh\necho tampered\n")
	_, errs, err := launch(t, root, append(base, "MOODLEMCP_GITHUB_TOKEN="+ghToken), "x")
	if err == nil || !strings.Contains(errs, "does not match") {
		t.Errorf("a tampered download: %v %s", err, errs)
	}
	if strings.Contains(errs, ghToken) {
		t.Error("the launcher printed the GitHub token")
	}
	rel.set(name, fakeBinary)
	out, errs, err := launch(t, root, append(base, "MOODLEMCP_GITHUB_TOKEN="+ghToken), "serve")
	if err != nil || out != "prebuilt serve\n" {
		t.Fatalf("download: %v %q %s", err, out, errs)
	}
	if !strings.Contains(errs, "no signing key") {
		t.Errorf("no word about the missing signature: %s", errs)
	}
	// The token went only to the fork's API; the redirected downloads
	// reached the second host without it.
	rel.checkTokenPlaces(t, ghToken)
	if paths, _ := rel.seen(); !slices.Contains(paths, "/cdn/"+name) {
		t.Errorf("the asset redirect was not followed: %v", paths)
	}
	// Now cached: no token needed.
	n := rel.requests()
	if out, _, err := launch(t, root, base, "again"); err != nil || out != "prebuilt again\n" || rel.requests() != n {
		t.Errorf("cached release: %v %q", err, out)
	}
	// The public repository needs no token; its downloads redirect to
	// another host.
	pub := newRelease(t, "1.2.3", "")
	pub.set("SHA256SUMS", sumsFor(name, fakeBinary))
	pub.set(name, fakeBinary)
	if out, errs, err := launch(t, root, pub.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "public"); err != nil || out != "prebuilt public\n" {
		t.Errorf("public download without a token: %v %q %s", err, out, errs)
	}
	paths, _ := pub.seen()
	if want := "/isg0/moodlemcp/releases/download/v1.2.3/" + name; !slices.Contains(paths, want) || !slices.Contains(paths, "/cdn/"+name) {
		t.Errorf("public download paths %v, want %s and its redirect", paths, want)
	}
}

// Without MOODLEMCP_VERSION the launcher fetches the plugin's own release,
// so a plugin install needs no Go.
func TestLauncherDefaultsToThePluginVersion(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	rel := newRelease(t, "4.5.6", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	_ = os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o750)
	plugin := "{\n  \"name\": \"moodlemcp\",\n  \"version\": \"4.5.6\",\n  \"userConfig\": {}\n}\n"
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), []byte(plugin), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errs, err := launch(t, root, rel.env(root, t.TempDir()), "serve")
	paths, _ := rel.seen()
	if err != nil || out != "prebuilt serve\n" || !strings.Contains(strings.Join(paths, " "), "/releases/download/v4.5.6/") {
		t.Fatalf("plugin version: %v %q %s %v", err, out, errs, paths)
	}
	// MOODLEMCP_VERSION=source skips the download (here: no source).
	n := rel.requests()
	if _, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=source"), "x"); err == nil || rel.requests() != n || !strings.Contains(errs, "no source") {
		t.Errorf("source: %v %s", err, errs)
	}
	// A failed download says how to go on.
	rel.set("SHA256SUMS", "")
	rel.set(name, "")
	_, errs, _ = launch(t, root, rel.env(root, t.TempDir()), "x")
	if !strings.Contains(errs, "Go 1.27.4") || !strings.Contains(errs, "MOODLEMCP_VERSION") {
		t.Errorf("fallback message: %s", errs)
	}
}

// The shipped plugin manifest names the version the launcher downloads.
func TestPluginManifestHasAVersion(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &m); err != nil || !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(m.Version) {
		t.Errorf("plugin.json version: %q %v", m.Version, err)
	}
}

func TestLauncherRefusesABadVersion(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	needCurl(t)
	rel := newRelease(t, "1.0.0", "")
	root := fakeRoot(t)
	for _, v := range []string{"../../etc", "1.2/3", "v1.2.3", "1.2.3;id", "1.2.3 x", "-1", "1..2/x"} {
		_, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION="+v), "x")
		if err == nil || !strings.Contains(errs, "must be a release") {
			t.Errorf("version %q: %v %s", v, err, errs)
		}
	}
	if rel.requests() != 0 {
		t.Errorf("a bad version was requested: %d requests", rel.requests())
	}
}

// A token never crosses a redirect: the request a redirect points to goes
// without it. A public download follows its redirect to another host.
func TestLauncherTokenNeverFollowsARedirect(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	const tok = "ghp_redirect0123456789"
	rel := newRelease(t, "1.2.3", tok)
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	rel.setRedirect()
	root := fakeRoot(t)
	_, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITHUB_REPO="+forkRepo,
		"MOODLEMCP_GITHUB_TOKEN="+tok), "x")
	if err == nil || !strings.Contains(errs, "could not download") {
		t.Errorf("redirect with a token: %v %s", err, errs)
	}
	paths, auths := rel.seen()
	for i, p := range paths {
		if strings.HasPrefix(p, "/repos/moved/") && auths[i] != "" {
			t.Error("the token followed a redirect")
		}
	}
	rel.checkTokenPlaces(t, tok)
	pub := newRelease(t, "1.2.3", "")
	pub.set("SHA256SUMS", sumsFor(name, fakeBinary))
	pub.set(name, fakeBinary)
	if out, errs, err := launch(t, root, pub.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "p"); err != nil || out != "prebuilt p\n" {
		t.Errorf("public redirect: %v %q %s", err, out, errs)
	}
}

// A cached release is checked again before every start; a changed binary
// is downloaded again, and an old cache directory is replaced in place.
func TestLauncherRechecksTheCache(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	data := t.TempDir()
	env := rel.env(root, data, "MOODLEMCP_VERSION=1.2.3")
	// A cache directory from an older launcher: a binary without a digest.
	dir := filepath.Join(data, "bin", "release-1.2.3")
	_ = os.MkdirAll(dir, 0o700)
	if err := writeExecutable(filepath.Join(dir, name), []byte("#!/bin/sh\necho stale\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, errs, err := launch(t, root, env, "a"); err != nil || out != "prebuilt a\n" {
		t.Fatalf("over an old cache: %v %q %s", err, out, errs)
	}
	if err := writeExecutable(filepath.Join(dir, name), []byte("#!/bin/sh\necho changed\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	n := rel.requests()
	out, errs, err := launch(t, root, env, "b")
	if err != nil || out != "prebuilt b\n" || rel.requests() == n || !strings.Contains(errs, "no longer matches") {
		t.Errorf("changed cache: %v %q %s", err, out, errs)
	}
}

// With a signing key in the plugin, SHA256SUMS must carry a valid
// minisign signature. minisign is a stand-in script here.
func TestLauncherChecksTheSignature(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), []byte("untrusted comment: test\nRWTEST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The stand-in accepts a signature file that says "good" for the
	// plugin's key.
	fake := t.TempDir()
	if err := writeExecutable(filepath.Join(fake, "minisign"), []byte(minisignStub), 0o700); err != nil {
		t.Fatal(err)
	}
	path := "PATH=" + fake + string(os.PathListSeparator) + os.Getenv("PATH")
	rel.set("SHA256SUMS.minisig", "bad")
	_, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", path), "x")
	if err == nil || !strings.Contains(errs, "no valid signature") {
		t.Errorf("bad signature: %v %s", err, errs)
	}
	rel.set("SHA256SUMS.minisig", "")
	if _, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", path), "x"); err == nil || !strings.Contains(errs, "could not download") {
		t.Errorf("no signature: %v %s", err, errs)
	}
	rel.set("SHA256SUMS.minisig", "good")
	out, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", path), "s")
	if err != nil || out != "prebuilt s\n" || strings.Contains(errs, "no signing key") {
		t.Errorf("good signature: %v %q %s", err, out, errs)
	}
	// A key but no minisign: SHA256SUMS alone is checked, with a note, so
	// the plugin still installs.
	rel.set("SHA256SUMS.minisig", "bad")
	out, errs, err = launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "PATH="+toolsOnly(t)), "n")
	if err != nil || out != "prebuilt n\n" || !strings.Contains(errs, "minisign is not installed") || strings.Contains(errs, "SLH-DSA") {
		t.Errorf("no minisign: %v %q %s", err, out, errs)
	}
}

// minisignStub stands in for minisign: -v prints the version in
// STUB_MINISIGN (default 2.0.1); -V accepts a signature file that says
// "good" for a key that holds TEST.
const minisignStub = "#!/bin/sh\n[ \"$1\" = -v ] && { echo \"minisign ${STUB_MINISIGN:-2.0.1}\"; exit 0; }\n" +
	"key= sig=\nwhile [ $# -gt 0 ]; do case $1 in -p) key=$2; shift ;; -x) sig=$2; shift ;; esac; shift; done\n" +
	"grep -q TEST \"$key\" && grep -q good \"$sig\" && echo 'Trusted comment: moodlemcp 1.2.3 SHA256SUMS'\n"

// An SLH-DSA key (base64 "U0w...") needs minisign 2.0: an older one
// checks SHA256SUMS alone and says why; 2.0 checks the signature.
func TestLauncherPostQuantumKeyNeedsMinisign2(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	rel.set("SHA256SUMS.minisig", "bad")
	root := fakeRoot(t)
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), []byte("untrusted comment: minisign2 public key\nU0wTEST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	if err := writeExecutable(filepath.Join(fake, "minisign"), []byte(minisignStub), 0o700); err != nil {
		t.Fatal(err)
	}
	path := "PATH=" + fake + string(os.PathListSeparator) + os.Getenv("PATH")
	out, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", path, "STUB_MINISIGN=0.12"), "o")
	if err != nil || out != "prebuilt o\n" || !strings.Contains(errs, "minisign 0.12 is too old") || !strings.Contains(errs, "post-quantum") {
		t.Errorf("minisign 0.12: %v %q %s", err, out, errs)
	}
	if _, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", path), "x"); err == nil || !strings.Contains(errs, "no valid signature") {
		t.Errorf("minisign 2.0.1, bad signature: %v %s", err, errs)
	}
	if _, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "PATH="+toolsOnly(t)), "x"); err != nil ||
		!strings.Contains(errs, "needs minisign 2.0 or later") {
		t.Errorf("no minisign: %v %s", err, errs)
	}
}

// toolsOnly is a PATH with the tools the launcher needs, without minisign.
func toolsOnly(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"sh", "uname", "cut", "awk", "sed", "head", "grep", "mkdir", "chmod", "mv", "cat", "dirname",
		"curl", "sha256sum", "shasum", "openssl", "find", "sort", "env", "mktemp", "rm", "tr", "cp"} {
		if p, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(p, filepath.Join(dir, tool)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}
