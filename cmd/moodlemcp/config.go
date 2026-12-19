// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxTokenFile caps the token file.
const maxTokenFile = 4096

// readConfigFile reads the JSON config file into c. It holds settings and
// at most a token file path, never a token.
func readConfigFile(path string, c *config) error {
	raw, err := os.ReadFile(path) //nolint:gosec // the user's own config path
	if absent(err) {
		return err
	}
	if err != nil {
		return errConfigRead
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		if _, isType := errors.AsType[*json.UnmarshalTypeError](err); isType {
			return fmt.Errorf("config file %s is not a JSON object", path)
		}
		return fmt.Errorf("config file %s is not valid JSON", path)
	}
	courses, rate := false, false
	for k := range probe {
		switch strings.ToLower(k) {
		case "token", "wstoken", "moodletoken", "httptoken", "password":
			return fmt.Errorf("config file %s must not hold a token (%q): put the token in a file readable only by you and name it in \"tokenFile\"", path, k)
		case "courses":
			courses = true
		case "rateperminute":
			rate = true
		}
		if _, known := configKeyText[strings.ToLower(k)]; !known {
			return fmt.Errorf("config file %s has an unknown key; the keys are %s", path, strings.Join(configKeys, ", "))
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		if te, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			key, _, _ := strings.Cut(te.Field, ".")
			if text, known := configKeyText[strings.ToLower(key)]; known {
				return fmt.Errorf("config file %s: %s", path, text)
			}
		}
		return fmt.Errorf("config file %s is not valid JSON", path)
	}
	if rate && c.RatePerMinute < 1 {
		return fmt.Errorf("config file %s: \"ratePerMinute\" must be at least 1", path)
	}
	if courses {
		if err := checkCourses(c.Courses); err != nil {
			return fmt.Errorf("config file %s, \"courses\": %w", path, err)
		}
	}
	return nil
}

// configKeys are the config file's keys, in the help's order.
var configKeys = []string{"site", "tokenFile", "allowWrite", "courses", "http", "allowRemote", "ratePerMinute",
	"allowPrivateSite", "logLevel", "tools", "denyTools", "dataDir"}

// configKeyText is the fixed text of a config value of the wrong type,
// by lower-case key.
var configKeyText = map[string]string{
	"site":             `"site" must be a text, the Moodle site URL`,
	"tokenfile":        `"tokenFile" must be a text, the path of the token file`,
	"allowwrite":       `"allowWrite" must be true or false`,
	"courses":          `"courses" must be a list of course ids, such as [12, 345]`,
	"http":             `"http" must be a text, host:port such as 127.0.0.1:8765`,
	"allowremote":      `"allowRemote" must be true or false`,
	"rateperminute":    `"ratePerMinute" must be a whole number, at least 1`,
	"allowprivatesite": `"allowPrivateSite" must be true or false`,
	"loglevel":         `"logLevel" must be a text: debug, info, warn or error`,
	"tools":            `"tools" must be a list of tool or group names, such as ["moodle_due", "discovery"]`,
	"denytools":        `"denyTools" must be a list of tool or group names, such as ["write"]`,
	"datadir":          `"dataDir" must be a text, the path of the folder moodlemcp may write to`,
}

// errConfigRead is a config file that exists but cannot be read.
var errConfigRead = errors.New("cannot read the config file")

// absent tells a missing config file (or a missing directory on its path).
func absent(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// token returns the Moodle token from the first source that holds one
// (tokenWithSource).
func (c *config) token() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), keyringTimeout)
	defer cancel()
	t, _, err := c.tokenWithSource(ctx)
	return t, err
}

// tokenFromFile reads the token file: a regular file of the current user
// that nobody else can read (the owner and mode checks need Unix). It is
// checked before it is opened, so a FIFO or a device is refused without
// waiting on it, and opened without blocking (tokenOpenFlags) in case it
// was swapped in between; the opened file must be the one checked.
// A token file may name the site its token is for on a second line
// ("site " and the site's base URL); a token file that names another
// site is refused.
func (c *config) tokenFromFile() (string, error) {
	path := expandHome(c.TokenFile)
	tok, site, err := readTokenFile(path)
	if err != nil {
		return "", err
	}
	if site != "" && !sameSite(site, c.siteKey()) {
		return "", fmt.Errorf("the token file %s names another Moodle site; its token is never sent to this one", path)
	}
	return tok, nil
}

// readTokenFile reads and checks a token file (see tokenFromFile): the
// token and the site it names, or "" when it names none.
func readTokenFile(path string) (string, string, error) {
	pre, err := os.Stat(path) //nolint:gosec // the user's own token file path
	switch {
	case absent(err):
		return "", "", fmt.Errorf("the token file %s does not exist", path)
	case err != nil:
		return "", "", fmt.Errorf("cannot read the token file %s", path)
	case !pre.Mode().IsRegular():
		return "", "", fmt.Errorf("the token file %s is not a regular file", path)
	}
	f, err := os.OpenFile(path, tokenOpenFlags, 0) //nolint:gosec // the user's own token file
	if err != nil {
		return "", "", fmt.Errorf("cannot read the token file %s", path)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(pre, st) {
		return "", "", fmt.Errorf("the token file %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return "", "", fmt.Errorf("the token file %s is readable by other users (mode %04o); run: chmod 600 %s", path, st.Mode().Perm(), path)
	}
	if !ownedByMe(st) {
		return "", "", fmt.Errorf("the token file %s belongs to another user; keep the token in a file of your own", path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxTokenFile+1))
	if err != nil || len(raw) > maxTokenFile {
		return "", "", fmt.Errorf("cannot read the token file %s", path)
	}
	return parseTokenFile(string(raw))
}

// siteLine starts the line of a token file that names its site.
const siteLine = "site "

// parseTokenFile reads a token file's text: the token on the first line,
// and optionally "site <base URL>" on the second.
func parseTokenFile(raw string) (string, string, error) {
	first, rest, _ := strings.Cut(strings.TrimSpace(raw), "\n")
	tok, err := checkToken(first)
	if err != nil {
		return "", "", err
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return tok, "", nil
	}
	site, ok := strings.CutPrefix(rest, siteLine)
	if site = strings.TrimSpace(site); !ok || site == "" || strings.ContainsAny(site, " \t\r\n") {
		return "", "", errors.New("the token file holds more than a token and its site line")
	}
	return tok, site, nil
}

// checkToken trims a token and checks its shape without printing it.
func checkToken(t string) (string, error) {
	t = strings.TrimSpace(t)
	if len(t) < 8 || len(t) > 256 || strings.ContainsAny(t, " \t\r\n") {
		return "", errors.New("the Moodle token looks wrong (empty, too short, too long or with spaces)")
	}
	return t, nil
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~"+string(os.PathSeparator)); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return home + string(os.PathSeparator) + rest
		}
	}
	return p
}

// stdioTransport serves MCP over the given stdin and stdout.
type stdioTransport struct {
	in  io.Reader
	out io.Writer
}

func (t *stdioTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	return (&mcp.IOTransport{Reader: io.NopCloser(t.in), Writer: nopWriteCloser{t.out}}).Connect(ctx)
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// rememberSite adds "site" to the config file at path when the file has
// no site yet, making the file (mode 600, its folder 700) when there is
// none, so that a run without a site setting (the plugin with its fields
// left empty) finds the site a token was stored for. Every other key and
// the file's layout stay as they are; a file that is not a JSON object,
// or that has a "site" key already, is left alone. It reports whether it
// wrote.
func rememberSite(path, site string) (bool, error) {
	site = strings.TrimSpace(site)
	if path == "" || site == "" {
		return false, nil
	}
	fail := fmt.Errorf("cannot write the config file %s", path)
	mode := os.FileMode(0o600)
	text := "{\n  \"site\": " + jsonText(site) + "\n}\n"
	st, err := os.Lstat(path) //nolint:gosec // the user's own config path
	switch {
	case err == nil && !st.Mode().IsRegular():
		return false, fmt.Errorf("the config file %s is not a regular file", path)
	case err == nil:
		raw, err := os.ReadFile(path) //nolint:gosec // the user's own config path
		if err != nil {
			return false, fail
		}
		var keys map[string]json.RawMessage
		if json.Unmarshal(raw, &keys) != nil || keys == nil {
			return false, nil
		}
		for k := range keys {
			if strings.EqualFold(k, "site") {
				return false, nil
			}
		}
		if len(keys) > 0 {
			at := bytes.IndexByte(raw, '{') + 1
			text = string(raw[:at]) + "\n  \"site\": " + jsonText(site) + "," + string(raw[at:])
		}
		mode = st.Mode().Perm()
	case !absent(err):
		return false, fail
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil { //nolint:gosec // the user's own config folder
		return false, fail
	}
	f, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return false, fail
	}
	_, werr := f.WriteString(text)
	// The new file takes the old one's place only when it is whole.
	if errors.Join(werr, f.Chmod(mode), f.Sync(), f.Close()) != nil || os.Rename(f.Name(), path) != nil { //nolint:gosec // the user's own config path
		_ = os.Remove(f.Name()) //nolint:gosec // the temp file this call made
		return false, fail
	}
	return true, nil
}

// jsonText is s as a JSON string.
func jsonText(s string) string {
	b, _ := json.Marshal(s) //nolint:errchkjson // a string always encodes
	return string(b)
}
