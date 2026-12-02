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
	"strings"
	"sync"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/rterr"
	"github.com/tim-riep/go-runtime/vm"
)

// panicSink is a log sink with a defect.
type panicSink struct{}

func (panicSink) Log(level, text string) { panic("the log sink broke") }

// TestPanicInExecutionRollsBack: a panic in the Go code of an execution
// ends it with *rterr.Internal and rolls back what it wrote; the next
// execution commits as usual.
func TestPanicInExecutionRollsBack(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		dbKernel(t, k)
		const S = "/TRDB/STORE"
		err := k.Execute(context.Background(), kernel.ExecOptions{Tenant: "ACME"}, func(ctx context.Context, m *vm.Machine) error {
			if _, err := m.CallJSON(ctx, S, "ADD", []json.RawMessage{json.RawMessage(`"P"`), json.RawMessage(`"Pea"`), json.RawMessage(`"1.00"`)}); err != nil {
				t.Errorf("ADD: %v", err)
			}
			panic("defect")
		})
		var ie *rterr.Internal
		if !errors.As(err, &ie) || ie.Op != "execution" || ie.Value != "defect" || !strings.Contains(ie.Stack, "goroutine") {
			t.Fatalf("Execute = %v; want *rterr.Internal", err)
		}
		expectCall(t, k, "ACME", S, "GET", "null", `"P"`)
		mustCall(t, k, "ACME", S, "ADD", `"P"`, `"Pea"`, `"1.00"`)
		if got := mustCall(t, k, "ACME", S, "GET", `"P"`); !strings.Contains(got, `"ITEM_ID":"P"`) {
			t.Errorf("GET after the commit = %s", got)
		}
	})
}

// TestHTTPPanicAnswers500: a request whose execution panics is answered
// with 500 internal-error and rolled back, and the server serves the next
// request. The panic happens in the log statement, inside the VM, so this
// covers the recovery of the VM and the rollback of the execution; the
// recovery of the request itself is tested in recover_internal_test.go.
func TestHTTPPanicAnswers500(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		c := httpKernel(t, k)
		anna := basicAuth("anna", "secret")
		if err := k.ActivateHTTPService(ctx, "/trhttp"); err != nil {
			t.Fatal(err)
		}
		k.SetHTTPLog(panicSink{})
		a := c.do("POST", "/trhttp/notes?text=p&log=1", anna, "")
		if code, _ := errorCode(t, a); a.status != 500 || code != "internal-error" || strings.Contains(a.body, "log sink") {
			t.Errorf("panic: %d %s", a.status, a.body)
		}
		if a := c.do("GET", "/trhttp/notes", anna, ""); a.status != 200 || a.body != "0" {
			t.Errorf("notes after the panic: %d %s", a.status, a.body)
		}
		if a := c.do("POST", "/trhttp/notes?text=q", anna, ""); a.status != 201 {
			t.Errorf("the request after the panic: %d %s", a.status, a.body)
		}
		if a := c.do("GET", "/trhttp/notes", anna, ""); a.body != "1" {
			t.Errorf("notes stored: %s", a.body)
		}
	})
}

// recordHandler keeps the records of slog.
type recordHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *recordHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *recordHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}
func (h *recordHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordHandler) WithGroup(string) slog.Handler      { return h }

// find returns the attributes of the first record with the message.
func (h *recordHandler) find(msg string) map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.records {
		if r.Message == msg {
			attrs := map[string]string{}
			r.Attrs(func(a slog.Attr) bool {
				attrs[a.Key] = a.Value.String()
				return true
			})
			return attrs
		}
	}
	return nil
}

// TestPanicIsLoggedWithStack: a recovered panic is logged with slog, with
// the panic value and the stack. It changes the default logger, so it
// does not run in parallel.
func TestPanicIsLoggedWithStack(t *testing.T) {
	forEachDBInTurn(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		c := httpKernel(t, k)
		if err := k.ActivateHTTPService(ctx, "/trhttp"); err != nil {
			t.Fatal(err)
		}
		k.SetHTTPLog(panicSink{})
		h := &recordHandler{}
		old := slog.Default()
		slog.SetDefault(slog.New(h))
		defer slog.SetDefault(old)
		_ = k.Execute(ctx, kernel.ExecOptions{Tenant: "ACME"}, func(ctx context.Context, m *vm.Machine) error {
			panic("defect")
		})
		if a := c.do("POST", "/trhttp/notes?text=p&log=1", basicAuth("anna", "secret"), ""); a.status != 500 {
			t.Errorf("panic: %d %s", a.status, a.body)
		}
		for _, msg := range []string{"panic in an execution", "panic in the vm"} {
			attrs := h.find(msg)
			if attrs == nil {
				t.Errorf("no record %q", msg)
				continue
			}
			if attrs["panic"] == "" || !strings.Contains(attrs["stack"], "goroutine") {
				t.Errorf("record %q: %v", msg, attrs)
			}
		}
	})
}
