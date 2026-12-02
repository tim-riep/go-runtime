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
	"github.com/tim-riep/go-runtime/model"
)

func (c *cli) tenant(ctx context.Context, k *kernel.Kernel, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(c.stderr, "usage: rt tenant create|list|delete")
		return exitUsage
	}
	ten := k.Tenants()
	switch args[0] {
	case "create":
		if !c.need(args[1:], 1, "tenant create <id> [--description text]") {
			return exitUsage
		}
		desc := model.None[string]()
		if c.set["description"] {
			desc = model.Some(c.description)
		}
		t, err := ten.Create(ctx, args[1], desc)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(t)
		} else {
			fmt.Fprintf(c.stdout, "Tenant %s created.\n", t.ID)
		}
		return exitOK
	case "list":
		list, err := ten.List(ctx)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(list)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "TENANT\tCREATED\tDESCRIPTION")
		for _, t := range list {
			fmt.Fprintf(w, "%s\t%s\t%s\n", t.ID, t.CreatedAt.Format("2006-01-02 15:04:05"), t.Description)
		}
		w.Flush()
		return exitOK
	case "delete":
		if !c.need(args[1:], 1, "tenant delete <id> [--yes]") {
			return exitUsage
		}
		p, err := ten.Delete(ctx, args[1], c.opts())
		if err != nil {
			return c.fail(err)
		}
		return c.printPlan(p)
	}
	fmt.Fprintf(c.stderr, "error: unknown tenant command %q\n", args[0])
	return exitUsage
}
