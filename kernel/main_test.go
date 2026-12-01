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
	"os"
	"testing"

	"github.com/tim-riep/go-runtime/internal/auth"
)

// TestMain hashes passwords at the lowest cost: the tests create many
// users, and CheckPassword reads the parameters from the hash.
func TestMain(m *testing.M) {
	auth.UseTestParameters()
	os.Exit(m.Run())
}
