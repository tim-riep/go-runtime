# The user interface

## User interface

The package `TRFRONTEND` in [packages/TRFRONTEND](../packages/TRFRONTEND) brings the user
interface to the browser, built with the components of
[TRUI](https://github.com/tim-riep/trui):

- a **shell** at `/trfrontend/` with sign-in over browser sessions (`/rt/session`), a header
  with search over the apps, a switch between spaces and a user menu for language, tenant,
  theme, density and signing out;
- a **start page** of the spaces of the roles of the user: pages and their sections as groups
  of tiles, metric tiles that count entities of a service with the authorizations of the user;
- **generic list and detail pages** for apps of the kind `LIST`, driven by the metadata of
  the service and the UI annotations of packages; tables of dependent entities on a detail
  page follow their navigation to an entity set or, for a contained navigation (dependent
  entities that an extension adds to a business object and the service offers without an
  entity set), the path below the parent, e.g. `Partners('1')/TRFIN_CUSTOMER_COMPANIES`:
  their rows are created, opened, changed and deleted there with the annotations of their
  type and the capabilities that the `NavigationRestrictions` of the parent set state;
- **apps** of the kinds `PAGE` (a page of a service node in the content area), `REMOTE` (a
  module loaded with Module Federation that shares React and TRUI with the shell) and `URL`;
- **administration**: apps for local apps, tiles, app collections, pages, spaces and role
  contents, and a role page for local roles and role assignments, for the role
  `/TRFRONTEND/ADMINISTRATOR`.

Packages contribute through the object types of TRFRONTEND: `/TRFRONTEND/APP`, `TILE`,
`APP_COLLECTION`, `PAGE`, `SPACE`, `ROLE_CONTENT` (which collections and spaces a role gets)
and `UI_ANNOTATIONS` (columns, filters, sections and field groups of an entity, which other
packages extend). [docs/frontend-vocabulary.md](frontend-vocabulary.md) describes the
annotations in the metadata. Administrators add local entries under `/LOCAL/` in the
administration apps or copy shipped ones.

The module of a `REMOTE` app exports a React component as default. Since TRFRONTEND 1.1.0 it
gets, besides the parameters of the app in `params`, the `context` of the shell:

| Member | Meaning |
|---|---|
| `odata(service)` | the OData client of the shell for a service, by its name such as `/TRFIN/JOURNAL_ENTRY_SERVICE` or by its URL, with the CSRF token and the language of the session |
| `fetchJSON(path, init)` | a JSON request to a node, e.g. `/trfin/reports/balances` with `{ body: {...} }` (`POST` with a body, else `GET`, or `init.method`), with the CSRF token for changes; failures throw an error with `status`, `code` and the message of the answer |
| `download(path, init)` | requests a file the same way and saves it in the browser under the name of `Content-Disposition`, e.g. `/trfin/reports/balances?format=xlsx` with `{ body: {...} }`; it resolves with the file name and throws like `fetchJSON` |
| `navigate(app, params, entity)` | opens another app of the user with parameters; a list app opens at an entity given by its path in the service, such as `JournalEntries(COMPANY='1000',FISCAL_YEAR=2026,DOCUMENT_NO='0000000001')` from `odata(service).entityPath(set, key)` |
| `language` | the language of the session |
| `notify(message, tone)` | shows a toast, by default of the tone `information` |

An answer 401 to either kind of request leads to the sign-in. Remotes share React and TRUI
0.2 with the shell and render without a provider of their own.

From an empty database to the shell with the example companies, in the directory of the
repository (Node 22 builds the user interface):

```bash
export RT_DATABASE=sqlite:rt.db
rt init --admin admin --tenant ACME
rt language add de
make trfrontend
rt install packages/TRFRONTEND/dist/TRFRONTEND examples/TRDEMOFIN examples/TRDEMOOTTO examples/TRDEMOFINUI examples/TRDEMOOTTOUI --yes
rt http activate /trui
rt http activate /trfrontend
rt service activate /TRDEMOFIN/COMPANY_SERVICE
rt service activate /TRFRONTEND/CONFIGURATION_SERVICE
rt user create clara --tenant ACME
rt role assign clara /TRFRONTEND/USER --tenant ACME
rt role assign clara /TRDEMOFIN/COMPANY_CLERK --tenant ACME
rt role assign clara /TRDEMOFIN/COMPANY_ADMIN --tenant ACME
rt role assign clara /TRDEMOFIN/ODATA_USER --tenant ACME
rt role assign admin /TRFRONTEND/ADMINISTRATOR --tenant ACME
rt run TRDEMOFIN /TRDEMOFIN/COMPANY_SERVICE ADD_COUNTRY '["DE", "Germany"]' --tenant ACME --user admin
rt serve --insecure-session-cookie
```

`rt init` and `rt user create` read the passwords from standard input; the examples have
German texts, hence `rt language add de`. `/TRDEMOFIN/COMPANY_CLERK` gives clara the start page
of companies, `/TRDEMOFIN/COMPANY_ADMIN` lets her create them. `rt install` of TRFRONTEND brings
TRUI from GitHub along, since the manifest names its
source. Instead of `make trfrontend`, a release of TRFRONTEND installs directly:
`rt install github.com/tim-riep/go-runtime/packages/TRFRONTEND@1.0.2`. Then open
`http://localhost:8080/trfrontend/` and sign in as `clara` or `admin`.
`--insecure-session-cookie` lets the session cookie travel without TLS and is meant for
development only.
