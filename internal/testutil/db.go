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

package testutil

import (
	"crypto/rand"
	"database/sql"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
)

// PostgresEnv names the environment variable with a PostgreSQL connection
// URL for integration tests. Without it, only SQLite is tested.
const PostgresEnv = "RT_TEST_POSTGRES_DSN"

// Database is a fresh, empty database for one test.
type Database struct {
	Name string // dialect name
	DSN  string // kernel connection string
}

// Databases returns an empty SQLite database and, if PostgresEnv is set, an
// empty PostgreSQL schema. Both are removed when the test ends.
func Databases(t testing.TB) []Database {
	t.Helper()
	dbs := []Database{{Name: "sqlite", DSN: "sqlite:" + filepath.Join(t.TempDir(), "rt.db")}}
	if dsn := os.Getenv(PostgresEnv); dsn != "" {
		dbs = append(dbs, postgresSchema(t, dsn))
	}
	return dbs
}

// postgresSchema creates a schema with a random name and returns a
// connection string whose search_path selects it.
func postgresSchema(t testing.TB, dsn string) Database {
	t.Helper()
	var b [6]byte
	_, _ = rand.Read(b[:])
	schema := fmt.Sprintf("rt_test_%x", b)
	admin := adminDB(t, dsn)
	if _, err := admin.Exec(`CREATE SCHEMA "` + schema + `"`); err != nil {
		t.Fatalf("creating test schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`)
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	s := u.String()
	if !strings.HasPrefix(s, "postgres") {
		t.Fatalf("%s must be a postgres:// URL", PostgresEnv)
	}
	return Database{Name: "postgres", DSN: s}
}

// adminDBs are the connection pools that create and drop the test schemas,
// one per connection string. Tests share them, and they stay open until
// the test binary ends.
var (
	adminDBs   = map[string]*sql.DB{}
	adminDBsMu sync.Mutex
)

func adminDB(t testing.TB, dsn string) *sql.DB {
	t.Helper()
	adminDBsMu.Lock()
	defer adminDBsMu.Unlock()
	if db, ok := adminDBs[dsn]; ok {
		return db
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxIdleConns(2)
	adminDBs[dsn] = db
	return db
}

// Another returns a second empty database of the dialect of db.
func Another(t testing.TB, db Database) Database {
	t.Helper()
	if db.Name == "postgres" {
		return postgresSchema(t, os.Getenv(PostgresEnv))
	}
	return Database{Name: "sqlite", DSN: "sqlite:" + filepath.Join(t.TempDir(), "rt2.db")}
}

// MaxPostgresParallel is the number of parallel tests that LimitParallel
// allows against PostgreSQL. Every kernel opens a connection pool of its
// own, so a parallel test holds about seven connections; four of them stay
// well below the default max_connections of 100, and more gain nothing.
const MaxPostgresParallel = 4

// LimitParallel lowers -test.parallel to MaxPostgresParallel when
// PostgresEnv is set and the flag was not given. It must be called from
// TestMain before m.Run.
func LimitParallel() {
	if !flag.Parsed() {
		flag.Parse()
	}
	explicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "test.parallel" {
			explicit = true
		}
	})
	f := flag.Lookup("test.parallel")
	if f == nil {
		return
	}
	current, err := strconv.Atoi(f.Value.String())
	if err != nil {
		return
	}
	n := parallelLimit(current, explicit, os.Getenv(PostgresEnv) != "")
	if n != current {
		_ = f.Value.Set(strconv.Itoa(n))
	}
}

// parallelLimit returns the number of parallel tests for the given value of
// -test.parallel.
func parallelLimit(current int, explicit, postgres bool) int {
	if explicit || !postgres || current <= MaxPostgresParallel {
		return current
	}
	return MaxPostgresParallel
}
