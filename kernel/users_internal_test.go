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

package kernel

import (
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/model"
)

// TestLoginLockDuration checks the temporary lock after failed logins: it
// doubles with each further failure up to the cap, without overflow, and
// the configuration is normalized.
func TestLoginLockDuration(t *testing.T) {
	t.Parallel()
	k, err := NewConfig(nil, nil, Config{KernelPackages: []*model.Package{}})
	if err != nil {
		t.Fatal(err)
	}
	if k.maxFailedLogins != 5 || k.failedLoginLock != time.Minute || k.maxFailedLoginLock != 15*time.Minute {
		t.Fatalf("defaults: %d %s %s", k.maxFailedLogins, k.failedLoginLock, k.maxFailedLoginLock)
	}
	for failed, want := range map[int]time.Duration{
		4: time.Minute, 5: time.Minute, 6: 2 * time.Minute, 7: 4 * time.Minute, 8: 8 * time.Minute, 9: 15 * time.Minute,
		10: 15 * time.Minute, 100: 15 * time.Minute, 1_000_000: 15 * time.Minute,
	} {
		if got := k.loginLockDuration(failed); got != want {
			t.Errorf("after %d failures: %s, want %s", failed, got, want)
		}
	}

	// A huge cap still does not overflow.
	k, _ = NewConfig(nil, nil, Config{KernelPackages: []*model.Package{}, MaxFailedLoginLock: time.Duration(1<<63 - 1)})
	if got := k.loginLockDuration(1_000_000); got <= 0 || got != k.maxFailedLoginLock {
		t.Errorf("huge cap: %s", got)
	}

	// A cap below the first lock becomes the first lock.
	k, _ = NewConfig(nil, nil, Config{KernelPackages: []*model.Package{}, MaxFailedLogins: 3, FailedLoginLock: time.Hour, MaxFailedLoginLock: time.Minute})
	if k.maxFailedLoginLock != time.Hour {
		t.Fatalf("cap: %s", k.maxFailedLoginLock)
	}
	for _, failed := range []int{3, 4, 50} {
		if got := k.loginLockDuration(failed); got != time.Hour {
			t.Errorf("misconfigured cap after %d failures: %s", failed, got)
		}
	}
}
