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
	"fmt"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
)

// TestNullOrder checks that order by puts null last in ascending and first
// in descending order on every database, for rows, groups and aggregates,
// and that "" stays a value apart from null.
func TestNullOrder(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		aggregateKernel(t, k)
		for i, p := range [][]string{
			{`"1000"`, "1", `"1.00"`, "1", `"b"`},
			{`"1000"`, "1", `"1.00"`, "2", "null"},
			{`"2000"`, "1", `"1.00"`, "null", `""`},
			{`"2000"`, "1", `"1.00"`, "null", `"a"`},
			{`"3000"`, "1", `"1.00"`, "7", "null"},
		} {
			mustSums(t, k, "ADD", append([]string{fmt.Sprint(i + 1)}, p...)...)
		}
		for _, c := range []struct {
			method string
			args   []string
			want   string
		}{
			{"BY_NOTE", nil, `["3","4","1","2","5"]`},
			{"BY_NOTE_DESC", nil, `["2","5","1","4","3"]`},
			{"TOP_NOTES", []string{"1"}, `["3"]`},
			{"TOP_NOTES_DESC", []string{"1"}, `["2"]`},
			{"TOP_NOTES_DESC", []string{"2"}, `["2","5"]`},
			{"NOTE_GROUPS", nil, `[{"NOTE":"","COUNT":1},{"NOTE":"a","COUNT":1},{"NOTE":"b","COUNT":1},{"NOTE":null,"COUNT":2}]`},
			{"NOTE_GROUPS_DESC", nil, `[{"NOTE":null,"COUNT":2},{"NOTE":"b","COUNT":1},{"NOTE":"a","COUNT":1},{"NOTE":"","COUNT":1}]`},
			{"FIRST_NOTE_GROUP", nil, `{"NOTE":"","COUNT":1}`},
			{"UNITS_BY_ACCOUNT", nil, `[{"ACCOUNT":"1000","UNITS":3},{"ACCOUNT":"3000","UNITS":7},{"ACCOUNT":"2000","UNITS":null}]`},
			{"UNITS_BY_ACCOUNT_DESC", nil, `[{"ACCOUNT":"2000","UNITS":null},{"ACCOUNT":"3000","UNITS":7},{"ACCOUNT":"1000","UNITS":3}]`},
		} {
			if got := mustSums(t, k, c.method, c.args...); got != c.want {
				t.Errorf("%s%v:\n%s\nwant\n%s", c.method, c.args, got, c.want)
			}
		}
	})
}
