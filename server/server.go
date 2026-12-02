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

// Package server runs the http services of a kernel with net/http: TLS,
// timeouts and a graceful shutdown that lets running requests end with
// the generation they started with. On request it also serves debug
// endpoints, profiles and metrics, on a listener of their own; see
// DebugConfig.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Config configures a server. Zero durations take the defaults.
type Config struct {
	Addr            string // e.g. :8080
	TLSCert, TLSKey string // both or neither
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	ShutdownTimeout time.Duration
	// Debug configures the debug endpoints; the zero value serves none.
	Debug DebugConfig
}

// Defaults of Config.
const (
	DefaultAddr            = ":8080"
	DefaultReadTimeout     = 30 * time.Second
	DefaultWriteTimeout    = 60 * time.Second
	DefaultShutdownTimeout = 30 * time.Second
	readHeaderTimeout      = 10 * time.Second
)

func (c Config) withDefaults() Config {
	if c.Addr == "" {
		c.Addr = DefaultAddr
	}
	if c.ReadTimeout == 0 {
		c.ReadTimeout = DefaultReadTimeout
	}
	if c.WriteTimeout == 0 {
		c.WriteTimeout = DefaultWriteTimeout
	}
	if c.ShutdownTimeout == 0 {
		c.ShutdownTimeout = DefaultShutdownTimeout
	}
	return c
}

// Validate returns all problems of a configuration, joined, without
// listening on anything.
func (c Config) Validate() error {
	var errs []error
	if (c.TLSCert == "") != (c.TLSKey == "") {
		errs = append(errs, errors.New("server: a TLS certificate needs a key and a key a certificate"))
	}
	if err := c.Debug.validate(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Run listens on the address of the configuration and serves until the
// context ends; see Serve.
func Run(ctx context.Context, cfg Config, h http.Handler) error {
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("server: %w", err)
	}
	return Serve(ctx, ln, cfg, h)
}

// running is a server that serves in a goroutine of its own.
type running struct {
	name  string
	srv   *http.Server
	done  chan error
	ended bool // done was received
}

func start(name string, srv *http.Server, ln net.Listener) *running {
	r := &running{name: name, srv: srv, done: make(chan error, 1)}
	go func() { r.done <- srv.Serve(ln) }()
	return r
}

// Serve serves on a listener until the context ends, then shuts down: it
// stops accepting connections and waits for running requests at most the
// shutdown timeout before it closes the remaining connections. With debug
// endpoints it serves them on their listener as well; when one of the two
// servers fails, both stop and the error is returned.
func Serve(ctx context.Context, ln net.Listener, cfg Config, h http.Handler) error {
	cfg = cfg.withDefaults()
	// Serve owns the listeners and closes them when it cannot start.
	closeAll := func() {
		ln.Close()
		if cfg.Debug.Listener != nil {
			cfg.Debug.Listener.Close()
		}
	}
	if err := cfg.Validate(); err != nil {
		closeAll()
		return err
	}
	srv := &http.Server{
		Handler:           h,
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: min(readHeaderTimeout, cfg.ReadTimeout),
		WriteTimeout:      cfg.WriteTimeout,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	secure := cfg.TLSCert != ""
	if secure {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			closeAll()
			return fmt.Errorf("server: %w", err)
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		ln = tls.NewListener(ln, srv.TLSConfig)
	}
	var dsrv *http.Server
	var dln net.Listener
	if cfg.Debug.enabled() {
		dln = cfg.Debug.Listener
		if dln == nil {
			var err error
			if dln, err = net.Listen("tcp", cfg.Debug.Addr); err != nil {
				ln.Close()
				return fmt.Errorf("server: debug endpoints: %w", err)
			}
		}
		dsrv = &http.Server{
			Handler:           cfg.Debug.handler(),
			ReadHeaderTimeout: readHeaderTimeout,
			ErrorLog:          srv.ErrorLog,
		}
		if secure {
			dsrv.TLSConfig = srv.TLSConfig
			dln = tls.NewListener(dln, dsrv.TLSConfig)
		}
	}
	slog.Info("serving http services", "addr", ln.Addr().String(), "tls", secure)
	servers := []*running{start("http services", srv, ln)}
	if dsrv != nil {
		slog.Info("serving debug endpoints", "addr", dln.Addr().String(), "tls", secure, "pprof", cfg.Debug.Pprof != nil,
			"metrics", cfg.Debug.Metrics != nil, "token", cfg.Debug.Token != "")
		servers = append(servers, start("debug endpoints", dsrv, dln))
	}
	var failed error
	select {
	case err := <-servers[0].done:
		servers[0].ended, failed = true, fmt.Errorf("server: %w", err)
	case err := <-debugDone(servers):
		servers[1].ended, failed = true, fmt.Errorf("server: debug endpoints: %w", err)
	case <-ctx.Done():
	}
	slog.Info("shutting down", "timeout", cfg.ShutdownTimeout)
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	errs := []error{failed}
	for _, r := range servers {
		if r.ended {
			continue
		}
		err := r.srv.Shutdown(sctx)
		if errors.Is(err, context.DeadlineExceeded) {
			slog.Warn("requests still ran at the end of the shutdown timeout; closing their connections", "server", r.name)
			err = r.srv.Close()
		}
		if serr := <-r.done; !errors.Is(serr, http.ErrServerClosed) && err == nil {
			err = serr
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("server: %w", err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	slog.Info("server stopped")
	return nil
}

// debugDone returns the channel of the debug server, or nil, which never
// receives, without one.
func debugDone(servers []*running) chan error {
	if len(servers) > 1 {
		return servers[1].done
	}
	return nil
}
