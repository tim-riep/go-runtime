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
	"time"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

// user manages users.
func (c *cli) user(ctx context.Context, k *kernel.Kernel, args []string) int {
	us := k.Users()
	usage := func() int {
		fmt.Fprintln(c.stderr, "usage: rt user create <name> [--tenant T] [--lang L] | list | lock <name> | unlock <name> | passwd <name> | tenant add|remove <name> <tenant> | "+
			"roles <name> [--tenant T] | authorizations <name> --tenant T [--date D]")
		return exitUsage
	}
	if len(args) == 0 {
		return usage()
	}
	done := func(err error, format string, a ...any) int {
		if err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.stdout, format+"\n", a...)
		return exitOK
	}
	switch {
	case args[0] == "create" && len(args) == 2:
		pw, err := c.readSecret()
		if err != nil {
			return c.fail(err)
		}
		opts := kernel.UserOptions{}
		if c.tenantID != "" {
			opts.Tenant = model.Some(c.tenantID)
		}
		if c.lang != "" {
			opts.Language = model.Some(c.lang)
		}
		_, err = us.Create(ctx, args[1], pw, opts)
		return done(err, "User %s created.", args[1])
	case args[0] == "list" && len(args) == 1:
		list, err := us.List(ctx)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			if list == nil {
				list = []*kernel.User{}
			}
			c.json(list)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "USER\tSTATUS\tLANGUAGE\tDEFAULT TENANT\tTENANTS\tFAILED LOGINS\tLOCKED UNTIL")
		for _, u := range list {
			until := "-"
			if t, ok := u.LockedUntil.Get(); ok {
				until = t.UTC().Format(time.RFC3339)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n", u.Name, u.Status, u.Language.Or("-"), u.DefaultTenant.Or("-"), strings.Join(u.Tenants, ", "),
				u.FailedLogins, until)
		}
		w.Flush()
		return exitOK
	case args[0] == "lock" && len(args) == 2:
		return done(us.Lock(ctx, args[1], c.roleOpts()), "User %s locked.", args[1])
	case args[0] == "unlock" && len(args) == 2:
		return done(us.Unlock(ctx, args[1]), "User %s unlocked.", args[1])
	case args[0] == "passwd" && len(args) == 2:
		pw, err := c.readSecret()
		if err != nil {
			return c.fail(err)
		}
		return done(us.SetPassword(ctx, args[1], pw), "Password of %s set.", args[1])
	case args[0] == "tenant" && len(args) == 4 && args[1] == "add":
		return done(us.AddTenant(ctx, args[2], args[3]), "User %s may work in tenant %s.", args[2], args[3])
	case args[0] == "tenant" && len(args) == 4 && args[1] == "remove":
		return done(us.RemoveTenant(ctx, args[2], args[3], c.roleOpts()), "User %s no longer works in tenant %s.", args[2], args[3])
	case args[0] == "roles" && len(args) == 2:
		return c.userRoles(ctx, k, args[1])
	case args[0] == "authorizations" && len(args) == 2:
		return c.userAuthorizations(ctx, k, args[1])
	case args[0] == "last-failed-check" && len(args) == 2:
		return c.lastFailedCheck(ctx, k, args[1])
	}
	return usage()
}
