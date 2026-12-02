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
	"strings"
	"text/tabwriter"

	"github.com/tim-riep/go-runtime/kernel"
)

// natives lists the native methods of the kernel.
func (c *cli) natives(ctx context.Context, k *kernel.Kernel) int {
	list, err := k.Natives(ctx)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(list)
		return exitOK
	}
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "METHOD\tDECLARATION\tCAPABILITIES\tTIMEOUT\tDECLARED\tUSED")
	for _, n := range list {
		timeout := "-"
		if n.Timeout > 0 {
			timeout = n.Timeout.String()
		}
		caps := strings.Join(n.Capabilities, ", ")
		if caps == "" {
			caps = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", n.Key, n.Declaration, caps, timeout, yes(n.Declared), yes(n.Used))
	}
	w.Flush()
	return exitOK
}
