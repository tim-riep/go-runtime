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

func (c *cli) list(ctx context.Context, k *kernel.Kernel) int {
	pkgs, err := k.Packages(ctx)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(pkgs)
		return exitOK
	}
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tVERSION\tINSTALLED\tUPDATED\tREQUIRES\tDESCRIPTION")
	for _, p := range pkgs {
		var req []string
		for _, r := range p.Manifest.Requires {
			if c, ok := r.Constraint.Get(); ok {
				req = append(req, string(r.ID)+" "+c)
			} else {
				req = append(req, string(r.ID))
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", p.Manifest.ID, p.Manifest.Version, p.InstalledAt.Format("2006-01-02 15:04:05"),
			p.UpdatedAt.Format("2006-01-02 15:04:05"), strings.Join(req, ", "), p.Manifest.Description)
	}
	w.Flush()
	return exitOK
}

func (c *cli) log(ctx context.Context, k *kernel.Kernel) int {
	entries, err := k.Log(ctx)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(entries)
		return exitOK
	}
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "STARTED\tOPERATION\tSTATUS\tOBJECTS\tSTATEMENTS\tID")
	for _, e := range entries {
		var objs []string
		for _, p := range e.Packages {
			from, hasFrom := p.From.Get()
			to, hasTo := p.To.Get()
			switch {
			case hasFrom && hasTo:
				objs = append(objs, p.ID+" "+from+"->"+to)
			case hasTo:
				objs = append(objs, p.ID+" "+to)
			default:
				objs = append(objs, p.ID+" "+from)
			}
		}
		if t, ok := e.Target.Get(); ok {
			objs = append(objs, t)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\n", e.StartedAt.Format("2006-01-02 15:04:05"), e.Operation, e.Status, strings.Join(objs, ", "), len(e.Statements), e.ID)
	}
	w.Flush()
	return exitOK
}

// loadPackage loads a package from a directory or a ZIP archive.
func (c *cli) loadPackage(path string) (*model.Package, error) {
	if strings.HasSuffix(strings.ToLower(path), ".zip") {
		limits := kernel.DefaultArchiveLimits
		limits.File = max(limits.File, c.maxAssetSize)
		return kernel.LoadZip(path, limits)
	}
	return kernel.LoadDir(path)
}
