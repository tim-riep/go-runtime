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

// Command rt manages packages and tenants of a go-runtime database.
//
//	rt [flags] <command> [arguments]
//
// The database is selected with --db or the RT_DATABASE environment
// variable: sqlite:<path> or postgres://...
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
	"github.com/tim-riep/go-runtime/rterr"
	"github.com/tim-riep/go-runtime/server"
	"github.com/tim-riep/go-runtime/server/pprofhandler"
	"github.com/tim-riep/go-runtime/source"
)

// Exit codes.
const (
	exitOK            = 0
	exitError         = 1
	exitUsage         = 2
	exitInvalid       = 3 // validation or dependency problems
	exitNeedsPermit   = 4 // destructive change or confirmation required
	exitCheck         = 5 // check found discrepancies
	exitExec          = 6 // execution failed and was rolled back
	exitNotAuthorized = 7 // an authorization check failed
)

const usage = `usage: rt [flags] <command> [arguments]

Commands:
  init [--admin U --tenant T]
                           create or migrate the kernel tables; a first user with all
                           authorizations is created with --admin or asked for on a terminal
  plan <package>           show the install or upgrade plan of a package directory
  install <package>...     install package directories, ZIP archives or packages from GitHub
                           addresses: github.com/<owner>/<repo>[/<dir>][@<version|constraint|commit|branch>]
                           or https://github.com/<owner>/<repo>[/tree/<ref>/<dir>]; dependencies
                           with a source come along; the plan is confirmed first (--yes);
                           --package ID, --allow-branch, --expect-sha256 H, --allow-retag,
                           --upgrade-dependencies, --lock file
  upgrade <package>        upgrade an installed package from a directory or ZIP archive, or
                           <ID>[@<spec>] from its source within the constraint of its installation
  outdated                 list the packages from sources with the installed, the highest
                           matching and the latest version
  export lock [-o file]    write where the installed packages come from: commits and hashes
  uninstall <id>           remove a package and its data (needs --yes)
  list                     list installed packages
  show <object>            show a package, table, domain, data element, structure, array type
                           or authorization object (kind:name to disambiguate)
  check                    compare the repository with the database schema; list the users
                           with all authorizations and warn when no active user has them
  log                      show the operation log
  tenant create <id>       create a tenant (--description)
  tenant list              list tenants
  tenant delete <id>       delete a tenant and all its data (needs --yes)
  asset repos [package]    list asset repositories
  asset list <package> <repository> [folder]
                           list a folder of an asset repository
  asset show <package> <repository> <path>
                           show an asset with its language variants
  asset get <package> <repository> <path> -o <file> [--lang code]
                           write an asset to a file, - for standard output
  language add <code>      set up a language (ISO 639-1, --name)
  language list            list languages
  language remove <code>   remove a language; texts in it need --yes
  natives list             list the methods executed by kernel that this kernel implements
  user create <name> [--tenant T] [--lang L]
                           create a user; the password is read from standard input
  user list                list users
  user lock|unlock <name>  lock a user until it is unlocked, or unlock it and end a temporary
                           lock and its failed logins
  user passwd <name>       set the password of a user from standard input; ends a temporary
                           lock and its failed logins
  user tenant add|remove <name> <tenant>
                           let a user work in a tenant, or no longer
  token create <user> --label X [--expires 2027-01-31]
                           create an API token; it is shown only once
  token list [user]        list API tokens without their secrets
  token revoke <id>        delete an API token
  role list [--package P] [--incomplete]
                           list package roles and local roles
  role show <role>         show a role with its authorizations, their origin and problems
  role create|update|import <file.json>
                           create, replace or create-or-replace a local role (/LOCAL/<NAME>)
  role delete <role>       delete a local role; one in use needs --yes
  role export <role> [-o file]
                           write a role in the format of role files
  role assign <user> <role> --tenant T [--from D] [--to D]
                           assign a role to a user in a tenant, valid from and to a day
  role unassign <assignment>
                           remove a role assignment
  role history [role] [--user U]
                           show the changes of local roles and role assignments
  user roles <user> [--tenant T]
                           show the role assignments of a user
  user authorizations <user> --tenant T [--date D]
                           show the effective authorizations of a user with their origin
  user last-failed-check <user> --tenant T
                           show the last failed authorization check of a user in a tenant,
                           where it was made and the user's grants on the object
  trace authorizations start <user> [--tenant T] [--minutes 30] [--max 10000]
                           record the authorization checks of a user, in one tenant or all
  trace authorizations stop <user>
                           stop recording; the entries stay until the next start
  trace authorizations show <user> [--tenant T]
                           show the recorded checks with their result and place
  trace extension-points start|stop|show <user> [--tenant T] [--minutes 30] [--max 10000]
                           record which implementations the extension points that a user
                           runs select, and why
  authorization-objects list [package]
                           list the authorization objects of a package or of all packages
  activities list          list the activities of the kernel (--lang for the texts)
  extension-point list [package]
                           list the extension points of a package or of all packages
  extension-point show <name>
                           show an extension point with its implementations, their activation
                           globally and per tenant, and the code that runs it
  business-object list [package] [--data-class C]
                           list the business objects of a package or of all packages,
                           optionally of a data class
  business-object show <name> [--base]
                           show a business object with its extensions, entities, fields,
                           behavior, authorization and the code that works on it; the
                           package of every part that an extension adds is in parentheses
  http configure <path> [--authentication basic,token] [--tenant-sources header,query,user]
       [--language-sources query,header,user] [--max-body-size N] [--max-response-size N]
       [--timeout S] [--budget N] [--max-page-size N] [--metadata-timeout S] [--reset]
                           change the settings of a service node of the kernel such as
                           /rt/odata; nodes of packages take theirs from the package
  service list [package]   list the services of a package or of all packages with their path
                           and activation
  service show <name>      show a service with its entity sets, the public names of fields,
                           navigations and actions, and the operations it offers
  service metadata <name> [--lang L] [--format xml|json] [--without-extensions]
                           print the metadata document of a service as clients get it
  service activate|deactivate <name>
                           serve a service below /rt/odata or stop serving it
  object-type list [package]
                           list the object types that packages define, with the number
                           of their objects
  object-type show <name>  show an object type with its resolved content structure
  object-type schema <name> [--lang L]
                           print a JSON Schema of the object files of a type for editors
  object list <type> [package]
                           list the objects of a type in the dependency order of packages
  object show <name>       show an object with its references and canonical content
  implementation activate|deactivate <name> [--tenant T]
                           activate or deactivate an implementation of an extension point,
                           globally or in a tenant, whose setting wins over the global one
  implementation reset <name> [--tenant T]
                           remove the setting of a tenant, or the global one
  implementation history [name]
                           show the changes of the activation of implementations
  number-range list [package]
                           list the number range objects of a package or of all packages
  number-range show <name> show a number range object with length, subobject and buffering
  number-range history [name] --tenant T
                           show the changes of the intervals of a tenant
  number-range interval list <object> --tenant T
                           list the intervals of an object with their current numbers
  number-range interval add|change <object> <id> --tenant T --from N --to N [--current N]
       [--external] [--subobject V] [--year Y]
                           add or change an interval; moving the current number back
                           needs --yes
  number-range interval delete <object> <id> --tenant T [--subobject V] [--year Y] [--yes]
                           delete an interval; one that gave numbers needs --yes
  http list [package]      list the service nodes with their activation
  http show <path>         show a service node with its resolved settings and handlers
  http activate <path>     activate a service node and the never activated nodes below it
  http deactivate <path>   deactivate a service node; its subtree is not reachable
  serve [--addr :8080]     serve the reachable http services until SIGINT or SIGTERM
                           (--tls-cert/--tls-key, --read-timeout, --write-timeout,
                           --shutdown-timeout, --session-idle, --session-lifetime,
                           --insecure-session-cookie for development without TLS;
                           --debug-addr with --pprof and/or --metrics serves debug
                           endpoints on their own address, off by default; outside
                           loopback they need the token in $RT_DEBUG_TOKEN)
  session list [user]      list the browser sessions of a user or of all users
  session revoke <user>    end all browser sessions of a user
  effects list             list effects of native methods that failed after their commit
  effects retry <id>       run a failed effect again
  run <package> <class> <method> [json] --tenant <id> [--lang code] [--user U]
                           call a public static method of an installed package for a
                           tenant; arguments and result are JSON
  test <package|dir>       run the test classes of an installed package, or of a package
                           directory compiled against the installed packages; every test
                           method runs in a tenant of its own and nothing it writes stays

Commands for source files (no database needed):
  fmt [path...]            format source files in canonical form (--check only lists them)
  build <dir>              compile the sources of a package directory and show diagnostics;
                           required packages come from sibling directories
  disasm <dir> [name]      compile a package directory and list the bytecode of its
                           functions, or of a class or class.METHOD
  gen natives <dir> --go-package <name> [-o file]
                           generate the Go types of the structures, tables and enums that
                           the native methods of a kernel package use

Flags (anywhere on the command line):
`

type cli struct {
	stdout, stderr    io.Writer
	fs                *flag.FlagSet
	db                string
	asJSON            bool
	dryRun            bool
	allowDestr        bool
	yes               bool
	description       string
	name              string
	lang              string
	tenantID          string
	goPackage         string
	label             string
	expires           string
	set               map[string]bool // flags given on the command line
	output            string
	maxAssetSize      int64
	maxAssetRead      int64
	pkg               string
	incomplete        bool
	userFilter        string
	from, to, date    string
	admin             string
	check             bool
	dataClass         string
	base              bool
	node              nodeFlags
	format            string
	withoutExtensions bool
	minutes           int
	maxEntries        int
	allowBranch       bool
	allowRetag        bool
	upgradeDeps       bool
	expectSHA         string
	lockFile          string
	serve             server.Config
	pprof, metrics    bool
	sessions          kernel.SessionSettings
	subobject, year   string
	current           string
	external          bool
}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	c := &cli{stdout: stdout, stderr: stderr, fs: flag.NewFlagSet("rt", flag.ContinueOnError)}
	c.fs.SetOutput(stderr)
	c.fs.StringVar(&c.db, "db", os.Getenv("RT_DATABASE"), "database: sqlite:<path> or postgres://... (default $RT_DATABASE)")
	c.fs.BoolVar(&c.asJSON, "json", false, "print JSON")
	c.fs.BoolVar(&c.dryRun, "dry-run", false, "only print the plan")
	c.fs.BoolVar(&c.allowDestr, "allow-destructive", false, "permit destructive changes")
	c.fs.BoolVar(&c.yes, "yes", false, "confirm deleting data")
	c.fs.StringVar(&c.description, "description", "", "description of a new tenant")
	c.fs.StringVar(&c.name, "name", "", "name of a new language (default: English name of the code)")
	c.fs.StringVar(&c.lang, "lang", "", "language of an asset to read, or of texts in run")
	c.fs.StringVar(&c.tenantID, "tenant", "", "run: the tenant whose data the code reads and writes")
	c.fs.StringVar(&c.goPackage, "go-package", "", "gen natives: the Go package of the generated file")
	c.fs.StringVar(&c.label, "label", "", "token create: the label of the token")
	c.fs.StringVar(&c.expires, "expires", "", "token create: the day the token expires, YYYY-MM-DD")
	c.fs.StringVar(&c.output, "o", "", "file to write an asset or a role to, - for standard output")
	c.fs.StringVar(&c.pkg, "package", "", "role list: only the roles of a package, LOCAL for local roles; install: the package among several assets of a release")
	c.fs.BoolVar(&c.allowBranch, "allow-branch", false, "install: allow addresses that name a branch, which may change")
	c.fs.BoolVar(&c.allowRetag, "allow-retag", false, "install, upgrade: accept a tag whose commit or archive changed")
	c.fs.BoolVar(&c.upgradeDeps, "upgrade-dependencies", false, "install: upgrade installed packages that the new ones need in a newer version")
	c.fs.StringVar(&c.expectSHA, "expect-sha256", "", "install: the SHA-256 the archive of the only address must have")
	c.fs.StringVar(&c.lockFile, "lock", "", "install: install the packages of a lock file written by rt export lock")
	c.fs.BoolVar(&c.incomplete, "incomplete", false, "role list: only roles with authorizations that grant nothing")
	c.fs.StringVar(&c.userFilter, "user", "", "run: the user of the execution; role history: only the changes of a user")
	c.fs.StringVar(&c.from, "from", "", "role assign: first day of validity, YYYY-MM-DD; number-range interval: the first number")
	c.fs.StringVar(&c.to, "to", "", "role assign: last day of validity, YYYY-MM-DD; number-range interval: the last number")
	c.fs.StringVar(&c.admin, "admin", "", "init: create this first user with all authorizations in --tenant; the password is read from standard input")
	c.fs.StringVar(&c.date, "date", "", "user authorizations: the day, YYYY-MM-DD (default today)")
	c.fs.BoolVar(&c.check, "check", false, "fmt: only list files that are not in canonical form")
	c.fs.StringVar(&c.dataClass, "data-class", "", "business-object list: only business objects of a data class: application, configuration or runtimeConfiguration")
	c.fs.StringVar(&c.subobject, "subobject", "", "number-range interval: the value of the subobject")
	c.fs.StringVar(&c.year, "year", "", "number-range interval: the fiscal year")
	c.fs.StringVar(&c.current, "current", "", "number-range interval: the last number given")
	c.fs.BoolVar(&c.external, "external", false, "number-range interval: numbers are given from outside")
	c.fs.BoolVar(&c.base, "base", false, "business-object show: without the extensions of other packages")
	c.node.register(c.fs)
	c.fs.StringVar(&c.format, "format", "", "service metadata: xml (the default) or json")
	c.fs.BoolVar(&c.withoutExtensions, "without-extensions", false, "service metadata: without the implementations of /TRBASE/ODATA_METADATA")
	c.fs.IntVar(&c.minutes, "minutes", 30, "trace authorizations start: how long the trace runs")
	c.fs.IntVar(&c.maxEntries, "max", 10_000, "trace authorizations start: the most checks it records")
	c.fs.StringVar(&c.serve.Addr, "addr", server.DefaultAddr, "serve: the address to listen on")
	c.fs.StringVar(&c.serve.TLSCert, "tls-cert", "", "serve: PEM file of the TLS certificate")
	c.fs.StringVar(&c.serve.TLSKey, "tls-key", "", "serve: PEM file of the TLS key")
	c.fs.DurationVar(&c.serve.ReadTimeout, "read-timeout", server.DefaultReadTimeout, "serve: time to read a request with its body")
	c.fs.DurationVar(&c.serve.WriteTimeout, "write-timeout", server.DefaultWriteTimeout, "serve: time to write a response")
	c.fs.DurationVar(&c.serve.ShutdownTimeout, "shutdown-timeout", server.DefaultShutdownTimeout, "serve: time running requests get on shutdown")
	c.fs.DurationVar(&c.sessions.IdleTimeout, "session-idle", kernel.DefaultSessionIdleTimeout, "serve: browser sessions end after this time without use")
	c.fs.DurationVar(&c.sessions.Lifetime, "session-lifetime", kernel.DefaultSessionLifetime, "serve: browser sessions end this long after the sign-in")
	c.fs.BoolVar(&c.sessions.InsecureCookie, "insecure-session-cookie", false, "serve: send the session cookie without TLS, for development only")
	c.fs.StringVar(&c.serve.Debug.Addr, "debug-addr", "", "serve: the address of the debug endpoints, e.g. 127.0.0.1:6060 (default: none)")
	c.fs.BoolVar(&c.pprof, "pprof", false, "serve: serve the profiles of net/http/pprof at --debug-addr")
	c.fs.BoolVar(&c.metrics, "metrics", false, "serve: serve the metrics in JSON at --debug-addr")
	maxSize := int64(model.DefaultMaxAssetSize)
	if env := os.Getenv("RT_MAX_ASSET_SIZE"); env != "" {
		n, err := strconv.ParseInt(env, 10, 64)
		if err != nil || n <= 0 {
			fmt.Fprintln(stderr, "error: RT_MAX_ASSET_SIZE must be a positive number of bytes")
			return exitUsage
		}
		maxSize = n
	}
	c.fs.Int64Var(&c.maxAssetSize, "max-asset-size", maxSize, "maximum size of one asset in bytes (default $RT_MAX_ASSET_SIZE or 16 MiB)")
	maxRead := int64(kernel.DefaultMaxAssetRead)
	if env := os.Getenv("RT_MAX_ASSET_READ"); env != "" {
		n, err := strconv.ParseInt(env, 10, 64)
		if err != nil || n <= 0 {
			fmt.Fprintln(stderr, "error: RT_MAX_ASSET_READ must be a positive number of bytes")
			return exitUsage
		}
		maxRead = n
	}
	c.fs.Int64Var(&c.maxAssetRead, "max-asset-read", maxRead, "largest asset in bytes that code loads into memory (default $RT_MAX_ASSET_READ or 16 MiB)")
	c.fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		c.fs.PrintDefaults()
	}
	pos, err := c.parse(args)
	c.set = map[string]bool{}
	c.fs.Visit(func(f *flag.Flag) { c.set[f.Name] = true })
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if len(pos) == 0 {
		c.fs.Usage()
		return exitUsage
	}
	if code, ok := c.dispatchLang(ctx, pos[0], pos[1:]); ok {
		return code
	}
	if pos[0] == "serve" {
		if err := c.serveConfig(nil).Validate(); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitUsage
		}
	}
	if c.db == "" {
		fmt.Fprintln(stderr, "error: no database; use --db or set RT_DATABASE")
		return exitUsage
	}
	k, err := kernel.Open(ctx, c.db)
	if err != nil {
		return c.fail(err)
	}
	defer k.Close()
	if c.maxAssetSize <= 0 {
		fmt.Fprintln(stderr, "error: --max-asset-size must be positive")
		return exitUsage
	}
	k.SetMaxAssetSize(c.maxAssetSize)
	sources, err := newSources()
	if err != nil {
		return c.fail(err)
	}
	k.SetSources(sources)
	if c.maxAssetRead <= 0 {
		fmt.Fprintln(stderr, "error: --max-asset-read must be positive")
		return exitUsage
	}
	k.SetMaxAssetRead(c.maxAssetRead)
	return c.dispatch(ctx, k, pos[0], pos[1:])
}

// serveConfig returns the configuration of rt serve with the debug
// endpoints of the flags and the token of $RT_DEBUG_TOKEN. Without the
// handler of the metrics, for validation before the kernel opens, a
// placeholder stands in for it.
func (c *cli) serveConfig(metrics http.Handler) server.Config {
	cfg := c.serve
	if c.pprof {
		cfg.Debug.Pprof = pprofhandler.Handler()
	}
	cfg.Debug.Token = os.Getenv("RT_DEBUG_TOKEN")
	if c.metrics {
		if metrics == nil {
			metrics = http.NotFoundHandler()
		}
		cfg.Debug.Metrics = metrics
	}
	return cfg
}

// parse accepts flags before, between and after positional arguments.
func (c *cli) parse(args []string) ([]string, error) {
	var pos []string
	for {
		if err := c.fs.Parse(args); err != nil {
			return nil, err
		}
		rest := c.fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

func (c *cli) need(args []string, n int, what string) bool {
	if len(args) != n && !(n < 0 && len(args) >= -n) {
		fmt.Fprintf(c.stderr, "usage: rt %s\n", what)
		return false
	}
	return true
}

func (c *cli) opts() kernel.Options {
	return kernel.Options{DryRun: c.dryRun, AllowDestructive: c.allowDestr, Confirm: c.yes, By: "cli"}
}

func (c *cli) dispatch(ctx context.Context, k *kernel.Kernel, cmd string, args []string) int {
	switch cmd {
	case "run":
		if (len(args) != 3 && len(args) != 4) || c.tenantID == "" {
			fmt.Fprintln(c.stderr, "usage: rt run <package> <class> <method> [arguments as JSON array] --tenant <id> [--lang code]")
			return exitUsage
		}
		return c.run(ctx, k, args)
	case "test":
		if !c.need(args, 1, "test <package|directory>") {
			return exitUsage
		}
		return c.test(ctx, k, args[0])
	case "init":
		if !c.need(args, 0, "init") {
			return exitUsage
		}
		p, err := k.Init(ctx, c.opts())
		if err != nil {
			return c.fail(err)
		}
		if code := c.printPlan(p); code != exitOK || c.dryRun {
			return code
		}
		return c.firstAdmin(ctx, k)
	case "plan":
		if !c.need(args, 1, "plan <package>") {
			return exitUsage
		}
		pkg, err := kernel.LoadDir(args[0])
		if err != nil {
			return c.fail(err)
		}
		p, err := k.Plan(ctx, pkg)
		if err != nil {
			return c.fail(err)
		}
		return c.printPlan(p)
	case "install":
		if c.lockFile != "" || slices.ContainsFunc(args, func(a string) bool { return source.IsAddress(a, k.SourceHosts()...) }) {
			return c.installSources(ctx, k, args)
		}
		if !c.need(args, -1, "install <package>...") {
			return exitUsage
		}
		var pkgs []*model.Package
		for _, a := range args {
			pkg, err := c.loadPackage(a)
			if err != nil {
				return c.fail(err)
			}
			pkgs = append(pkgs, pkg)
		}
		p, err := k.Install(ctx, pkgs, c.opts())
		if err != nil {
			return c.fail(err)
		}
		return c.printPlan(p)
	case "upgrade":
		if !c.need(args, 1, "upgrade <package>") {
			return exitUsage
		}
		if !isLocal(args[0]) {
			return c.upgradeSource(ctx, k, args[0])
		}
		pkg, err := c.loadPackage(args[0])
		if err != nil {
			return c.fail(err)
		}
		p, err := k.Upgrade(ctx, pkg, c.opts())
		if err != nil {
			return c.fail(err)
		}
		return c.printPlan(p)
	case "uninstall":
		if !c.need(args, 1, "uninstall <id>") {
			return exitUsage
		}
		p, err := k.Uninstall(ctx, model.PackageID(args[0]), c.opts())
		if err != nil {
			return c.fail(err)
		}
		return c.printPlan(p)
	case "list":
		return c.list(ctx, k)
	case "natives":
		if !c.need(args, 1, "natives list") || args[0] != "list" {
			return exitUsage
		}
		return c.natives(ctx, k)
	case "http":
		return c.http(ctx, k, args)
	case "implementation":
		return c.implementation(ctx, k, args)
	case "extension-point":
		return c.extensionPoint(ctx, k, args)
	case "business-object":
		return c.businessObject(ctx, k, args)
	case "service":
		return c.service(ctx, k, args)
	case "object-type":
		return c.objectType(ctx, k, args)
	case "object":
		return c.object(ctx, k, args)
	case "authorization-objects":
		return c.authorizationObjects(ctx, k, args)
	case "number-range":
		return c.numberRange(ctx, k, args)
	case "role":
		return c.role(ctx, k, args)
	case "activities":
		return c.activities(ctx, k, args)
	case "serve":
		if !c.need(args, 0, "serve [--addr :8080] [--tls-cert file --tls-key file]") {
			return exitUsage
		}
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		k.SetSessionSettings(c.sessions)
		if err := server.Run(ctx, c.serveConfig(k.MetricsHandler()), k.HTTPHandler()); err != nil {
			return c.fail(err)
		}
		return exitOK
	case "user":
		return c.user(ctx, k, args)
	case "session":
		return c.session(ctx, k, args)
	case "trace":
		return c.trace(ctx, k, args)
	case "outdated":
		if !c.need(args, 0, "outdated") {
			return exitUsage
		}
		return c.outdated(ctx, k)
	case "export":
		if len(args) != 1 || args[0] != "lock" {
			fmt.Fprintln(c.stderr, "usage: rt export lock [-o file]")
			return exitUsage
		}
		return c.exportLock(ctx, k)
	case "token":
		return c.token(ctx, k, args)
	case "effects":
		switch {
		case len(args) == 1 && args[0] == "list":
			return c.effects(ctx, k)
		case len(args) == 2 && args[0] == "retry":
			if err := k.RetryEffect(ctx, args[1]); err != nil {
				return c.fail(err)
			}
			fmt.Fprintf(c.stdout, "Effect %s ran.\n", args[1])
			return exitOK
		}
		fmt.Fprintln(c.stderr, "usage: rt effects list | rt effects retry <id>")
		return exitUsage
	case "show":
		if !c.need(args, 1, "show <object>") {
			return exitUsage
		}
		return c.show(ctx, k, args[0])
	case "check":
		d, err := k.Check(ctx)
		if err != nil {
			return c.fail(err)
		}
		holders, warnings, err := c.allHolders(ctx, k)
		if err != nil {
			return c.fail(err)
		}
		if c.asJSON {
			c.json(map[string]any{"discrepancies": append([]kernel.Discrepancy{}, d...), "allAuthorizations": holders, "warnings": warnings})
		} else {
			if len(d) == 0 {
				fmt.Fprintln(c.stdout, "Repository and database schema match.")
			}
			for _, x := range d {
				fmt.Fprintln(c.stdout, x)
			}
			c.printHolders(holders, warnings)
		}
		if len(d) > 0 {
			return exitCheck
		}
		return exitOK
	case "log":
		return c.log(ctx, k)
	case "tenant":
		return c.tenant(ctx, k, args)
	case "language":
		return c.language(ctx, k, args)
	case "asset":
		return c.asset(ctx, k, args)
	}
	fmt.Fprintf(c.stderr, "error: unknown command %q\n", cmd)
	c.fs.Usage()
	return exitUsage
}

func (c *cli) printPlan(p *plan.Plan) int {
	if c.asJSON {
		c.json(p)
		return exitOK
	}
	fmt.Fprint(c.stdout, p.Text())
	switch {
	case p.Executed:
		fmt.Fprintf(c.stdout, "\nExecuted (log %s).\n", p.LogID)
	case len(p.Changes) == 0:
		fmt.Fprintln(c.stdout, "\nNothing to do.")
	default:
		fmt.Fprintln(c.stdout, "\nDry run, nothing was changed.")
	}
	return exitOK
}

func joinIDs(ids []model.PackageID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = string(id)
	}
	return strings.Join(s, ", ")
}

func (c *cli) json(v any) {
	enc := json.NewEncoder(c.stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// fail prints err and returns the exit code for its class.
func (c *cli) fail(err error) int {
	fmt.Fprintln(c.stderr, "error: "+strings.ReplaceAll(err.Error(), "\n", "\n  "))
	var (
		v    *rterr.ValidationError
		dep  *rterr.DependencyError
		nc   *rterr.NameConflict
		dc   *rterr.DestructiveChange
		conf *rterr.ConfirmationRequired
		ee   *rterr.ExecError
		ml   *rterr.MissingLanguages
		anf  *rterr.AssetNotFound
		nsv  *rterr.NamespaceViolation
		ce   *rterr.CompileError
		kp   *rterr.KernelPackage
		ua   *rterr.UnsafeArchive
		ie   *rterr.IntegrityError
		io   *rterr.ImplementationOverlap
		nr   *rterr.NumberRangeError
	)
	switch {
	case errors.As(err, &nr) && nr.Kind == rterr.NumberRangeConfirmation:
		fmt.Fprintln(c.stderr, "hint: rerun with --yes")
		return exitNeedsPermit
	case errors.As(err, &nr) && nr.Kind == rterr.NumberRangeArgument:
		return exitInvalid
	case errors.As(err, &dc):
		fmt.Fprintln(c.stderr, "hint: rerun with --allow-destructive, or with --dry-run to see the plan")
		return exitNeedsPermit
	case errors.As(err, &conf) && strings.Contains(conf.Operation, "dependencies"):
		fmt.Fprintln(c.stderr, "hint: rerun with --upgrade-dependencies, or with --dry-run to see the plan")
		return exitNeedsPermit
	case errors.As(err, &conf):
		fmt.Fprintln(c.stderr, "hint: rerun with --yes, or with --dry-run to see the plan")
		return exitNeedsPermit
	case errors.As(err, &anf):
		return exitError
	case errors.As(err, &ml):
		fmt.Fprintln(c.stderr, "hint: add the languages with rt language add")
		return exitInvalid
	case errors.As(err, &v), errors.As(err, &dep), errors.As(err, &nc), errors.As(err, &nsv), errors.As(err, &ce), errors.As(err, &kp),
		errors.As(err, &ua), errors.As(err, &ie), errors.As(err, &io):
		return exitInvalid
	case errors.As(err, &ee):
		return exitExec
	case errors.Is(err, rterr.ErrNotInitialized):
		fmt.Fprintln(c.stderr, "hint: run rt init")
	}
	return exitError
}
