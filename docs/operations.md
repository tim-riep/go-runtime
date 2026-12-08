# Operations on packages

## Operations

All operations share one path: read the repository, compute the target schema, validate it as
a whole, diff, let the dialect plan the statements, and run them in one transaction with the
repository update and a log entry. On error everything is rolled back; the failure is logged
afterwards. With `DryRun` only the plan is returned.

- **Install**: packages given together are installed in dependency order in one transaction.
- **Upgrade**: compares the new version with the repository. Allowed without further options:
  new tables, new fields that are nullable or have a default, longer CHAR, new foreign keys,
  new fixed values, relaxing NOT NULL, changed defaults. Everything that removes or restricts
  (fields, tables, foreign keys, fixed values, shorter or different types, key changes, NOT
  NULL on existing fields, tenant flag) needs `AllowDestructive` and is marked
  `[DESTRUCTIVE]` in the plan. Changes that break another installed package are rejected
  regardless. A field may change its base type only where every database converts the
  stored values the same way: between `INT4`, `INT8` and `DEC` (rounding half away from
  zero), between `DATE` and `TIMESTAMP` (in UTC), between `CHAR` and `STRING`, and from any
  type but `BLOB` to `CHAR` or `STRING`, which store the canonical text. Other base type
  changes fail with the code `type-change`; add a new field instead.
- **Uninstall**: only if no installed package requires the package; needs `Confirm`. Removes
  its tables, domains and its extension fields in tables of other packages.
- **Check**: compares repository and database (tables, columns, types, nullability, defaults,
  keys, foreign keys, constraint names) and validates the repository, including all business objects and their extensions.

### Packages from GitHub

Packages come from directories, ZIP files or GitHub repositories, one package per repository
or several in directories of one:

```bash
rt install github.com/tim-riep/trdemofin@v1.2.0
rt install github.com/tim-riep/trdemootto@^1.0
rt install https://github.com/tim-riep/erp-packages/tree/v2.0.0/packages/TRDEMOFIN
rt upgrade TRDEMOFIN
rt outdated
```

- **Addresses** have the canonical form `github.com/<owner>/<repo>[/<dir>][@<spec>]`; URLs
  `https://github.com/<owner>/<repo>` and `…/tree/<ref>/<dir>` become that form. The spec is
  a version (the tag `v1.2.0` or `1.2.0`), a constraint in the syntax of manifests (`^1.0`,
  `>=1.2.0 <2.0.0`, highest matching tag, pre-releases only when the constraint names one), a
  full commit hash or, with `--allow-branch`, a branch. Without spec the highest stable version
  counts. A branch with `/` in its name is written after `@`.
- **Tags of packages in directories**: a repository that releases several packages tags
  each with the ID of the package in lower case as prefix, e.g. `trfrontend-v1.2.0` for
  `github.com/tim-riep/go-runtime/packages/TRFRONTEND`. For an address whose directory ends
  with a package ID only such tags count, as long as the repository has one; otherwise its
  tags without prefix do. `@1.2.0` and `@trfrontend-v1.2.0` name the same version.
- **Archives**: the asset `<ID>-<version>.zip` of the release of the tag comes first, the way
  for packages with a build step; with several package assets the last segment of the
  directory or `--package <ID>` chooses. Otherwise the archive of the commit counts, with
  the package at the root or in the directory; of a repository only the package entries
  (`manifest.json`, `schema/`, `src/`, `assets/`, `transformations/`, `objects/`) are taken, not
  README.md and the like. The manifest decides the ID, and its version must be that of the
  tag. Then the usual path follows: validation, namespace check, dependencies, compiling,
  plan, one transaction.
- **Dependencies**: a requirement may name a source, `{ "id": "TRDEMOFIN", "version": "^1.0",
  "source": "github.com/tim-riep/trdemofin" }`. A required package that is missing, or installed
  but too old, comes from its source at the highest version that every known constraint of
  the set and of the installed packages allows; a later constraint that excludes it is a
  conflict. Without source the package must be installed. Upgrades of installed packages need
  `--upgrade-dependencies`; the plan shows them first. Kernel packages never come from a
  source. Everything is resolved and downloaded into the cache before the plan is shown, and
  installed in one transaction in dependency order.
- **Confirmation**: with an address `rt install` shows the plan with all packages, sources,
  commits and hashes and asks; `--yes` confirms, `--dry-run` only shows it.
- **Origins** are kept in `/RT/PACKAGE_ORIGINS`: address, requested spec, the constraint of
  later upgrades (the requested constraint, else `^<version>`), tag, commit, asset, SHA-256 of
  the archive, time and who; `rt show <ID>` shows them. Packages from directories and ZIP files
  are local. `rt upgrade <ID>` chooses the highest version that the constraint and the
  requirements of the installed packages allow, `rt upgrade <ID>@<spec>` another one;
  `rt outdated` lists the installed, the highest matching and the latest version.
- **Integrity**: `--expect-sha256 <hash>` checks the archive of a single address. The commit
  and hash of every tag seen are kept in `/RT/SOURCE_TAGS`, also after uninstalling; a tag
  that points elsewhere later is rejected unless `--allow-retag`. `rt export lock -o rt.lock`
  writes the origins of all packages, `rt install --lock rt.lock` installs exactly these
  commits and archives elsewhere; local packages of a lock must be installed already.
- **Cache**: archives are kept by SHA-256 in `$RT_CACHE_DIR` (default the user cache
  directory, `go-runtime/`), API answers with their ETag beside them. A lock installs from the
  cache without network.
- **Access**: public repositories need nothing. `RT_GITHUB_TOKEN`, else `GITHUB_TOKEN`, gives a
  token for private repositories and higher rate limits; it goes only to the API, never to
  download hosts, and is never stored, logged or shown. `RT_GITHUB_URL` names a GitHub
  Enterprise Server (API at `<url>/api/v3`). `RT_SOURCE_HOSTS` lists the hosts requests and
  redirects may reach (default github.com, api.github.com, codeload.github.com and the
  download hosts), `RT_SOURCE_ALLOW` the owners or `owner/repo` that packages may come from,
  also as dependencies. Only HTTPS; requests time out after 30 seconds, downloads after 5
  minutes; 502, 503, 504 and network errors are retried three times; a reached rate limit is
  reported with the time of its reset.
- **Archives are data**: entries outside the package, absolute paths, links and other
  special files are rejected, and so are archives above 64 MiB, more than 256 MiB of files,
  files above 32 MiB (at least the asset limit) or more than 20 000 entries. Nothing of an
  archive is executed; its source files are compiled like any others.

### Dialect notes

- SQLite: every connection enforces foreign keys. Because `PRAGMA foreign_keys` has no effect
  inside a transaction, the kernel switches it off on a dedicated connection before a schema
  transaction and runs `PRAGMA foreign_key_check` before commit. Changes that `ALTER TABLE`
  cannot express rebuild the table (create, copy, drop, rename), keeping the fields of all
  extending packages.
  A key of one integer column is declared `INT`, not `INTEGER`, so it is no alias of the
  rowid and a null key is rejected as on PostgreSQL. Init to kernel version 24 rebuilds such
  tables of existing databases once; the plan and the dry run do not list these rebuilds.
- PostgreSQL: DDL is transactional, operations are serialized with an advisory lock, foreign
  keys are `DEFERRABLE INITIALLY IMMEDIATE`. The kernel uses the first schema of the
  `search_path`. pgx caches prepared statements on each connection; after a schema
  transaction the kernel's connections drop them before their next use, since they describe
  the old column types. A server whose database is changed by another process (for example
  the CLI) can see each cached statement that uses a changed column fail once per
  connection; pgx then prepares that statement again.
  `default_query_exec_mode=describe_exec` in the connection string avoids that, at the cost
  of a second round trip per statement.
- Sessions of code: on PostgreSQL every session has its own connection with a lock timeout
  (default 2 seconds), every statement runs in a savepoint and cursors are fetched in
  portions. On SQLite sessions begin their transactions deferred and read in parallel,
  but only one session of an execution writes at a time: a second writing session gets
  `/RT/SESSION_ERROR` at once instead of waiting for itself. `/TRDEMOOTTO/COMPANY_SYNC`, which
  updates companies in the default session and writes the audit log in another one, thus
  works on PostgreSQL and on SQLite only when no company needs an update.
