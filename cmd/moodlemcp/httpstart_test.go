// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// logBuffer is a stderr that may be read while the server writes to it;
// ready is closed once the server says it listens.
type logBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	ready chan struct{}
	once  sync.Once
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	if strings.Contains(b.buf.String(), "serving MCP over HTTP") {
		b.once.Do(func() { close(b.ready) })
	}
	return n, err
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitFor waits until the log holds s (polled, up to a minute, so a
// loaded machine is no failure) and tells whether it came.
func (b *logBuffer) waitFor(s string) bool {
	deadline := time.Now().Add(time.Minute)
	for !strings.Contains(b.String(), s) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return true
}

// httpServer is a moodlemcp --http server run in the test.
type httpServer struct {
	port   string
	log    *logBuffer
	cancel context.CancelFunc
	done   chan int
	once   sync.Once
	code   int
}

// stop ends the server and returns its exit code; the test's cleanup
// calls it too, so no server outlives its test.
func (s *httpServer) stop() int {
	s.once.Do(func() {
		s.cancel()
		s.code = <-s.done
	})
	return s.code
}

// startHTTP runs moodlemcp with the arguments args(port) gives and waits
// until it logs that it listens: no fixed sleeps or retry counts, so a
// slow start under load (the race detector, parallel packages) is no
// failure. A port another process took between freePort and the listen
// gets a new port (a few times); a server that ends early or never
// listens fails the test with its log.
func startHTTP(t *testing.T, e map[string]string, args func(port string) []string) *httpServer {
	t.Helper()
	for range 5 {
		_, port, err := net.SplitHostPort(freePort(t))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		s := &httpServer{port: port, log: &logBuffer{ready: make(chan struct{})}, cancel: cancel, done: make(chan int, 1)}
		go func() {
			s.done <- run(ctx, args(port), envOf(e), strings.NewReader(""), io.Discard, s.log)
		}()
		select {
		case <-s.log.ready:
			t.Cleanup(func() { s.stop() })
			return s
		case code := <-s.done:
			cancel()
			if code == 1 && strings.Contains(s.log.String(), "cannot listen on") {
				continue // the port was taken meanwhile
			}
			t.Fatalf("the server ended before it listened: exit %d\n%s", code, s.log.String())
		case <-time.After(2 * time.Minute):
			cancel()
			t.Fatalf("the server did not listen within 2 minutes\n%s", s.log.String())
		}
	}
	t.Fatal("no free port after 5 tries")
	return nil
}
