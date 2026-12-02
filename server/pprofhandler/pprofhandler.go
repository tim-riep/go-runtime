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

// Package pprofhandler offers the profiles of net/http/pprof for the debug
// listener of the server (server.DebugConfig.Pprof).
//
// It is a package of its own because importing net/http/pprof registers
// its handlers, cmdline included, on http.DefaultServeMux. Only programs
// that import this package get that side effect; the package server does
// not import it. Such programs must not serve http.DefaultServeMux.
package pprofhandler

import (
	"net/http"
	"net/http/pprof"
)

// Handler returns the handler of the profiles below /debug/pprof/: the
// index, profile, symbol, trace and the named profiles such as heap and
// goroutine. cmdline, which would show the command line with its
// credentials, answers 404. It never uses http.DefaultServeMux.
func Handler() http.Handler {
	mux := http.NewServeMux()
	// Index serves the named profiles below /debug/pprof/ too; cmdline is
	// not one of them.
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	mux.Handle("/debug/pprof/cmdline", http.NotFoundHandler())
	return mux
}
