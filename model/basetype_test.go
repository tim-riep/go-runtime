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

package model

import "testing"

func TestConvertsTo(t *testing.T) {
	yes := map[[2]BaseType]bool{}
	for _, t := range BaseTypes {
		yes[[2]BaseType{t, t}] = true
		if t != Blob {
			yes[[2]BaseType{t, Char}] = true
			yes[[2]BaseType{t, String}] = true
		}
	}
	for _, a := range []BaseType{Int4, Int8, Dec} {
		for _, b := range []BaseType{Int4, Int8, Dec} {
			yes[[2]BaseType{a, b}] = true
		}
	}
	yes[[2]BaseType{Date, Timestamp}] = true
	yes[[2]BaseType{Timestamp, Date}] = true
	for _, from := range BaseTypes {
		for _, to := range BaseTypes {
			if got := from.ConvertsTo(to); got != yes[[2]BaseType{from, to}] {
				t.Errorf("%s to %s: %v", from, to, got)
			}
		}
	}
}
