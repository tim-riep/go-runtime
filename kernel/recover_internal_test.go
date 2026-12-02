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
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tim-riep/go-runtime/internal/httpsvc"
	"github.com/tim-riep/go-runtime/model"
)

// TestRecoverRequest wires recoverRequest as serveHTTP does and panics in
// the handler: before the response started, the answer is 500
// internal-error without the headers of the handler; after it started, the
// connection is aborted; http.ErrAbortHandler passes through. The server
// serves the next request in every case.
func TestRecoverRequest(t *testing.T) {
	t.Parallel()
	k := &Kernel{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		entry := &accessEntry{}
		tw := &trackingWriter{ResponseWriter: rw}
		w := http.ResponseWriter(tw)
		fail := func(status int, code string) {
			entry.status = status
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			body, _ := json.Marshal(map[string]string{"code": code, "message": httpText(code, model.DefaultLanguage)})
			entry.size, _ = w.Write(body)
		}
		defer k.recoverRequest(tw, r, entry, fail)
		switch r.URL.Path {
		case "/before":
			w.Header().Set("Content-Length", "1000")
			w.Header().Set("X-Handler", "yes")
			panic("defect before the response")
		case "/after":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("partial"))
			panic("defect after the response")
		case "/abort":
			panic(http.ErrAbortHandler)
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	get := func(path string) (*http.Response, string, error) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return resp, string(b), err
	}
	ok := func() {
		t.Helper()
		if resp, body, err := get("/ok"); err != nil || resp.StatusCode != 200 || body != "ok" {
			t.Fatalf("the next request: %v %q", err, body)
		}
	}

	resp, body, err := get("/before")
	if err != nil {
		t.Fatal(err)
	}
	var e struct{ Code string }
	if resp.StatusCode != 500 || json.Unmarshal([]byte(body), &e) != nil || e.Code != httpsvc.CodeInternal || resp.Header.Get("X-Handler") != "" {
		t.Errorf("before: %d %v %s", resp.StatusCode, resp.Header, body)
	}
	ok()

	if _, _, err := get("/after"); !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("after: %v; want an incomplete response", err)
	}
	ok()

	if _, _, err := get("/abort"); err == nil {
		t.Errorf("abort: no error")
	}
	ok()
}
