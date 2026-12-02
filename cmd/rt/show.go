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
	"io"
	"strings"
	"text/tabwriter"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/structure"
)

func (c *cli) show(ctx context.Context, k *kernel.Kernel, ref string) int {
	kind, name, err := k.Resolve(ctx, ref)
	if err != nil {
		return c.fail(err)
	}
	switch kind {
	case kernel.KindPackage:
		d, err := k.Package(ctx, model.PackageID(name))
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(d)
			return exitOK
		}
		m := d.Package.Manifest
		fmt.Fprintf(c.stdout, "Package %s %s\n  %s\n", m.ID, m.Version, m.Description)
		if m.KernelPackage {
			fmt.Fprintln(c.stdout, "  origin: the kernel")
		} else {
			c.showOrigin(ctx, k, m.ID)
		}
		for _, r := range m.Requires {
			fmt.Fprintf(c.stdout, "  requires %s %s", r.ID, r.Constraint)
			if s, ok := r.Source.Get(); ok {
				fmt.Fprintf(c.stdout, " from %s", s)
			}
			fmt.Fprintln(c.stdout)
		}
		if len(d.RequiredBy) > 0 {
			fmt.Fprintf(c.stdout, "  required by %v\n", d.RequiredBy)
		}
		for _, dom := range d.Domains {
			fmt.Fprintf(c.stdout, "  domain %s %s\n", dom.Name, dom.TypeString())
		}
		for _, t := range d.Tables {
			fmt.Fprintf(c.stdout, "  table %s\n", t)
		}
		for _, e := range d.Extensions {
			fmt.Fprintf(c.stdout, "  extension of %s (%d fields)\n", e.Table, len(e.Fields))
		}
	case kernel.KindTable:
		d, err := k.Table(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(d)
			return exitOK
		}
		t := d.Table
		fmt.Fprintf(c.stdout, "Table %s (owner %s, tenant-specific %v)\n  %s\n  data class %s\n", t.Name, t.Owner, t.TenantSpecific, t.Description, t.DataClass)
		if bo, ok := d.BusinessObject.Get(); ok {
			fmt.Fprintf(c.stdout, "  entity of business object %s\n", bo)
		}
		fmt.Fprintln(c.stdout)
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "  FIELD\tDATA ELEMENT\tDOMAIN\tKEY\tNOT NULL\tDEFAULT\tOWNER\tORIGIN")
		for _, f := range t.Fields {
			key := ""
			if t.IsKey(f.Name) {
				key = "yes"
			}
			def := f.ResolvedDefault.String() // empty without default, <null>, or a quoted value
			origin := string(f.Origin)
			if src, ok := f.Source.Get(); ok {
				origin += " via " + src
				if inc := f.Included.Or(""); inc != src {
					origin += " (include " + inc + ")"
				}
			}
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%v\t%s\t%s\t%s\n", f.Name, f.DataElement, f.Domain, key, f.NotNull, def, f.Owner, origin)
		}
		w.Flush()
		for _, fk := range t.ForeignKeys {
			var cols []string
			for _, p := range fk.Columns {
				cols = append(cols, p.Field+" -> "+p.References)
			}
			fmt.Fprintf(c.stdout, "  foreign key %s to %s (%s)\n", fk.Name, fk.Target, strings.Join(cols, ", "))
		}
		for _, r := range d.ReferencedBy {
			fmt.Fprintf(c.stdout, "  referenced by %s\n", r)
		}
		for _, inc := range d.Includes {
			fmt.Fprintf(c.stdout, "  includes %s after %d fields\n", inc.Name, inc.After)
		}
		for _, u := range d.UsedBy {
			fmt.Fprintf(c.stdout, "  used by %s %s (%s)\n", u.Kind, u.Name, u.Via)
		}
	case kernel.KindAuthorizationObject:
		return c.showAuthorizationObject(ctx, k, name)
	case kernel.KindNumberRange:
		if code := c.numberRange(ctx, k, []string{"show", name}); code != exitOK || c.asJSON {
			return code
		}
		uses, err := k.CodeUses(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		for _, u := range uses {
			fmt.Fprintf(c.stdout, "  used by %s %s:%d\n", u.Package, u.File, u.Line)
		}
	case kernel.KindObjectType:
		if code := c.showObjectType(ctx, k, name); code != exitOK || c.asJSON {
			return code
		}
	case kernel.KindObject:
		if code := c.showObject(ctx, k, name); code != exitOK || c.asJSON {
			return code
		}
	case kernel.KindClass:
		d, err := k.Class(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(d)
			return exitOK
		}
		fmt.Fprintf(c.stdout, "%s %s (package %s, %s)\n", strings.ToUpper(string(d.Kind[:1]))+string(d.Kind[1:]), d.Name, d.Package, d.File)
	case kernel.KindStructure, kernel.KindArrayType:
		d, err := k.Structure(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(d)
			return exitOK
		}
		printStructure(c.stdout, d)
	case kernel.KindDataElement:
		d, err := k.DataElement(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(d)
			return exitOK
		}
		de := d.DataElement
		typ := ""
		if d.Domain != nil {
			typ = " " + d.Domain.TypeString()
		}
		fmt.Fprintf(c.stdout, "Data element %s (owner %s)\n  domain %s%s\n\n", de.Name, de.Owner, de.Domain, typ)
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "  LANGUAGE\tSHORT\tMEDIUM\tLONG\tHEADING\tDESCRIPTION")
		for _, lang := range de.Languages() {
			t := de.Texts[lang]
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\t%s\n", lang, t.Short, t.Medium, t.Long, t.Heading, t.Description)
		}
		w.Flush()
		for _, u := range d.UsedBy {
			fmt.Fprintf(c.stdout, "  used by %s\n", u)
		}
	case kernel.KindDomain:
		d, err := k.Domain(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(d)
			return exitOK
		}
		dom := d.Domain
		fmt.Fprintf(c.stdout, "Domain %s %s (owner %s)\n  %s\n", dom.Name, dom.TypeString(), dom.Owner, dom.Description)
		if dom.Type.IsString() {
			fmt.Fprintf(c.stdout, "  allows empty string %v\n", dom.AllowsEmpty())
		}
		if !dom.Default.IsZero() {
			fmt.Fprintf(c.stdout, "  default %s\n", dom.Default)
		}
		for _, v := range dom.Values {
			fmt.Fprintf(c.stdout, "  value %q  %s\n", v.Value, v.Description)
		}
		for _, u := range d.UsedBy {
			fmt.Fprintf(c.stdout, "  used by %s\n", u)
		}
	}
	if kind != kernel.KindPackage {
		uses, err := k.CodeUses(ctx, name)
		if err != nil {
			return c.fail(err)
		}
		for _, u := range uses {
			what := u.Kind
			if m, ok := u.Member.Get(); ok {
				what += " " + m
			}
			fmt.Fprintf(c.stdout, "  used in code by %s at %s:%d (%s)\n", u.Package, u.File, u.Line, what)
		}
	}
	if err := c.showObjectUses(ctx, k, name); err != nil {
		return c.fail(err)
	}
	return exitOK
}

// printStructure prints a resolved definition as a tree with the type,
// key data and origin of every component, then its uses.
func printStructure(out io.Writer, d *kernel.StructureDetail) {
	def := d.Definition
	shape := "flat"
	if !def.Flat {
		shape = "deep"
	}
	if def.Kind == structure.KindArrayType {
		shape = "array"
	}
	fmt.Fprintf(out, "%s %s (owner %s, %s)\n", strings.ToUpper(string(def.Kind[:1]))+strings.ReplaceAll(string(def.Kind[1:]), "-", " "), def.Name, def.Owner, shape)
	if t, ok := def.Texts[model.DefaultLanguage]; ok {
		fmt.Fprintf(out, "  %s\n", t.Label)
	}
	if len(def.Extensions) > 0 {
		fmt.Fprintf(out, "  extended by %s\n", joinIDs(def.Extensions))
	}
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "  COMPONENT\tTYPE\tNOT NULL\tDEFAULT\tORIGIN")
	var walk func(d *structure.Definition, indent string)
	row := func(c structure.Component, indent string) {
		typ := ""
		switch c.Kind {
		case structure.Elementary:
			typ = c.Domain + " " + string(c.Type)
			if c.Length > 0 {
				typ += fmt.Sprintf("(%d", c.Length)
				if c.Decimals > 0 {
					typ += fmt.Sprintf(",%d", c.Decimals)
				}
				typ += ")"
			}
			if c.DataElement != nil {
				typ = c.DataElement.Name + " = " + typ
			}
		case structure.Nested:
			typ = "structure " + c.Structure.Name
		case structure.Array:
			typ = "array " + c.ArrayType.Name
		}
		origin := ""
		if o := c.Origin; o != nil {
			origin = o.Declared
			if len(o.Includes) > 0 {
				origin = "include " + strings.Join(o.Includes, " > ")
			}
			if ext, ok := o.Extension.Get(); ok {
				origin += ", extension " + string(ext)
			}
		}
		name := c.Name
		if name == "" {
			name = "(row)"
		}
		fmt.Fprintf(w, "  %s%s\t%s\t%v\t%s\t%s\n", indent, name, typ, c.NotNull, c.Default, origin)
		switch c.Kind {
		case structure.Nested:
			walk(c.Structure, indent+"  ")
		case structure.Array:
			walk(c.ArrayType, indent+"  ")
		}
	}
	walk = func(d *structure.Definition, indent string) {
		if d.Array != nil {
			row(d.Array.Row, indent)
			return
		}
		for _, c := range d.Components {
			row(c, indent)
		}
	}
	walk(def, "")
	w.Flush()
	if a := def.Array; a != nil && a.Key != nil {
		kind := "non-unique"
		if a.Key.Unique {
			kind = "unique"
		}
		fmt.Fprintf(out, "  %s key %s\n", kind, strings.Join(a.Key.Fields, ", "))
	}
	for _, u := range d.UsedBy {
		fmt.Fprintf(out, "  used by %s %s (%s)\n", u.Kind, u.Name, u.Via)
	}
}
