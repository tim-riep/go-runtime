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

package kernel_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tim-riep/go-runtime/internal/obs"
	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/vm"
)

// withRequestID sets the request ID header of a request with basic
// authentication of anna.
func withRequestID(id string) func(r *http.Request) {
	return func(r *http.Request) {
		r.SetBasicAuth("anna", "secret")
		r.Header.Set(obs.HeaderRequestID, id)
	}
}

// snapshot reads the metrics of a kernel from its handler.
func snapshot(t *testing.T, k *kernel.Kernel) obs.Snapshot {
	t.Helper()
	w := httptest.NewRecorder()
	k.MetricsHandler().ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	var s obs.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatalf("metrics: %v %s", err, w.Body)
	}
	return s
}

// TestRequestIDWithoutRequest: a context that belongs to no request has
// no request ID, not an empty one.
func TestRequestIDWithoutRequest(t *testing.T) {
	t.Parallel()
	if id := kernel.RequestID(context.Background()); id.Valid() {
		t.Errorf("request ID %v without a request", id)
	}
}

// TestObserveRequestID: the handler of the kernel returns the request ID,
// also for a 500 after a panic, and serves no debug endpoints.
func TestObserveRequestID(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		c := httpKernel(t, k)
		if err := k.ActivateHTTPService(context.Background(), "/trhttp"); err != nil {
			t.Fatal(err)
		}
		if a := c.do("GET", "/trhttp/echo", withRequestID("abc-1"), ""); a.status != 200 || a.header.Get(obs.HeaderRequestID) != "abc-1" {
			t.Errorf("echo: %d %v", a.status, a.header)
		}
		if a := c.do("GET", "/trhttp/echo", basicAuth("anna", "secret"), ""); len(a.header.Get(obs.HeaderRequestID)) != 32 {
			t.Errorf("a new ID: %v", a.header)
		}
		for _, path := range []string{"/debug/pprof/", "/debug/vars"} {
			if a := c.do("GET", path, basicAuth("anna", "secret"), ""); a.status != 404 || a.header.Get(obs.HeaderRequestID) == "" {
				t.Errorf("%s: %d", path, a.status)
			}
		}
		k.SetHTTPLog(panicSink{})
		if a := c.do("POST", "/trhttp/notes?text=p&log=1", withRequestID("abc-2"), ""); a.status != 500 || a.header.Get(obs.HeaderRequestID) != "abc-2" {
			t.Errorf("panic: %d %v", a.status, a.header)
		}
	})
}

// TestObserveMetrics checks the changes of the metrics by requests and
// executions.
func TestObserveMetrics(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		c := httpKernel(t, k)
		if err := k.ActivateHTTPService(ctx, "/trhttp"); err != nil {
			t.Fatal(err)
		}
		anna := basicAuth("anna", "secret")
		// Warms up the caches of the kernel.
		c.do("GET", "/trhttp/echo", anna, "")

		before := snapshot(t, k)
		if a := c.do("GET", "/trhttp/echo", anna, ""); a.status != 200 {
			t.Fatalf("echo: %d", a.status)
		}
		after := snapshot(t, k)
		if n := after.HTTPRequests["2xx"].Count - before.HTTPRequests["2xx"].Count; n != 1 {
			t.Errorf("2xx: +%d", n)
		}
		if n := after.VMExecutions.Count - before.VMExecutions.Count; n != 1 {
			t.Errorf("executions: +%d", n)
		}
		if after.HTTPRequests["2xx"].DurationSecondsTotal <= before.HTTPRequests["2xx"].DurationSecondsTotal {
			t.Errorf("no duration: %+v", after.HTTPRequests["2xx"])
		}
		// The transactions of a request that reads only, such as for the
		// sign-in, are the base of the requests below.
		baseCommits := after.DBTransactions.Commits - before.DBTransactions.Commits
		baseRollbacks := after.DBTransactions.Rollbacks - before.DBTransactions.Rollbacks

		before = after
		if a := c.do("POST", "/trhttp/notes?text=a", anna, ""); a.status != 201 {
			t.Fatalf("201: %d %s", a.status, a.body)
		}
		after = snapshot(t, k)
		if n := after.DBTransactions.Commits - before.DBTransactions.Commits; n != baseCommits+1 {
			t.Errorf("commits of a write: +%d, base %d", n, baseCommits)
		}

		before = after
		if a := c.do("POST", "/trhttp/notes?text=b&status=409", anna, ""); a.status != 409 {
			t.Fatalf("409: %d", a.status)
		}
		after = snapshot(t, k)
		if n := after.DBTransactions.Rollbacks - before.DBTransactions.Rollbacks; n != baseRollbacks+1 {
			t.Errorf("rollbacks of a 4xx: +%d, base %d", n, baseRollbacks)
		}
		if n := after.DBTransactions.Commits - before.DBTransactions.Commits; n != baseCommits {
			t.Errorf("commits of a 4xx: +%d, base %d", n, baseCommits)
		}
		if n := after.HTTPRequests["4xx"].Count - before.HTTPRequests["4xx"].Count; n != 1 {
			t.Errorf("4xx: +%d", n)
		}

		before = after
		err := k.Execute(ctx, kernel.ExecOptions{Tenant: "ACME"}, func(ctx context.Context, m *vm.Machine) error {
			return errors.New("failed")
		})
		if err == nil {
			t.Fatal("the execution did not fail")
		}
		after = snapshot(t, k)
		if n := after.VMExecutions.Errors - before.VMExecutions.Errors; n != 1 {
			t.Errorf("execution errors: +%d", n)
		}
		if n := after.VMExecutions.Count - before.VMExecutions.Count; n != 1 {
			t.Errorf("executions: +%d", n)
		}
	})
}

// count returns the number of records with a message and an attribute.
func (h *recordHandler) count(msg, key, value string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, r := range h.records {
		if r.Message != msg {
			continue
		}
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == key && a.Value.String() == value {
				n++
				return false
			}
			return true
		})
	}
	return n
}

// attrsOf returns the attributes of the first record with a message and
// an attribute.
func (h *recordHandler) attrsOf(msg, key, value string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.records {
		attrs := map[string]string{}
		r.Attrs(func(a slog.Attr) bool {
			attrs[a.Key] = a.Value.String()
			return true
		})
		if r.Message == msg && attrs[key] == value {
			return attrs
		}
	}
	return nil
}

// TestObserveRequestLog: every request writes one log line with its ID,
// user, tenant and node; its error lines and the log statements of its
// code carry the ID. It changes the default logger, so it does not run in
// parallel.
func TestObserveRequestLog(t *testing.T) {
	forEachDBInTurn(t, func(t *testing.T, k *kernel.Kernel) {
		c := httpKernel(t, k)
		if err := k.ActivateHTTPService(context.Background(), "/trhttp"); err != nil {
			t.Fatal(err)
		}
		h := &recordHandler{}
		old := slog.Default()
		slog.SetDefault(slog.New(h))
		defer slog.SetDefault(old)

		if a := c.do("GET", "/trhttp/echo?secret=s3cr3t", withRequestID("abc-1"), ""); a.status != 200 {
			t.Fatalf("echo: %d", a.status)
		}
		if n := h.count("http request", "request_id", "abc-1"); n != 1 {
			t.Fatalf("%d records of the request", n)
		}
		attrs := h.attrsOf("http request", "request_id", "abc-1")
		if attrs["user"] != "anna" || attrs["tenant"] != "ACME" || attrs["node"] != "/trhttp/echo" || attrs["path"] != "/trhttp/echo" ||
			attrs["status"] != "200" || attrs["method"] != "GET" || attrs["handler"] == "" {
			t.Errorf("record: %v", attrs)
		}

		if a := c.do("POST", "/trhttp/notes?text=c&fail=1", withRequestID("abc-2"), ""); a.status != 500 {
			t.Fatalf("failure: %d", a.status)
		}
		if attrs := h.attrsOf("a request failed", "request_id", "abc-2"); attrs == nil || attrs["user"] != "anna" || attrs["tenant"] != "ACME" {
			t.Errorf("error line: %v", attrs)
		}
		if attrs := h.attrsOf("http request", "request_id", "abc-2"); attrs["status"] != "500" {
			t.Errorf("record: %v", attrs)
		}

		if a := c.do("POST", "/trhttp/notes?text=d&log=1", withRequestID("abc-3"), ""); a.status != 201 {
			t.Fatalf("log: %d", a.status)
		}
		if attrs := h.attrsOf("note stored", "request_id", "abc-3"); attrs == nil || attrs["node"] != "/trhttp/notes" {
			t.Errorf("log statement: %v", attrs)
		}

		// Without user, no user is logged, not an empty one.
		c.do("GET", "/trhttp/echo", func(r *http.Request) { r.Header.Set(obs.HeaderRequestID, "abc-4") }, "")
		if attrs := h.attrsOf("http request", "request_id", "abc-4"); attrs == nil || attrs["status"] != "401" {
			t.Errorf("record: %v", attrs)
		} else if _, ok := attrs["user"]; ok {
			t.Errorf("user without user: %v", attrs)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, r := range h.records {
			r.Attrs(func(a slog.Attr) bool {
				if a.Value.String() == "s3cr3t" || a.Key == "path" && a.Value.String() != "/trhttp/echo" && a.Value.String() != "/trhttp/notes" {
					t.Errorf("logged %s=%s", a.Key, a.Value)
				}
				return true
			})
		}
	})
}
