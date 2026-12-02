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
	"database/sql"
	"net/http"
	"time"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/internal/obs"
	"github.com/tim-riep/go-runtime/model"
)

// MetricsHandler returns the handler that answers with the metrics of the
// kernel in JSON: HTTP requests by status class, database transactions
// and executions of code, with their durations in seconds. The kernel
// does not serve it; the server offers it on a separate listener only when
// configured.
func (k *Kernel) MetricsHandler() http.Handler {
	if k.metrics == nil {
		return http.NotFoundHandler()
	}
	return k.metrics
}

// RequestID returns the ID of the HTTP request a context belongs to, as
// the handler of the kernel returns it in the header X-Request-ID. It is
// absent when the context belongs to no request.
func RequestID(ctx context.Context) model.Optional[string] { return obs.RequestID(ctx) }

// meteredDialect counts the transactions of the kernel.
type meteredDialect struct {
	dialect.Dialect
	metrics *obs.Metrics
}

var _ dialect.Dialect = meteredDialect{}

func (d meteredDialect) Transact(ctx context.Context, db *sql.DB, opts dialect.TxOptions, fn func(tx *sql.Tx) error) error {
	start := time.Now()
	err := d.Dialect.Transact(ctx, db, opts, fn)
	d.metrics.ObserveTx(err == nil, time.Since(start))
	return err
}

// logArgs returns the attributes of a log line of a request: the request
// ID when the context belongs to a request, then args.
func logArgs(ctx context.Context, args ...any) []any {
	return withRequestID(obs.RequestID(ctx), args...)
}

// withRequestID returns the attributes of a log line with the request ID
// first when it is present.
func withRequestID(id model.Optional[string], args ...any) []any {
	if s, ok := id.Get(); ok {
		return append([]any{"request_id", s}, args...)
	}
	return args
}

// withOptional appends an attribute to the attributes of a log line only
// when its value is present.
func withOptional(args []any, key string, v model.Optional[string]) []any {
	if s, ok := v.Get(); ok {
		return append(args, key, s)
	}
	return args
}

// userArgs returns the attributes user and tenant of the access entry of
// a request, each only when present.
func (e *accessEntry) userArgs() []any {
	return withOptional(withOptional(nil, "user", e.user), "tenant", e.tenant)
}

// publish copies what the access entry learned into the request of the
// context, which the middleware logs. Without middleware, as for OData
// calls from code, there is no request.
func (e *accessEntry) publish(ctx context.Context) {
	if r := obs.FromContext(ctx); r != nil {
		r.User, r.Tenant, r.Node, r.Handler = e.user, e.tenant, e.node, e.handler
	}
}
