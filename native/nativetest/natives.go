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

// Package nativetest holds the native methods of the test kernel package
// TRTEST in testdata/lang/native. They exist only for tests and are not
// part of the registry of the kernel binary.
package nativetest

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tim-riep/go-runtime/lang/dec"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/native"
)

//go:generate go run ../../cmd/rt gen natives ../../testdata/lang/native/TRTEST --go-package nativetest -o types_gen.go

// Registry holds the native methods of TRTEST.
var Registry = native.NewRegistry()

const class = "/TRTEST/NATIVES"

func register(method, sig string, fn any) {
	Registry.Register(native.Method{Package: "TRTEST", Class: class, Method: method, Static: true, Signature: sig, Func: fn})
}

// Counter is the Go value of /TRTEST/COUNTER.
type Counter struct{ n int64 }

// Close records that a counter was freed.
func (c *Counter) Close() error {
	Closed.Add(1)
	return nil
}

// Closed counts the counters that were freed.
var Closed atomic.Int64

// Failing makes the effect TRTEST.RECORD fail.
var Failing atomic.Bool

var recorded struct {
	sync.Mutex
	texts []string
}

// Recorded returns and clears the texts of the effects that ran.
func Recorded() []string {
	recorded.Lock()
	defer recorded.Unlock()
	out := recorded.texts
	recorded.texts = nil
	return out
}

func init() {
	register("AUTHORIZE", "(country: STRING, any: BOOL) returns STRING", func(c *native.Context, country string, any bool) (string, error) {
		values := map[string]string{"COMPANY_ID": "C1", "COUNTRY": country, "ACTIVITY": "READ"}
		var anyFields []string
		if any {
			delete(values, "COMPANY_ID")
			anyFields = append(anyFields, "COMPANY_ID")
		}
		if err := c.Authorize("/TRDEMOFIN/COMPANY", values, anyFields...); err != nil {
			return "", err
		}
		return "authorized", nil
	})
	register("AUTHORIZE_MANY", "(n: INT4) returns INT4", func(c *native.Context, n int32) (int32, error) {
		values := map[string]string{"COMPANY_ID": "C1", "COUNTRY": "DE", "ACTIVITY": "READ"}
		for i := int32(0); i < n; i++ {
			if err := c.Authorize("/TRDEMOFIN/COMPANY", values); err != nil {
				return i, err
			}
		}
		return n, nil
	})
	Registry.RegisterClass("TRTEST", "/TRTEST/COUNTER", (*Counter)(nil))
	const counter = "/TRTEST/COUNTER"
	Registry.Register(native.Method{Package: "TRTEST", Class: counter, Method: "START", Static: true, Signature: "(first: INT8) returns /TRTEST/COUNTER",
		Func: func(c *native.Context, first int64) (*Counter, error) { return &Counter{n: first}, nil }})
	Registry.Register(native.Method{Package: "TRTEST", Class: counter, Method: "NEXT", Signature: "() returns INT8",
		Func: func(c *native.Context, self *Counter) (int64, error) {
			self.n++
			return self.n - 1, nil
		}})
	Registry.Register(native.Method{Package: "TRTEST", Class: counter, Method: "CLOSE", Signature: "()", Releases: true,
		Func: func(c *native.Context, self *Counter) error { return nil }})

	register("ECHO", "(item: /TRTEST/ITEM) returns /TRTEST/ITEM", func(c *native.Context, item Item) (Item, error) {
		item.Name = strings.ToUpper(item.Name)
		if note, ok := item.Note.Get(); ok {
			item.Note = model.Some(note + "!")
		}
		if item.Status == StatusOpen {
			item.Status = StatusClosed
		}
		return item, nil
	})
	register("ECHO_ALL", "(items: /TRTEST/ITEMS) returns /TRTEST/ITEMS", func(c *native.Context, items []Item) ([]Item, error) {
		out := make([]Item, 0, len(items))
		for i := len(items) - 1; i >= 0; i-- {
			out = append(out, items[i])
		}
		return out, nil
	})
	register("TEXT", "(text: STRING?) returns STRING?", func(c *native.Context, text model.Optional[string]) (model.Optional[string], error) {
		s, ok := text.Get()
		if !ok {
			return model.None[string](), nil
		}
		return model.Some("[" + s + "]"), nil
	})
	register("DOUBLE", "(amount: DEC(15,2)) returns DEC(15,2)", func(c *native.Context, amount dec.Dec) (dec.Dec, error) {
		return dec.Add(amount, amount)
	})
	register("BAD_CODE", "() returns /TRTEST/CODE", func(c *native.Context) (string, error) { return "TOOLONG", nil })
	register("FAIL", "(code: INT4) raises /TRTEST/FAILED", func(c *native.Context, code int32) error {
		return native.Raise("/TRTEST/FAILED", "failed with code", code)
	})
	register("UNDECLARED", "()", func(c *native.Context) error { return native.Raise("/TRTEST/FAILED", "not declared", 1) })
	register("BROKEN", "() returns STRING", func(c *native.Context) (string, error) { return "", errors.New("the disk is full") })
	// A deliberate panic: tests check that it becomes /RT/NATIVE_ERROR.
	register("PANIC", "()", func(c *native.Context) error { panic("something impossible") })
	notify := func(c *native.Context, session native.Session, text string) error {
		payload, _ := json.Marshal(text)
		return c.AfterCommit(int(session), native.Effect{Kind: "TRTEST.RECORD", Payload: payload})
	}
	register("NOTIFY", "(text: STRING)", func(c *native.Context, text string) error { return notify(c, 1, text) })
	register("NOTIFY_IN", "(target: SESSION, text: STRING)", notify)
	Registry.RegisterEffect("TRTEST.RECORD", func(ctx context.Context, payload json.RawMessage) error {
		var text string
		if err := json.Unmarshal(payload, &text); err != nil {
			return err
		}
		if Failing.Load() {
			return errors.New("the receiver is down")
		}
		recorded.Lock()
		defer recorded.Unlock()
		recorded.texts = append(recorded.texts, text)
		return nil
	})
	register("SLOW", "()", func(c *native.Context) error {
		select {
		case <-c.Done():
			return c.Err()
		case <-time.After(10 * time.Second):
			return nil
		}
	})
	Registry.Register(native.Method{Package: "TRTEST", Class: class, Method: "SLOW_LIMITED", Static: true, Signature: "()", Timeout: 50 * time.Millisecond,
		Func: func(c *native.Context) error {
			<-c.Done()
			return c.Err()
		}})
	register("SIZE", "(data: BYTES) returns INT8", func(c *native.Context, data []byte) (int64, error) {
		if err := c.CheckSize("the data", len(data)); err != nil {
			return 0, err
		}
		return int64(len(data)), nil
	})
	register("DATE_OF_DAYS", "(days: INT8) returns DATE?", func(c *native.Context, days int64) (model.Optional[native.Date], error) {
		return model.Some(native.Date(days)), nil
	})
	register("TIMESTAMP_OF_SECONDS", "(seconds: INT8) returns TIMESTAMP", func(c *native.Context, seconds int64) (time.Time, error) {
		return time.Unix(seconds, 0), nil
	})
	unhex := func(s string) string {
		b, _ := hex.DecodeString(s)
		return string(b)
	}
	register("HEX_TEXT", "(hex: STRING) returns STRING", func(c *native.Context, h string) (string, error) { return unhex(h), nil })
	register("HEX_OPTIONAL", "(hex: STRING) returns STRING?", func(c *native.Context, h string) (model.Optional[string], error) {
		return model.Some(unhex(h)), nil
	})
	item := func(h string) Item {
		amount, _ := dec.Parse("1.00", 2)
		return Item{Code: "A1", Name: "n", Note: model.Some(unhex(h)), Amount: amount, Status: StatusOpen}
	}
	register("HEX_ITEM", "(hex: STRING) returns /TRTEST/ITEM", func(c *native.Context, h string) (Item, error) { return item(h), nil })
	register("HEX_ITEMS", "(hex: STRING) returns /TRTEST/ITEMS", func(c *native.Context, h string) ([]Item, error) {
		ok := item("")
		bad := item("")
		bad.Name = unhex(h)
		return []Item{ok, bad}, nil
	})
	register("HEX_FAIL", "(hex: STRING) raises /TRTEST/FAILED", func(c *native.Context, h string) error {
		return native.Raise("/TRTEST/FAILED", unhex(h), 1)
	})
	register("HEX_ITEMS_FAIL", "(hex: STRING) raises /TRTEST/ITEMS_FAILED", func(c *native.Context, h string) error {
		bad := item("")
		bad.Name = unhex(h)
		return native.Raise("/TRTEST/ITEMS_FAILED", unhex(h), []Item{item(""), bad})
	})
	Registry.Register(native.Method{Package: "TRTEST", Class: class, Method: "TICK", Static: true, Signature: "() returns TIMESTAMP",
		Capabilities: []string{model.CapabilityClock}, Func: func(c *native.Context) (time.Time, error) { return c.Now(), nil }})
}
