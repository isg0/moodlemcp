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
	"allowPrivateSite", "logLevel", "tools", "denyTools"}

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
}

// errConfigRead is a config file that exists but cannot be read.
var errConfigRead = errors.New("cannot read the config file")

// absent tells a missing config file (or a missing directory on its path).
func absent(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// token returns the Moodle token: MOODLE_TOKEN, else the token file.
func (c *config) token() (string, error) {
	if c.tokenValue != "" {
		t, err := checkToken(c.tokenValue)
		if err != nil {
			return "", withHint(err, c.hint(true, pluginToken))
		}
		return t, nil
	}
	if c.TokenFile == "" {
		return "", withHint(errors.New("no Moodle token: set MOODLE_TOKEN, or MOODLE_TOKEN_FILE / --token-file / \"tokenFile\" to a file that holds it"),
			c.hint(true, pluginToken))
	}
	t, err := c.tokenFromFile()
	if err != nil {
		return "", withHint(err, c.hint(c.tokenFileFromEnv, pluginTokenFile))
	}
	return t, nil
}

// tokenFromFile reads the token file: a regular file of the current user
// that nobody else can read (the owner and mode checks need Unix). It is
// checked before it is opened, so a FIFO or a device is refused without
// waiting on it, and opened without blocking (tokenOpenFlags) in case it
// was swapped in between; the opened file must be the one checked.
func (c *config) tokenFromFile() (string, error) {
	path := expandHome(c.TokenFile)
	pre, err := os.Stat(path) //nolint:gosec // the user's own token file path
	switch {
	case absent(err):
		return "", fmt.Errorf("the token file %s does not exist", path)
	case err != nil:
		return "", fmt.Errorf("cannot read the token file %s", path)
	case !pre.Mode().IsRegular():
		return "", fmt.Errorf("the token file %s is not a regular file", path)
	}
	f, err := os.OpenFile(path, tokenOpenFlags, 0) //nolint:gosec // the user's own token file
	if err != nil {
		return "", fmt.Errorf("cannot read the token file %s", path)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(pre, st) {
		return "", fmt.Errorf("the token file %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("the token file %s is readable by other users (mode %04o); run: chmod 600 %s", path, st.Mode().Perm(), path)
	}
	if !ownedByMe(st) {
		return "", fmt.Errorf("the token file %s belongs to another user; keep the token in a file of your own", path)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxTokenFile+1))
	if err != nil || len(raw) > maxTokenFile {
		return "", fmt.Errorf("cannot read the token file %s", path)
	}
	return checkToken(string(raw))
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
