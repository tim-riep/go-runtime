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
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/rterr"
)

func (c *cli) asset(ctx context.Context, k *kernel.Kernel, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(c.stderr, "usage: rt asset repos|list|show|get")
		return exitUsage
	}
	switch args[0] {
	case "repos":
		if len(args) > 2 {
			fmt.Fprintln(c.stderr, "usage: rt asset repos [package]")
			return exitUsage
		}
		var pkg model.PackageID
		if len(args) == 2 {
			pkg = model.PackageID(args[1])
		}
		repos, err := k.AssetRepositories(ctx, pkg)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(repos)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "PACKAGE\tREPOSITORY\tFILES\tFOLDERS\tBYTES\tLABEL")
		for _, r := range repos {
			fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%s\n", r.Package, r.ID, r.Files, r.Folders, r.Size, r.Description[model.DefaultLanguage])
		}
		w.Flush()
		return exitOK
	case "list":
		if len(args) != 3 && len(args) != 4 {
			fmt.Fprintln(c.stderr, "usage: rt asset list <package> <repository> [folder]")
			return exitUsage
		}
		dir := ""
		if len(args) == 4 {
			dir = args[3]
		}
		list, err := k.ListAssets(ctx, model.PackageID(args[1]), args[2], dir)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(list)
			return exitOK
		}
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "KIND\tPATH\tBYTES\tMEDIA TYPE\tLANGUAGES")
		for _, a := range list {
			if a.Folder {
				fmt.Fprintf(w, "folder\t%s/\t\t\t\n", a.Path)
				continue
			}
			fmt.Fprintf(w, "file\t%s\t%d\t%s\t%s\n", a.Path, a.Size, a.MimeType.Or(""), strings.Join(a.Variants, ", "))
		}
		w.Flush()
		return exitOK
	case "show":
		if !c.need(args[1:], 3, "asset show <package> <repository> <path>") {
			return exitUsage
		}
		return c.showAsset(ctx, k, model.PackageID(args[1]), args[2], args[3])
	case "get":
		if !c.need(args[1:], 3, "asset get <package> <repository> <path> -o <file> [--lang code]") {
			return exitUsage
		}
		if c.output == "" {
			fmt.Fprintln(c.stderr, "error: name the target file with -o, or - for standard output")
			return exitUsage
		}
		r, err := k.OpenAsset(ctx, model.PackageID(args[1]), args[2], args[3], c.langOption())
		if err != nil {
			return c.fail(err)
		}
		defer r.Close()
		out := c.stdout
		if c.output != "-" {
			f, err := os.Create(c.output)
			if err != nil {
				return c.fail(err)
			}
			defer f.Close()
			out = f
		}
		if _, err := io.Copy(out, r); err != nil {
			return c.fail(err)
		}
		if c.output != "-" {
			info := r.Info()
			fmt.Fprintf(c.stderr, "Wrote %d bytes (%s, %s) to %s.\n", info.Size, info.MimeType.Or(""), versionName(info.Language), c.output)
		}
		return exitOK
	}
	fmt.Fprintf(c.stderr, "error: unknown asset command %q\n", args[0])
	return exitUsage
}

func (c *cli) showAsset(ctx context.Context, k *kernel.Kernel, pkg model.PackageID, repoID, path string) int {
	info, err := k.StatAsset(ctx, pkg, repoID, path, model.None[string]())
	var nf *rterr.AssetNotFound
	if errors.As(err, &nf) && nf.Path != "" {
		// Assets with variants only have no version without a language.
		info, err = k.StatAsset(ctx, pkg, repoID, path, model.Some(model.DefaultLanguage))
	}
	if err != nil {
		return c.fail(err)
	}
	type version struct {
		Language model.Optional[string] `json:"language"` // None for the language-independent version
		Source   model.Optional[string] `json:"source"`
		Size     int64                  `json:"size"`
		SHA256   model.Optional[string] `json:"sha256"`
		Modified string                 `json:"modifiedAt"`
	}
	var versions []version
	add := func(i *kernel.AssetInfo) {
		versions = append(versions, version{i.Language, i.Source, i.Size, i.SHA256, i.ModifiedAt.Format("2006-01-02 15:04:05")})
	}
	if !info.Folder {
		if info.HasNeutral {
			n, err := k.StatAsset(ctx, pkg, repoID, path, model.None[string]())
			if err != nil {
				return c.fail(err)
			}
			add(n)
		}
		for _, l := range info.Variants {
			v, err := k.StatAsset(ctx, pkg, repoID, path, model.Some(l))
			if err != nil {
				return c.fail(err)
			}
			add(v)
		}
	}
	if c.asJSON {
		c.json(struct {
			*kernel.AssetInfo
			Versions []version `json:"versions,omitempty"`
		}{info, versions})
		return exitOK
	}
	kind := "Asset"
	if info.Folder {
		kind = "Folder"
	}
	fmt.Fprintf(c.stdout, "%s %s\n  package %s, repository %s\n", kind, path, pkg, repoID)
	if !info.Folder {
		fmt.Fprintf(c.stdout, "  media type %s\n", info.MimeType.Or(""))
	}
	for _, l := range slices.Sorted(maps.Keys(info.Description)) {
		fmt.Fprintf(c.stdout, "  description (%s) %s\n", l, info.Description[l])
	}
	if len(versions) > 0 {
		fmt.Fprintln(c.stdout)
		w := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "  VERSION\tSOURCE\tBYTES\tSHA-256\tMODIFIED")
		for _, v := range versions {
			fmt.Fprintf(w, "  %s\t%s\t%d\t%s\t%s\n", versionName(v.Language), v.Source.Or(""), v.Size, v.SHA256.Or(""), v.Modified)
		}
		w.Flush()
	}
	return exitOK
}

// versionName names the version of an asset for display.
func versionName(lang model.Optional[string]) string {
	return lang.Or("language-independent")
}

// langOption returns --lang if it was given.
func (c *cli) langOption() model.Optional[string] {
	if c.set["lang"] {
		return model.Some(c.lang)
	}
	return model.None[string]()
}
