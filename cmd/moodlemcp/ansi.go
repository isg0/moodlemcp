// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"runtime"
)

// ansi colors text written to a terminal; the zero value writes plain
// text (pipes, files, NO_COLOR, TERM=dumb, tests).
type ansi struct{ on bool }

// ansiFor colors w when it is a terminal and nothing asks for plain text.
// Windows colors only in Windows Terminal (WT_SESSION), where VT codes are
// sure to work.
func ansiFor(w io.Writer) ansi {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" ||
		runtime.GOOS == "windows" && os.Getenv("WT_SESSION") == "" {
		return ansi{}
	}
	st, err := f.Stat()
	return ansi{on: err == nil && st.Mode()&os.ModeCharDevice != 0}
}

func (a ansi) wrap(code, s string) string {
	if !a.on {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// link makes url a clickable link (OSC 8) shown in cyan; plain text
// without colors. Terminals without OSC 8 show the url as it is.
func (a ansi) link(url string) string {
	if !a.on {
		return url
	}
	return "\x1b]8;;" + url + "\x1b\\" + a.cyan(url) + "\x1b]8;;\x1b\\"
}

func (a ansi) bold(s string) string   { return a.wrap("1", s) }
func (a ansi) dim(s string) string    { return a.wrap("2", s) }
func (a ansi) cyan(s string) string   { return a.wrap("36", s) }
func (a ansi) green(s string) string  { return a.wrap("32", s) }
func (a ansi) yellow(s string) string { return a.wrap("33", s) }
