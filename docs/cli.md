# The rt command

## Command line

```bash
go install github.com/tim-riep/go-runtime/cmd/rt@latest
```

Each release `v<version>` of the repository also carries `rt` built for Linux, macOS and
Windows; a tag `v<version>` releases it with `.github/workflows/rt-release.yml`. The packages
in `packages/` have releases of their own: `trbp-v<version>`, `trfin-v<version>` and
`trbpui-v<version>` with `.github/workflows/package-release.yml`, `trfrontend-v<version>` and
`trfinui-v<version>`, which build a user interface, with workflows of their own. Their
requirements name their sources, so one address installs a package with what it needs:

```bash
rt install github.com/tim-riep/go-runtime/packages/TRFINUI@1.0.0
```

```bash
export RT_DATABASE=sqlite:app.db
rt init
rt language add de
rt install examples/TRDEMOFIN examples/TRDEMOOTTO
rt plan examples/upgrade/TRDEMOOTTO
rt upgrade examples/upgrade/TRDEMOOTTO
rt list
rt show /TRDEMOFIN/COMPANIES
rt check
rt install testdata/businessobjects/TRSET testdata/businessobjects/TRSETX
rt business-object list --data-class configuration
rt business-object show /TRSET/PARTNER
rt service list
rt service show /TRDEMOFIN/COMPANY_SERVICE
rt service activate /TRDEMOFIN/COMPANY_SERVICE
rt service metadata /TRDEMOFIN/COMPANY_SERVICE --lang de --format json
rt http configure /rt/odata --max-page-size 100
rt install testdata/objects/TRDEF testdata/objects/TRUSE
rt object-type list
rt object-type schema /TRDEF/VIEW > view.schema.json
rt object list /TRDEF/VIEW
rt object show /TRUSE/COMPANIES
rt show data-element:/TRBASE/COUNTRY
rt show /TRBASE/ADDRESS
rt show number-range:/TRDEMOFIN/JOURNAL_ENTRY
rt show /TRDEMOFIN/COMPANY_ARRAY --json
rt show /TRDEMOFIN/COMPANIES_ARCHIVE
rt asset repos
rt asset list TRDEMOFIN templates invoice
rt asset show TRDEMOFIN templates invoice/invoice.xsl
rt asset get TRDEMOFIN templates invoice/invoice.xsl --lang de -o invoice.xsl
rt tenant create ACME --description "Acme Corp"
rt tenant delete ACME --yes
rt uninstall TRDEMOOTTO --yes
rt log
```

```bash
rt fmt examples/TRDEMOORDER
rt fmt --check .
rt build examples/TRDEMOORDER
rt disasm examples/TRDEMOORDER /TRDEMOORDER/ORDER_RATING
rt install examples/TRDEMOORDER
rt install TRDEMOFIN-1.0.0.zip
rt tenant create ACME
rt run TRDEMOOTTO /TRDEMOOTTO/COMPANY_SYNC SYNC '["DE"]' --tenant ACME --user anna
rt run TRDEMOFIN /TRDEMOFIN/INVOICE_RENDERER RENDER '[{"INVOICE_ID":"R-1","COMPANY_ID":"C1","ISSUED_ON":"2026-11-07","NOTE":null,"REFERENCE":null,"TOTAL":"10.00","ITEMS":[]}]' --tenant ACME
rt test TRDEMOORDER
rt test examples/TRDEMOORDER
rt natives list
rt user create anna --tenant ACME
rt user tenant add anna BETA
rt user list
rt token create anna --label cli --expires 2027-01-31
rt token list anna
rt show authorization-object:/TRDEMOFIN/COMPANY
rt authorization-objects list TRDEMOFIN
rt activities list --lang de
rt user last-failed-check anna --tenant ACME
rt trace authorizations start anna --tenant ACME
rt init --admin root --tenant ACME < password.txt
rt role list --incomplete
rt role show /TRDEMOFIN/COMPANY_CLERK
rt role import operations.json
rt role export /LOCAL/OPERATIONS -o operations.json
rt role assign anna /LOCAL/OPERATIONS --tenant ACME --from 2027-01-01
rt user roles anna
rt user authorizations anna --tenant ACME --date 2027-01-15
rt role history --user anna
rt extension-point list TRDEMOFIN
rt extension-point show /TRDEMOFIN/COMPANY_CHECKS
rt business-object list TRDEMOFIN
rt business-object show /TRDEMOFIN/COMPANY
rt implementation deactivate /TRDEMOOTTO/COMPANY_CHECKS --tenant ACME
rt implementation history /TRDEMOOTTO/COMPANY_CHECKS
rt trace extension-points start anna --tenant ACME
rt http list TRDEMOFIN
rt http show /trdemofin/companies
rt http activate /trdemofin
rt serve --addr :8443 --tls-cert cert.pem --tls-key key.pem
rt effects list
rt gen natives testdata/lang/native/TRTEST --go-package nativetest -o types_gen.go
```

`fmt`, `build` and `disasm` work on package directories and need no database; `build`
and `disasm` look up the packages a package requires next to it, in a directory named
after their ID. `disasm` lists the bytecode of all functions, of a class or of one
method (`/TRDEMOORDER/ORDER_RATING.RATE`), with the source line before its instructions and
comments that name the called methods, classes, constants, types, transformations and
database statements. `run`
calls a public static method of an installed package for a tenant. `test` runs the test
classes of an installed package, or of a directory compiled against the installed
packages; every test method runs in a tenant of its own and leaves no rows.

Flags may appear anywhere: `--db`, `--dry-run`, `--allow-destructive`, `--yes`, `--json`,
`--description`, `--name`, `--lang`, `--tenant`, `-o`, `--max-asset-size`, `--max-asset-read`, `--label`,
`--expires`, `--package`, `--incomplete`, `--user`, `--from`, `--to`, `--date`, `--admin`, `--addr`, `--tls-cert`, `--tls-key`, `--read-timeout`, `--write-timeout`,
`--shutdown-timeout`, `--debug-addr`, `--pprof`, `--metrics`. Exit codes: 0 success, 2 usage, 3 validation or dependency error,
4 destructive change or confirmation required, 5 check found discrepancies, 6 execution
failed and was rolled back, 1 other errors.
