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

package compile

import (
	"errors"
	"testing"

	"github.com/tim-riep/go-runtime/lang/types"
	"github.com/tim-riep/go-runtime/rterr"
)

// A panic that is no compileError is a defect of the compiler: Compile
// returns it as *rterr.Internal instead of crashing the process.
func TestCompileRecoversDefects(t *testing.T) {
	t.Parallel()
	prog, err := Compile(&types.Program{Package: "/TRX/", Classes: []*types.Class{nil}}, Options{})
	var ie *rterr.Internal
	if prog != nil || !errors.As(err, &ie) {
		t.Fatalf("Compile = %v, %v; want *rterr.Internal", prog, err)
	}
	if ie.Op != "compile /TRX/" || ie.Stack == "" {
		t.Errorf("internal error %+v", ie)
	}
}
