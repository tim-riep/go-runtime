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

package kernel

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/tim-riep/go-runtime/authorization"
	"github.com/tim-riep/go-runtime/internal/auth"
	"github.com/tim-riep/go-runtime/internal/httpsvc"
	"github.com/tim-riep/go-runtime/internal/obs"
	"github.com/tim-riep/go-runtime/internal/repo"
	"github.com/tim-riep/go-runtime/kernelpkg/natives"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/native"
	"github.com/tim-riep/go-runtime/vm"
)

// httpState is the activation of the service nodes at one generation of
// the activation.
type httpState struct {
	n      int64
	states map[string]httpsvc.State
	// services are the active services; kernel the settings operators
	// gave the service nodes of the kernel.
	services map[string]bool
	kernel   map[string]repo.KernelNodeSettings
}

// HTTPHandler returns the http.Handler of the http services of the kernel.
// Every request reads the generations of code and activation, so
// installations, upgrades and activations take effect without restart; a
// request keeps the generation it started with.
//
// Every request gets an ID, which the response returns in the header
// X-Request-ID and RequestID reads from the context; a well-formed ID of
// the request is kept. Every request writes one log line "http request"
// to slog, and the error lines of a request carry its ID as request_id.
func (k *Kernel) HTTPHandler() http.Handler {
	return &obs.Middleware{Next: http.HandlerFunc(k.serveHTTP), Metrics: k.metrics}
}

// treeOf returns the tree of service nodes of a generation.
func (g *generation) treeOf() *httpsvc.Tree {
	g.treeOnce.Do(func() { g.tree = httpsvc.Build(g.schema) })
	return g.tree
}

// activation returns the activation of service nodes and services and the
// settings of the nodes of the kernel, cached until the next change.
func (k *Kernel) activation(ctx context.Context) (*httpState, error) {
	n, err := k.repo.HTTPGeneration(ctx, k.db)
	if err != nil {
		return nil, err
	}
	if s := k.httpStates.Load(); s != nil && s.n == n {
		return s, nil
	}
	stored, err := k.repo.HTTPStates(ctx, k.db)
	if err != nil {
		return nil, err
	}
	svcs, err := k.repo.ServiceStates(ctx, k.db)
	if err != nil {
		return nil, err
	}
	kernel, err := k.repo.KernelNodeSettings(ctx, k.db)
	if err != nil {
		return nil, err
	}
	s := &httpState{n: n, states: states(stored), services: map[string]bool{}, kernel: kernel}
	for name, st := range svcs {
		s.services[name] = st.Active
	}
	k.httpStates.Store(s)
	return s, nil
}

// settingsOf returns the settings of a node: for nodes of the kernel with
// the changes of operators, never anonymous.
func (s *httpState) settingsOf(n *httpsvc.Node) httpsvc.Settings {
	set := n.Settings
	if n.Package == model.Kernel {
		if ks, ok := s.kernel[n.Path]; ok {
			set = httpsvc.Override(set, ks.Settings)
		}
		set.Anonymous, set.AnonymousTenant = false, model.None[string]()
	}
	return set
}

// accessEntry is what the access log of a request tells about the user,
// the tenant, the service node and the handler, each once known.
type accessEntry struct {
	user, tenant, node, handler model.Optional[string]
}

func (k *Kernel) serveHTTP(rw http.ResponseWriter, r *http.Request) {
	entry := &accessEntry{}
	ctx := r.Context()
	// Registered before recoverRequest, so the access log learns what
	// the request learned even when it panics.
	defer entry.publish(ctx)
	tw := &trackingWriter{ResponseWriter: rw}
	w := http.ResponseWriter(tw)
	lang := model.DefaultLanguage
	fail := func(status int, code string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if status == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "1")
		}
		w.WriteHeader(status)
		body, _ := json.Marshal(map[string]string{"code": code, "message": httpText(code, lang)})
		_, _ = w.Write(body)
	}
	defer k.recoverRequest(tw, r, entry, fail)
	if err := k.requireInit(ctx, k.db); err != nil {
		slog.Error("http services are not available", logArgs(ctx, "error", err)...)
		fail(http.StatusServiceUnavailable, httpsvc.CodeUnavailable)
		return
	}
	g, err := k.generation(ctx)
	if err != nil {
		slog.Error("loading the code", logArgs(ctx, "error", err)...)
		fail(http.StatusInternalServerError, httpsvc.CodeInternal)
		return
	}
	st, err := k.activation(ctx)
	if err != nil {
		slog.Error("loading the activation of service nodes", logArgs(ctx, "error", err)...)
		fail(http.StatusInternalServerError, httpsvc.CodeInternal)
		return
	}
	langs, err := k.repo.LanguageCodes(ctx, k.db)
	if err != nil {
		slog.Error("loading the languages", logArgs(ctx, "error", err)...)
		fail(http.StatusInternalServerError, httpsvc.CodeInternal)
		return
	}
	node, rest := g.treeOf().Match(r.URL.Path)
	if node != nil {
		lang = httpsvc.Language(r, node.Settings, nil, langs)
	}
	if node == nil || !httpsvc.Reachable(node, st.states) || len(node.Handlers()) == 0 {
		fail(http.StatusNotFound, httpsvc.CodeNotFound)
		return
	}
	entry.node = model.Some(node.Path)
	if node.Package == model.Kernel && node.Handlers()[0].Class == httpsvc.SessionHandler {
		entry.handler = model.Some(httpsvc.SessionHandler)
		k.serveSession(w, r, langs, entry)
		return
	}
	set := st.settingsOf(node)

	user, err := k.Authenticate(ctx, r, set.Authentication)
	if err != nil && !errors.Is(err, auth.ErrInvalid) {
		slog.Error("authentication", logArgs(ctx, "error", err)...)
		fail(http.StatusInternalServerError, httpsvc.CodeInternal)
		return
	}
	if errors.Is(err, auth.ErrSessionExpired) {
		if !set.Anonymous {
			fail(http.StatusUnauthorized, httpsvc.CodeSessionExpired)
			return
		}
		// Nodes open to everyone, such as the page to sign in, serve the
		// request without a user and drop the cookie; otherwise a browser
		// with an expired cookie could not reach the page to sign in again.
		c := k.sessionCookie("", time.Unix(0, 0))
		c.MaxAge = -1
		http.SetCookie(w, c)
		user, err = nil, nil
	}
	// Requests of a browser session that change something carry the token
	// of the session, which other sites cannot know.
	if user != nil && user.Session != nil && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions &&
		subtle.ConstantTimeCompare([]byte(r.Header.Get(auth.CSRFHeader)), []byte(user.Session.CSRFToken)) != 1 {
		fail(http.StatusForbidden, httpsvc.CodeCSRF)
		return
	}
	if err != nil || user == nil && !set.Anonymous {
		for _, c := range auth.Challenges(set.Authentication) {
			w.Header().Add("WWW-Authenticate", c)
		}
		fail(http.StatusUnauthorized, httpsvc.CodeUnauthorized)
		return
	}
	userName := model.None[string]()
	if user != nil {
		userName = model.Some(user.Name)
	}
	entry.user = userName
	lang = httpsvc.Language(r, set, user, langs)
	tenant, err := httpsvc.Tenant(r, set, user)
	var he *httpsvc.Error
	if errors.As(err, &he) {
		fail(he.Status, he.Code)
		return
	}
	entry.tenant = tenant
	if u, ok := userName.Get(); ok && tenant.Valid() {
		k.noteAllAuthorizations(ctx, u, tenant.Or(""))
	}
	// Nodes with sign-in check the node and their additional check before
	// the first handler.
	if user != nil && !set.Anonymous {
		allowed, err := k.checkNode(ctx, node, user.Name, tenant.Or(""))
		if err != nil {
			slog.Error("checking the authorization of a request", logArgs(ctx, "node", node.Path, "error", err)...)
			fail(http.StatusInternalServerError, httpsvc.CodeInternal)
			return
		}
		if !allowed {
			fail(http.StatusForbidden, httpsvc.CodeForbidden)
			return
		}
	}

	if node.Package == model.Kernel {
		entry.handler = model.Some(node.Handlers()[0].Class)
		k.serveKernelNode(w, r, &kernelRequest{g: g, st: st, node: node, rest: rest, set: set, user: user, tenant: tenant, lang: lang, entry: entry,
			requestID: obs.RequestID(ctx)})
		return
	}
	req := &natives.HTTPRequest{R: r, Path: node.Path, Rest: rest, Package: node.Package, MaxBody: set.MaxBodySize}
	resp := natives.NewHTTPResponse(set.MaxResponseSize)
	handled := false
	opts := ExecOptions{Tenant: tenant.Or(""), Language: lang, User: userName, Timeout: set.Timeout, VM: vm.Options{Budget: set.Budget, Log: k.requestLog(ctx, node.Path)},
		Rollback: func() bool { return !handled || resp.Status >= 400 }}
	err = k.executeWith(ctx, g, opts, func(ctx context.Context, m *vm.Machine) error {
		reqV, err := m.NewNative("/TRBASE/HTTP_REQUEST", req)
		if err != nil {
			return err
		}
		respV, err := m.NewNative("/TRBASE/HTTP_RESPONSE", resp)
		if err != nil {
			return err
		}
		for _, h := range node.Handlers() {
			entry.handler = model.Some(h.Class)
			req.Params = h.Parameters
			obj, err := m.NewObject(ctx, h.Class)
			if err != nil {
				return err
			}
			v, err := m.Invoke(ctx, obj, "HANDLE", reqV, respV)
			if err != nil {
				return err
			}
			if v.AsBool() {
				handled = true
				return nil
			}
		}
		return nil
	})
	var ex *vm.Exception
	var le *vm.LimitError
	switch {
	case errors.As(err, &ex) && ex.Class == model.NotAuthorizedClass:
		fail(http.StatusForbidden, httpsvc.CodeForbidden)
		return
	case errors.As(err, &ex) && ex.Class == "/RT/INPUT_TOO_LARGE" && req.TooLarge:
		fail(http.StatusRequestEntityTooLarge, httpsvc.CodeTooLarge)
		return
	case errors.As(err, &le) && (le.Limit == "time limit" || le.Limit == "canceled"):
		slog.Warn("a request exceeded its time limit", logArgs(ctx, withOptional([]any{"node", node.Path}, "handler", entry.handler), "error", err)...)
		fail(http.StatusServiceUnavailable, httpsvc.CodeUnavailable)
		return
	case err != nil:
		args := append(withOptional([]any{"node", node.Path}, "handler", entry.handler), entry.userArgs()...)
		slog.Error("a request failed", logArgs(ctx, append(args, "error", err)...)...)
		fail(http.StatusInternalServerError, httpsvc.CodeInternal)
		return
	case !handled:
		fail(http.StatusNotFound, httpsvc.CodeNotHandled)
		return
	}
	for name, vals := range resp.Header {
		w.Header()[name] = vals
	}
	if resp.Serve != nil {
		resp.Serve(ctx, w)
		return
	}
	if w.Header().Get("Content-Length") == "" {
		w.Header().Set("Content-Length", strconv.Itoa(resp.Body.Len()))
	}
	w.WriteHeader(resp.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(resp.Body.Bytes())
	}
}

// recoverRequest is the boundary of an HTTP request: a panic while serving
// it is logged with its stack and answered with 500 internal-error, so
// that the process keeps running. Executions roll back on their own
// boundary before the panic gets here. When the response has started, the
// status cannot change any more: the connection is aborted instead, so
// that the HTTP connection sees an incomplete response rather than a
// truncated one that looks complete. http.ErrAbortHandler passes through.
// It must be deferred directly.
func (k *Kernel) recoverRequest(tw *trackingWriter, r *http.Request, entry *accessEntry, fail func(status int, code string)) {
	p := recover()
	if p == nil {
		return
	}
	if p == http.ErrAbortHandler {
		panic(p)
	}
	args := []any{"method", r.Method, "path", r.URL.Path}
	args = withOptional(withOptional(args, "node", entry.node), "handler", entry.handler)
	args = append(append(args, entry.userArgs()...), "panic", p, "stack", string(debug.Stack()))
	slog.Error("panic while serving an http request", logArgs(r.Context(), args...)...)
	if tw.started {
		panic(http.ErrAbortHandler)
	}
	// Headers a handler set, such as Content-Length or cookies, do not
	// belong to the error.
	h := tw.Header()
	for name := range h {
		delete(h, name)
	}
	fail(http.StatusInternalServerError, httpsvc.CodeInternal)
}

// trackingWriter records whether a response has started.
type trackingWriter struct {
	http.ResponseWriter
	started bool
}

func (t *trackingWriter) WriteHeader(status int) {
	t.started = true
	t.ResponseWriter.WriteHeader(status)
}

func (t *trackingWriter) Write(b []byte) (int, error) {
	t.started = true
	return t.ResponseWriter.Write(b)
}

// ReadFrom keeps the fast path of io.Copy into the underlying writer.
func (t *trackingWriter) ReadFrom(src io.Reader) (int64, error) {
	t.started = true
	return io.Copy(t.ResponseWriter, src)
}

// Flush flushes the underlying writer when it can.
func (t *trackingWriter) Flush() {
	t.started = true
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the underlying writer, for http.ResponseController.
func (t *trackingWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// requestLog returns the sink for the log statements of a request.
func (k *Kernel) requestLog(ctx context.Context, node string) vm.LogSink {
	if k.httpLog != nil {
		return k.httpLog
	}
	return slogSink{node: node, requestID: obs.RequestID(ctx)}
}

// slogSink writes log statements to slog with the service node and the
// ID of the request.
type slogSink struct{ node, requestID string }

func (s slogSink) Log(level, text string) {
	l := slog.LevelInfo
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warning":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	}
	if s.requestID == "" {
		slog.Log(context.Background(), l, text, "node", s.node)
		return
	}
	slog.Log(context.Background(), l, text, "request_id", s.requestID, "node", s.node)
}

// HTTPServiceObject is the authorization object of the kernel package
// TRBASE that requests with sign-in need for a service node.
const HTTPServiceObject = "/TRBASE/HTTP_SERVICE"

// nodeChecks returns the checks of a request to a node: EXECUTE on the
// node, then its additional check.
func nodeChecks(node *httpsvc.Node) []authorization.Check {
	out := []authorization.Check{{Object: HTTPServiceObject,
		Values: map[string]string{"PACKAGE_ID": string(node.Package), "SERVICE_PATH": node.Path, model.ActivityField: "EXECUTE"}}}
	if a := node.Settings.Authorization; a != nil {
		c := authorization.Check{Object: a.Object, Values: map[string]string{}}
		for name, v := range a.Fields {
			if v.Any {
				if c.Any == nil {
					c.Any = map[string]bool{}
				}
				c.Any[name] = true
			} else {
				c.Values[name] = v.Value
			}
		}
		out = append(out, c)
	}
	return out
}

// checkNode reports whether a user may call a node in a tenant.
func (k *Kernel) checkNode(ctx context.Context, node *httpsvc.Node, user, tenant string) (bool, error) {
	e, err := k.EffectiveAuthorizations(ctx, user, tenant, k.now())
	if err != nil {
		return false, err
	}
	for _, c := range nodeChecks(node) {
		ok := e.Check(c)
		if !ok || e.Tracing(k.now()) {
			k.recordKernelCheck(ctx, e, checkRecord{user: user, tenant: tenant, at: k.timestamp(), mode: native.CheckStatement, check: c, allowed: ok,
				site: native.CheckLocation{Kernel: "http " + node.Path}})
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}
