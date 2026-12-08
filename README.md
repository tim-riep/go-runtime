# go-runtime

`go-runtime` is a kernel written in Go that manages installable software packages and their
database structures on a single SQLite or PostgreSQL database. Applications embed it as a
library; the `rt` command line tool is a thin layer on top.

A package brings domains (technical types), tables with primary and foreign keys, and
extensions that add fields to tables of other packages. The kernel validates packages,
resolves their dependencies, plans the DDL for the target dialect and executes it in one
transaction together with its own bookkeeping.

## Concepts

- **Package**: a directory with a manifest and schema files. Its ID consists of upper-case
  letters and digits and starts with a letter, e.g. `TRBASE`, `TRDEMOFIN`, `TRDEMOOTTO`.
- **Kernel package**: a package embedded in the kernel binary (`kernelpkg/`), marked with
  `"kernelPackage": true` in its manifest and with the version of the kernel packages of the
  kernel. `rt init` installs it, a newer kernel upgrades it when it opens a database and
  compiles the packages that require it again; if that fails, the kernel does not start. It
  is never installed, upgraded or removed from outside, and only kernel packages have
  methods executed by kernel. Kernel packages are installed with the texts of the languages
  that are set up and get the texts of every language added later. `TRBASE` is the kernel
  package: base domains, data elements, the address structure, `/TRBASE/AUDIT_LOG` and the
  classes executed by kernel.
- **Ownership and namespace**: every object belongs to exactly one package, and its name
  starts with the namespace of that package: `/TRDEMOFIN/COMPANIES` belongs to `TRDEMOFIN`, even if
  `TRDEMOOTTO` extends it. The full name is used everywhere, in package files for definitions and
  references alike.
- **Domain**: base type, length, decimals and optional fixed values. Usable by the owning
  package and by every package that requires it directly or transitively.
- **Data element**: a domain with field labels in every language. A field references either a
  domain or a data element; fields without data element have no labels.
- **Table**: fields, a primary key, foreign keys and the mandatory attributes
  `tenantSpecific` and `dataClass`.
- **Extension**: additional fields and foreign keys for a table of a required package. Their
  names carry the namespace of the extending package, e.g. the column `/TRDEMOOTTO/OTTO_ID` in
  `/TRDEMOFIN/COMPANIES`. Extension fields are never key fields and must be nullable or have a
  default. Several packages can extend the same table without collisions. Fields and foreign
  keys declared by the table itself have no namespace.
- **Repository**: kernel tables that describe all installed objects, their owners and the
  physical layout. The repository, not database introspection, is the basis for every
  comparison. `Check` compares it with the actual schema and reports discrepancies.
- **Tenants**: the kernel table `/RT/TENANTS`. Tenant-specific tables get the field
  `/RT/TENANT` as first key field and a foreign key to the tenant table.
- **Languages**: the kernel table `/RT/LANGUAGES` lists the languages translatable texts may
  use. English always exists.
- **Asset repository**: a folder below `assets/` of a package with files (assets) and
  subfolders, such as images, stylesheets, fonts or print templates. It is identified by the
  package ID and its folder name, installed and removed with the package and read-only at
  runtime.
- **Business object**: a root table and dependent tables of a package as one object with
  operations, behavior and authorization; code changes its tables only with entity
  statements. A business object of the data class `configuration` or `runtimeConfiguration`
  maintains configuration.
- **Business object extension**: properties of fields, determinations, validations, actions
  and dependent tables that a package adds to a business object of a package it requires.
- **Structure**: named components without database table. A component has a data element, a
  domain, a structure or an array type. A structure is flat when all its components are
  elementary (data element or domain), otherwise deep. Every table is a flat structure as
  well: its fields without tenant field, keys and foreign keys.
- **Array type**: rows of a structure, table, data element or domain, optionally with a key.
- **Include**: an entry in the components of a structure or the fields of a table whose
  place is taken by all components of an included structure or table.
- **Structure extension**: additional components for a structure of a required package. They
  appear wherever the structure is used, including every table that includes it.
- **Extension point**: a place in the code of a package that other packages extend: a public
  interface, filter fields that select the implementations and whether one or all of them run.
- **Implementation**: a class of a package that implements the interface of an extension point
  of the package or of a required one, for the filter values it names. The kernel selects the
  active implementations when the code runs; the defining package does not know them.
- **Number range object**: numbers of a fixed length that the kernel gives from intervals,
  which every tenant maintains, without gaps or in blocks.
- **Object type**: a type of objects that a package defines, whose content is a structure of
  the package. Packages that require it ship objects of the type, e.g. descriptions of
  pages; the kernel checks them like every other object and keeps them read-only.

## Documentation

- [Package format](docs/package-format.md): the files of a package, the manifest, the object
  files and the base types.
- [Rules](docs/rules.md): names and namespaces, asset repositories, null and the empty string,
  data classes, texts, structures, authorization objects, roles, extension points, business
  objects, object types, number ranges and tenants.
- [Operations](docs/operations.md): install, upgrade, uninstall and check, packages from
  GitHub and notes on the dialects.
- [Source language](docs/code.md): code of packages and how the kernel runs it; the
  [language reference](docs/language.md) describes syntax, types and rules.
- [HTTP services](docs/http.md): service nodes, users and signing in, authorizations of
  requests, serving, logging and metrics.
- [Services over OData](docs/odata.md) and the [OData vocabulary](docs/odata-vocabulary.md)
  of the kernel.
- [User interface](docs/user-interface.md): the package TRFRONTEND, and the
  [vocabulary of the user interface](docs/frontend-vocabulary.md).
- [Command line](docs/cli.md): the commands of `rt`.
- Packages: [business partners](docs/trbp.md) and their [user interface](docs/trbpui.md),
  [general ledger](docs/trfin.md) and its [user interface](docs/trfinui.md).

## Package format

A package is a directory with a manifest and schema files. Every file is validated against
the JSON Schemas in [schemas](schemas). [docs/package-format.md](docs/package-format.md)
describes the files of a package, the manifest, domains, data elements, tables, extensions and
the other object files, and the base types.

## Rules

Names of objects of a package are `/<PACKAGE-ID>/<NAME>`; the loader checks namespaces on
import. [docs/rules.md](docs/rules.md) lists the rules for packages and their objects: names
and namespaces, asset repositories, null and the empty string, data classes, languages and
texts, structures and array types, authorization objects, roles, authorization checks,
extension points, business objects, object types and objects, number ranges and tenants.

## Operations

All operations share one path: read the repository, compute the target schema, validate it as
a whole, diff, let the dialect plan the statements, and run them in one transaction with the
repository update and a log entry. [docs/operations.md](docs/operations.md) describes
install, upgrade, uninstall and check, packages from GitHub and notes on the dialects.

## Source language

Packages contain code in the go-runtime language in `src/`: classes, interfaces,
exception and test classes, and includes. The [language reference](docs/language.md)
describes syntax, types and rules; its examples are compiled by the tests.
[docs/code.md](docs/code.md) shows an example, the compiler pipeline and how the kernel
compiles and runs the code of packages.

## HTTP services

A package offers endpoints over HTTP with service nodes. [docs/http.md](docs/http.md)
describes service nodes, users and signing in, authorizations of requests, requests,
serving with `rt serve`, and logging and metrics.

## Services over OData

A package offers entities of business objects and tables of configuration over OData with a
service in `schema/services/`. The kernel serves every service below
`/rt/odata/<package>/<service>/` with the node `/rt/odata` of its own and derives metadata,
queries with `$filter`, `$orderby`, `$top`, `$skip`, `$count`, `$select` and `$expand`,
changes through the transaction buffer and actions from the business objects, with the
authorizations of the business objects in SQL. Services are inactive after installation;
`rt service activate` switches them on. Packages annotate the metadata through the extension
point `/TRBASE/ODATA_METADATA`. [docs/odata.md](docs/odata.md) describes services, the
supported parts of OData and the use in a spreadsheet; [docs/odata-vocabulary.md](docs/odata-vocabulary.md)
the vocabulary `RT.Fields` of the kernel.

## User interface

The package `TRFRONTEND` in [packages/TRFRONTEND](packages/TRFRONTEND) brings the user
interface to the browser. [docs/user-interface.md](docs/user-interface.md) describes the
shell, the start page, the generic pages, apps and administration, how packages contribute,
and the way from an empty database to the shell with the example companies.

## Business partners

The package `TRBP` in [packages/TRBP](packages/TRBP) keeps business partners: persons and
organizations with roles, numbered from the number range `/TRBP/PARTNER` by the interval of
their grouping or given from outside for external groupings. Other packages ship partner roles
as objects of the type `/TRBP/PARTNER_ROLE`. [docs/trbp.md](docs/trbp.md) describes
the business objects, authorizations, roles and the service `/TRBP/PARTNER_SERVICE`. TRBP
has German texts, hence `rt language add de`. The package `TRBPUI` in
[packages/TRBPUI](packages/TRBPUI) brings the partners to the start page of TRFRONTEND
([docs/trbpui.md](docs/trbpui.md)).

```bash
rt language add de
rt install packages/TRBP --yes
rt number-range interval add /TRBP/PARTNER 01 --tenant ACME --from 1 --to 4999999999
rt service activate /TRBP/PARTNER_SERVICE
```

## General ledger

The package `TRFIN` in [packages/TRFIN](packages/TRFIN) is the general ledger. It requires
TRBP and brings its configuration and master data: currencies, charts of accounts
(operational and of countries), companies, ledgers with exactly one primary ledger, groups
of ledgers, document types, balance sheet structures, posting periods and the fiscal
calendar, the accounts of charts and companies, and the company data of customers and
suppliers as an extension of the business partner with the partner roles `/TRFIN/CUSTOMER`
and `/TRFIN/SUPPLIER`. Journal entries take numbers without gaps per company and fiscal year
and post to a ledger, a group of ledgers or the ledgers of their company, with totals per
period, running balances of customers and suppliers and the reclassification of their
opposite balances to alternative accounts; posted entries change only in their texts and are
reversed by entries with debit and credit swapped; open items of an account, customer or
supplier that sum up to zero are cleared, with a new posting or without, and clearings are
reset. The reports in `/TRFIN/REPORTS` give balances of accounts (by the operational or the
country chart) and of partners with carry-forward, open items at a key date by due date, the
balance sheet by a balance sheet structure, line items and a check of reclassifications, for
code and `rt run` and over the node `/trfin/reports` as JSON or as workbook;
`/TRFIN/LEDGER_RECONCILIATION` reconciles totals and running balances with the ledger entries,
and `/TRFIN/SAMPLE_DATA` sets up a tenant with sample data. [docs/trfin.md](docs/trfin.md)
describes the business objects, their rules, the posting, the reports, authorizations, roles,
the services `/TRFIN/CONFIGURATION_SERVICE`, `/TRFIN/MASTER_DATA_SERVICE` and
`/TRFIN/JOURNAL_ENTRY_SERVICE`, the node `/trfin/number-ranges` for the intervals of journal
entries and partners, and the sample data. The package `TRFINUI` in
[packages/TRFINUI](packages/TRFINUI) brings configuration, master data and journal entries to
the start page of TRFRONTEND, with remote apps for posting, clearing, the reports with
drill-down and export, and the number ranges ([docs/trfinui.md](docs/trfinui.md)); `make
trfinui` builds it into `packages/TRFINUI/dist/TRFINUI`.

```bash
rt install packages/TRFIN --yes
rt service activate /TRFIN/CONFIGURATION_SERVICE
rt service activate /TRFIN/MASTER_DATA_SERVICE
rt service activate /TRFIN/JOURNAL_ENTRY_SERVICE
rt http activate /trfin
rt number-range interval add /TRFIN/JOURNAL_ENTRY 01 --tenant ACME --subobject 1000 --year 2026 --from 1 --to 999999999
```

In a tenant without data of TRFIN, `rt run TRFIN /TRFIN/SAMPLE_DATA SETUP '[]' --tenant ACME
--user admin` sets up two companies, charts, ledgers, partners and journal entries of two
years instead of the interval above; `rt run TRFIN /TRFIN/REPORTS BALANCE_SHEET '[{"COMPANY":
"1000", "KEY_DATE": "2026-12-31"}]' --tenant ACME --user admin` shows their balance sheet.

## Library

```go
k, err := kernel.Open(ctx, "sqlite:app.db") // or "postgres://user@host/db"
if err != nil { ... }
defer k.Close()

if _, err := k.Init(ctx, kernel.Options{}); err != nil { ... }

fin, _ := kernel.LoadDir("examples/TRDEMOFIN") // TRBASE is a kernel package, installed by Init
p, err := k.Install(ctx, []*model.Package{fin}, kernel.Options{})
fmt.Print(p.Text())

_, err = k.Upgrade(ctx, newVersion, kernel.Options{DryRun: true})
var dc *rterr.DestructiveChange
if errors.As(err, &dc) { ... }

tenant, err := k.Tenants().Create(ctx, "ACME", model.Some("Acme Corp"))
discrepancies, err := k.Check(ctx)
```

Packages from sources go through `kernel.Config.Sources` (or `SetSources`) with
`source/github` or another implementation of `source.Source`: `ResolveSources` resolves a
`SourceRequest` with its dependencies, `ApplyResolution` installs it (with `DryRun` for the
plan), `UpgradeSource`, `Outdated`, `PackageOrigin`, `ExportLock`, `ParseLock` and
`ResolveLock` cover upgrades, listings and locks. `kernel.LoadZip` reads a ZIP file.

All errors are typed (package [rterr](rterr)) and can be inspected with `errors.As`.
Several problems found at once are returned as `rterr.List`. `kernel.LoadFS` reads a package
from any `fs.FS`. `Dialect().Encode` and `Decode` convert Go values to and from the stored
representation.

## Command line

```bash
go install github.com/tim-riep/go-runtime/cmd/rt@latest
```

[docs/cli.md](docs/cli.md) describes the releases of `rt` and of the packages and the
commands of `rt`.

## Development

```bash
go test ./...
```

```bash
RT_TEST_POSTGRES_DSN=postgres://localhost/go_runtime_test go test -p 1 -timeout 30m ./...
```

SQLite tests always run. PostgreSQL tests run when `RT_TEST_POSTGRES_DSN` is set; each test
works in its own schema that is dropped afterwards. The tests of `./kernel` run in parallel and
take about eight minutes against PostgreSQL with 4 CPUs, close to the default timeout of
`go test`, hence `-timeout 30m`, which `make test` passes as well. Against PostgreSQL at most
four of them run at once unless `-parallel` is given: each one opens connection pools of its
own and holds about seven connections, and the default `max_connections` of PostgreSQL is
100. More gain nothing. The generated DDL per dialect is compared
with golden files in `testdata/golden`; after an intended change, update them with:

```bash
go test ./internal/planner ./kernel ./lang/syntax -update
```

`.github/workflows/ci.yml` runs `go vet ./...` and `go test -timeout 40m ./...` against SQLite
and PostgreSQL on every push to a branch and on pull requests; its `lint` job checks gofmt
formatting, runs staticcheck and the check for banned terms described below.

### Repository checks

- **License headers.** `TestLicenseHeaders` in `internal/testutil` fails for every `.go` file
  that does not start with the Apache 2.0 header (any year in the copyright line) followed by
  an empty line. Hidden directories, `testdata`, `node_modules` and `dist` are skipped. It runs
  with the other tests.
- **Markdown links.** `TestMarkdownLinks` in `internal/testutil` fails for every relative link
  of a `.md` file whose file does not exist or, into a Markdown file, whose anchor names no
  heading. Anchors follow GitHub's rules; links and headings inside fenced code blocks and
  code spans are ignored, and links with a scheme are not checked. All broken links are
  reported together as `file:line: target`. The same directories are skipped as for the
  license headers.
- **gofmt.** `make lint` and the CI lint job fail when `gofmt -l` lists tracked Go files (plain
  gofmt, no -s); the pre-commit example checks the staged Go files.
- **staticcheck.** `make lint` runs
  `go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...` (with `GOTOOLCHAIN=auto` when the
  pinned version needs a newer Go than `go.mod`). `staticcheck.conf` keeps the default checks
  and allows dot imports of `lang/bytecode` only, whose opcode names read as an instruction
  set. A single exception is marked with `//lint:ignore <check> <reason>` on the line before;
  a check is not turned off for the whole repository without a documented reason. The pinned
  version is bumped deliberately, together with the fixes for new findings.
- **Banned terms.** The rules forbid the terminology of other vendors' enterprise software.
  The list of terms is kept outside the repository; `scripts/check-terms.sh` reads it from the
  file named by `RT_BANNED_TERMS_FILE` and prints a notice and succeeds when the variable is
  unset. A terms file inside the working tree is refused. The modes are `--all` (all tracked
  files, also `make check-terms`), `--staged` (staged content), `--range A..B` (files changed
  in the range and its commit messages) and `--message FILE` (a commit message, without `#`
  comment lines and the diff of `git commit -v`); they can be combined. The file lists one
  term per line, matched as a whole word, ignoring case; blank lines and lines starting with
  `#` are ignored, and a line `!text` drops every reported line (`file:line: text`) that
  contains `text`, for unavoidable uses such as identifiers of other libraries. The script
  exits 1 on matches and 2 on errors. In CI the list comes from the repository secret
  `RT_BANNED_TERMS`, and only the pushed range (for pull requests base to head) is checked;
  the step therefore runs even when gofmt or staticcheck failed, since a later push would not
  check that range again. Without the secret, as in forks, the step is skipped with a notice.
- **Hooks.** `scripts/pre-commit` checks the staged content for banned terms, runs `gofmt -l`
  on the staged Go files and the header test; `scripts/commit-msg` checks the message. They
  are examples and not installed automatically:

  ```bash
  ln -s ../../scripts/pre-commit .git/hooks/pre-commit
  ln -s ../../scripts/commit-msg .git/hooks/commit-msg
  # or both at once
  git config core.hooksPath scripts
  ```

The user interface of TRFRONTEND has tests of its own in `packages/TRFRONTEND/web`, which need
Node 22: `npm test` runs the unit tests and the components in Chromium, Firefox and WebKit,
`TRUI_PACKAGE=<TRUI directory or ZIP> npm run test:e2e` builds `rt`, sets up a database as in
[User interface](docs/user-interface.md#user-interface) and drives the shell in the three browsers with checks of
axe. A tag `trfrontend-v<version>` releases the package with
`.github/workflows/trfrontend-release.yml`. The remote apps of TRFINUI in
`packages/TRFINUI/web` have the same kinds of tests; their browser tests install TRFRONTEND,
TRBP, TRFIN, TRBPUI and TRFINUI with the sample data, post a journal entry, show the message
of a wrong account at its cell, clear an invoice with a payment and show, export and drill
down the balance sheet ([docs/trfinui.md](docs/trfinui.md#tests)).

## Not included yet

Stylesheets that include, import or read other stylesheets and documents, native methods
with network or file access, outgoing HTTP connections, responses streamed from code,
further ways of signing in, messages with texts per language, a
language server and a debugger, views, indexes beyond keys,
data migrations with custom logic, joins, `having` and `distinct` in code,
display properties of fields, translation packages
for objects of other packages, export, delivery or protection of configuration by data class, field and operation control per
instance, extensions of drafts and of services, assets uploaded at runtime or per tenant, extending asset repositories of
other packages, references to assets from other objects, compression of stored assets and image processing,
includes in extensions, derived roles with organizational levels, suggested values per application, groups of users and
external role sources, extension points of kernel packages for events of the kernel such as
sign-in or installation, implementations in local objects without package, implementations
called asynchronously after the commit, drafts of business
objects, `$batch`, `$search`, `$apply`, lambda operators, delta queries, media and OData
Version 2 in services, business objects in
`/TRBASE/REFLECTOR` and data migrations of business object tables that bypass their
behavior.

## License

Apache License 2.0, see [LICENSE](LICENSE).
