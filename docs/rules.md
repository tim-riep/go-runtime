# Rules for packages

## Rules

- Names of objects of a package are `/<PACKAGE-ID>/<NAME>`, where `<NAME>` consists of
  upper-case letters, digits and underscores and starts with a letter. Table, domain, data
  element and business object names are unique in the database; tables, structures and array types
  share one set of names, because a component of kind `structure` may name either. Names are always quoted in SQL.
- The loader checks namespaces on import, right after the JSON Schema check and before any
  object is built: definitions must carry the namespace of the package, references that of
  the package, of a package listed in its manifest, or the kernel's. All violations are
  reported together as `rterr.NamespaceViolation`, with file, JSON Pointer, the name found and
  the expected namespaces. Files that belong to no known object type are rejected as well.
  Every object type registers with the loader for this check.
- Names defined by packages are limited to 63 bytes and rejected when longer, never shortened.
- Generated names: `<TABLE>#PK`, `<TABLE>#FK#<KEY>`, `<TABLE>#CK#<FIELD>`. A generated name
  longer than 63 bytes keeps its first 52 bytes followed by `~` and 10 hex digits of the
  SHA-256 of the full name. The repository stores the generated names; `rt check` compares
  them. `#` and `~` cannot occur in object names.
- The kernel owns the namespace `/RT/`; the package ID `RT` is reserved.
- A foreign key references the complete primary key of its target, which must belong to the
  same package or a required one. Field types must match (same base type, CHAR not longer
  than the target, DEC with equal precision and scale).
- Kernel domains and the tenant table are available to every package. Other kernel tables
  can neither be referenced nor extended.

### Asset repositories

`assets/templates/asset.json` of `TRDEMOFIN`:

```json
{
  "description": { "en": "Finance print templates", "de": "Druckvorlagen Finanzen" },
  "folders": { "invoice": { "description": { "en": "Invoices", "de": "Rechnungen" } } },
  "files": {
    "invoice/invoice.xsl": {
      "languages": { "en": "invoice/invoice_en.xsl", "de": "invoice/invoice_de.xsl" }
    },
    "data/rates.dat": { "mimeType": "text/csv" }
  }
}
```

- The repository ID is the folder name: up to 32 lower-case letters, digits, `_` and `-`,
  starting with a letter. `web` of `TRBASE` and `web` of `TRDEMOFIN` are separate repositories.
  Repositories and assets are always addressed by package ID, repository ID and path.
- `description` (the label) is mandatory and needs English. `folders` adds descriptions and
  folders that may be missing on disk. `files` sets the media type, a description and
  language variants per path. Descriptions of folders and files may be `""`, which differs
  from no description.
- A path with `languages` is language-dependent. Its variant files are reachable only through
  that path; a file at the path itself is the language-independent version. Reading with a
  language takes the requested language, then English, then the language-independent version;
  without a language the language-independent version, then English. Variants in languages
  that are not set up are rejected like texts.
- Paths: segments of ASCII letters, digits, `.`, `_` and `-` that do not start with `.`, at
  most 100 bytes per segment and 255 bytes per path, no leading, trailing or double slashes,
  and no two paths that differ only in case.
- Rejected: files directly below `assets/`, folders without `asset.json`, entries in
  `asset.json` without file, and symbolic links anywhere in the package.
- The media type comes from a fixed table of extensions; unknown extensions give
  `application/octet-stream`. Files may have at most 16 MiB by default
  (`Kernel.SetMaxAssetSize`, `--max-asset-size`, `RT_MAX_ASSET_SIZE`).
- Contents are stored in the database in chunks of 256 KiB, addressed by their SHA-256 and
  stored once. Reading streams chunk by chunk. Upgrades compare hashes: new assets are added,
  changed ones replaced, removed ones dropped, and contents no longer referenced are deleted
  in the same transaction. Asset changes are listed one by one in the plan and are never
  destructive. `rt check` verifies every content against its hash.

Reading at runtime:

```go
r, err := k.OpenAsset(ctx, "TRDEMOFIN", "templates", "invoice/invoice.xsl", model.Some("de"))
defer r.Close()
info := r.Info() // MimeType, Size, ETag(), ModifiedAt, Language
io.Copy(w, r)    // r is an io.ReadSeeker

fsys, err := k.AssetFS(ctx, "TRDEMOFIN", "templates", model.Some("de")) // io/fs.FS for one language
tmpl, err := template.ParseFS(fsys, "mail/*.html")
```

`StatAsset`, `ListAssets`, `AssetExists` and `AssetRepositories` complete the API. Code
reads asset repositories with `/TRBASE/ASSET_REPOSITORY`; see the
[language reference](language.md#asset-repositories). Missing
assets return `rterr.AssetNotFound`, which matches `fs.ErrNotExist`.

### null and the empty string

`null` means "no value"; `""` is a value. The kernel keeps them apart in package files,
validation, repository, database, Go API, JSON and CLI and never converts one into the other.

- A field with `notNull: false` accepts `null` and `""` as different values; `notNull: true`
  rejects `null` but accepts `""`.
- Key fields reject `null` on both databases, also a single key of an integer type on SQLite
  (from kernel version 24).
- Domains of type CHAR and STRING may set `"allowEmpty": false` (default `true`); the kernel
  then adds a check that rejects `""`. Fixed values may be `""`, never `null`.
- Defaults have three cases, in domains and fields alike: no `default` attribute (no
  default), `"default": null` (the explicit default null) and `"default": ""` or another value.
  A field without own default takes the default of its domain. The DDL writes no DEFAULT,
  `DEFAULT NULL` or `DEFAULT '…'` accordingly, and the repository stores the kind. A default
  `null` on a `notNull` field is invalid.
- CHAR(n) is `VARCHAR(n)` in PostgreSQL and a length check in SQLite: values are neither
  padded nor trimmed, trailing spaces are kept.
- CHAR and STRING values cannot contain the character U+0000, on every database: writing one
  raises `/RT/CHECK_VIOLATION`, and defaults and fixed values with it are invalid. A value
  with U+0000 compared with a text field follows the rule that no stored text holds it (see
  the language reference).
- CHAR and STRING values are always valid UTF-8, on every database and in every layer:
  writing other bytes raises `/RT/CHECK_VIOLATION`, OData answers 400 for paths, system
  query options and bodies, natives returning such text raise `/RT/VALUE_ERROR`, and run
  arguments and JSON inputs are rejected. JSON with a lone surrogate escape such as
  `"\ud800"` is rejected too, because `encoding/json` would replace it by U+FFFD: nothing is
  ever replaced. The kernel never binds such a text in SQL: `=` matches nothing, `<>` every
  non-null value, `in` leaves it out, ordering is an error. Existing SQLite rows with such
  bytes are not migrated: they still read, keys and `=` do not reach them, and rewriting them
  raises `/RT/CHECK_VIOLATION`. Only diagnostic texts are repaired with U+FFFD: the texts
  passed to an exception and the messages of the kernel, so the exception keeps its class.
- Text columns compare in byte order on both databases: PostgreSQL columns have the
  collation `"C"`, as SQLite and Go compare. Comparisons, `order by`, indexes and
  authorization filters therefore give the same result everywhere. Kernel version 14
  changes the columns of existing databases.
- In Go, values that may be absent are `model.Optional[T]`; defaults are `model.Default`. JSON
  writes `null` for absent values, `""` for the empty string, and leaves out a default only if
  there is none. The CLI shows `<null>` and quoted strings.

### Data classes

| Class | Meaning |
|---|---|
| `configuration` | Defines the behavior of the application; set up once, rarely changed. |
| `application` | Master and transactional data of the running business. |
| `runtimeConfiguration` | Configuration maintained during operation, e.g. exchange rates. |
| `system` | Reserved for the kernel's native tables. |

Extensions inherit the class of their table. Changing a class on upgrade is not destructive
and needs no statements; the plan marks it with `[DATA CLASS]`. Databases created by the first
kernel version get the class `application` for all package tables when they are migrated, as
a provisional value until each package is applied again.

### Languages and texts

Language codes are ISO 639-1 codes in lower case. Texts of data elements and other objects are
stored in text tables per language. Installing a package with texts in a language that is not
set up fails with `rterr.MissingLanguages`, which names the missing languages. A language with
texts can only be removed with confirmation, which removes its texts as well.

### Structures and array types

- Component names are unique after all includes and extensions are resolved. A collision
  names both origins, e.g. `component CITY of /X/SITES collides with component CITY from
  include /TRBASE/ADDRESS`. `/RT/TENANT` is reserved and cannot be a component.
- Structures, tables and array types must not contain themselves, through any mix of
  includes, nested components, array components and row types. The error shows the full
  chain, e.g. `/X/A -> include /X/B -> component C /X/C -> row type /X/A`.
- Referenced objects belong to the own package, a required one or the kernel.
- Structures may include flat and deep structures and tables; tables include only flat ones.
  A structure extension that would make a structure deep is rejected when a table includes
  that structure.
- An included table brings only its fields, including the fields of its table extensions:
  not its tenant field, primary key, foreign keys or data class. Its key fields come without
  their NOT NULL, which follows from the key. The including table may use included columns
  in its primary key and foreign keys, and foreign keys may reference included key columns.
- Components of structure extensions follow the components of the structure, ordered by
  package. Structure extensions follow the rules of table extensions: names in the namespace
  of the extending package, nullable or with a default, no includes.
- `default` exists only for elementary components. A structure or array component with
  `notNull` is never null: new values start with an empty structure or array.
- Array keys consist of elementary top-level components of a structure or table row type.
- A change of a structure changes the columns of every table that includes it, in every
  package; the plan shows the structure, e.g. `add-column /TRDEMOFIN/COMPANIES.REGION (CHAR(80))
  via /TRBASE/ADDRESS`. A removed or narrowed component is destructive. A change that makes an
  object of another package invalid is rejected and names that object. Uninstalling a package
  removes its structures, array types and structure extensions with their columns, after
  confirmation.
- The repository stores structures, array types, extensions and includes, and for every
  column the include it comes from (`INCLUDE_NAME`) and the declaring structure or table
  (`SOURCE_NAME`) with origin `INCLUDE`. `rt check` compares the stored columns with the
  resolved includes.

`kernel.Structure` (and `rt show`) returns the resolved definition from package
[structure](../structure) with its uses: components in their final order with type, labels,
effective default and origin (declaring object, include chain, extending package); nested
structures and array types are resolved as well. Fields name the include and the source of
included columns.

### Authorization objects

An authorization object names the fields whose values grants will give, and with the field
`ACTIVITY` the activities that can be granted (`schema/authorization-objects/COMPANY.json` of
`TRDEMOFIN`):

```json
{
  "name": "/TRDEMOFIN/COMPANY",
  "texts": {
    "en": { "label": "Company master data", "description": "Reading and changing companies by company and country" },
    "de": { "label": "Stammdaten Firma" }
  },
  "fields": [
    { "name": "COMPANY_ID", "dataElement": "/TRDEMOFIN/COMPANY" },
    { "name": "COUNTRY", "dataElement": "/TRBASE/COUNTRY" },
    { "name": "ACTIVITY" }
  ],
  "activities": ["READ", "CREATE", "UPDATE", "DELETE", "EXPORT"]
}
```

- One to ten fields in a fixed order, with names of upper-case letters, digits and
  underscores, unique in the object. Each has a data element or a domain of the own or a
  required package, of the types `CHAR(n)`, `INT4`, `INT8`, `BOOL` or `UUID`: grants will
  give single values, ranges and patterns, which other types do not support well. Fixed
  values of the domain stay part of the field.
- `ACTIVITY` is the field of the kernel. It has neither data element nor domain; its type is
  the data element and domain `/RT/ACTIVITY`, `CHAR(16)` with the codes below as fixed
  values. With it, `activities` lists the activities that can be granted, at least one and
  none twice; without it, `activities` is not allowed. A field of its own named `ACTIVITY` is
  an error.
- A change of a data element or domain, also in another package, that gives a field another
  type than these is rejected and names the object and field.
- Upgrades may add fields and activities and change texts and order. Removing an object, a
  field or an activity and changing the data element, domain or type of a field are
  destructive, so grants of later versions stay valid; a longer `CHAR` is not destructive.
- Data elements and domains list the fields of authorization objects that use them.

| Activity | Meaning |
|---|---|
| `READ` | Display and read data |
| `CREATE` | Create new data |
| `UPDATE` | Change existing data |
| `DELETE` | Delete data |
| `EXECUTE` | Start a processing, evaluation or action |
| `APPROVE` | Approve or release in business terms |
| `REJECT` | Reject in business terms |
| `CANCEL` | Cancel or reverse a posted or completed transaction |
| `IMPORT` | Take over data from files or other systems |
| `EXPORT` | Download data or output it as a file |
| `PRINT` | Output and print |
| `SEND` | Transmit to third parties, e.g. by e-mail or interface |
| `ADMINISTER` | Maintain settings and administrative functions |

The list is closed; packages cannot add activities. Every activity has a label and an
explanation in English and German (`model.Activities`), and the kernel adds new ones at the
end without changing a code. A placeholder for all activities belongs to the grants of a
later version, not to the codes.

`kernel.AuthorizationObject`, `AuthorizationObjects` and `Activities` return the resolved
definitions from package [reflector](../reflector): per field the data element with its labels
in all languages set up, the domain, type, length and fixed values, and for `ACTIVITY` the
allowed activities with their texts. `rt show authorization-object:/TRDEMOFIN/COMPANY`,
`rt authorization-objects list [package]` and `rt activities list` show them, with `--json`
in the form of the reflector. Code reads them with `/TRBASE/REFLECTOR`.

### Roles

A role bundles authorizations on authorization objects (`schema/roles/COMPANY_CLERK.json` of
`TRDEMOFIN`):

```json
{
  "name": "/TRDEMOFIN/COMPANY_CLERK",
  "texts": { "en": { "label": "Company clerk" }, "de": { "label": "Sachbearbeitung Firma" } },
  "authorizations": [
    {
      "object": "/TRDEMOFIN/COMPANY",
      "fields": {
        "COMPANY_ID": [{ "pattern": "*" }],
        "COUNTRY": [{ "value": "DE" }, { "value": "AT" }, { "from": "PL", "to": "SK" }],
        "ACTIVITY": [{ "value": "READ" }, { "value": "UPDATE" }]
      }
    }
  ]
}
```

- An authorization names every field of its object; a missing field is an error, not a
  grant. Each field lists values (`{"value": v}`), ranges with both bounds included
  (`{"from": a, "to": b}`) and patterns: `*` for all values or a prefix followed by `*`
  (`DE*`). The entries of a field combine with or, the fields of an authorization with and,
  and several authorizations on the same object, in one role or several, with or.
- Values fit the type and length of the field: strings for `CHAR` and `UUID`, numbers for
  `INT4` and `INT8`, `true` or `false` for `BOOL`; with fixed values only those. Ranges and
  prefixes need `CHAR` or an integer type; ranges of `CHAR` compare code points, prefixes of
  integers their decimal digits. `ACTIVITY` takes allowed activities of the object or `*`,
  which includes activities the object allows later.
- `""` is a value where the domain allows it, and `*` includes it; a prefix never matches
  `""`. `null` is never granted.
- A composite role has `"roles"` instead of `"authorizations"`: single roles only, no
  composite roles and not `/RT/ALL_AUTHORIZATIONS`.
- Package roles reference objects and roles of the own and required packages. They are
  installed, upgraded and uninstalled with their package and must fit their objects then.
  When an upgrade of another package adds a field to an object or removes an activity,
  authorizations that no longer fit grant nothing until they are maintained; the plan lists
  them as `incomplete-authorization` before the commit. An operation that removes a role
  that is assigned is rejected.
- Local roles have the same format in the namespace `/LOCAL/` (the package ID `LOCAL` is
  reserved) and are maintained at runtime: `kernel.Roles().Create`, `Update`, `Import`,
  `Export`, `Delete`, and the `rt role` commands. They may use every installed object and
  role. Deleting one that is assigned or in a composite role needs a confirmation, which
  removes it from both. Uninstalling a package removes its roles from local composite roles,
  the authorizations on its objects from local roles and the assignments of its roles.

Roles are assigned to users per tenant, with an optional first and last day of validity
(`kernel.Roles().Assign`, `rt role assign`). A user gets roles only in tenants it works in;
when it loses the tenant, or the tenant is deleted, its assignments there go too. The same
role may be assigned several times, also with overlapping periods.

`/RT/ALL_AUTHORIZATIONS` is the role of the kernel for the first setup and emergencies. It
grants every authorization object with all values and every allowed activity, decided when
authorizations are evaluated: objects, fields and activities installed later are included,
nothing is stored and nothing can become incomplete. It is part of the kernel tables with
texts in English and German, written by `rt init` with the other kernel objects, and cannot
be changed or deleted, neither by commands, the library, imports nor packages, which cannot
use the namespace `/RT/`. The kernel checks it when it starts, after `rt init`, after every
operation on packages and when languages change; a missing or changed role, e.g. after
direct access to the database, is restored with its assignments kept and recorded as
`all-authorizations-restored`.

- It is assigned only with `rt role assign` (`RoleOptions.AllAuthorizations` in the library),
  never by packages, imports or composite roles.
- Every assignment, removal, restoration and sign-in of a user who has it is recorded in the
  history and written to the log at level warn with `audit=true`, whatever level the log is
  set to.
- Removing the last effective assignment, locking the last user who has it or taking the
  tenant of that user needs `--yes`, since nobody could administer everything afterwards.
  Failed logins lock a user only temporarily (see [Users and signing in](http.md#users-and-signing-in)),
  which needs no confirmation and is not audited.
- `rt check` lists the users who have it and warns when no active user has it today.
- `rt init --admin <user> --tenant <tenant>` creates a first user with it, with the password
  on standard input; `RT_ADMIN_USER`, `RT_ADMIN_TENANT` and `RT_ADMIN_PASSWORD` do the same,
  flags win. On a terminal of a database without users, `rt init` asks. A missing tenant is
  created.

TRBASE brings the authorization objects `/TRBASE/USER_ADMIN` (`USER_NAME`),
`/TRBASE/ROLE_ADMIN` (`ROLE_NAME`, also `IMPORT` and `EXPORT`) and
`/TRBASE/ROLE_ASSIGNMENT` (`ROLE_NAME`, `TENANT`) for the administration. Applications that
let their users administer call the library on behalf of an actor:
`k.Users().As(kernel.Actor{User: "rita", Tenant: "ACME"})` and `k.Roles().As(...)` check
every function with the actor's authorizations in the tenant first: creating needs
`CREATE`, changes, locks, passwords and tenants `UPDATE`, reading `READ`, deleting
`DELETE`; `List` and `Assignments` return only what the actor may read. A failed check
returns `*rterr.NotAuthorized`, which names the object and the activity but not the
authorizations; the history records the actor as who made the change. Without actor, as
on the command line, nothing is checked.

Every change of local roles and assignments, also those that operations on packages,
users and tenants make, is recorded in `/RT/ROLE_HISTORY` with who made it and the old and
new state; entries are never changed (`rt role history`).

`kernel.EffectiveAuthorizations(user, tenant, day)` returns the effective authorizations from
package [authorization](../authorization): the assignments valid on the day, composite roles
resolved, grouped by object with their origin, compiled for fast checks, and the
authorizations that are not effective. Locked users have none. Results are cached per user,
tenant and day until `/RT/AUTH_GENERATION` changes, which every relevant change increases in
its transaction; every call reads the counter, so that kernels on the same database see the
changes of each other at once.

### Authorization checks

Code checks authorizations with `check authorization` and `authorized`, also as filter in
`where` conditions (see the [language guide](language.md)); native methods with
`native.Context.Authorize`; the kernel checks service nodes and, with an actor, the
administration. An execution reads the effective authorizations of its user once, every
check after that runs in memory (`go test -bench Check ./authorization ./kernel`: about
0.1 µs per check). An execution without user fails every check; `rt run --user anna`
runs as a user, who must work in the tenant, and an unhandled `/RT/NOT_AUTHORIZED` ends
`rt run` with exit code 7 and shows the values of the check.

The kernel keeps the **last failed check** of every user and tenant in
`/RT/AUTH_LAST_FAILED`: the object, the values (`null` for `any`), where the check was made
(class, method and line of code, or the function of the kernel) and the grants of the user
on the object at that time. It is written after the execution ended, so a rollback keeps
it. Failed `authorized` expressions and filters are expected and not kept, and neither are
checks without user.

```bash
rt user last-failed-check anna --tenant ACME
```

An **authorization trace** records the checks of a user, in one tenant or in all, for a
time (default 30 minutes) and up to a number of entries (default 10 000): every check with
its result and place, every filter with the SQL condition the kernel made and the number of
rows the statement read or changed. A trace that is off costs nothing: whether one runs is
part of the cached effective authorizations.

```bash
rt trace authorizations start anna --tenant ACME --minutes 10
rt trace authorizations show anna
rt trace authorizations stop anna
```

Test methods set their own authorizations with `/TRBASE/TEST_AUTHORIZATIONS`, whatever
roles their user has; every test method starts without authorizations, and outside of
`rt test` the methods fail:

```
/TRBASE/TEST_AUTHORIZATIONS.GRANT("/TRDEMOFIN/COMPANY", ["COMPANY_ID=*", "COUNTRY=D*", "ACTIVITY=UPDATE"])
/TRBASE/TEST_AUTHORIZATIONS.GRANT_ROLE("/TRDEMOFIN/COMPANY_CLERK")
/TRBASE/TEST_AUTHORIZATIONS.GRANT_ALL()
/TRBASE/TEST_AUTHORIZATIONS.CLEAR()
```

The examples check as well: `/TRDEMOFIN/COMPANY_API` lists the companies the user may read,
`/TRDEMOFIN/COMPANY_INTAKE` creates only companies the user may create, and
`/TRDEMOOTTO/COMPANY_SYNC` needs `EXECUTE` on `/TRDEMOOTTO/SYNC` for the country.

### Extension points

An extension point lets other packages run code at a place of the own code, typed, filtered
and switchable per tenant. `TRDEMOFIN` defines `/TRDEMOFIN/COMPANY_CHECKS`
(`schema/extension-points/COMPANY_CHECKS.json`) on the interface of the same name:

```json
{
  "name": "/TRDEMOFIN/COMPANY_CHECKS",
  "description": { "en": "Checks when a company is created", "de": "Prüfungen beim Anlegen einer Company" },
  "interface": "/TRDEMOFIN/COMPANY_CHECKS",
  "use": "multiple",
  "filters": [{ "name": "COUNTRY", "dataElement": "/TRBASE/COUNTRY" }],
  "fallback": null
}
```

`TRDEMOOTTO` implements it for Germany and Austria
(`schema/extension-implementations/COMPANY_CHECKS.json`):

```json
{
  "name": "/TRDEMOOTTO/COMPANY_CHECKS",
  "description": { "en": "Companies wait for the OTTO sync" },
  "extensionPoint": "/TRDEMOFIN/COMPANY_CHECKS",
  "class": "/TRDEMOOTTO/COMPANY_CHECKS",
  "filters": { "COUNTRY": [{ "value": "DE" }, { "value": "AT" }] },
  "order": 100
}
```

and the behavior class `/TRDEMOFIN/COMPANY_BEHAVIOR` of the business object `/TRDEMOFIN/COMPANY`
runs it with `extension point /TRDEMOFIN/COMPANY_CHECKS filters COUNTRY = ...` when it adjusts
and validates new companies; see the [language reference](language.md#extension-points).

- **Extension point**: a name in the namespace of the package, unique among extension points,
  a description per language (English mandatory, at most 60 characters) and a `public`
  interface of the own package. `use` is `single`, exactly one implementation runs, or
  `multiple`, all matching active implementations run in their order. Up to five `filters`
  with a data element or a domain of the types of fields of authorization objects (`CHAR(n)`,
  `INT4`, `INT8`, `BOOL`, `UUID`). `fallback` names a class of the own package that implements
  the interface and runs when no implementation matches; `null` or no attribute is none.
  Without fallback, no matching implementation is a runtime error for `single`
  (`/RT/NO_IMPLEMENTATION`) and runs nothing for `multiple`. `commitAllowed` (default `false`)
  lets implementations commit or roll back the default session. `activation` is `tenant`
  (the default: implementations are switched globally and per tenant) or `global` for points
  the kernel runs without tenant, such as `/TRBASE/ODATA_METADATA`, whose implementations are
  switched only globally.
- **Implementation**: a name in the namespace of the implementing package, a description, the
  extension point, which belongs to the package or to a package it requires, a `public` class
  of the package with a public constructor without parameters that raises no checked
  exception, and per filter field values, ranges and patterns with the rules of roles: `*` for
  all values, every field given. `order` (default 0) orders the implementations of a
  `multiple` extension point; equal numbers are ordered by package ID and name. A package may
  bring several implementations of one extension point and implement its own ones. Extension
  points and implementations are names of their own: they may be called like the interface
  and the class, as in the example.
- **Checks on installation**: the interface exists, is an interface and public; the classes
  implement it with the constructor described; the values fit the fields; the methods suit
  the use (see the language reference). Two active implementations of a `single` extension
  point that match a common filter value are rejected, globally and in every tenant with
  settings of its own; the message names both and the values in which they overlap. Should two
  still match when the code runs, it raises `/RT/IMPLEMENTATION_CONFLICT` with both names.
- **No recompilation of the definer**: the kernel selects the implementations from a registry
  that every generation of code builds. Installing or removing an implementation compiles only
  its own package and starts a new generation. A change of the interface compiles every
  implementing package again through the requirements, and fails when a class no longer fits.
- **Upgrades**: new methods in the interface and changed texts are allowed; implementations then
  have to implement the new methods. The interface has no default methods: a package that wants
  to add methods later offers a `public open` class implementing the interface, which
  implementations extend, as `/TRDEMOFIN/COMPANY_CHECKS_BASE`. A new filter field needs a `default`
  (entries as in implementations) for implementations that do not name it. Removing an
  extension point or a filter field, changing the type of a field, switching between `single`
  and `multiple`, another interface and forbidding commits are destructive and need
  `AllowDestructive`; as always, a change that breaks an implementation of another package is
  rejected in any case.

**Activation.** Implementations are active after their installation.
`rt implementation deactivate|activate <name> [--tenant T]` (`k.Implementations().Deactivate`,
`Activate`) switch them globally or for a tenant, whose setting takes precedence over the global
one; `rt implementation reset <name> [--tenant T]` removes a setting. Activating an
implementation of a `single` extension point that overlaps with another active one is rejected.
The settings are runtime configuration in `/RT/IMPLEMENTATION_STATES` and the tenant-specific
`/RT/IMPLEMENTATION_TENANT_STATES`: upgrades keep them, removing the implementation or its
package and deleting the tenant remove them. Every change increases
`/RT/IMPLEMENTATION_GENERATION`; an execution reads it once, when it first runs an extension
point, so a change reaches every kernel on the database with its next execution, without a
restart. Every change, also installations and removals of implementations, is recorded in
`/RT/IMPLEMENTATION_HISTORY` (`rt implementation history [name]`).

**Description and trace.** `kernel.ExtensionPoint` and `ExtensionPoints` (from package
[reflector](../reflector), plus the activation and the code that runs an extension point),
`rt extension-point list [package]` and `rt extension-point show <name>` describe extension
points: interface, use, filters, fallback and the implementations with package, class, filter
values, order and activation globally and per tenant; `--json` gives the form of the reflector.
Code reads them with `/TRBASE/REFLECTOR`. `rt trace extension-points start|show|stop <user>
[--tenant T]` records for a time which implementations the extension points that a user runs
select and why: selected, inactive globally or in the tenant, a filter field that does not
match, or the fallback class.

**Extension points and `include ... if found`.** Both stay. Extension points are the
recommended way for business extensions: they are typed against an interface, filtered,
switchable per tenant and installed without compiling the defining package again.
`include ... if found` remains for code that belongs into the context of the including package
itself, such as members or statements that use its private parts.

### Business objects

A business object combines a root table and dependent tables of the own package, its
entities, into one object with fixed behavior. Code changes its tables only with entity
statements (see [docs/language.md](language.md)), which work in a transaction buffer
and go through a fixed save sequence. `TRDEMOFIN` defines `/TRDEMOFIN/COMPANY`
(`schema/business-objects/COMPANY.json`):

```json
{
  "name": "/TRDEMOFIN/COMPANY",
  "description": { "en": "Company", "de": "Firma" },
  "root": "/TRDEMOFIN/COMPANIES",
  "behaviorClass": "/TRDEMOFIN/COMPANY_BEHAVIOR",
  "entities": {
    "/TRDEMOFIN/COMPANIES": {
      "operations": ["create", "update", "delete"],
      "numbering": "external",
      "fields": { "NAME": { "mandatory": true }, "STATUS": { "readOnly": true } },
      "administrative": { "createdBy": "CREATED_BY", "createdAt": "CREATED_AT", "changedBy": "CHANGED_BY", "changedAt": "CHANGED_AT" },
      "etag": "CHANGED_AT",
      "determinations": [
        { "name": "SET_INITIAL_STATUS", "when": "modify", "on": ["create"] },
        { "name": "ADJUST", "when": "save", "on": ["create"] }
      ],
      "validations": [{ "name": "CHECK_COUNTRY", "on": ["create", "update"], "fields": ["COUNTRY"] }],
      "actions": [{ "name": "BLOCK", "parameter": "/TRDEMOFIN/BLOCK_REASON", "result": "self" }],
      "authorization": {
        "object": "/TRDEMOFIN/COMPANY",
        "fields": { "COMPANY_ID": "COMPANY_ID", "COUNTRY": "COUNTRY" },
        "activities": { "read": "READ", "create": "CREATE", "update": "UPDATE", "delete": "DELETE", "BLOCK": "UPDATE" }
      }
    },
    "/TRDEMOFIN/CONTACTS": { "parent": "/TRDEMOFIN/COMPANIES", "foreignKey": "COMPANY", "operations": ["create", "update", "delete"], "numbering": "uuid" },
    "/TRDEMOFIN/BANK_ACCOUNTS": { "parent": "/TRDEMOFIN/COMPANIES", "foreignKey": "COMPANY", "operations": ["create", "update", "delete"] }
  }
}
```

- Every entity is a table of the own package in at most one business object, all with the
  same tenant flag and the data class of the business object. Dependent entities name
  their `parent` and a `foreignKey` of their table that covers the key of the parent; they
  may not have fields `LINK` or `PARENT_LINK`, which link new instances in a statement.
- `numbering` is `external` (the caller gives the key, the default), `uuid` (the kernel
  gives the single key field of type `UUID`) or `late` for the root: `"lateNumbering":
  {"fields": ["DOCUMENT_NO"], "method": "ASSIGN_NUMBERS"}` names key fields, one of them
  `CHAR`, that a method of the behavior class gives when the instance is saved, e.g. from a
  number range. Until then a `CHAR` field the caller leaves out has the preliminary value
  `$<n>` and a number 0, and dependent instances take the key of their parent.
- `save` names a method of the behavior class that the root runs in the save sequence after
  the instances are written. It writes tables without business object, also with
  `update ... set A = A + x`, and the dependent entities with `"maintainedBy": "save"`, which
  have no operations and are read like other entities, also over OData; the kernel allows
  their writes only while the save method runs. Such an entity with an authorization of its
  own is read only where the user may read its parent instance as well, so ledger entries
  are checked with the ledger and with the journal entry they belong to.
- `fields` sets `readOnly`, `readOnlyOnUpdate` and `mandatory`; `administrative` names the
  fields the kernel fills when it saves (`createdAt`/`changedAt` TIMESTAMP, `createdBy`/
  `changedBy` text) and `etag` a TIMESTAMP, UUID or INT8 field for optimistic locking.
- `dataClass` is `configuration` or `runtimeConfiguration`; without it the business object
  holds application data. The behavior class is optional for a business object without
  determinations, validations and actions, the usual case for configuration.
- Determinations (`when`: `modify` or `save`) and validations name methods of the behavior
  class and trigger on operations, for `update` optionally only on some `fields`. Actions
  are `instance` (the default) or static, with an optional `parameter` structure, a `result`
  (`self` or a structure) and `modifies` (default `true`). An action of the root that
  creates an instance with late numbering names it in its result by a component `LINK`;
  over OData the answer has the final key in the components named like the key fields.
- `authorization` maps every field of the authorization object except `ACTIVITY` to a field
  of the entity, or to `*` when the entity does not check it, and every operation, `read`
  and every action to an activity. The root of a
  business object of application data needs one. A dependent entity without one takes that
  of the nearest parent entity with one: `read` with its activity for read, everything else
  with its activity for update.
- A new dependent instance with an authorization of its own is checked for `create` with
  the value of the field of the same name of its parent for every field of the
  authorization it leaves `null`. So a dependent entity can keep a copy of a field of its
  parent for its checks and the filters of `read`: TRBP copies the grouping of a business
  partner into its roles with a determination on modify, which runs after that check; the
  copy is `readOnly`, so callers cannot give another value.
- A business object of configuration without an authorization is checked with
  `/TRBASE/CONFIGURATION` of TRBASE: its field `BUSINESS_OBJECT` gets the name of the
  business object, `DATA_CLASS` its data class, `ACTIVITY` is `READ`, `CREATE`, `UPDATE` or
  `DELETE` for the operation, and `UPDATE` for actions.
- `extensible` lists the kinds of extensions other packages may make (`fieldProperties`,
  `determinations`, `validations`, `actions`, `entities`), for the business object and
  narrower per entity. Without it everything is allowed; `[]` allows nothing.
- In an upgrade new entities, actions, determinations and validations are allowed, and
  removed ones or stricter field properties as far as the code compiles again. A new root, a
  new parent, foreign key or numbering of an entity and removing the business object are
  destructive. A table that becomes an entity fails the upgrade with every place of code
  that still writes it.

Configuration is maintained the same way: `TRDEMOFIN` keeps its countries in the business object
`/TRDEMOFIN/COUNTRY` of the data class `configuration` without behavior class and authorization,
and the test package [testdata/businessobjects/TRSET](../testdata/businessobjects/TRSET) has
partners with their accounts. Code writes no table of a business object directly.

#### Extensions of business objects

A package extends a business object of a package it requires in
`schema/business-object-extensions/<NAME>.json`. `TRDEMOOTTO` extends `/TRDEMOFIN/COMPANY`:

```json
{
  "businessObject": "/TRDEMOFIN/COMPANY",
  "behaviorClass": "/TRDEMOOTTO/COMPANY_BEHAVIOR",
  "entities": {
    "/TRDEMOFIN/COMPANIES": {
      "fields": { "/TRDEMOOTTO/OTTO_ID": { "readOnly": true } },
      "determinations": [{ "name": "/TRDEMOOTTO/RESERVE_ID", "when": "save", "on": ["create"] }],
      "validations": [{ "name": "/TRDEMOOTTO/CHECK_MARKET", "on": ["create", "update"], "fields": ["COUNTRY"] }],
      "actions": [{ "name": "/TRDEMOOTTO/SYNC", "result": "self", "activity": "EXECUTE",
        "authorization": { "object": "/TRDEMOOTTO/MARKETPLACE", "fields": { "COUNTRY": "COUNTRY" } } }]
    },
    "/TRDEMOOTTO/COMPANY_CHANNELS": { "parent": "/TRDEMOFIN/COMPANIES", "foreignKey": "COMPANY",
      "operations": ["create", "update", "delete"], "numbering": "uuid" }
  }
}
```

- An extension sets field properties only for fields of its own package, from extensions of
  tables or of structures they include. It cannot change operations, numbering,
  administrative fields, ETag or authorization of the business object, nor replace or switch
  off behavior of other packages.
- Determinations, validations and actions carry the namespace of the extending package; the
  methods of its behavior class have their names without it (`RESERVE_ID`). Code runs an
  action of an extension with its full name: `execute /TRDEMOFIN/COMPANIES./TRDEMOOTTO/SYNC`.
- An action on an entity of the business object takes an `activity` of its authorization or
  of an `authorization` object of the extending package with fields of the entity.
- Dependent entities of the extending package follow the rules of entities, have the data
  class of the business object and take the authorization of their parent unless they have
  one. Deleting an instance deletes them with it.
- Code uses actions, entities and fields of an extension only when its package requires the
  extending package. In local mode the behavior class of an extension reads the whole
  business object but changes only fields of its own package and its own entities.
- Determinations of the business object run first, then those of the extensions by the
  level of the extending package (a package that requires another extending package comes
  after it) and package ID. Their changes trigger the others; each runs at most once per
  instance and save, in at most ten rounds. Validations run in the same order, all of them.
  Failures and messages carry the package in `ORIGIN`.
- The kernel finds the extensions in a registry per generation, so installing or removing
  one compiles the package of the business object only when the layout of its rows changes.
  A change of the business object that breaks an installed extension is rejected with a
  message that names it. A field that becomes `mandatory` leaves existing rows as they are
  and is checked when their instance is next saved.

`kernel.BusinessObject` and `BusinessObjects` (from package [reflector](../reflector), plus the
code that works on it), `rt business-object list [package] [--data-class C]` and `rt
business-object show <name> [--base]` describe business objects with their installed
extensions: entities as a tree with key, parent key, operations, numbering, fields with
type, texts and properties, behavior and authorization, each with the package it comes from;
`--base` leaves the extensions out and `--json` gives the form of the reflector.

### Object types and objects

A package defines an object type in `schema/object-types/<NAME>.json`:

```json
{ "name": "/TRDEF/VIEW", "description": { "en": "View" },
  "content": "/TRDEF/VIEW", "behavior": "/TRDEF/VIEW_BEHAVIOR" }
```

`content` is a structure of the package, flat or deep with nested structures and array
types. A package that requires the defining package directly, or the defining package
itself, ships objects in `objects/<DEFINING PACKAGE>/<TYPE WITHOUT NAMESPACE>/<NAME>.json`;
the name carries the namespace of the shipping package:

```json
{ "name": "/TRUSE/NOTES",
  "content": { "ENTITY": "/TRDEF/NOTES", "TEXTS": [{ "LANGUAGE": "en", "TITLE": "Notes" }],
               "COLUMNS": [{ "FIELD": "TITLE" }, { "FIELD": "BODY", "WIDTH": 20 }] } }
```

- The content has the format of `/TRBASE/JSON`: components by name, extension fields by their
  full name, `DEC` as string, fixed values by their name, `null` and `""` apart. Data
  elements, domains, fixed values, `notNull` and defaults apply as everywhere. The kernel
  stores the canonical form: every component in order, a missing optional component as
  `null`, a missing component with `notNull` with its default. Its SHA-256 is the hash.
- **References** are components with a data element of TRBASE that has the meaning of a
  reference: `/TRBASE/REF_PACKAGE`, `REF_BUSINESS_OBJECT`, `REF_ENTITY`, `REF_FIELD`,
  `REF_ACTION`, `REF_SERVICE`, `REF_ENTITY_SET`, `REF_ROLE`, `REF_HTTP_NODE`,
  `REF_ASSET_REPOSITORY` and `REF_OBJECT`. A field, an action, an entity set and an asset
  repository belong to the nearest entity (or business object), service or package in the
  same structure or one that encloses it; the type needs such a component in scope. A data
  element of the package with the domain `/TRBASE/REF_OBJECT` and `"objectType"` refers to
  objects of that type. References take part in the namespace check of the import, must name
  existing objects of the package or of packages it requires, and keep them from being
  removed by an upgrade; `rt show` lists the objects that use an object.
- **Texts** are arrays whose rows include `/TRBASE/TEXT_LANGUAGE` and have the unique key
  `LANGUAGE`. English is mandatory and other languages must be set up, as for all texts.
- Types of the repository and of the same installation are known. An object whose type, or
  whose folder, is unknown is rejected, so is an object of a type whose package is not
  required.
- When an upgrade changes the content structure, every installed object of the type must
  fit the new structure, or the upgrade fails with the name of the object and its package.
- Objects are not tenant-specific and read-only at runtime. Code reads them with
  `/TRBASE/OBJECTS` (see the [language](language.md#objects-of-package-defined-types)).
- The **behavior class** implements `/TRBASE/OBJECT_TYPE_BEHAVIOR`. In the transaction of an
  installation, upgrade or removal, after the repository holds the new objects, the kernel
  calls `CHECK` and then `CHANGED` once per type with all changed objects of the type
  (`CREATED`, `CHANGED`, `DELETED` with the old and new hash), types in the dependency order
  of their packages. Both run in an execution that only reads, without tenant and user, for
  at most `Config.ObjectBehaviorTimeout` (5 seconds). `CHECK` returns messages: an error, or
  an exception of either method, rejects the operation; warnings appear in its plan as
  `object-message`. A dry run does not call them. Combining several objects that refer to
  the same target is up to the defining package.
- `rt object-type list|show|schema`, `rt object list <type> [package]` and `rt object show
  <name>` describe types and objects; `rt object-type schema` writes a JSON Schema of the
  object files for editors. `rt show` lists the objects that refer to an object.

### Number ranges

A number range object (`schema/number-ranges/JOURNAL_ENTRY.json`) describes numbers that the
kernel gives from intervals:

```json
{
  "name": "/TRDEMOFIN/JOURNAL_ENTRY",
  "texts": { "en": { "label": "Journal entries" }, "de": { "label": "Belege" } },
  "length": 10,
  "subobject": { "name": "COMPANY", "dataElement": "/TRDEMOFIN/COMPANY" },
  "perFiscalYear": true,
  "buffering": { "mode": "none" },
  "warningPercent": 90
}
```

- `length` is 1 to 20 digits; numbers are text with leading zeros. `subobject` (optional) is a
  field of type `CHAR(n)`, `INT4` or `INT8` whose values divide the intervals, such as a
  company; `perFiscalYear` divides them by year as well.
- `buffering` `none` gives numbers without gaps in the transaction of the execution: a
  number counts as used with the commit, a rollback returns it, and executions on the same
  interval wait for each other (PostgreSQL holds the lock of the row of the interval until
  the commit, SQLite has one writer). `buffered` with a `blockSize` reserves blocks per
  process in a transaction of their own; numbers of a block that a restart loses leave gaps.
  Under SQLite an execution that has already written or has a transaction open, and every
  execution in tests, gives buffered numbers in its transaction instead.
- When an interval reaches `warningPercent` (default 90), the kernel logs a warning once; an
  interval that gave its last number raises `/TRBASE/NUMBER_RANGE_EXHAUSTED`.
- Upgrades may make numbers longer and change texts, buffering and the warning. A shorter
  length, another subobject and another division by year are destructive and remove the
  intervals of the object in all tenants, as removing the object does.

**Intervals** are runtime configuration of each tenant in `/RT/NUMBER_RANGE_INTERVALS`: an
ID of two characters `A-Z0-9`, the value of the subobject (`null` for objects without one,
`""` is a value), the fiscal year, the from and to number, the current number and whether
numbers come from outside (`external`). Intervals of the same subobject and year do not
overlap. The kernel gives the numbers of internal intervals and only checks those of external
ones. Moving the current number back and deleting an interval that gave numbers need a
confirmation, are logged with `audit=true` and recorded with every other change in
`/RT/NUMBER_RANGE_HISTORY`.

```bash
rt number-range list TRDEMOFIN
rt number-range interval add /TRDEMOFIN/JOURNAL_ENTRY 01 --tenant ACME --subobject 1000 --year 2026 --from 1 --to 999999999
rt number-range interval list /TRDEMOFIN/JOURNAL_ENTRY --tenant ACME
rt number-range interval change /TRDEMOFIN/JOURNAL_ENTRY 01 --tenant ACME --subobject 1000 --year 2026 --from 1 --to 999999999 --current 41 --yes
rt number-range history --tenant ACME
```

The library offers the same with `k.AddNumberInterval`, `ChangeNumberInterval`,
`DeleteNumberInterval`, `NumberIntervals` and `NumberRangeHistory`, with an `Actor` for the
checks of `/TRBASE/NUMBER_RANGE` (`NUMBER_RANGE_OBJECT`, `ACTIVITY`). Code maintains intervals
with `/TRBASE/NUMBER_RANGE_ADMINISTRATION` and gives numbers with `/TRBASE/NUMBER_RANGE`; see the
[language reference](language.md#number-ranges).

### Tenants

For a table with `tenantSpecific: true` the kernel

- adds `/RT/TENANT` as first field and first key field,
- adds a foreign key from it to `/RT/TENANTS`,
- prepends the tenant field to every foreign key to another tenant-specific table, so a row
  can never reference data of another tenant.

Foreign keys from tenant-specific to shared tables run without the tenant field. Foreign keys
from shared to tenant-specific tables are rejected. Extensions inherit the flag of their
table; changing the flag of an existing table is destructive.

The tenant key is `CHAR(16)` of upper-case letters, digits and underscores: short, because it
is part of every key of every tenant-specific table, readable in logs and on the command line,
and stable across databases. A tenant with data cannot be deleted through a plain `DELETE`.
`Tenants().Delete` with confirmation removes its rows from all tenant-specific tables in
dependency order first.
