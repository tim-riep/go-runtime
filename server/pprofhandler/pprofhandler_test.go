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

package pprofhandler_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/server/pprofhandler"
)

func TestHandler(t *testing.T) {
	t.Parallel()
	h := pprofhandler.Handler()
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		b, _ := io.ReadAll(w.Result().Body)
		return w.Code, string(b)
	}
	if status, body := get("/debug/pprof/"); status != 200 || !strings.Contains(body, "goroutine") {
		t.Errorf("index: %d %s", status, body)
	}
	if status, _ := get("/debug/pprof/goroutine?debug=1"); status != 200 {
		t.Errorf("goroutine: %d", status)
	}
	if status, body := get("/debug/pprof/cmdline"); status != http.StatusNotFound {
		t.Errorf("cmdline: %d %s", status, body)
	}
}
