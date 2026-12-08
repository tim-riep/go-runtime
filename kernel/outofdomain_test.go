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
	"encoding/json"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
)

// TestOutOfDomainSelect compares fields in selects of code with values
// their domain cannot hold: an INT4 field with INT8 values beyond its
// range, a DEC(18,2) field with values of three places or beyond its
// precision, and an INT4 field with a fraction. They compare by their
// value, the same on every database.
func TestOutOfDomainSelect(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		aggregateKernel(t, k)
		mustSums(t, k, "ADD", "1", `"A"`, "1", `"10.50"`, "5", "null")
		mustSums(t, k, "ADD", "2", `"A"`, "2", `"20.00"`, "null", "null")
		mustSums(t, k, "ADD", "3", `"A"`, "3", `"-10.51"`, "1", "null")
		labels := []string{"PERIOD<big", "PERIOD>big", "PERIOD=big", "PERIOD<>big", "QTY<big", "not QTY<big",
			"AMOUNT>amount", "AMOUNT>=amount", "AMOUNT<amount", "AMOUNT<=amount", "AMOUNT=amount", "AMOUNT<>amount",
			"amount<AMOUNT", "PERIOD<amount", "AMOUNT<big"}
		for _, c := range []struct {
			big, amount string
			want        []string // ids per label
		}{
			{"3000000000", `"10.505"`, []string{"1 2 3", "", "", "1 2 3", "1 3", "",
				"2", "2", "1 3", "1 3", "", "1 2 3", "2", "1 2 3", "1 2 3"}},
			{"-3000000000", `"-10.505"`, []string{"", "1 2 3", "", "1 2 3", "", "1 3",
				"1 2", "1 2", "3", "3", "", "1 2 3", "1 2", "", ""}},
			{"2", `"10.500"`, []string{"1", "3", "2", "1 3", "3", "1",
				"2", "1 2", "3", "1 3", "1", "2 3", "2", "1 2 3", "3"}},
			{"100000000000000000", `"1.5"`, []string{"1 2 3", "", "", "1 2 3", "1 3", "",
				"1 2", "1 2", "3", "3", "", "1 2 3", "1 2", "1", "1 2 3"}},
		} {
			var got []string
			if err := json.Unmarshal([]byte(mustSums(t, k, "COMPARED", c.big, c.amount)), &got); err != nil {
				t.Fatal(err)
			}
			var want []string
			for i, ids := range c.want {
				if ids != "" {
					ids = " " + ids
				}
				want = append(want, labels[i]+":"+ids)
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("big %s, amount %s:\n%s\nwant\n%s", c.big, c.amount, strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
	})
}
