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
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
)

// TestODataOutOfDomain compares properties with numbers their domain
// cannot hold: they compare by their value, the same on every database.
func TestODataOutOfDomain(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		c := itemsKernel(t, k)
		eva := basicAuth("eva", "secret")
		ids := func(filter string) string {
			t.Helper()
			_, ids := get(t, c, eva, filtered(filter))
			return strings.Join(ids, ",")
		}
		for _, f := range []struct{ filter, want string }{
			{"AMOUNT gt 10.505", "I2"},
			{"AMOUNT ge 10.505", "I2"},
			{"AMOUNT lt 10.505", "I1"},
			{"AMOUNT le 10.495", ""},
			{"AMOUNT eq 10.505", ""},
			{"AMOUNT ne 10.505", "I1,I2,I3"},
			{"10.505 lt AMOUNT", "I2"},
			{"10.505 ge AMOUNT", "I1"},
			{"AMOUNT gt 15.001", "I2"},
			{"AMOUNT ge 10.500", "I1,I2"},
			{"AMOUNT lt 99999999999999", "I1,I2"},
			{"AMOUNT gt -99999999999999", "I1,I2"},
			{"AMOUNT gt 99999999999999", ""},
			{"PRIORITY lt 3000000000", "I1,I2"},
			{"PRIORITY gt -3000000000", "I1,I2"},
			{"PRIORITY gt 3000000000", ""},
			{"PRIORITY eq 3000000000", ""},
			{"PRIORITY ne 3000000000", "I1,I2,I3"},
			{"PRIORITY in (1, 3000000000)", "I1"},
			{"PRIORITY in (3000000000, null)", "I3"},
			{"not (PRIORITY lt 3000000000)", "I3"},
			{"not (PRIORITY in (3000000000))", "I1,I2,I3"},
			{"not (AMOUNT eq 10.505)", "I1,I2,I3"},
			{"QUANTITY lt 99999999999999999999", "I1"},
			{"QUANTITY gt 99999999999999999999", ""},
		} {
			if got := ids(f.filter); got != f.want {
				t.Errorf("$filter=%s: %q, want %q", f.filter, got, f.want)
			}
		}
		for _, same := range [][2]string{
			{"AMOUNT ne 10.505", "AMOUNT ne 999"},
			{"PRIORITY in (1, 3000000000)", "PRIORITY in (1)"},
		} {
			if a, b := ids(same[0]), ids(same[1]); a != b {
				t.Errorf("$filter=%s: %q, $filter=%s: %q", same[0], a, same[1], b)
			}
		}
		if a := c.do("GET", itemsRoot+"Items('"+strings.Repeat("X", 300)+"')", eva, ""); a.status != 404 {
			t.Errorf("key too long: %d %s", a.status, a.body)
		}
	})
}
