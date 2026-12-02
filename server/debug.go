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

package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/http/pprof"
	"strings"
)

// DebugConfig configures the debug endpoints, which are off unless Pprof
// or Metrics is set. They are served on a listener of their own, never on
// the address of the http services:
//
//   - /debug/pprof/ the profiles of net/http/pprof, without cmdline,
//     which would show the command line with its credentials;
//   - /debug/vars the metrics in JSON.
//
// An address that is not a loopback address needs a token, which every
// request sends as "Authorization: Bearer <token>"; on a loopback address
// the token is optional. With TLS the debug listener uses the certificate
// of the server.
type DebugConfig struct {
	// Addr is the address of the debug listener, e.g. 127.0.0.1:6060.
	Addr string
	// Listener is used instead of Addr when set.
	Listener net.Listener
	// Pprof serves the profiles of net/http/pprof.
	Pprof bool
	// Metrics, when set, serves the metrics at /debug/vars.
	Metrics http.Handler
	// Token is the bearer token that requests need; "" for none.
	Token string
}

// MinDebugTokenLength is the length a token of the debug endpoints needs
// at least.
const MinDebugTokenLength = 16

// enabled reports whether a debug endpoint is configured.
func (d DebugConfig) enabled() bool { return d.Pprof || d.Metrics != nil }

// addr returns the address of the debug listener.
func (d DebugConfig) addr() string {
	if d.Listener != nil {
		return d.Listener.Addr().String()
	}
	return d.Addr
}

// validate returns the problems of the configuration, joined.
func (d DebugConfig) validate() error {
	var errs []error
	addr := d.addr()
	switch {
	case d.enabled() && addr == "":
		errs = append(errs, errors.New("server: the debug endpoints need a debug address"))
	case !d.enabled() && addr != "":
		errs = append(errs, errors.New("server: a debug address needs pprof or metrics"))
	}
	if d.Token != "" && len(d.Token) < MinDebugTokenLength {
		errs = append(errs, errors.New("server: the token of the debug endpoints needs at least 16 characters"))
	}
	if d.enabled() && addr != "" && d.Token == "" && !loopback(addr) {
		errs = append(errs, errors.New("server: the debug address "+addr+" is not a loopback address and needs a token"))
	}
	return errors.Join(errs...)
}

// loopback reports whether an address is a loopback address: a literal
// loopback IP or the host localhost. An empty host listens on all
// interfaces and is not.
func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// handler returns the handler of the debug endpoints. It never uses
// http.DefaultServeMux, on which net/http/pprof registers itself.
func (d DebugConfig) handler() http.Handler {
	mux := http.NewServeMux()
	if d.Pprof {
		// Index serves the named profiles below /debug/pprof/ too;
		// cmdline is not one of them.
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
		mux.Handle("/debug/pprof/cmdline", http.NotFoundHandler())
	}
	if d.Metrics != nil {
		mux.Handle("/debug/vars", d.Metrics)
	}
	if d.Token == "" {
		return mux
	}
	want := sha256.Sum256([]byte("Bearer " + d.Token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The hashes have the same length, so the comparison tells
		// nothing about the length of the token.
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
