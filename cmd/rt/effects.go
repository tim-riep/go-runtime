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

package main

import (
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/tim-riep/go-runtime/kernel"
)

// effects lists the effects that failed after their commit.
func (c *cli) effects(ctx context.Context, k *kernel.Kernel) int {
	list, err := k.Effects(ctx)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(list)
		return exitOK
	}
	if len(list) == 0 {
		fmt.Fprintln(c.stdout, "No failed effects.")
		return exitOK
	}
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tFAILED\tTENANT\tKIND\tATTEMPTS\tERROR")
	for _, e := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\n", e.ID, e.FailedAt.Format("2006-01-02 15:04:05"), e.Tenant.Or("-"), e.Kind, e.Attempts, e.Error)
	}
	w.Flush()
	return exitOK
}
