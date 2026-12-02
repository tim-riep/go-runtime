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

package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/model"
)

// logBuffer collects the JSON log lines of a logger.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) records(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// serve runs a handler behind the middleware and returns the response and
// the log records.
func serve(t *testing.T, h http.HandlerFunc, setup func(r *http.Request)) (*httptest.ResponseRecorder, []map[string]any, *logBuffer) {
	t.Helper()
	var buf logBuffer
	m := &Middleware{Next: h, Logger: slog.New(slog.NewJSONHandler(&buf, nil))}
	r := httptest.NewRequest("GET", "/x", nil)
	if setup != nil {
		setup(r)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return w, buf.records(t), &buf
}

func TestRequestIDKept(t *testing.T) {
	t.Parallel()
	var inCtx model.Optional[string]
	w, recs, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		inCtx = RequestID(r.Context())
		_, _ = io.WriteString(w, "ok")
	}, func(r *http.Request) { r.Header.Set(HeaderRequestID, "abc-1.x_y:z") })
	if got := w.Header().Get(HeaderRequestID); got != "abc-1.x_y:z" || inCtx != model.Some(got) {
		t.Errorf("header %q, context %q", got, inCtx)
	}
	if len(recs) != 1 || recs[0]["request_id"] != "abc-1.x_y:z" {
		t.Errorf("log: %v", recs)
	}
}

func TestRequestIDReplaced(t *testing.T) {
	t.Parallel()
	for name, values := range map[string][]string{
		"empty":   {""},
		"long":    {strings.Repeat("a", 129)},
		"space":   {"a b"},
		"newline": {"a\nb"},
		"semi":    {"a;b"},
		"two":     {"a", "b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {}, func(r *http.Request) { r.Header[HeaderRequestID] = values })
			got := w.Header().Get(HeaderRequestID)
			if len(got) != 32 || got == values[0] {
				t.Errorf("request ID %q", got)
			}
		})
	}
	if !validID([]string{strings.Repeat("a", 128)}) {
		t.Error("128 characters are valid")
	}
	a, _, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
	b, _, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {}, nil)
	if a.Header().Get(HeaderRequestID) == b.Header().Get(HeaderRequestID) {
		t.Error("two requests share an ID")
	}
}

func TestRequestIDSurvivesHandler(t *testing.T) {
	t.Parallel()
	cases := map[string]http.HandlerFunc{
		"delete all": func(w http.ResponseWriter, r *http.Request) {
			for name := range w.Header() {
				delete(w.Header(), name)
			}
			w.WriteHeader(204)
		},
		"overwrite": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(HeaderRequestID, "mine")
			_, _ = io.WriteString(w, "x")
		},
		"nothing": func(w http.ResponseWriter, r *http.Request) {},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _, _ := serve(t, h, func(r *http.Request) { r.Header.Set(HeaderRequestID, "id-1") })
			if got := w.Header().Get(HeaderRequestID); got != "id-1" {
				t.Errorf("header %q", got)
			}
		})
	}
}

func TestRecorderStatus(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		h      http.HandlerFunc
		status int
		bytes  float64
	}{
		{"flush first", func(w http.ResponseWriter, r *http.Request) {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
			}
			_, _ = io.WriteString(w, "abc")
		}, 200, 3},
		{"read from", func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(w, strings.NewReader("hello"))
		}, 200, 5},
		{"only early hints", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(103) }, 103, 0},
		{"write without status", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "x") }, 200, 1},
		{"nothing", func(w http.ResponseWriter, r *http.Request) {}, 200, 0},
		{"status", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, 404, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, recs, _ := serve(t, c.h, nil)
			if w.Header().Get(HeaderRequestID) == "" {
				t.Error("no request ID")
			}
			if len(recs) != 1 || recs[0]["status"] != float64(c.status) || recs[0]["bytes"] != c.bytes {
				t.Errorf("log: %v", recs)
			}
		})
	}
}

// TestRecorderOverServer checks status, size and header with a real
// server, whose writer implements ReadFrom and Flush and sends 1xx
// responses.
func TestRecorderOverServer(t *testing.T) {
	t.Parallel()
	var buf logBuffer
	srv := httptest.NewServer(&Middleware{Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flush":
			_ = http.NewResponseController(w).Flush()
			_, _ = io.WriteString(w, "x")
		case "/copy":
			_, _ = io.Copy(w, strings.NewReader("copied"))
		case "/hints":
			w.Header().Set("Link", "</a.css>; rel=preload")
			w.WriteHeader(103)
			w.WriteHeader(201)
			_, _ = io.WriteString(w, "ab")
		}
	}), Logger: slog.New(slog.NewJSONHandler(&buf, nil))})
	defer srv.Close()
	for _, c := range []struct {
		path   string
		status int
	}{{"/flush", 200}, {"/copy", 200}, {"/hints", 201}} {
		resp, err := http.Get(srv.URL + c.path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != c.status || len(resp.Header.Get(HeaderRequestID)) != 32 {
			t.Errorf("%s: %d %v", c.path, resp.StatusCode, resp.Header)
		}
	}
	recs := buf.records(t)
	if len(recs) != 3 {
		t.Fatalf("records: %v", recs)
	}
	for i, want := range []struct {
		status, bytes float64
	}{{200, 1}, {200, 6}, {201, 2}} {
		if recs[i]["status"] != want.status || recs[i]["bytes"] != want.bytes {
			t.Errorf("record %d: %v", i, recs[i])
		}
	}
}

func TestRequestLog(t *testing.T) {
	t.Parallel()
	_, recs, buf := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
	}, func(r *http.Request) {
		*r = *httptest.NewRequest("POST", "/x?token=secret", nil)
	})
	if len(recs) != 1 {
		t.Fatalf("records: %v", recs)
	}
	rec := recs[0]
	if rec["msg"] != "http request" || rec["method"] != "POST" || rec["path"] != "/x" || rec["status"] != float64(201) || rec["level"] != "INFO" {
		t.Errorf("record: %v", rec)
	}
	for _, key := range []string{"user", "tenant", "node", "handler", "aborted"} {
		if _, ok := rec[key]; ok {
			t.Errorf("%s logged without a value: %v", key, rec)
		}
	}
	if _, ok := rec["duration"]; !ok {
		t.Errorf("no duration: %v", rec)
	}
	if strings.Contains(buf.String(), "secret") {
		t.Errorf("the query is logged: %s", buf.String())
	}

	_, recs, _ = serve(t, func(w http.ResponseWriter, r *http.Request) {
		req := FromContext(r.Context())
		req.User, req.Tenant, req.Node, req.Handler = model.Some("anna"), model.Some(""), model.Some("/n"), model.Some("/C")
	}, nil)
	if rec := recs[0]; rec["user"] != "anna" || rec["tenant"] != "" || rec["node"] != "/n" || rec["handler"] != "/C" {
		t.Errorf("record: %v", rec)
	}
}

func TestAbortLogged(t *testing.T) {
	t.Parallel()
	var buf logBuffer
	metrics := NewMetrics()
	m := &Middleware{Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "partial")
		panic(http.ErrAbortHandler)
	}), Metrics: metrics, Logger: slog.New(slog.NewJSONHandler(&buf, nil))}
	func() {
		defer func() {
			if p := recover(); p != http.ErrAbortHandler {
				t.Errorf("recovered %v", p)
			}
		}()
		m.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	}()
	recs := buf.records(t)
	if len(recs) != 1 || recs[0]["status"] != float64(500) || recs[0]["aborted"] != true {
		t.Errorf("log: %v", recs)
	}
	if n := metrics.Snapshot().HTTPRequests["5xx"].Count; n != 1 {
		t.Errorf("5xx: %d", n)
	}
}

func TestFromContextWithout(t *testing.T) {
	t.Parallel()
	if FromContext(context.Background()) != nil || RequestID(context.Background()).Valid() {
		t.Error("a request without middleware")
	}
}

func TestStatusClass(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]string{100: "1xx", 101: "1xx", 200: "2xx", 304: "3xx", 404: "4xx", 599: "5xx", 600: "other", 0: "other", 99: "other"} {
		if got := statusClasses[statusClass(status)]; got != want {
			t.Errorf("%d: %s, want %s", status, got, want)
		}
	}
}

func TestMetrics(t *testing.T) {
	t.Parallel()
	m := NewMetrics()
	m.ObserveHTTP(200, time.Millisecond)
	m.ObserveHTTP(204, 3*time.Millisecond)
	m.ObserveHTTP(700, time.Microsecond)
	m.ObserveTx(true, 2*time.Millisecond)
	m.ObserveTx(false, time.Millisecond)
	m.ObserveExec(false, time.Millisecond)
	m.ObserveExec(true, 5*time.Millisecond)
	s := m.Snapshot()
	if d := s.HTTPRequests["2xx"]; d.Count != 2 || d.DurationSecondsMax != 0.003 || d.DurationSecondsTotal != 0.004 {
		t.Errorf("2xx: %+v", d)
	}
	if s.HTTPRequests["other"].Count != 1 || s.HTTPRequests["5xx"].Count != 0 {
		t.Errorf("classes: %+v", s.HTTPRequests)
	}
	if tx := s.DBTransactions; tx.Count != 2 || tx.Commits != 1 || tx.Rollbacks != 1 || tx.DurationSecondsMax != 0.002 {
		t.Errorf("transactions: %+v", tx)
	}
	if x := s.VMExecutions; x.Count != 2 || x.Errors != 1 || x.DurationSecondsMax != 0.005 {
		t.Errorf("executions: %+v", x)
	}

	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/debug/vars", nil))
	var doc map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"uptime_seconds", "goroutines", "memory", "http_requests", "db_transactions", "vm_executions"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("no %s: %s", key, w.Body)
		}
	}
	tx := doc["db_transactions"].(map[string]any)
	for _, key := range []string{"count", "commits", "rollbacks", "duration_seconds_total", "duration_seconds_max"} {
		if _, ok := tx[key]; !ok {
			t.Errorf("no db_transactions.%s: %v", key, tx)
		}
	}

	var nilMetrics *Metrics
	nilMetrics.ObserveHTTP(200, time.Second)
	nilMetrics.ObserveTx(true, time.Second)
	nilMetrics.ObserveExec(true, time.Second)
}

func TestMetricsConcurrent(t *testing.T) {
	t.Parallel()
	m := NewMetrics()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 1000 {
				m.ObserveHTTP(200+i, time.Duration(j))
				m.ObserveTx(j%2 == 0, time.Duration(j))
				m.ObserveExec(j%3 == 0, time.Duration(j))
				if j%100 == 0 {
					if s := m.Snapshot(); s.DBTransactions.Rollbacks < 0 {
						t.Error("negative rollbacks")
					}
				}
			}
		}()
	}
	wg.Wait()
	s := m.Snapshot()
	if s.HTTPRequests["2xx"].Count != 8000 || s.DBTransactions.Commits != 4000 || s.VMExecutions.Errors != 8*334 {
		t.Errorf("%+v", s)
	}
	if s.HTTPRequests["2xx"].DurationSecondsMax != time.Duration(999).Seconds() {
		t.Errorf("max: %v", s.HTTPRequests["2xx"].DurationSecondsMax)
	}
}
