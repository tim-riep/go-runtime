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
	"github.com/tim-riep/go-runtime/reflector"
)

// showAuthorizationObject prints the resolved definition of an
// authorization object and where code uses it.
func (c *cli) showAuthorizationObject(ctx context.Context, k *kernel.Kernel, name string) int {
	o, err := k.AuthorizationObject(ctx, name)
	if err != nil {
		return c.fail(err)
	}
	uses, err := k.CodeUses(ctx, name)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(struct {
			Definition any              `json:"definition"`
			CodeUses   []kernel.CodeUse `json:"codeUses"`
		}{o, uses})
		return exitOK
	}
	fmt.Fprintf(c.stdout, "Authorization object %s (package %s)\n", o.Name, o.Package)
	for _, l := range o.Languages {
		if t, ok := o.Texts[l]; ok {
			fmt.Fprintf(c.stdout, "  %s: %s", l, t.Label)
			if d, ok := t.Description.Get(); ok {
				fmt.Fprintf(c.stdout, " - %s", d)
			}
			fmt.Fprintln(c.stdout)
		}
	}
	fmt.Fprintln(c.stdout)
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "  FIELD\tDATA ELEMENT\tDOMAIN\tTYPE\tLABEL\tVALUES")
	for _, f := range o.Fields {
		typ := string(f.Type)
		if n, ok := f.Length.Get(); ok {
			typ = fmt.Sprintf("%s(%d)", f.Type, n)
		}
		label := ""
		if t, ok := f.Labels[model.DefaultLanguage]; ok {
			label = t.Medium
		}
		var values []string
		for _, v := range f.Values {
			values = append(values, v.Value)
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\t%s\n", f.Name, f.DataElement.Or("-"), f.Domain, typ, label, strings.Join(values, " "))
	}
	w.Flush()
	if len(o.Activities) > 0 {
		fmt.Fprintln(c.stdout)
		for _, a := range o.Activities {
			fmt.Fprintf(c.stdout, "  activity %s: %s\n", a.Code, a.Texts[model.DefaultLanguage].Label)
		}
	}
	// Every check and lookup in code once, without its fields.
	first := true
	for _, u := range uses {
		if u.Member.Valid() {
			continue
		}
		if first {
			fmt.Fprintln(c.stdout, "\nUsed in code:")
			first = false
		}
		fmt.Fprintf(c.stdout, "  %s %s:%d\n", u.Package, u.File, u.Line)
	}
	return exitOK
}

// authorizationObjects lists the authorization objects of a package or of
// all packages.
func (c *cli) authorizationObjects(ctx context.Context, k *kernel.Kernel, args []string) int {
	if len(args) == 0 || args[0] != "list" || len(args) > 2 {
		fmt.Fprintln(c.stderr, "usage: rt authorization-objects list [package]")
		return exitUsage
	}
	pkg := model.PackageID("")
	if len(args) == 2 {
		pkg = model.PackageID(args[1])
	}
	list, err := k.AuthorizationObjects(ctx, pkg)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(list)
		return exitOK
	}
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tPACKAGE\tLABEL\tFIELDS")
	for _, o := range list {
		var fields []string
		for _, f := range o.Fields {
			fields = append(fields, f.Name)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", o.Name, o.Package, o.Texts[model.DefaultLanguage].Label, strings.Join(fields, ", "))
	}
	w.Flush()
	return exitOK
}

// activities lists the activities of the kernel in the language of --lang.
func (c *cli) activities(ctx context.Context, k *kernel.Kernel, args []string) int {
	if len(args) != 1 || args[0] != "list" {
		fmt.Fprintln(c.stderr, "usage: rt activities list [--lang code]")
		return exitUsage
	}
	list, err := k.Activities(ctx)
	if err != nil {
		return c.fail(err)
	}
	if c.asJSON {
		c.json(list)
		return exitOK
	}
	lang := c.lang
	if lang == "" {
		lang = model.DefaultLanguage
	}
	w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "CODE\tLABEL\tEXPLANATION")
	for _, a := range list {
		t := reflector.In(a.Texts, lang).Or(model.ActivityText{})
		fmt.Fprintf(w, "%s\t%s\t%s\n", a.Code, t.Label, t.Description)
	}
	w.Flush()
	return exitOK
}
