# Serving packages over HTTP

## HTTP services

A package offers endpoints over HTTP with service nodes. Every installed package has a root
node `/<package ID in lower case>`; a file in `schema/http-services` adds a node below it:

```json
{
  "path": "companies",
  "texts": { "en": { "label": "Companies" }, "de": { "label": "Firmen" } },
  "handlers": [{ "class": "/TRDEMOFIN/COMPANY_API" }, { "class": "/TRDEMOFIN/COMPANY_INTAKE" }],
  "settings": { "maxBodySize": 65536 }
}
```

- The path is relative to the root node of the package; `""` is the root node itself.
  Segments consist of `A-Z a-z 0-9 . _ ~ -`, start with a letter or digit and are
  case-sensitive. Missing nodes in between exist without handlers. A request goes to the
  deepest node whose path is a prefix of the request path, segment by segment; the rest is
  the rest path of the request.
- Handlers are classes of the own or a required package that implement
  `/TRBASE/HTTP_HANDLER` and have a public constructor without parameters. The kernel
  creates a new object for every request and calls `HANDLE` of one handler after the other
  until one returns `true`. `parameters` gives a handler entry name-value pairs that the
  handler reads with `HANDLER_PARAMETER`. Installation and upgrades check the references
  and record them as uses of the classes.
- Settings that a node does not set come from its parent; the root nodes have the defaults
  of the kernel:

  | Setting           | Default                     | Meaning                                         |
  | ----------------- | --------------------------- | ----------------------------------------------- |
  | `authentication`  | `["basic", "token"]`        | accepted ways of signing in                     |
  | `anonymous`       | `false`                     | requests without credentials are allowed        |
  | `anonymousTenant` | `null`                      | tenant of anonymous requests; `null` runs without tenant |
  | `tenantSources`   | `["header", "query", "user"]` | `X-Tenant`, `?tenant=`, default tenant of the user |
  | `languageSources` | `["query", "header", "user"]` | `?lang=`, `Accept-Language`, language of the user |
  | `maxBodySize`     | 1 MiB                       | larger request bodies are answered with 413     |
  | `maxResponseSize` | 16 MiB                      | larger responses fail with 500                  |
  | `timeoutSeconds`  | 30                          | longer requests are answered with 503           |
  | `budget`          | 10 000 000                  | instructions per request                        |
  | `authorization`   | none                        | an additional check, see below; `null` removes the inherited one |

Nodes are not reachable after installation. `rt http activate <path>` activates a node and
the nodes below it that were never activated; `rt http deactivate <path>` deactivates one.
A node is reachable when it and all nodes above it are active; other nodes answer 404 as if
they did not exist. The activation is runtime configuration: upgrades keep it, new nodes
start inactive, and uninstalling a package removes it. Activations, installations and
upgrades take effect with the next request, without a restart.

### Users and signing in

Users have a password (stored as Argon2id hash), a status, a default language, a default
tenant and the tenants they may work in. `basic` signs in with user name and password,
`token` with `Authorization: Bearer <token>` and an API token of the user, which is shown
only when it is created and stored as SHA-256 hash. Every failure answers 401 with
`WWW-Authenticate` and does not tell whether the user exists.

Failed logins lock a user only temporarily, so that nobody who knows a user name can lock
an account for good:

- After 5 failed logins in a row (`kernel.Config.MaxFailedLogins`) password sign-ins, with
  `basic` and `POST /rt/session`, are refused for 1 minute (`FailedLoginLock`). The counter
  is not reset when a lock ends: each further failure locks again at once, for twice as
  long, up to 15 minutes (`MaxFailedLoginLock`).
- Attempts during a lock do not count and get the same 401 as a wrong password, also with
  the right password, and take as long; the answer does not tell whether the user is locked.
- API tokens and existing sessions keep working: the lock is per user, not per source, and
  it neither ends sessions nor changes authorizations.
- A successful login, `rt user unlock` or a new password with `rt user passwd` resets the
  counter and ends the lock. `rt user list` shows `FAILED LOGINS` and `LOCKED UNTIL`, which
  stays until then, also after the lock has ended.
- `rt user lock` is different: it refuses every method, ends the sessions and lasts until
  `rt user unlock`; `rt user passwd` does not end it.
- Failed logins are counted atomically in the database, without the kernel lock, so
  concurrent attempts are all counted and do not wait for package imports.
- Every refused password attempt runs one Argon2id check with the current parameters, also
  for unknown users, users without a password and malformed stored hashes. A stored hash
  keeps the parameters it was made with, so after a future change of the parameters its
  check takes the time of its own parameters until the password is set again. A wrong
  password of an existing user that is not locked also writes the counter, a small
  difference next to the Argon2id check.
- Trade-off: whoever tries about once per 15 minutes can still keep one account from
  signing in with its password; tokens and sessions are not affected.
- Users that kernel versions before 23 locked after failed logins stay locked until `rt user
  unlock`.

`session` signs in browsers with the cookie of a session of the kernel node `/rt/session`,
which works without the dialog of the browser:

- `POST /rt/session` with `{"user": "...", "password": "..."}` as `application/json`, and
  optionally `"tenant"` and `"language"`, signs in. Failed attempts count as for `basic`. The
  answer sets the cookie `rt_session` with `HttpOnly`, `Secure`, `SameSite=Strict` and
  `Path=/`; the database keeps only a hash of the session ID.
- `GET /rt/session` describes the session: `user`, `name` (`null` until users have names),
  `tenants` of the user, the current `tenant` and `language`, the `languages` set up,
  `csrfToken` and `expiresAt`. Without a valid session it answers 401 `session-expired`.
- `PATCH /rt/session` with `{"tenant": ..., "language": ...}` changes tenant and language of
  the session, a tenant only among those of the user; `DELETE /rt/session` signs out.
- A request of a session with a method other than GET, HEAD and OPTIONS needs the header
  `X-CSRF-Token` with `csrfToken`, otherwise it is answered with 403 `csrf-token-invalid`.
  `basic` and `token` need none.
- A session ends after 30 minutes without use and 12 hours after the sign-in (`rt serve
  --session-idle`, `--session-lifetime`, `kernel.Config.Sessions`). Locking a user, a new
  password and taking a tenant from the user end the sessions of the user; `rt session list
  [user]` lists them and `rt session revoke <user>` ends them. `rt serve
  --insecure-session-cookie` leaves out `Secure` for development without TLS.

`session` is part of the defaults of all nodes, including `/rt/odata`.

The tenant of a request comes from the first source of the node that gives one; a tenant the
user is not assigned to is answered with 403, a request without tenant with 400. Anonymous
requests run in `anonymousTenant` only. The language is the first one of the sources that is
set up, else English. For a browser session the source `user` gives the tenant and language
of the session before the defaults of the user.

### Authorizations of requests

Before the first handler runs, a request with sign-in to a node without anonymous access
needs the authorization object `/TRBASE/HTTP_SERVICE` of TRBASE in the tenant of the
request, with the package of the node, its full path and the activity `EXECUTE`:

```json
{ "object": "/TRBASE/HTTP_SERVICE",
  "fields": { "PACKAGE_ID": [{ "value": "TRDEMOFIN" }], "SERVICE_PATH": [{ "pattern": "/trdemofin*" }],
              "ACTIVITY": [{ "value": "EXECUTE" }] } }
```

A node may add a check of its own with the setting `authorization`, which its subtree
inherits; `"authorization": null` removes the inherited check for a node and its subtree.
Every field of the object needs a value of its type, or `{"any": true}`; the object belongs
to the package, a required one or the kernel, and the activity must be one of the object:

```json
"settings": {
  "authorization": { "object": "/TRDEMOFIN/COMPANY",
                     "fields": { "COMPANY_ID": { "any": true }, "COUNTRY": { "any": true }, "ACTIVITY": "READ" } }
}
```

A failed check answers 403 `forbidden` without saying which authorization is missing.
Nodes with anonymous access check nothing. The code of the handlers checks further with
`check authorization` and `authorized`, and an unhandled `/RT/NOT_AUTHORIZED` answers 403
as well and rolls the request back.

### Requests

A request runs as one execution with the tenant, language and user of the request and the
time limit and budget of the node. Its changes are committed when a handler returned `true`
and the status is below 400; a status of 400 or more, an exception that no handler catches,
and requests that no handler takes are rolled back. Errors are answered with JSON in the
language of the request:

```json
{ "code": "not-found", "message": "There is no service at this path." }
```

The codes are `not-found`, `method-not-handled`, `unauthorized`, `forbidden`,
`bad-request`, `body-too-large`, `internal-error` (details only in the log) and
`unavailable` (time limit, with `Retry-After`). A defect of the kernel (a recovered panic)
answers 500 `internal-error`, rolls back and is logged with its stack; the process keeps
running. Every request writes an access log line with its request ID, user, tenant, node,
handler, method, status, duration and size; see [Logging and metrics](#logging-and-metrics).

TRBASE ships two handlers and two nodes:

- `/TRBASE/PING_HANDLER` on `/trbase/ping` (anonymous) answers `{"status":"ok"}`.
- `/TRBASE/ASSET_HANDLER` serves the files of the asset repository that its parameters
  `package` and `repository` name, at the rest path of the request, with `Content-Type`,
  `Content-Length`, `ETag`, `Last-Modified` and `Cache-Control: no-cache`. It answers
  `HEAD`, and 304 for `If-None-Match` and `If-Modified-Since`, and gives assets in the
  language of the request. The package of the node may serve its own repositories and those
  of the packages it requires. `/trbase/web` serves the repository `web` of TRBASE.

### Serving

```bash
rt user create anna --tenant ACME < password.txt
rt token create anna --label cli
rt http activate /trbase
rt http activate /trdemofin
rt serve --addr :8080
curl localhost:8080/trbase/ping
curl -u anna localhost:8080/trdemofin/companies
curl -H "Authorization: Bearer rt_..." -H "X-Tenant: ACME" localhost:8080/trdemofin/companies
curl -u anna -o companies.zip localhost:8080/trdemofin/companies/export
curl -u anna -o companies.xlsx "localhost:8080/trdemofin/companies/export?file=companies.xlsx"
curl -u anna --data-binary @companies.zip localhost:8080/trdemofin/companies/import
```

`rt serve` serves until SIGINT or SIGTERM. Then it accepts no new connections and gives
running requests `--shutdown-timeout` (default 30s) to finish; they end with the code they
started with, also when an upgrade committed new code in the meantime. `--tls-cert` and
`--tls-key` serve HTTPS; `--read-timeout` (30s) and `--write-timeout` (60s) limit reading a
request and writing a response. In Go, `k.HTTPHandler()` is an `http.Handler` and
[server](../server) runs it with the same options.

### Logging and metrics

Every request writes one line `http request` to the default `slog` logger, at level INFO,
with `method`, `path`, `status`, `duration`, `bytes` and `request_id`, and `user`, `tenant`,
`node` and `handler` once the request knows them; an attribute without a value is left out,
never logged empty. The path is logged without the query string, which may carry secrets.
A request whose response was aborted after it started logs status 500 and `aborted=true`.

The request ID comes from the header `X-Request-ID` of the request when it is exactly one
value of 1 to 128 letters, digits, `.`, `_`, `:` or `-`; otherwise the kernel makes a new
one of 32 hex digits. A caller can choose its ID, so the ID correlates log lines but proves
nothing. Every response returns it in `X-Request-ID`, also errors and responses whose
handler changed its headers. The error lines of a request (`a request failed`, the panic of
a request, errors of OData and of browser sessions) and the `log` statements of its code
carry the same `request_id`. In Go, `kernel.RequestID(ctx)` reads it from the context of a
request as a `model.Optional[string]`, which is absent when the context belongs to no
request.

`rt serve` offers debug endpoints on an address of their own, never on the address of the
http services, and only when asked; by default there are none:

```bash
rt serve --addr :8080 --debug-addr 127.0.0.1:6060 --pprof --metrics
curl localhost:6060/debug/vars
go tool pprof localhost:6060/debug/pprof/heap
RT_DEBUG_TOKEN=$(openssl rand -hex 24) rt serve --debug-addr 10.0.0.5:6060 --metrics --tls-cert c.pem --tls-key k.pem
curl -H "Authorization: Bearer $RT_DEBUG_TOKEN" https://10.0.0.5:6060/debug/vars
```

- `--debug-addr` is the address of the debug listener. It needs `--pprof`, `--metrics` or
  both, and they need it; `rt serve` checks this before it opens the database or listens.
  Invalid combinations exit with 2.
- `--pprof` serves the profiles of `net/http/pprof` below `/debug/pprof/` (index, `profile`,
  `trace`, `symbol` and the named profiles such as `heap` and `goroutine`). `cmdline` is left
  out, because the command line can carry the password of `--db`.
- `--metrics` serves the metrics at `/debug/vars` in JSON. The runtime does not use the Go
  package `expvar`, which would publish the command line too.
- An address that is a loopback address (`127.0.0.0/8`, `::1` or `localhost`) needs no
  token. Every other address, also an empty host such as `:6060`, `0.0.0.0` and `::`,
  needs a token of at least 16 characters in the environment variable `RT_DEBUG_TOKEN`;
  there is no flag for it, so that it does not show in the list of processes. Requests send
  it as `Authorization: Bearer <token>` and get 401 without it. With a token on a loopback
  address the token is checked as well.
- With `--tls-cert` and `--tls-key` the debug listener uses the same certificate. Without
  TLS the token travels in clear text: use a token outside loopback only with TLS or in a
  network you trust.
- When the debug listener cannot start, `rt serve` does not start; when it fails while
  running, both listeners stop. On shutdown both get `--shutdown-timeout`.

The metrics count since the start of the process:

| Field | Meaning |
| --- | --- |
| `uptime_seconds` | seconds since the kernel opened |
| `goroutines` | goroutines running now |
| `memory` | `alloc_bytes`, `sys_bytes`, `heap_objects` and `num_gc` of the Go runtime |
| `http_requests` | per status class `1xx` to `5xx` and `other`: `count`, `duration_seconds_total`, `duration_seconds_max` |
| `db_transactions` | `count`, `commits`, `rollbacks`, `duration_seconds_total`, `duration_seconds_max` |
| `vm_executions` | `count`, `errors`, `duration_seconds_total`, `duration_seconds_max` |

Durations are seconds as floating-point numbers, with the precision of nanoseconds. Database
transactions are those of the sessions of code and those of the kernel itself, such as
installations and the storage of browser sessions; a transaction of code counts once, at
its real end, and the executions inside the transaction of the kernel count none. Executions
are all executions of code: HTTP requests, `rt run`, behaviors of object types, OData and
test methods; one that ends with an error, including a failed commit or a recovered panic,
counts in `errors`. Executions the kernel refuses before they start, such as for an unknown
tenant, do not count. Reading the memory statistics stops the program for a moment, which is
why the endpoint is meant to be polled every few seconds at most.

In Go, `k.MetricsHandler()` is the handler of the metrics and `server.Config.Debug`
configures the debug listener; `Debug.Pprof` takes the handler of the profiles. The package
`server` does not import `net/http/pprof`, so embedding it registers nothing on
`http.DefaultServeMux`. The profiles come from the separate package `server/pprofhandler`,
which `rt` imports for `--pprof`: `pprofhandler.Handler()` serves them without `cmdline`.
Importing that package imports `net/http/pprof`, which registers its handlers, `cmdline`
included, on `http.DefaultServeMux`; programs that import it must not serve that mux.
