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
	"time"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

// token manages API tokens.
func (c *cli) token(ctx context.Context, k *kernel.Kernel, args []string) int {
	ts := k.Tokens()
	switch {
	case len(args) == 2 && args[0] == "create":
		expires := model.None[time.Time]()
		if c.expires != "" {
			d, err := time.Parse(time.DateOnly, c.expires)
			if err != nil {
				fmt.Fprintln(c.stderr, "error: --expires needs a date YYYY-MM-DD")
				return exitUsage
			}
			expires = model.Some(d.UTC())
		}
		token, info, err := ts.Create(ctx, args[1], c.label, expires)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(map[string]any{"token": token, "info": info})
			return exitOK
		}
		fmt.Fprintf(c.stdout, "Token %s for %s created. It is shown only now:\n%s\n", info.ID, info.User, token)
		return exitOK
	case len(args) <= 2 && len(args) >= 1 && args[0] == "list":
		user := ""
		if len(args) == 2 {
			user = args[1]
		}
		list, err := ts.List(ctx, user)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			if list == nil {
				list = []*kernel.APIToken{}
			}
			c.json(list)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tUSER\tLABEL\tEXPIRES\tCREATED")
		for _, t := range list {
			exp := "-"
			if e, ok := t.ExpiresAt.Get(); ok {
				exp = e.Format(time.DateOnly)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.User, t.Label, exp, t.CreatedAt.Format("2006-01-02 15:04:05"))
		}
		w.Flush()
		return exitOK
	case len(args) == 2 && args[0] == "revoke":
		if err := ts.Revoke(ctx, args[1]); err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.stdout, "Token %s revoked.\n", args[1])
		return exitOK
	}
	fmt.Fprintln(c.stderr, "usage: rt token create <user> --label X [--expires YYYY-MM-DD] | list [user] | revoke <id>")
	return exitUsage
}
