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

package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// pgx prepares statements and caches them by their text on each
// connection. A cached statement keeps the parameter and result types of the
// tables at the time it was prepared, so after a schema change the same
// text fails: arguments are encoded for the old type ("cannot encode ...
// into int4") or PostgreSQL rejects the plan (SQLSTATE 0A000, cached plan
// must not change result type). This concerns every statement that pgx
// prepares, also queries without arguments.
//
// Each pool opened by Open counts its schema transactions in an epoch. A
// connection records the epoch it is current with, and when database/sql
// hands out a connection whose epoch is older, it first drops all its
// cached statements (DEALLOCATE ALL). The connection of a schema
// transaction drops them before the transaction starts, so that the
// transaction does not reuse statements prepared before earlier changes.
//
// DeallocateAll also removes the statements of database/sql's *sql.Stmt.
// A *sql.Stmt prepared before a schema transaction fails afterwards with
// "prepared statement does not exist"; the kernel prepares none.
//
// Changes made by other processes are not seen. pgx then prepares a
// statement again after it failed once on a connection.

// poolState is shared by the connections of one pool.
type poolState struct {
	// epoch counts the schema transactions of the pool.
	epoch atomic.Uint64
}

// connEpoch is stored in the custom data of each connection.
type connEpoch struct {
	state *poolState
	// epoch is the epoch of the pool up to which the connection's cached
	// statements are current.
	epoch uint64
}

// epochKey is the key of the connEpoch in the custom data of a connection.
const epochKey = "go-runtime/postgres.epoch"

// openDB opens a pool whose connections drop their cached statements after
// schema transactions of the pool.
func openDB(dsn string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	state := &poolState{}
	return stdlib.OpenDB(*cfg,
		// A new connection has no cached statements, so it is current.
		stdlib.OptionAfterConnect(func(_ context.Context, c *pgx.Conn) error {
			c.PgConn().CustomData()[epochKey] = &connEpoch{state: state, epoch: state.epoch.Load()}
			return nil
		}),
		stdlib.OptionResetSession(func(ctx context.Context, c *pgx.Conn) error {
			if err := refresh(ctx, c); err != nil {
				// Any other error would be ignored by database/sql.
				return driver.ErrBadConn
			}
			return nil
		}),
	), nil
}

// epochOf returns the record of the connection, or nil if its pool does not
// come from Open.
func epochOf(c *pgx.Conn) *connEpoch {
	rec, _ := c.PgConn().CustomData()[epochKey].(*connEpoch)
	return rec
}

// refresh drops the cached statements of the connection if a schema
// transaction of its pool ran since it was last current.
func refresh(ctx context.Context, c *pgx.Conn) error {
	rec := epochOf(c)
	if rec == nil {
		return nil
	}
	// The epoch is read before the statements are dropped, so that a
	// schema transaction that ends meanwhile still counts as newer.
	target := rec.state.epoch.Load()
	if rec.epoch >= target {
		return nil
	}
	if err := c.DeallocateAll(ctx); err != nil {
		return err
	}
	rec.epoch = target
	return nil
}

// schemaConn takes a connection for a schema transaction and drops its cached
// statements. It returns the state of the pool, whose epoch the caller
// advances once the transaction ended, or nil if the pool does not come from
// Open.
func schemaConn(ctx context.Context, db *sql.DB) (*sql.Conn, *poolState, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	var state *poolState
	err = conn.Raw(func(dc any) error {
		sc, ok := dc.(*stdlib.Conn)
		if !ok {
			return nil
		}
		rec := epochOf(sc.Conn())
		if rec == nil {
			return nil
		}
		state = rec.state
		target := state.epoch.Load()
		if err := sc.Conn().DeallocateAll(ctx); err != nil {
			// The connection is discarded instead of going back to the pool.
			return fmt.Errorf("%w: %w", driver.ErrBadConn, err)
		}
		rec.epoch = target
		return nil
	})
	if err != nil {
		_ = conn.Close()
		return nil, state, err
	}
	return conn, state, nil
}
