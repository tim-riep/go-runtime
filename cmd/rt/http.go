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
	"github.com/tim-riep/go-runtime/model"
)

// http manages the service nodes.
func (c *cli) http(ctx context.Context, k *kernel.Kernel, args []string) int {
	usage := func() int {
		fmt.Fprintln(c.stderr, "usage: rt http list [package] | show <path> | activate <path> | deactivate <path> | configure <path of a node of the kernel> [settings]")
		return exitUsage
	}
	if len(args) == 0 {
		return usage()
	}
	switch {
	case args[0] == "list" && len(args) <= 2:
		pkg := model.PackageID("")
		if len(args) == 2 {
			pkg = model.PackageID(args[1])
		}
		list, err := k.HTTPServices(ctx, pkg)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(list)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "PATH\tSTATE\tREACHABLE\tHANDLERS")
		for _, n := range list {
			depth := strings.Count(n.Path, "/") - 1
			var handlers []string
			for _, h := range n.Handlers {
				handlers = append(handlers, h.Class)
			}
			reach := "no"
			if n.Reachable {
				reach = "yes"
			}
			fmt.Fprintf(w, "%s%s\t%s\t%s\t%s\n", strings.Repeat("  ", depth), n.Path, n.State, reach, strings.Join(handlers, ", "))
		}
		w.Flush()
		return exitOK
	case args[0] == "configure" && len(args) == 2:
		change, err := c.node.change()
		if err != nil {
			return c.fail(err)
		}
		if err := k.ConfigureHTTPService(ctx, args[1], change, cliUser); err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.stdout, "Settings of %s changed.\n", args[1])
		return exitOK
	case args[0] == "show" && len(args) == 2:
		n, err := k.HTTPService(ctx, args[1])
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(n)
			return exitOK
		}
		s := n.Settings
		fmt.Fprintf(c.stdout, "Service node %s (package %s, %s)\n", n.Path, n.Package, n.File.Or("no file, a parent of other nodes"))
		if l, ok := n.Texts["en"]; ok {
			fmt.Fprintf(c.stdout, "  label: %s\n", l.Label)
		}
		reach := "not reachable"
		if n.Reachable {
			reach = "reachable"
		}
		fmt.Fprintf(c.stdout, "  state: %s, %s\n", n.State, reach)
		fmt.Fprintf(c.stdout, "  authentication: %s, anonymous: %v, anonymous tenant: %s\n", strings.Join(s.Authentication, ", "), s.Anonymous, s.AnonymousTenant.Or("-"))
		fmt.Fprintf(c.stdout, "  tenant from: %s, language from: %s\n", strings.Join(s.TenantSources, ", "), strings.Join(s.LanguageSources, ", "))
		fmt.Fprintf(c.stdout, "  max body: %d bytes, max response: %d bytes, timeout: %s, budget: %d\n", s.MaxBodySize, s.MaxResponseSize, s.Timeout, s.Budget)
		if o := n.OData; o != nil {
			fmt.Fprintf(c.stdout, "  max page size: %d, timeout of the metadata: %s\n", o.MaxPageSize, o.MetadataTimeout)
		}
		for i, h := range n.Handlers {
			fmt.Fprintf(c.stdout, "  handler %d: %s", i+1, h.Class)
			for _, p := range h.Parameters {
				fmt.Fprintf(c.stdout, " %s=%q", p.Name, p.Value)
			}
			fmt.Fprintln(c.stdout)
		}
		return exitOK
	case (args[0] == "activate" || args[0] == "deactivate") && len(args) == 2:
		var err error
		if args[0] == "activate" {
			err = k.ActivateHTTPService(ctx, args[1])
		} else {
			err = k.DeactivateHTTPService(ctx, args[1])
		}
		if err != nil {
			return c.fail(err)
		}
		fmt.Fprintf(c.stdout, "Service node %s %sd.\n", args[1], args[0])
		return exitOK
	}
	return usage()
}
