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

func (c *cli) language(ctx context.Context, k *kernel.Kernel, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(c.stderr, "usage: rt language add|list|remove")
		return exitUsage
	}
	langs := k.Languages()
	switch args[0] {
	case "add":
		if !c.need(args[1:], 1, "language add <code> [--name text]") {
			return exitUsage
		}
		l, err := langs.Add(ctx, args[1], c.name)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(l)
		} else {
			fmt.Fprintf(c.stdout, "Language %s (%s) added.\n", l.Code, l.Name)
		}
		return exitOK
	case "list":
		list, err := langs.List(ctx)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(list)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "LANGUAGE\tNAME")
		for _, l := range list {
			fmt.Fprintf(w, "%s\t%s\n", l.Code, l.Name)
		}
		w.Flush()
		return exitOK
	case "remove":
		if !c.need(args[1:], 1, "language remove <code> [--yes]") {
			return exitUsage
		}
		p, err := langs.Remove(ctx, args[1], c.opts())
		if err != nil {
			return c.fail(err)
		}
		return c.printPlan(p)
	}
	fmt.Fprintf(c.stderr, "error: unknown language command %q\n", args[0])
	return exitUsage
}
