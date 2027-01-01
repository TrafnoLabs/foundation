# Monitoring

How a deployment watches itself: every machine's logs, and later its metrics and alerts, kept in the deployment's own VictoriaLogs and VictoriaMetrics, everything sent over NATS (forge iteration 72, `forge/documentation/plans/archive/072-Monitoring.md`). [Logging.md](Logging.md) has the records themselves and the Log Explorer; Forge's `documentation/Deployment.md` has the `monitor` container they run in.

## Built in forge 72a-1: logs from every machine, through one gate

- **The gate** (`features/controlplane/gate`, `axiomd gate`, unit `axiomd-gate.service` in the `axiomd` package, not enabled) is the only way to the two stores, which listen on their own loopback. It runs beside them and is a client of the deployment's NATS, so no machine opens a connection to another: containers reach NATS and Vault, never each other.
  - **Who a request is from is its subject**, which NATS lets only that caller publish on. All are in the control account, under `ctl.mon.`:

    | Subject | Who | What |
    |---|---|---|
    | `ctl.mon.put.<kind>.<id>.logs` and `.metrics` (`ctl.Target.MonitorPut`) | that machine's `axiomd` (`ctl.DaemonPermissions`) | a gzipped batch; the reply carries the store's status |
    | `ctl.mon.server` | `serve`, as a user minted from the keys | any allowed request, as the headers `Method`, `Uri`, `Content-Type` and the body |
    | `ctl.mon.out.<id>` | the gate | an answer in numbered pieces of at most 256 KB, the last marked `End` |
    | `ctl.mon.in.<id>` | `serve` | `alive` every 15 s while it reads, `stop` when it leaves |

    The gate's own user may do nothing else (`gate.Permissions`; `cli nats user --account CTL --gate`, Forge's `forge monitor-creds`).
  - **Daemons only write**, as themselves: `Own` replaces a log record's `machine` and `source` (`machine`) and drops its tenant and user, and a metric gets `machine` as an extra label.
  - **The server reads, and writes its own records.** It may ask for `POST /insert/jsonline`, `POST /api/v1/import/prometheus`, VictoriaLogs' `/select/logsql/<one word>` and VictoriaMetrics' query, series, label, metadata and `status/tsdb` reads. Everything else is 404, deleting included.
  - `gate.Transport` is an `http.RoundTripper` over those subjects (`logging.Target.Via`), so `logging` and `logsservice` speak to the deployment's store as to one of their own, live tail included. A lost piece is an error, never a gap; both ends give up after three missed signs of life.
  - **Bounds**: one NATS message a request (8 MB), 8 MB unpacked, 5 MB a second a machine (429).
- **Shipping** (`features/controlplane/ship`): `axiomd host` and `axiomd agent` follow their machine's journal when `axiomd.json` says `shipLogs` (an enrollment file may, and a host hands its own on to the instances it makes). The cursor in `<state>/journal.cursor` moves only once the store has taken a batch (500 records or a second), so while NATS or the gate is away records wait in the journal and arrive afterwards with their own times, and a killed daemon repeats at most one batch. A batch the store finds malformed (400, 413) is dropped, and said.
  - A record is in our own field names: `app` the unit, `level` from the priority (PostgreSQL's and Go panics' from their text), `instance`, `source=machine`, `machine` the record it is known by.
  - `serve` sends its own records itself, so from its unit only what is **not** such a record is shipped: a panic, a crash, a library's print.
  - `Redact` cuts every query string and what follows `/r/`, `/f/`, `/join/`, `/prefs/`, `/t/`, `/book/`, `/hooks/cx/`, `/mcp/pictures/` and `/p/<tenant>/<slug>/i/`, since a private link is a key. A new public address with a token in it goes in that list.
  - A daemon enrolled before this part has no permission to send and is enrolled again (Forge's `axiomd` step does).
- **`serve --monitor`** (`$FOUNDATION_MONITOR=1`; needs `--nats-keys`) stores and reads logs there, in place of `--vlogs-url`. Until NATS is connected the queue is kept. The queue holds 10,000 records: what `serve` logs beyond that while NATS is down stays only in its own journal.
- **The database logger** (`features/db/Logger.go`): GORM's own logger printed slow queries with their values. Queries slower than 200 ms and failed ones are now `warn` records (`db` domain) with the SQL without values, the rows and the duration; a PostgreSQL data error, whose message quotes the value, is reduced to its code.
- **The Log Explorer** has `machine` beside the other stream fields, and `source` offers `machine`. These records have no tenant, so only who holds `logs.readAll` sees them.
- **Development**: `backend/scripts/victorialogs.sh` (v1.56.0) and `backend/scripts/victoriametrics.sh` (v1.159.0). Neither needs a gate: `--vlogs-url` reaches the first directly.
- **Tests**: `go test ./features/controlplane/gate ./features/controlplane/ship ./features/db`. With `VICTORIA_BIN` naming a folder that holds `victoria-logs-prod` and `victoria-metrics-prod`, `TestRealDatabases` runs the gate in front of the real ones. `FOUNDATION_TEST_POSTGRES` runs the logger's test on PostgreSQL.

## Built in forge 72a-2: figures of machines and services

- **`features/metrics` is the one way to measure**, as `logging` is the one way to log. A metric is declared once, at package level, with its description: `metrics.Counter`, `Gauge` and `Histogram` for what this program does, `metrics.Read` for a figure read from elsewhere each time it is sent. Over [`VictoriaMetrics/metrics`](https://github.com/VictoriaMetrics/metrics), whose histograms choose their own buckets.
  - **Names** are `axiom_<area>_<what>_<unit>`: seconds and bytes, counters (and only they) ending in `_total`. **Labels** only from `metrics.Labels`, and never a user, a record, a trace, a file's name, an address or an error's text; `machine` is the gate's to set. A declaration outside the rules panics at start, so its package's first test fails.
  - A metric keeps at most 2,000 sets of label values; the rest count under `other`. Counting takes under 0.1 µs.
  - `metrics.Catalog()` lists every metric with its description (Forge's `forge metrics list`).
- **`metrics.Pusher`** sends everything every 15 seconds, each batch with the time it was taken, through a `Send` such as `gate.Put`. What cannot be sent waits: in memory up to an hour, or with `Dir` on disk up to 50 MB and across a restart. `serve` has had one since 72b-1.
- **The collectors** (`features/controlplane/collect`) run in `axiomd host` and `axiomd agent` when `axiomd.json` says `shipMetrics` (an enrollment file may, as with `shipLogs`). Each finds out by itself whether its subject is on the machine, so nothing else is configured. A batch waits 5 seconds for them; one that is slow or fails is counted in `axiom_collect_errors_total{type}`, said once in the log, and keeps nothing back from the others.

  | Collector | Where | From |
  |---|---|---|
  | machine | host | `/proc`, `statfs`, `adjtimex` |
  | containers | host | LXD's `GET /1.0/metrics`, summed per container |
  | units | everywhere | `systemctl show` of Axiom's, NATS's, Vault's, PostgreSQL's, nginx's and the stores' units; the agent's own health checks |
  | packages | everywhere, every 6 h | `apt-get --simulate dist-upgrade`, `/run/reboot-required` |
  | postgres | where its socket is | statistics views, as the role `axiomd` in `pg_monitor`, which reads no table's rows; sizes every 5 min |
  | vault | where `/etc/vault.d/vault.hcl` is | `sys/seal-status`, which needs no token |
  | nginx | where Forge's `axiom-status.conf` is | `stub_status`; requests per site counted from its lines in the journal |
  | certificates | host, every 10 min | the files nginx's configuration names |
  | backups | host | `/var/lib/axiom-backup/last.json` |
  | stores | beside the two databases | their `/metrics` |

  - `axiom_up{unit}` is 1 while a unit runs and its health check passes; a unit that runs once (`oneshot`) is 1 unless its last run failed; a disabled unit that is not running has none.
  - A web address's name comes from nginx's configuration (`$server_name`), never from the `Host` a visitor sends.
- **Reading them**: until the Health page (72c-1), `forge metrics query` against a VictoriaMetrics in reach. `serve` may read through `gate.Transport` already.
- **Tests**: `go test ./features/metrics ./features/controlplane/collect ./cmd/axiomd`. `FOUNDATION_TEST_POSTGRES` runs the PostgreSQL collector on a real one, and `VICTORIA_BIN` the gate's test in which figures taken while the gate was away arrive with their own times.

## Built in forge 72d-2: the host mails when Axiom is down

`features/controlplane/watch`, run by `axiomd host --watch /etc/axiomd/watch.json` (a machine without that file watches nothing). It is for what Axiom cannot say itself, so it needs only the host: no NATS, no Vault, no database.

- **What it looks at** is a file the deploy writes: `{name, mailFile, quietFile, checks: [{id, title, help, logs: {container, unit}, …}]}`, each check exactly one of: `container` (running, and with `command` one that answers 0 in it, through LXD), `nats` (its greeting), `vault` (unsealed), `ready` (an address's bootstrap status, reached `via` this machine's own nginx, with its certificate checked), `disk` with `over`, `backup` with `hours`. Every 30 seconds, all at once, 15 seconds each.
- **When it mails**: failing for two minutes is one mail to each person told, with what failed, since when, the last 20 lines of its journal and the command that usually helps; its return is another. At most six an hour, what was held back said in the next. A letter the mail server did not take is tried again for a day.
- **When it does not**: until the Unix time in the quiet file, at most an hour ahead (deploys, upgrades and backups set it), and for six minutes after a boot.
- **State** (`<state>/watch.json`) survives a restart, so nobody is told twice of one outage and its end is not forgotten.
- **Who is told** are the root tenant's `monContact` records of the `infrastructure` app (`name`, `email`, `order`, `enabled`, `testAsked`, `azureEmail`). They reach every host in its desired state (`contacts`), and the last ones known are kept on its disk. With nobody enabled, the last who were are still told. A new `testAsked` sends that person a test; `cli infra contacts` (`infracli.ContactsCommand`) keeps the first two and waits for it.
- **The mail server** (`{host, port, username, password, from}`) is a file on tmpfs, read again for each mail; TLS is required, by STARTTLS or on 465. Without it the host says so in its facts.
- **What it found** is in the host's facts, `alerts`: `{checks, failing: [{id, title, since, error}], tests: {<contact>: {asked, sentAt, error}}, waiting, problem}`, and in `axiom_check_up{type}`.
- **`axiomd host` now starts without NATS** and keeps trying, or a host rebooted with NATS down would watch nothing.
- **Tests**: `go test ./features/controlplane/watch ./features/controlplane/hostd ./cmd/axiomd`; `TestWatch` stops NATS and sees the mail leave.

## Built in forge 72b-1: NATS, stream by stream

NATS carries every change in Axiom, so what is stuck shows there first: which stream is busy, who is behind on it, since when, and whose it is.

- **The collector** (`features/monitoring/natsmon`) runs in `serve --control-plane`, started by `monitoring.WatchNATS`. Every process starts it and one works, holding a 30-second lease (`ctl.NewLease`, KV `ctl_leases`: `Held` says who has it, `Run` does work while holding it); when that one stops, another takes over within a minute. Use the same lease for other work of the control plane that must happen in one place and may be done again.
  - Every 15 seconds one system-account user asks `$SYS.REQ.SERVER.PING.STATSZ`, `$SYS.REQ.ACCOUNT.PING.STATZ` and `$SYS.REQ.SERVER.PING.JSZ` (paged, stream leaders only): one request answers for every tenant's account. It never asks `CONNZ` with `auth`, which returns people's tokens.
  - A server without a `server_name` calls itself by its id, another at each start, so its figures are kept under `nats` (`nats-2` and so on when there are several; `Reading.name`, forge 099-046). Health passes over figures kept under an id before that.
  - In development the embedded server is read directly. An external server without a system account tells nobody, and is not watched.
- **Names people know** come from the streams and consumers themselves: whoever makes one gives it a `Description`, and `natsmon.Describe` and `DescribeConsumer` turn the rest of the name into a kind (events, projections, jobs, connectors, activity, files, push, control, state) and a title. `Projections.Follow` and `FollowNew` take that text as `about`, after the name. `TestEveryoneSaysWhatTheyAre` reads the code and fails for a stream, bucket or durable consumer without one.
- **What is stored** (`axiom_nats_*`): everything per server and per account; per tenant and kind the sums `axiom_nats_stream_messages`, `_bytes` and `_in_total`; per tenant `axiom_nats_oldest_pending_seconds`; and per consumer `axiom_nats_consumer_pending`, `_ack_pending`, `_redelivered` and `_oldest_seconds` **only while it is behind** (5 seconds, 100 messages, or redelivering), with one zero when it has caught up. 50 tenants at rest make under 2,000 series. `_in_total` is counted by whoever holds the lease, so it starts again at a hand-over, as a counter does at a restart.
- **The full detail is not stored but read live**: `monitoring.nats {tenant?, kind?, search?, behind?, limit?}` (`infra.read`, the root tenant) gives the servers and every stream with its consumers, those somebody is behind on first, from the KV `mon_nats` (in memory, a key per tenant, gone 60 seconds after the last reading). Forge's `forge nats streams` prints it.
- **What NATS reports as it happens** becomes log records of the domain `nats`, at most one a minute of each: refused sign-ins, slow consumers cut off, a server shutting down, messages given up after their last delivery, a stream without a quorum.
- **`serve` sends its own figures** (`monitoring.Push`) with the label `instance`, the unit or the machine's name: to the deployment's store with `--monitor`, or to `--vmetrics-url` (`$FOUNDATION_VMETRICS_URL`) in development. NATS does not count requests per subject, so the caller does: `axiom_service_calls_total{service, operation, outcome}` and `axiom_service_call_seconds{service}` for calls between processes, `axiom_connector_calls_total{type, operation, outcome}` and `axiom_connector_call_seconds{type}` for connectors. A service called in the same process is not a call over NATS, and is not counted.
- **Tests**: `go test ./features/monitoring/... ./features/controlplane/ctl`.

## Built in forge 72b-2: Axiom's own figures

Measured where all work of a kind passes one point, so a feature is measured without code of its own: its commands, queries, jobs, followers, pages, tables and connectors have their figures from the first use.

| What | Where | Metrics |
|---|---|---|
| Requests | `rest.Middleware` | `axiom_request_*` by `route` (method and pattern; an address no route has is `other`), `axiom_request_sent_bytes_total`; those that stay open by design are only counted (`axiom_stream_total`) |
| Commands | `bus.Execute`, `Transact` | `axiom_command_*` by `command` (an app's as `<app>.<name>`, an app draft's all `draft`, a name nobody registered `other`, several committed together are one `transaction`), `axiom_command_retries_total`, `axiom_command_lock_seconds` |
| Live queries | `subscribe` | `axiom_query_*` timed to the first answer, `axiom_query_open`, `axiom_query_changes_total`, by `query` |
| Projections and followers | `project` | `axiom_projection_folds_total`, `_fold_seconds`, `_delay_seconds` (commit to fold, leaving out history caught up on) by `projector`; `axiom_follower_*` by `consumer` |
| Live connections | `liveservice` | `axiom_live_connections`, `_people`, `_connects_total`, `_dropped_total`, `_frames_total`, `_bytes_total` |
| Pages | `ui` sessions | `axiom_page_*` timed to the first content, `axiom_page_open`, `axiom_page_event_*`, `axiom_page_render_seconds` by `app`; `axiom_page_screens_total` by form factor |
| Jobs | `jobs.Runner` | `axiom_job_*` by `queue` (outcome `ok`, `retry`, `dead`), `axiom_job_running`, `axiom_job_wait_seconds` from when it was due, `axiom_job_app_total` |
| Blueprints | the Cognition engine | `axiom_blueprint_*` by graph kind; sandboxed runs left out |
| Connectors | the dispatcher (72b-1), `connections.Reconcile`, `hooks` | `axiom_connector_*`, `axiom_connection_failing` (the same in every process: take the most, not the sum), `axiom_hook_total` |
| Paid calls | `usage.Recorder` | `axiom_model_*` by `model`, `axiom_model_first_word_seconds`, `_tokens_total`, `_cost_usd_total` and the same cost by `feature` and by `tenant`, `_retries_total` |
| Search | retrieval, the index | `axiom_search_*` by `source`, `axiom_index_waiting` |
| Database | a GORM plugin (`db/Metrics.go`) | `axiom_database_statements_total` and `_rows_total` by table and kind, `_statement_seconds` by kind, `_table_seconds_total` by table; `_pool_*` per database. The tables of records are all `records`, SQL naming no table is `other` |
| Pushes to browsers | `notifications/push` | `axiom_push_total` |
| The process | `monitoring.Collect` | `axiom_process_*`: release, start, processor, memory, goroutines, garbage collection, open files |

- **`metrics.Operation(name, what, labels…)`** declares work that begins and ends as four metrics: `<name>_total{…, outcome}`, `<name>_seconds{first label}` (a histogram), and `<name>_tenant_total` and `<name>_tenant_seconds_total` by tenant. The spread of the times has no tenant and the tenants have only sums, since both together would be a series for every pair. `Done(start, tenant, outcome, values…)` takes about 0.3 microseconds.
- **Panics**: a deferred `recover` calls `metrics.Panicked(ctx, where, what, r)`, which counts it (`axiom_panics_total`) and logs it with its stack. `rest.Recovery()` replaces gin's.
- **When to declare a metric of your own**: when a number would tell somebody to act and none of the above has it, such as how much waits in a queue only your feature knows. Not for a command, a job or a connector call: those have theirs. Something that happens is a counter or an `Operation`; an amount held is a `Gauge`; what must be asked for goes in a collector. Add the package to the imports of Forge's `devtools/tools/metrics.go`, so that `forge metrics list` has it.
- **Size**: a `serve` that seeded five tenants with every library app had about 2,900 series, most of them the buckets of commands and followers. More tenants add a few each.
- **In tests**, `metricstest.Read(t)` gives this process's figures by series and `Since` how much one grew.
- **Tests**: `go test ./features/metrics/... ./features/live/... ./features/jobs ./features/rest ./features/db ./features/ui/livetest`; `TestTheFiguresTellWhatWasDone` compares commands, jobs, blueprints and queries with what was done.

## Built in forge 72c-1: reading the figures, and the pieces the pages are drawn with
`features/monitoring/figures` reads VictoriaMetrics through the gate as `monitoring.nats` does (`wiring.Env.Figures`, a `Store` over `serve`'s client; `--vmetrics-url` in development). There is no REST service: the figures are live queries, held by `infra.read` on the root tenant, which neither a member of another tenant nor a Super Administrator without an infrastructure role has.

| Query | Asks | Gives |
|---|---|---|
| `monitoring.range` | `{panels: [{key, expr, legend}], range, vars}`, at most 24 panels | `{from, to, step, live, away, panels: {<key>: {series, problem}}, marks}`: a chart's lines, at most 500 of 1,000 points |
| `monitoring.table` | `{by, columns: [{key, expr, unit}], range, vars, sort, search, limit}` | a row per value of the label (or labels) `by`, each figure written out in its unit and as a number |
| `monitoring.health` | nothing | a state per part with why, since when and its last hour; the three gauges; what `mui.busMap` draws |

- **`range`** is `1h`, `1d`, `1w` or `30d` up to now, or two times in Unix seconds, `from-to`. The step is the window cut in about 300, never below 15 seconds, the interval figures are taken at.
- **In an expression** `$every` is the stretch to take a rate over (the step, at least a minute), `$range` the whole window, and any other `$name` a value of `vars`, quoted for use in a `=~` match; one left out matches everything. An expression that does not parse is that panel's own `problem {message, position}`; the others are drawn.
- **Again every 15 seconds** while the window ends now, whole rather than as differences: a window that moves changes every line. People looking at the same thing share one read.
- **Marks**: every start of `serve`, with the release it started, every infrastructure run and, since forge 72d-1, every urgent alert (`Deps.Happened`), with their links.
- **Health's rules are fixed** (`Health.go`; their limits come from the alert rules since forge 72d-1), each part a heartbeat, whether it runs, and limits: down when it does not run, `slow` (shown as *Attention*) past a limit, and **no news** when nothing was heard of it for a minute, which is never fine. A new container or service gets its part there.
- **How long PostgreSQL takes to answer** (forge 099-116) is `answer` on its service, *2.3 ms average response*: the average of the last five minutes over every query Axiom's servers ran (`axiom_database_statement_seconds`, both databases), as long as they waited for it, a wait for a free connection included. PostgreSQL's own time per query would need the `pg_stat_statements` extension and a restart. It is the second line (`more`) of the part's box in `mui.busMap`, and begins its `detail`. Another part that others wait for gets an `answer` the same way.
- **Times under 10 ms** are said to a tenth (*0.4 ms*), by `figures.Say` and `say.ts` alike.
- **Trying it**: `figures/figurestest.Demo` makes up a deployment with four tenants, a working day's load, a release and one slow spell that passes; Forge's `forge metrics demo` sends it to a development VictoriaMetrics, parts broken by name.
- **Primitives** (`ServerUI.md` › *Changed in forge 72c-1*): `mui.panel`, `mui.gauge`, `mui.busMap`, `chart.states`, `chart.timeSeries`.
- **Tests**: `go test ./features/monitoring/figures`, against a real VictoriaMetrics when `VMETRICS_BIN` names one (every expression Health uses is sent to it), else against a stand-in; `yarn test` in `common` for the lines, the words, the states and the map's layout.

## Built in forge 72d-1: alerts
`features/monitoring/alerts` looks at every rule each 30 seconds, opens and closes alerts, and tells people once.

**Records**, in the `infrastructure` library app of the root tenant:

| Entity type | Holds | Who changes it |
|---|---|---|
| `monRule` | `kind` (`metric`: MetricsQL; `log`: LogsQL ending in `stats`; `own`: the watching itself), `expr`, `when` (`above`, `below`), `limit`, `urgentLimit`, `holdSeconds`, `closeSeconds`, `unit`, `severity` (`urgent`, `soon`), `advice`, `logs`, `enabled`, `builtin`, `builtinValues`, `builtinChanged`, `problem` | administrators |
| `monAlert` | one time that one thing broke one rule: `state` (`open`, `seen`, `closed`), `subject`, `since`, the figure, who saw it, `note`, `heldBack`, `mailProblem`, `ending` | operators mark and note; the rest is the evaluator's |
| `monQuiet` | nobody is told until `until`, of a `rule`, about a `machine`, or of anything | administrators |
| `monContact` | (72d-2) now with `alerts` (`urgent`, `all`, `outages`) and `after`, the minutes before a backup is mailed (15) | administrators |

- **One process looks**, whoever holds the lease `monitoring-alerts` (`ctl.NewLease`); another takes over within seconds. It keeps nothing: each look replays the last stretch of figures a rule needs, so a pause or a takeover loses nothing. A single missing figure is ignored; two are as good as well.
- **A rule** gives one series per thing watched, and each is an alert of its own. It opens after `holdSeconds` past the limit and closes after `closeSeconds` within it, so a figure that wavers opens one. Its id is `<rule>_<hash of the labels>_<number>`, so no two processes open it twice. A thing no longer measured closes its alert (`noFigures`), a rule turned off closes its alerts without a word (`off`).
- **Built-in rules** are `alerts/rules.json`, seeded as `builtin_<name>` at each start. One changed by a person keeps the change; when a release ships other values it gets `builtinChanged`, and `builtinValues` is what *As shipped* takes. `TestBuiltinsAreWhole` checks each. The rule `newError` finds an error, by `domain` and `error.code`, not logged in the 14 days before.
- **What the log says** (forge 099-043): an alert of a `log` rule keeps the commonest message among the records that opened it in `detail` (`Detail.go`: the rule's own filter, narrowed to the alert's labels), and the notification and mail lead with it, since a code tells a person nothing. When it cannot be read the alert opens without it. `VLOGS_BIN` runs its test on a real VictoriaLogs.
- **A refusal is not an error**: a query that ends because its reader may not see something fails with 403 (`live.StatusOf`), logged at debug, so it raises no alert. Give such an error one of the codes named there.
- **The watching itself** is the rule `unread`: a rule or a store that cannot be read three looks running opens an alert about it.
- **Telling** (`Tell.go`): everyone who holds `infra.operate` in the root tenant is notified (and pushed to, as they have it set), one notification per rule and look; urgent alerts are mailed through the deployment's sender (`identity.mail`), one mail per contact and look, with the advice and a link. Main contacts first; a backup when nobody has marked it seen after their minutes, or at once when no mail reached a main contact. An urgent one unseen is told again after 30 minutes, twice at most. Closing tells those who were told. Mails that all fail are tried again for 10 minutes, and `mailProblem` says why.
- **Quiet**: during a quiet time, a planned pause (`maintenance.Now`) or a run that changes something, alerts still open and show `heldBack`; one still open afterwards is told then. A server started with held work does not look at all.
- **Limits in one place**: `monitoring.health` and every chart read the built-in rules' limits (`alerts.Limits`, `RangeResult.limits` by rule name), so a page and an alert never disagree. A limit changed in Infrastructure moves the line on the charts.
- **`monitoring.preview {expr, kind, when, limit, holdSeconds, closeSeconds, unit, range}`** judges a rule as it is being written over the past day (or `range`), by the code that judges it for real: `{series, limit, text, would: [{subject, from, to, lasted, worst}], problem}`.
- **Kept** 90 days after closing; quiet times a week after they end.
- **Adding a rule**: an entry in `rules.json` with a title that says what is wrong, advice that says what to do, and an expression over figures that exist. A rule of one's own is made in Infrastructure.
- **Fixed on the way**: requests' outcomes are `ok`, `4xx` and `5xx`, but 72c-1 asked for `failed`, so failures never showed.
- **Tests**: `go test ./features/monitoring/alerts`: a breach too short, one that wavers, two processes, a pause, quiet times, the reminder, the backup, refusing addresses; with `VMETRICS_BIN` the built-in rules run on a real VictoriaMetrics over the made-up deployment, whole and broken.

## Built in forge 72c-2: questions nobody made a page for
- **`monitoring.range` answers more**: a panel's `logs`, in place of `expr`, is a LogsQL query ending in `stats`, counted once per step through `logsservice.StatsRange` as the viewer (`logs.read`, `logs.readAll` for every tenant's and the machines' own); `before` (`1d` or `1w`) gives the same lines that much earlier under `before`, moved onto this window's times and joined by their keys.
- **What there is to ask of**: `monitoring.metrics` lists every metric with what it says, its kind, unit, labels and whether it was heard of in the last day, from the declarations (`features/metrics`, the collectors) and what the store holds; `monitoring.labels {metric}` its labels' values with the names people know them by. Both need `infra.read`.
- **`figures.question`** (primitive; `ui/renderers/neon/Question.tsx`): a metric picked by what it says, how it is read (each second, the slowest 5% and so on, by its kind), a line per label's value, filters; or LogsQL. The expression is shown, and written by hand in Monaco with completion (`metricsql.ts`). `question.ts` turns picks into an expression (`ask`) and reads one back (`pickOf`); one it cannot read back stays as written and says so. `question.test.ts` holds that both agree.
- **`chart.timeSeries`** draws `before` thin and dashed, never of stacked lines. With more than seven lines the seven highest have the colours and keep them while they are there (`foremost`), the rest are grey. Two measures are two charts one over another with one crosshair, never one chart with two axes.
- **Boards** are the records `monBoard` and `monPanel` (a question, its width, its rank) of the `infrastructure` app: seen by whoever sees infrastructure, changed by operators and administrators.
- **In reports and dashboards** a widget may ask the same question (`Dashboards.md` › *Changed in forge 72c-2*). Go code reads one panel over any two times with `figures.Deps.Over` and `figures.Between`.
- **Roles**: *Infrastructure operator* and *Infrastructure administrator* now hold `logs.read`, so the root tenant's logs open to those whom *Show logs* sends there. The machines' journals still need `logs.readAll` (a Super Administrator).
- **Tests**: `go test ./features/monitoring/figures ./features/logs/... ./features/dashboards/...`, `yarn test` in `common`.

## Built in forge 72e-1: requests, step by step
From *it was slow* to *the third database query took four seconds*. `features/metrics/Steps.go` notes what a request does, `features/monitoring/steps` keeps it and reads it back, and the *Request* editor draws it.

- **A request is noted in parts.** `metrics.Begin(ctx, kind, name)` starts one (a request, page, event on a page, command, query up to its first answer, call, a service's part, a projection's fold, a follower, a job); inside another it nests. `metrics.Step(ctx, kind, name)` notes a step only within a part, `metrics.Note` one that is over already. `End(outcome)` ends either, `Drop` forgets it. Names are the ones the metrics have (a command's type, a table, a route), **never a value, an address, a prompt or anything a person wrote**.
- **What notes steps already**: everything 72b-2 measures, with a command's waiting, deciding and committing, waiting for a projection, a page's drawing, database queries by table, blueprints and their nodes (except those under 1 ms), model calls, retrieval, tools, connector calls and calls to services. Give work of a new kind a `Step`, in the place that measures it.
- **One tree across processes.** Every part and step has an id, and what it causes carries the trace and that id: over NATS between services in `Svc-Step` beside the trace, on events in the message headers `Axiom-Trace` and `Axiom-Step` (`live.Event.Trace`, `Step`; not in the event itself), and in a job's work message. A delayed or scheduled job is a request of its own.
- **Kept only when worth it.** A part that ends stays in memory for a minute and is written when it took longer than its kind's limit, failed (`failed`, `5xx`, `timeout`), belongs to a person with full logging on (`logs.UserLogLevel`), or its trace is one in 200. The process that keeps a part says so to the others on the core NATS subject `steps.keep`, and each writes its own parts of that trace: the slow part may be the last to end. The choice of one in 200 is a hash of the trace, so every process chooses the same ones.
- **Bounds**: 500 steps a part (what is left out is counted), steps under 10 ms with the same parent, kind, name and outcome told together (*42 × read rounds*), 1,000 parts of one trace in a process (one worth keeping by itself is always kept), 20,000 waiting steps in a process, the oldest forgotten first. A fast request with ten steps costs about 6 microseconds.
- **Settings**: `monitoring` (Settings › System › Slow requests, for the whole server): on or off, the limits by kind (1 s; follow-ups 5, calls 30, jobs 60), and one in how many. Applied at once in every process.
- **Stored in VictoriaLogs** as records with `domain=step`: `trace`, `step.id`, `step.parent`, `step.kind`, `step.name`, `step.outcome`, `durationMs`, `step.whole` for a part, `step.count` and `step.spanMs` for several told together, `step.left`. They are written straight to it at level *debug*, never to stderr. Without a log store nothing is kept.
- **Queries**, both `logs.read`, so a tenant's administrator reads their tenant's requests and `logs.readAll` everyone's:

| Query | Asks | Gives |
|---|---|---|
| `monitoring.trace` | `{trace, around?}` | the request as rows in order, each step under what caused it, with when it began, how long it took, how long **it itself** took, whether the request waited for it (`main`) or nobody did (`later`), and the log records written meanwhile; `most` is the step waited for that itself took the most. Read again for about a minute, since jobs may still run |
| `monitoring.slowest` | `{range, kind?, limit?}` | the slowest kept, each with a link; again every 30 seconds |

- **`main`** is found from the end: the step that was over last, then the last one over before that began, and so down each. Making one of these faster makes the request faster; making another faster does not.
- **In the browser**: `editors/trace` draws a bar per step on one axis, what was waited for lit, the rest quiet, later work as an outline and only when asked for. Opened by `workbench:trace/<trace>?at=<Unix seconds>`, by `openTrace(trace, at)` where there is no registry, from a record in the Log Explorer (*Step by step*), and from DevTools (Network › Timing, Live, Log) by those who may read the logs. What to draw is `view.ts`, without React.
- **Tests**: `go test ./features/metrics ./features/monitoring/steps`; `TestStepsOfARequestAreOneTree` (`features/jobs`) sends one request through a service, a command, projections and a job; `yarn test` in `common`.

## Built in forge 72e-2: what people feel
The server's figures say how long it worked; these say how long a person waited. Each window times itself and reports counts, which the server takes in only by names from a list.

- **What is timed** (`frontend/common/src/logging/vitals.ts`), each until what was asked for is on the screen:

| `operation` | From | Until |
|---|---|---|
| `start` | the browser began to load the page | the workbench, or a guest's spaces, can be used. Not when somebody had to sign in first |
| `open` | `EditorRegistry.edit`, or a channel chosen by a guest | the tab's content is drawn |
| `click` | a click or key press that a server-drawn page sends to the server | the page draws next. The server says when it is done with the event (`ui.done {session, trace}`); if nothing was drawn a second later, there was no change to wait for. A long list asking for more rows is not a click |
| `roundtrip` | the live connection's `ping`, every 20 s | its `pong` |
| `return` | the live connection was lost | it is open again |
| `blocked` | a task began that blocked the page for over 200 ms (Chromium's browsers only) | its end |

  Counted only: `error` (a fault in our code nobody caught) and `break` (a lost connection). A new kind of wait is timed with `took` or `shown`, its name added to `vitalsTally.ts` and `monitoring/vitals`.
- **Nothing is counted that ran while the page was hidden**: browsers slow such pages down.
- **What is sent** (`vitalsSender.ts`): how many fell in each bucket, by operation, app and kind of screen (`phone`, `tablet`, `desktop`), over the live call `monitoring.vitals`, once a minute and when the page is hidden. Bucket *n* holds what took up to 1.25ⁿ ms. Never what was on the page, an address, a record or who. A report that did not arrive goes with the next. It starts once there is a session: a visitor sends nothing.
- **What the server takes** (`features/monitoring/vitals`): the listed operations and screens; an app only if this process has opened a page of it (`ui.Opened`), `workbench` or `guest`; at most 100 rows of 1,000 counts; one report every 30 s from a connection (429 `too_soon`, `live.CallRun.Connection`). The tenant is the principal's. Anything else in a report is dropped without a word.
- **Figures**: `axiom_browser_seconds{operation, app, type}` (a histogram; each count is put at its bucket's middle, at most an eighth off), `axiom_browser_events_total{operation, app, type}`, and by tenant `axiom_browser_tenant_clicks_total` and `axiom_browser_tenant_click_seconds_total`.
- **Guests' client**: the same, as the app `guest`. Every frame of a guest's connection names a tenant, so its reports go to the tenant of the channel opened last, and wait until there is one.
- **Tests**: `go test ./features/monitoring/vitals`; `yarn test` in `common` (`vitalsTally.test.ts`).

## Built in forge 72f-1: asking about it
`features/monitoring/operator` lets a model read what the pages show, and changes nothing.

- **Eight tools**, `EffectRead`, given through `tools.Sources` only to a principal of the root tenant who holds `infra.read`, and checked again when called:
  - `monitoring.health` (every part, now or at a time), `monitoring.metrics` (find a metric by what it says), `monitoring.nats` (who is behind now, and who was, from when to when), `monitoring.alerts`, `monitoring.changes` (runs, starts of servers, alerts and changed settings, in order).
  - `monitoring.query` cuts each series to its least, most, average, last, when it was highest (`peak`) and when it jumped (`jump`), beside the same hours earlier with `before`.
  - `monitoring.logs` counts records by kind before it gives examples. Its `filter` takes no pipe.
  - `monitoring.trace` gives the slowest requests, or one step by step.
- **Times** are taken and told in the person's zone (their `peopleProfile`), or `timeZone`; a range is `1h`, `1d`, `1w`, `30d` or `from`/`to`.
- **What they return is citable**: each finding is a segment (source `monitoring`, class *internal*) whose link opens the chart, the logs or the alert over the same stretch.
- **Log text is data**: it comes back with a note that says so, no tool writes, and both prompts say to ignore orders in it and to tell the person that a record tried.
- **The 🩺 Operator mode** (`operatorMode`, editable) is offered where `infra.read` is held (`ModeEntry.Needs`, [ChatCompletion.md](ChatCompletion.md)) and chosen on the Monitoring app's tabs.
- **Explaining an alert**: the job `monitoring-explainAlert` runs the agent `monitoring-explainer` (both editable) as the root tenant's service and writes `explained`, `explainSources`, `explainedAt` or `explainProblem` on the `monAlert`. They are not the person's `note`, which two people may be typing in.
- **By itself, for urgent ones**: the `monitoring.explain` settings (*Explaining alerts*; `urgent`, off, and the chat `level`). `alerts.Deps.Explain` asks a minute after an urgent alert opens, so there is something to see, once per alert and at most four an hour.
- **For other pages**: `mui.markdown` takes `citations` (segments as `chat.sources` takes them) and draws each `[n]` as a chip that opens its source; `chat.sources` now opens a segment's `link` too.
- **Tests**: `operator_test.go` over `operator/operatortest`, an afternoon with a release, a follower that stopped after it, its errors and a log record that gives orders; `alerts/explain_test.go`; Forge's golden test `operator-behind` and `TestExplainAlert`.
