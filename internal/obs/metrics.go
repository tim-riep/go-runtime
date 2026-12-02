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

package obs

import (
	"encoding/json"
	"net/http"
	"runtime"
	"sync/atomic"
	"time"
)

// Metrics counts HTTP requests by status class, database transactions and
// executions of code, with their durations. All methods are safe for
// concurrent use; the methods of a nil *Metrics do nothing.
type Metrics struct {
	start time.Time
	http  [len(statusClasses)]timer
	tx    timer
	// commits are the transactions that committed; the others rolled back.
	commits atomic.Int64
	exec    timer
	// execErrors are the executions that ended with an error.
	execErrors atomic.Int64
}

// statusClasses are the names of the classes of HTTP status codes.
var statusClasses = [...]string{"1xx", "2xx", "3xx", "4xx", "5xx", "other"}

// NewMetrics returns metrics that start now.
func NewMetrics() *Metrics { return &Metrics{start: time.Now()} }

// timer counts events with the sum and the maximum of their durations in
// nanoseconds.
type timer struct {
	count atomic.Int64
	total atomic.Int64
	max   atomic.Int64
}

func (t *timer) observe(d time.Duration) {
	t.count.Add(1)
	t.total.Add(int64(d))
	for {
		cur := t.max.Load()
		if int64(d) <= cur || t.max.CompareAndSwap(cur, int64(d)) {
			return
		}
	}
}

// statusClass returns the index of the class of a status in statusClasses.
func statusClass(status int) int {
	if status >= 100 && status < 600 {
		return status/100 - 1
	}
	return len(statusClasses) - 1
}

// ObserveHTTP counts a request with its status and duration.
func (m *Metrics) ObserveHTTP(status int, d time.Duration) {
	if m == nil {
		return
	}
	m.http[statusClass(status)].observe(d)
}

// ObserveTx counts a database transaction that committed or rolled back.
func (m *Metrics) ObserveTx(committed bool, d time.Duration) {
	if m == nil {
		return
	}
	m.tx.observe(d)
	if committed {
		m.commits.Add(1)
	}
}

// ObserveExec counts an execution of code that succeeded or failed.
func (m *Metrics) ObserveExec(failed bool, d time.Duration) {
	if m == nil {
		return
	}
	m.exec.observe(d)
	if failed {
		m.execErrors.Add(1)
	}
}

// Durations are a count of events with the sum and the maximum of their
// durations in seconds.
type Durations struct {
	Count                int64   `json:"count"`
	DurationSecondsTotal float64 `json:"duration_seconds_total"`
	DurationSecondsMax   float64 `json:"duration_seconds_max"`
}

func (t *timer) durations() Durations {
	return Durations{Count: t.count.Load(), DurationSecondsTotal: time.Duration(t.total.Load()).Seconds(),
		DurationSecondsMax: time.Duration(t.max.Load()).Seconds()}
}

// Transactions are the database transactions.
type Transactions struct {
	Durations
	Commits   int64 `json:"commits"`
	Rollbacks int64 `json:"rollbacks"`
}

// Executions are the executions of code.
type Executions struct {
	Durations
	Errors int64 `json:"errors"`
}

// Memory is a summary of the memory statistics of the Go runtime.
type Memory struct {
	AllocBytes  uint64 `json:"alloc_bytes"`
	SysBytes    uint64 `json:"sys_bytes"`
	HeapObjects uint64 `json:"heap_objects"`
	NumGC       uint32 `json:"num_gc"`
}

// Snapshot are the metrics at one moment.
type Snapshot struct {
	UptimeSeconds  float64              `json:"uptime_seconds"`
	Goroutines     int                  `json:"goroutines"`
	Memory         Memory               `json:"memory"`
	HTTPRequests   map[string]Durations `json:"http_requests"`
	DBTransactions Transactions         `json:"db_transactions"`
	VMExecutions   Executions           `json:"vm_executions"`
}

// Snapshot returns the current metrics. The counters are read one after
// another, not at one instant.
func (m *Metrics) Snapshot() Snapshot {
	if m == nil {
		m = &Metrics{start: time.Now()}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	// Commits are read before the count, which grows first, so that
	// rollbacks never become negative.
	commits := m.commits.Load()
	s := Snapshot{
		UptimeSeconds:  time.Since(m.start).Seconds(),
		Goroutines:     runtime.NumGoroutine(),
		Memory:         Memory{AllocBytes: ms.Alloc, SysBytes: ms.Sys, HeapObjects: ms.HeapObjects, NumGC: ms.NumGC},
		HTTPRequests:   map[string]Durations{},
		DBTransactions: Transactions{Durations: m.tx.durations()},
		VMExecutions:   Executions{Durations: m.exec.durations(), Errors: m.execErrors.Load()},
	}
	for i, name := range statusClasses {
		s.HTTPRequests[name] = m.http[i].durations()
	}
	s.DBTransactions.Commits = commits
	s.DBTransactions.Rollbacks = s.DBTransactions.Count - s.DBTransactions.Commits
	return s
}

// ServeHTTP answers with the snapshot of the metrics in JSON.
func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := json.MarshalIndent(m.Snapshot(), "", "  ")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(append(body, '\n'))
}
