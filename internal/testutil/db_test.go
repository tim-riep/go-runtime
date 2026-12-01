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

import "testing"

func TestParallelLimit(t *testing.T) {
	for _, c := range []struct {
		current            int
		explicit, postgres bool
		want               int
	}{
		{16, false, true, MaxPostgresParallel},
		{16, true, true, 16},
		{16, false, false, 16},
		{2, false, true, 2},
		{MaxPostgresParallel, false, true, MaxPostgresParallel},
	} {
		if got := parallelLimit(c.current, c.explicit, c.postgres); got != c.want {
			t.Errorf("parallelLimit(%d, %v, %v) = %d, want %d", c.current, c.explicit, c.postgres, got, c.want)
		}
	}
}
