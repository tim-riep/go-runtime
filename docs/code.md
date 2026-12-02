# Code of packages

## Source language

Packages contain code in the go-runtime language in `src/`: classes, interfaces,
exception and test classes, and includes. The [language reference](language.md)
describes syntax, types and rules; its examples are compiled by the tests. The example
package [TRDEMOORDER](../examples/TRDEMOORDER) shows classes, an interface, schema types (a
structure, a table used as structure, an array type with a unique key and a domain with
fixed values as enum), an exception class, a test class and both kinds of includes.

```
public class /TRDEMOORDER/ORDER_RATING implements /TRDEMOORDER/RATER

  public constant LIMIT: DEC(15,2) = 1000.00
  private attribute HISTORY: array of /TRDEMOORDER/ORDER_INFO

  public method RATE(order: /TRDEMOORDER/ORDER_INFO) returns /TRDEMOORDER/RATING raises /TRDEMOORDER/INVALID_ORDER
    var note = order.NOTE default ""
    HISTORY.APPEND(order)
    if order.AMOUNT > LIMIT
      return /TRDEMOORDER/RATING.HIGH
    end
    return /TRDEMOORDER/RATING.NORMAL
  end

end
```

The pipeline needs no database: `lang/syntax` (lexer, parser, canonical printer),
`lang/types` (checker with null checks along the control flow, checked exceptions and
includes), `lang/compile` (layouts and typed stack instructions), `lang/bytecode` (the
program and its binary encoding with format version), `vm` (the machine with limits) and
`lang/build`, which reads a package directory and runs all of them.

### Code in the kernel

- Installing and upgrading a package compile its code after the schema check and before
  the commit; dry runs and `rt plan` compile too. A compile error or a file that is not
  in canonical form stops the operation, and the error names package, file, line, column
  and code. Sources and bytecode are stored in the kernel tables `/RT/SOURCES` and
  `/RT/BYTECODE`, which are the only source of later compilations.
- Code uses types, classes, interfaces and includes of the packages it requires, and
  `include ... if found` of any package. Compiled programs refer to classes and methods
  of other packages by direct indexes and offsets, so the kernel compiles a package again
  in the same transaction when a package it requires, a package with an include it names
  or an object it uses changes. The plan shows these steps as `compile-package` with the
  reason, such as `compile-package TRDEMOOTTO (requires TRDEMOFIN)`. Implementations of extension
  points need no compilation of the package that defines the extension point.
- `/RT/CODE_USES` records every reference of code with package, file and line;
  `rt show /TRDEMOFIN/COMPANIES` lists them, and `rt show class:/TRDEMOFIN/COMPANY_SERVICE` shows a
  class. `/RT/CODE_INCLUDES` keeps the includes, also those not found.
- Every change of code starts a new generation in `/RT/CODE_GENERATION`. An execution
  uses the generation that was current when it started until its end; the next one
  loads the new code. A kernel with another bytecode format compiles all packages again
  when it opens the database.
- Code reads and writes tables with `select`, `insert`, `update` and `delete`, always
  restricted to the tenant of the execution, and controls transactions over several
  sessions; see the [language reference](language.md#database-access). Tables of
  business objects change only with entity statements. The example packages show it:
  `TRDEMOFIN` reads companies in `/TRDEMOFIN/COMPANY_SERVICE` and changes them through the business
  object `/TRDEMOFIN/COMPANY`, and `TRDEMOOTTO` syncs them in `/TRDEMOOTTO/COMPANY_SYNC`, writes `/TRBASE/AUDIT_LOG` in a session
  of its own and checks new companies of `TRDEMOFIN` through the extension point
  `/TRDEMOFIN/COMPANY_CHECKS`.

- Kernel packages contain methods executed by kernel: Go functions registered in the
  package `native` with the signature they implement, which the compiler checks against
  the declaration. Values cross the boundary as Go types (`model.Optional` for optional
  values, `dec.Dec` for `DEC`, generated structs from `rt gen natives` for structures);
  declared exceptions are raised with `native.Raise`, other errors and panics become
  `/RT/NATIVE_ERROR`. Native methods run under the time limit of the execution, declare
  capabilities such as `clock` that packages must list in their manifest, and register
  effects outside that run after the commit of their session; failed effects are kept in
  `/RT/EFFECT_FAILURES`. `rt natives list` shows the registered methods. TRBASE brings
  XSLT, assets, clock, UUID and hash methods; see the
  [language reference](language.md#methods-executed-by-kernel).
- Transformations are XSLT stylesheets of packages, compiled with
  [go-xslt](https://github.com/tim-riep/go-xslt) on installation and kept compiled per
  generation. `transform value using /TRDEMOFIN/INVOICE_HTML parameters LANG = "de"` runs one on
  XML or on a value in a canonical XML format, and `into T` reads the result back; see the
  [language reference](language.md#transformations). `TRDEMOFIN` renders invoices with
  `/TRDEMOFIN/INVOICE_HTML`, imports orders with `/TRDEMOFIN/ORDER_IMPORT` into the table
  `/TRDEMOFIN/ORDERS` and renders a print template of its asset repository with
  `/TRBASE/XSLT_UTILITIES` and `/TRBASE/XSLT_STYLESHEET`.
- TRBASE reads and writes zip archives (`/TRBASE/ZIP_ARCHIVE`), gzip data (`/TRBASE/GZIP`)
  and workbooks in xlsx format, cell by cell with `/TRBASE/XLSX_WORKBOOK` and as whole
  arrays with the native transformation `/TRBASE/XLSX`, which matches columns by the
  headings of the data elements in all languages and reports all values that do not fit
  at once. Limits against archives that unpack to far more than they claim are measured
  while unpacking and set with `kernel.Config.Formats`; see the
  [language reference](language.md#xlsx). `TRDEMOFIN` exports its companies with
  `/TRDEMOFIN/COMPANY_FILES` as workbook in a zip archive with an invoice and imports them
  again, from code and through the nodes `/trdemofin/companies/export` and
  `/trdemofin/companies/import`:

  ```bash
  rt run TRDEMOFIN /TRDEMOFIN/COMPANY_FILES EXPORT '["2026-11-08"]' --tenant ACME --user anna | jq -r . | base64 -d > companies.zip
  rt run TRDEMOFIN /TRDEMOFIN/COMPANY_FILES IMPORT "[\"$(base64 < companies.zip | tr -d '\n')\"]" --tenant ACME --user anna
  ```

```go
out, err := k.Run(ctx, kernel.ExecOptions{Tenant: "ACME"}, "/TRDEMOOTTO/COMPANY_SYNC", "SYNC",
	[]json.RawMessage{json.RawMessage(`"DE"`)})
results, err := k.Test(ctx, "TRDEMOFIN", nil, kernel.ExecOptions{})
```
