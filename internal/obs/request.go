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

// Package obs observes the runtime: the request ID and the log line of
// every HTTP request, and counters of requests, database transactions and
// executions of code.
package obs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/tim-riep/go-runtime/model"
)

// HeaderRequestID is the header that carries the ID of a request, in the
// request and in the response.
const HeaderRequestID = "X-Request-ID"

// maxIDLength is the longest request ID taken from a request.
const maxIDLength = 128

// Request is what the log line of a request tells beyond the request
// itself. The handler fills in what it learns while it serves the request.
type Request struct {
	ID      string
	User    model.Optional[string]
	Tenant  model.Optional[string]
	Node    model.Optional[string]
	Handler model.Optional[string]
}

type requestKey struct{}

// WithRequest returns a context that carries a request.
func WithRequest(ctx context.Context, r *Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// FromContext returns the request of a context, or nil when there is none.
func FromContext(ctx context.Context) *Request {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(requestKey{}).(*Request)
	return r
}

// RequestID returns the ID of the request of a context, absent when the
// context carries no request.
func RequestID(ctx context.Context) model.Optional[string] {
	if r := FromContext(ctx); r != nil {
		return model.Some(r.ID)
	}
	return model.None[string]()
}

// validID reports whether the values of the request ID header of a
// request are exactly one ID of 1 to 128 letters, digits, '.', '_', ':'
// or '-'.
func validID(values []string) bool {
	if len(values) != 1 {
		return false
	}
	v := values[0]
	if len(v) == 0 || len(v) > maxIDLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}

// newID returns a new request ID: 16 random bytes in hex.
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // never fails
	return hex.EncodeToString(b[:])
}

// Middleware gives every request an ID, returns it in the response header
// X-Request-ID, puts it into the context of the request and writes one
// log line per request. A well-formed ID of the request is kept. The query
// string is never logged, because it may carry secrets.
type Middleware struct {
	Next http.Handler
	// Metrics counts the requests; nil counts nothing.
	Metrics *Metrics
	// Logger receives the log lines; nil writes them to slog.Default().
	Logger *slog.Logger
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	id := newID()
	if values := r.Header.Values(HeaderRequestID); validID(values) {
		id = values[0]
	}
	req := &Request{ID: id}
	rec := &recorder{rw: w, id: id}
	defer func() {
		p := recover()
		status := rec.finalStatus()
		if p != nil {
			// The handler panicked: net/http aborts the response.
			status = http.StatusInternalServerError
		} else {
			// A handler that wrote nothing gets 200 with the header.
			rec.setHeader()
		}
		d := time.Since(start)
		m.Metrics.ObserveHTTP(status, d)
		attrs := []slog.Attr{slog.String("method", r.Method), slog.String("path", r.URL.Path)}
		attrs = appendOptional(attrs, "user", req.User)
		attrs = appendOptional(attrs, "tenant", req.Tenant)
		attrs = appendOptional(attrs, "node", req.Node)
		attrs = appendOptional(attrs, "handler", req.Handler)
		attrs = append(attrs, slog.Int("status", status), slog.Duration("duration", d), slog.Int64("bytes", rec.bytes),
			slog.String("request_id", id))
		if p != nil {
			attrs = append(attrs, slog.Bool("aborted", true))
		}
		logger := m.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.LogAttrs(r.Context(), slog.LevelInfo, "http request", attrs...)
		if p != nil {
			panic(p)
		}
	}()
	m.Next.ServeHTTP(rec, r.WithContext(WithRequest(r.Context(), req)))
}

// appendOptional appends an attribute only when its value is present.
func appendOptional(attrs []slog.Attr, key string, v model.Optional[string]) []slog.Attr {
	if s, ok := v.Get(); ok {
		attrs = append(attrs, slog.String(key, s))
	}
	return attrs
}

// recorder records the status and size of a response and sets the
// request ID header just before the response starts, so that handlers
// that change their headers cannot lose it.
type recorder struct {
	rw http.ResponseWriter
	id string
	// started is set when the final header was sent; status is its
	// status. informational is the last 1xx status sent before.
	started       bool
	status        int
	informational int
	bytes         int64
}

func (rc *recorder) Header() http.Header { return rc.rw.Header() }

// setHeader sets the request ID header unless the final header was sent.
func (rc *recorder) setHeader() {
	if !rc.started {
		rc.rw.Header().Set(HeaderRequestID, rc.id)
	}
}

// begin marks the start of the response with status 200 when the handler
// writes without a status.
func (rc *recorder) begin() {
	if !rc.started {
		rc.setHeader()
		rc.started, rc.status = true, http.StatusOK
	}
}

func (rc *recorder) WriteHeader(status int) {
	if rc.started {
		rc.rw.WriteHeader(status) // net/http reports the superfluous call
		return
	}
	rc.setHeader()
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		rc.informational = status
	} else {
		rc.started, rc.status = true, status
	}
	rc.rw.WriteHeader(status)
}

func (rc *recorder) Write(b []byte) (int, error) {
	rc.begin()
	n, err := rc.rw.Write(b)
	rc.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the fast path of io.Copy into the underlying writer.
func (rc *recorder) ReadFrom(src io.Reader) (int64, error) {
	rc.begin()
	var n int64
	var err error
	if rf, ok := rc.rw.(io.ReaderFrom); ok {
		n, err = rf.ReadFrom(src)
	} else {
		n, err = io.Copy(writerOnly{rc.rw}, src)
	}
	rc.bytes += n
	return n, err
}

// Flush starts the response, with status 200 when none was set, and
// flushes the underlying writer when it can.
func (rc *recorder) Flush() {
	rc.begin()
	_ = http.NewResponseController(rc.rw).Flush()
}

// Unwrap returns the underlying writer, for http.ResponseController.
func (rc *recorder) Unwrap() http.ResponseWriter { return rc.rw }

// finalStatus returns the status of the response: the final status, else
// the last informational one, else 200, which net/http sends for a
// handler that writes nothing.
func (rc *recorder) finalStatus() int {
	switch {
	case rc.started:
		return rc.status
	case rc.informational != 0:
		return rc.informational
	}
	return http.StatusOK
}

// writerOnly hides other methods of a writer, so that io.Copy does not
// call ReadFrom again.
type writerOnly struct{ io.Writer }
