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
	"database/sql"
	"fmt"
	"testing"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

const tStmtItems = "/TRSTMT/ITEMS"

// stmtPackage writes TRSTMT with the base types of its key ID and its
// field V.
func stmtPackage(t *testing.T, version, idType, vType string) *model.Package {
	t.Helper()
	return writePackage(t, map[string]string{
		"manifest.json":          `{"id":"TRSTMT","version":"` + version + `"}`,
		"schema/domains/ID.json": `{"name":"/TRSTMT/ID","type":"` + idType + `"}`,
		"schema/domains/V.json":  `{"name":"/TRSTMT/V","type":"` + vType + `"}`,
		"schema/tables/ITEMS.json": `{"name":"/TRSTMT/ITEMS","tenantSpecific":false,"dataClass":"configuration",
			"fields":[{"name":"ID","domain":"/TRSTMT/ID"},{"name":"V","domain":"/TRSTMT/V"}],
			"primaryKey":["ID"]}`,
	})
}

// stmtTexts are the statements the test runs before and after the upgrade.
// They are built once, so both runs use the same texts.
type stmtTexts struct {
	insert, byID, all string
}

func newStmtTexts(d dialect.Dialect) stmtTexts {
	tab, id, v := d.QuoteIdent(tStmtItems), d.QuoteIdent("ID"), d.QuoteIdent("V")
	return stmtTexts{
		insert: "INSERT INTO " + tab + " (" + id + ", " + v + ") VALUES (" + d.Placeholder(1) + ", " + d.Placeholder(2) + ")",
		byID:   "SELECT " + v + ", " + id + " FROM " + tab + " WHERE " + id + " = " + d.Placeholder(1),
		all:    "SELECT " + id + ", " + v + " FROM " + tab + " ORDER BY " + id,
	}
}

// stmtRow is a decoded row of the table.
type stmtRow struct{ id, v any }

// run inserts a row and reads it back by its key and with all rows.
func (s stmtTexts) run(ctx context.Context, q dialect.Querier, d dialect.Dialect, p *model.Physical, id, v any) (any, []stmtRow, error) {
	tab := p.Tables[tStmtItems]
	idDom, vDom := p.Domain(tab.Field("ID")), p.Domain(tab.Field("V"))
	encID, err := d.Encode(idDom, id)
	if err != nil {
		return nil, nil, err
	}
	encV, err := d.Encode(vDom, v)
	if err != nil {
		return nil, nil, err
	}
	if _, err := q.ExecContext(ctx, s.insert, encID, encV); err != nil {
		return nil, nil, fmt.Errorf("insert: %w", err)
	}
	var rawV, rawID any
	if err := q.QueryRowContext(ctx, s.byID, encID).Scan(&rawV, &rawID); err != nil {
		return nil, nil, fmt.Errorf("select by key: %w", err)
	}
	got, err := d.Decode(vDom, rawV)
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.QueryContext(ctx, s.all)
	if err != nil {
		return nil, nil, fmt.Errorf("select all: %w", err)
	}
	defer rows.Close()
	var all []stmtRow
	for rows.Next() {
		if err := rows.Scan(&rawID, &rawV); err != nil {
			return nil, nil, fmt.Errorf("select all: %w", err)
		}
		i, err := d.Decode(idDom, rawID)
		if err != nil {
			return nil, nil, err
		}
		x, err := d.Decode(vDom, rawV)
		if err != nil {
			return nil, nil, err
		}
		all = append(all, stmtRow{i, x})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("select all: %w", err)
	}
	return got, all, nil
}

// heldConns takes n connections of the pool at the same time, so that each
// statement runs on every one of them, and releases them when fn returns.
func heldConns(t *testing.T, db *sql.DB, n int, fn func(i int, c *sql.Conn)) {
	t.Helper()
	ctx := context.Background()
	conns := make([]*sql.Conn, n)
	for i := range conns {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns[i] = c
	}
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for i, c := range conns {
		fn(i, c)
	}
}

// TestUpgradeChangesColumnTypeInUse runs the same statements on the pooled
// connections of a kernel before and after an upgrade changes the types of
// the columns they use. On PostgreSQL the connections cache prepared
// statements, which must not survive the change.
func TestUpgradeChangesColumnTypeInUse(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		initialized(t, k)
		if _, err := k.Install(ctx, []*model.Package{stmtPackage(t, "1.0.0", "INT4", "INT4")}, kernel.Options{}); err != nil {
			t.Fatal(err)
		}
		d := k.Dialect()
		texts := newStmtTexts(d)
		physical := func() *model.Physical {
			s, err := k.Schema(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return s.Physical()
		}
		const n = 4
		k.DB().SetMaxIdleConns(2 * n)

		p := physical()
		heldConns(t, k.DB(), n, func(i int, c *sql.Conn) {
			got, all, err := texts.run(ctx, c, d, p, int64(i), int64(10+i))
			if err != nil {
				t.Fatalf("before the upgrade on connection %d: %v", i, err)
			}
			if got != int64(10+i) || len(all) != i+1 {
				t.Fatalf("before the upgrade on connection %d: %v, %v", i, got, all)
			}
		})

		if _, err := k.Upgrade(ctx, stmtPackage(t, "1.1.0", "INT8", "STRING"), kernel.Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}

		p = physical()
		heldConns(t, k.DB(), n, func(i int, c *sql.Conn) {
			id := int64(1<<40 + i)
			v := fmt.Sprintf("v%d", i)
			got, all, err := texts.run(ctx, c, d, p, id, v)
			if err != nil {
				t.Fatalf("after the upgrade on connection %d: %v", i, err)
			}
			if got != v || len(all) != n+i+1 {
				t.Fatalf("after the upgrade on connection %d: %v, %v", i, got, all)
			}
			for j, r := range all[:n] {
				if r.id != int64(j) || r.v != fmt.Sprint(10+j) {
					t.Errorf("old row %d: %v", j, r)
				}
			}
			if last := all[len(all)-1]; last.id != id || last.v != v {
				t.Errorf("new row: %v", last)
			}
		})
	})
}
