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

package vm_test

import (
	"strings"
	"testing"
)

// TestLongDecimalInput reads JSON numbers with more decimals than the
// table of powers of ten holds; they used to read as zero.
func TestLongDecimalInput(t *testing.T) {
	zeros := strings.Repeat("0", 80)
	members := `
public static method RUN(a: /TRV/AMOUNT) returns /TRV/AMOUNT
  return a
end`
	for in, want := range map[string]string{
		`"1.` + zeros + `"`:     `"1.00"`,
		`"0.005` + zeros + `"`:  `"0.01"`,
		`"-0.5` + zeros + `"`:   `"-0.50"`,
		`"2.994` + zeros + `9"`: `"2.99"`,
	} {
		expect(t, members, want, in)
	}
}
