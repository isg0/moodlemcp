// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// newPty opens a pseudo terminal: the controlling side and the terminal.
func newPty(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo terminal here: %v", err)
	}
	t.Cleanup(func() { _ = ptmx.Close() })
	var n uint32
	if err := ioctl(ptmx, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil { //nolint:gosec // the ioctl of the pseudo terminal number
		t.Skipf("no pseudo terminal number: %v", err)
	}
	var unlock int32
	if err := ioctl(ptmx, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil { //nolint:gosec // the ioctl that unlocks the pseudo terminal
		t.Skipf("cannot unlock the pseudo terminal: %v", err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("cannot open the terminal: %v", err)
	}
	t.Cleanup(func() { _ = tty.Close() })
	return ptmx, tty
}

func ioctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

// echoOn tells whether the terminal shows the typing.
func echoOn(t *testing.T, tty *os.File) bool {
	t.Helper()
	var tio syscall.Termios
	if err := ioctl(tty, syscall.TCGETS, unsafe.Pointer(&tio)); err != nil { //nolint:gosec // the ioctl that reads the terminal settings
		t.Fatal(err)
	}
	return tio.Lflag&syscall.ECHO != 0
}

// A hang-up or Ctrl+\ during the hidden prompt ends it, and the terminal
// shows the typing again.
//
//nolint:paralleltest // the test sends a signal to its own process
func TestAHangUpGivesTheEchoBack(t *testing.T) {
	if sttyPath() == "" {
		t.Skip("no stty")
	}
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGQUIT} {
		ptmx, tty := newPty(t)
		go func() { _, _ = io.Copy(io.Discard, ptmx) }()
		if !echoOn(t, tty) {
			t.Fatal("a new terminal without echo")
		}
		done := make(chan error, 1)
		go func() {
			_, err := readSecret(t.Context(), bufio.NewReader(tty), tty, "secret: ", io.Discard)
			done <- err
		}()
		// The echo goes off only after the signals are caught.
		deadline := time.Now().Add(5 * time.Second)
		for echoOn(t, tty) {
			if time.Now().After(deadline) {
				t.Fatal("the prompt never turned the echo off")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := syscall.Kill(os.Getpid(), sig); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, errCanceled) {
				t.Errorf("%v: %v", sig, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%v did not end the prompt", sig)
		}
		if !echoOn(t, tty) {
			t.Errorf("%v left the terminal without echo", sig)
		}
	}
}

// stty runs as the system's own and never sees a token in its
// environment.
func TestSttyIsTheSystemsAndGetsNoToken(t *testing.T) {
	t.Setenv("MOODLE_TOKEN", "process-env-token-0123")
	t.Setenv("MOODLEMCP_HTTP_TOKEN", "process-http-token-0123")
	t.Setenv("PATH", t.TempDir())
	p := sttyPath()
	if p == "" {
		t.Skip("no stty")
	}
	if !slices.Contains([]string{"/bin/stty", "/usr/bin/stty"}, p) {
		t.Errorf("stty from %s", p)
	}
	cmd := sttyCmd(t.Context(), p, os.Stdin, "-g")
	for _, kv := range cmd.Env {
		if strings.Contains(kv, "process-") {
			t.Errorf("stty gets %s", kv)
		}
	}
	if cmd.Env == nil {
		t.Error("stty gets the whole environment")
	}
}
