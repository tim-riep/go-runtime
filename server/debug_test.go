// Copyright 2026 The go-runtime Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package server_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/server"
)

const token = "0123456789abcdef"

func TestDebugValidate(t *testing.T) {
	t.Parallel()
	metrics := http.NotFoundHandler()
	cases := []struct {
		name string
		cfg  server.Config
		want []string
	}{
		{"zero", server.Config{}, nil},
		{"loopback v4", server.Config{Debug: server.DebugConfig{Addr: "127.0.0.1:0", Pprof: true}}, nil},
		{"loopback v4 other", server.Config{Debug: server.DebugConfig{Addr: "127.0.0.2:6060", Metrics: metrics}}, nil},
		{"loopback v6", server.Config{Debug: server.DebugConfig{Addr: "[::1]:0", Pprof: true}}, nil},
		{"localhost", server.Config{Debug: server.DebugConfig{Addr: "localhost:0", Metrics: metrics}}, nil},
		{"remote with token", server.Config{Debug: server.DebugConfig{Addr: "0.0.0.0:0", Pprof: true, Token: token}}, nil},
		{"pprof without address", server.Config{Debug: server.DebugConfig{Pprof: true}}, []string{"need a debug address"}},
		{"metrics without address", server.Config{Debug: server.DebugConfig{Metrics: metrics}}, []string{"need a debug address"}},
		{"address without endpoint", server.Config{Debug: server.DebugConfig{Addr: "127.0.0.1:0"}}, []string{"needs pprof or metrics"}},
		{"all interfaces", server.Config{Debug: server.DebugConfig{Addr: ":6060", Pprof: true}}, []string{"needs a token"}},
		{"any v4", server.Config{Debug: server.DebugConfig{Addr: "0.0.0.0:6060", Pprof: true}}, []string{"needs a token"}},
		{"any v6", server.Config{Debug: server.DebugConfig{Addr: "[::]:6060", Pprof: true}}, []string{"needs a token"}},
		{"host name", server.Config{Debug: server.DebugConfig{Addr: "example.com:6060", Pprof: true}}, []string{"needs a token"}},
		{"short token", server.Config{Debug: server.DebugConfig{Addr: "127.0.0.1:0", Pprof: true, Token: "short"}}, []string{"at least 16"}},
		{"together", server.Config{TLSCert: "cert.pem", Debug: server.DebugConfig{Pprof: true, Token: "short"}},
			[]string{"TLS certificate needs a key", "need a debug address", "at least 16"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			err := c.cfg.Validate()
			if len(c.want) == 0 {
				if err != nil {
					t.Errorf("error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("no error")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q without %q", err, w)
				}
			}
		})
	}
}

// serveDebug serves h and the debug endpoints on loopback listeners until
// the returned stop is called, which returns the error of Serve.
func serveDebug(t *testing.T, debug server.DebugConfig) (mainURL, debugURL string, stop func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	debug.Listener = dln
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- server.Serve(ctx, ln, server.Config{ShutdownTimeout: 5 * time.Second, Debug: debug}, h)
	}()
	var once bool
	var result error
	stop = func() error {
		if !once {
			once = true
			cancel()
			result = <-served
		}
		return result
	}
	t.Cleanup(func() { _ = stop() })
	return "http://" + ln.Addr().String(), "http://" + dln.Addr().String(), stop
}

func get(t *testing.T, url string, auth string) (int, http.Header, string) {
	t.Helper()
	r, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

func TestDebugPprof(t *testing.T) {
	t.Parallel()
	mainURL, debugURL, stop := serveDebug(t, server.DebugConfig{Pprof: true})
	if status, _, body := get(t, debugURL+"/debug/pprof/", ""); status != 200 || !strings.Contains(body, "goroutine") {
		t.Errorf("index: %d %s", status, body)
	}
	if status, _, _ := get(t, debugURL+"/debug/pprof/goroutine?debug=1", ""); status != 200 {
		t.Errorf("goroutine: %d", status)
	}
	if status, _, body := get(t, debugURL+"/debug/pprof/cmdline", ""); status != 404 {
		t.Errorf("cmdline: %d %s", status, body)
	}
	if status, _, _ := get(t, debugURL+"/debug/vars", ""); status != 404 {
		t.Errorf("metrics without metrics: %d", status)
	}
	if status, _, _ := get(t, mainURL+"/debug/pprof/", ""); status != http.StatusTeapot {
		t.Errorf("the http services serve pprof: %d", status)
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{mainURL, debugURL} {
		if _, err := http.Get(url); err == nil {
			t.Errorf("%s still serves", url)
		}
	}
}

func TestDebugToken(t *testing.T) {
	t.Parallel()
	metrics := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"ok":true}`) })
	_, debugURL, _ := serveDebug(t, server.DebugConfig{Metrics: metrics, Token: token})
	for _, auth := range []string{"", "Bearer wrong", "Bearer " + token + "x", token} {
		if status, h, _ := get(t, debugURL+"/debug/vars", auth); status != 401 || h.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%q: %d %v", auth, status, h)
		}
	}
	if status, _, body := get(t, debugURL+"/debug/vars", "Bearer "+token); status != 200 || body != `{"ok":true}` {
		t.Errorf("token: %d %s", status, body)
	}
	if status, _, _ := get(t, debugURL+"/debug/pprof/", "Bearer "+token); status != 404 {
		t.Errorf("pprof without pprof: %d", status)
	}
}

// TestDebugListenFails: when the debug address is taken, Serve closes the
// listener of the http services and fails.
func TestDebugListenFails(t *testing.T) {
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := server.Config{Debug: server.DebugConfig{Addr: taken.Addr().String(), Pprof: true}}
	err = server.Serve(context.Background(), ln, cfg, http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "debug endpoints") {
		t.Fatalf("error: %v", err)
	}
	if _, err := ln.Accept(); err == nil {
		t.Error("the listener of the http services is open")
	}
}

// failingListener fails at once.
type failingListener struct{ net.Listener }

func (f failingListener) Accept() (net.Conn, error) { return nil, errors.New("the listener broke") }

// TestDebugServerFails: when the debug server fails while it runs, the
// http services stop as well and Serve returns the error.
func TestDebugServerFails(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dln.Close()
	cfg := server.Config{ShutdownTimeout: 5 * time.Second, Debug: server.DebugConfig{Listener: failingListener{dln}, Pprof: true}}
	err = server.Serve(context.Background(), ln, cfg, http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "the listener broke") {
		t.Fatalf("error: %v", err)
	}
	if _, err := http.Get("http://" + ln.Addr().String()); err == nil {
		t.Error("the http services still serve")
	}
}

// TestValidateBeforeListen: an invalid configuration fails before Run
// listens.
func TestValidateBeforeListen(t *testing.T) {
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	// The address is taken, so only an error of listening would mention it.
	cfg := server.Config{Addr: taken.Addr().String(), Debug: server.DebugConfig{Pprof: true}}
	err = server.Run(context.Background(), cfg, http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "need a debug address") || strings.Contains(err.Error(), "address already in use") {
		t.Errorf("error: %v", err)
	}
}
