# Bulk email

Sending marketing email and newsletters through a bulk provider account the tenant owns, or through Axiom's own ([below](#axioms-own-bulk-mail-forge-62c-3)), for the go-to-market app's sends (forge iteration 62c).

## Built in forge 62c-1a

**The contract** (`features/mailbulk`): `mail.bulk@1`, which every bulk email provider type implements, so a send goes the same way through every provider:

| Operation | What it does |
|---|---|
| `identity.status` | `{domain}` gives whether the provider lets it send (`verified`), its DKIM state (`verified`, `pending`, `failed`, `none`) and the DNS `records` the provider asks it to publish (`{type, name, value, purpose}`); a non-domain is `invalid` |
| `send` | one message to 1 to 50 `recipients`, each its own copy: `{{field}}` placeholders in `subject`, `text` and `html` filled from the recipient's `merge` fields (and `{{name}}`, `{{to}}`; HTML-escaped in `html`, `mailbulk.Merge`) with its own `headers` (`List-Unsubscribe`). **Keyed twice**: the batch `key` (the connector ledger: a retried call gives the first results) and each recipient's `key` (a key sent before is `duplicate` with the first message's id). Each recipient is `accepted` with a `messageId`, `duplicate`, `deferred` (62c-1b) or `rejected` with a `reason` (a bad address, one on the provider's suppression list) while the others go. A `from` on an unverified domain is `invalid` |
| `check` | signs in (`connection.test`) |

Events, by watch or callback, each with `id`, `messageId`, `to`, `at`: `delivered`, `bounced` (`type` permanent or transient, `reason`), `complained`, `opened` (unreliable), `clicked` (`url`). Go types are `mailbulk.Send`, `Recipient`, `Result`, `Identity`, `Record`; `mailbulk.CheckSend` checks a send the same way for every type (`MaxBatch` 50).

**The Bulk mail test server** (`features/mailbulk/bulktest`): the builtin type `bulktest.mail` over pretend provider accounts in memory; connections naming the same `account` share its domains, messages and suppression list; `domains` (comma separated) are verified from the start. As at Amazon SES's mailbox simulator, mail to an address at `bounce.test` bounces permanently and at `complaint.test` is marked as spam on its own; everything else is delivered. A permanent bounce or a complaint puts the address on the account's suppression list, so a later send rejects it. Its control contract `bulktest.control@1` has `verify` (a domain, optionally with DKIM failed), `bounce`, `complain`, `open` and `click` on a message, `fail` the next calls of an operation, and the `state` (messages newest first as each recipient got them, with their events; domains; suppressed addresses; faults). Its sessions `Watch` the account's events from a cursor. The live call `bulktest.call {connection, control, operation, args}` and the live query `bulktest.state {connection}` drive it, for Forge's `forge bulktest`. Its state lives in the process that serves the type.

**The suite** (`features/mailbulk/contracttest`): `contracttest.Run(t, call, Options{Domain, Verify, Unverified, To, Bounce, Events, Key})` checks that `check` signs in, `identity.status` gives the domain verified with records and refuses a non-domain, a send is accepted per recipient with merge fields, the same batch key gives the same results, a recipient key sent before is a duplicate, a bad address is rejected alone, an unverified domain, too many recipients and a missing subject are `invalid`, and (with `Events`) a permanent bounce comes back. Every `mail.bulk@1` type passes it: the test server here, Amazon SES against its simulator in 62c-1b.

Wired from `features/wiring/mailbulk.go`. Tests: `go test ./features/mailbulk/...`.

## Built in forge 62c-1b

**Amazon SES** (`features/mailbulk/ses`): the builtin type `mail.ses` implements `mail.bulk@1` on the SES v2 API with the tenant's own AWS account (no shared sending pool). Settings: `region`, `accessKeyId`, `secretAccessKey` (a secret), `configurationSet` (named on every send; its event destination is an SNS topic subscribed to the connection's hook address) and `topicArn` (when set, messages from any other topic are refused). Every request is signed with Signature Version 4 (`ses.Sign`, written from AWS's specification and checked against its test-suite vector; `ses.Verify` is the server side, used by the simulator).

| Operation | How |
|---|---|
| `check` | `GET /v2/email/account` |
| `identity.status` | `GET /v2/email/identities/<domain>`; the DKIM tokens become the three CNAMEs `<token>._domainkey.<domain>` → `<token>.dkim.amazonses.com`; a domain SES does not know is unverified with no records (add it in SES first) |
| `send` | the from domain checked first (cached ten minutes once verified; unverified is `invalid`), then one `POST /v2/email/outbound-emails` per recipient with its merged subject and bodies, its headers (`List-Unsubscribe`, `List-Unsubscribe-Post`), the configuration set and the tags `axiomKey` and `axiomTag<n>` |

SES has no idempotency key, so the connector ledger keys the batch, the session keeps the batch results and recipient keys it sent (a repeat in the same process gives the same results, a recipient sent before is `duplicate`), and only a crash between SES accepting a message and the ledger keeping the result can send one twice. **A throttle part way through a batch defers the rest**: the new status `deferred` (added to `mail.bulk@1`'s results) means "not sent, try again under a new batch key"; a throttle or outage on the first recipient is the call's own `rateLimited`/`unavailable` error, so a job retries it. A 401/403 is `auth`, not retried.

**Events through SNS** (callback scheme `sns`, added to `connectors.Receivers`): `Receive` checks the SNS message signature (SignatureVersion 1 SHA1 or 2 SHA256, RSA, over the type's fields in SNS's order, `SNSMessage.StringToSign`) with the certificate at `SigningCertURL`, fetched only over HTTPS from an `sns.<region>.amazonaws.com` host and cached; a `SubscriptionConfirmation` is confirmed by visiting its `SubscribeURL` (same host rule), so subscribing the topic to the hook needs no step in the AWS console beyond creating it. A notification's SES event (`eventType`, or `notificationType` from feedback forwarding) becomes one event per recipient: Delivery → `delivered`, Bounce → `bounced` (Permanent is `permanent`, Transient and Undetermined `transient`, the diagnostic code as `reason`), Complaint → `complained`, Open → `opened`, Click → `clicked` with the link; others are ignored. Event ids are `<connection>-<SNS message id>-<n>`, so SNS delivering a message again raises nothing new.

**The simulator** (`ses/sessim`, tests only): an HTTPS server written from AWS's API reference that checks each request's SigV4, keeps identities (`Verify`, `Add` for DKIM pending) and messages, answers errors as SES does (`X-Amzn-Errortype`), refuses sends past `Throttle(allow, n)`, acts on the mailbox simulator's `success@`, `bounce@` and `complaint@simulator.amazonses.com` (with `+labels`), and raises each message's SES events as SNS notifications signed by a certificate it serves (`Notifications`, `Subscribe`, `Open`, `Click`, `Forge` for a forged signature, `Confirmed`). `mail.ses` passes `mailbulk/contracttest` against it, with the bounce read back through `Receive`.

**Domain checks** (`features/mailbulk/dnscheck`): `dnscheck.Run(ctx, resolver, domain, records)` checks the records `identity.status` gave (CNAME or TXT), one SPF record (none is a warning, since the provider's return path passes SPF and DKIM carries DMARC; two, or `+all`, block) and a DMARC record at `_dmarc.<domain>` (missing blocks, since Gmail and Yahoo refuse bulk mail without one; `p=none` is a warning), each `ok`, `missing`, `wrong`, `warn` or `unknown` with the fix in plain words, and the report `ready` when no blocker fails. DNS goes through the `Resolver` seam (`net.DefaultResolver` is one); the Forge sending-domain page (62c-1d) shows it.

Wired from `features/wiring/mailbulk.go`. Tests: `go test ./features/mailbulk/...` (`ses`: the suite, the send's shape, throttles, identities, SNS receipt, bounces and complaints, metadata; `dnscheck`).

## Built in forge 62c-2

**Postmark and SendGrid**: two more builtin types implement `mail.bulk@1` with the tenant's own account, each passing `mailbulk/contracttest` against its own simulator. Like `mail.ses`, neither has an idempotency key: the connector ledger keys the batch, the session keeps a batch's results and the recipient keys it sent (`duplicate`), the from domain is checked first (cached ten minutes once verified; unverified is `invalid`), a 429 or outage is the call's `rateLimited`/`unavailable` error, and 401/403 is `auth`, not retried. Both make their own webhook on the connection's hook through `adapter.Registrar` (no step in the provider's console), so their events need nothing pasted.

| | `mail.postmark` (`features/mailbulk/postmark`) | `mail.sendgrid` (`features/mailbulk/sendgrid`) |
|---|---|---|
| Settings | `serverToken` (secret), `accountToken` (secret, for domains), `messageStream` (`broadcast` when empty) | `apiKey` (secret), `region` (`global` or `eu`, `api.eu.sendgrid.com`) |
| `check` | `GET /server` | `GET /v3/scopes`, which must hold `mail.send` |
| `identity.status` | the account's domain (`GET /domains`, then `/domains/<id>`, with the account token; without it `invalid`): verified once its DKIM is, the DKIM TXT record and the Return-Path CNAME | `GET /v3/whitelabel/domains?domain=`: verified once SendGrid found it valid, the mail CNAME and the two DKIM CNAMEs |
| `send` | one `POST /email/batch`, a message per recipient on the message stream, merged, with its headers, the first tag as `Tag`, `axiomKey` in `Metadata`, link tracking off; an entry's error code rejects that recipient alone (406 inactive, 300 a bad address), 429 defers it | one `POST /v3/mail/send`, a personalization per recipient with its merged subject, headers and custom args `axiomKey`/`axiomPlace`; the bodies' merge fields become substitution tags each personalization fills with `mailbulk.Merge`'s values (escaped in the HTML body); tags as categories (at most 10); click tracking off. A recipient's message id is the request's `X-Message-Id` and its place; a bad address is rejected here alone, since SendGrid refuses the whole request |
| Events | webhooks (`POST /webhooks` on the stream, triggers from the listened subscriptions) carrying a secret header `X-Axiom-Hook-Secret` the type made, since Postmark signs nothing (callback scheme `postmark`); Delivery, Bounce (HardBounce and other permanent types `permanent`, the rest `transient`), SpamComplaint, Open, Click; ids from the record (`d-<message>`, `b-<id>`, `c-<id>`, digests for opens and clicks) | the signed event webhook (`POST /v3/user/webhooks/event/settings`, then `PATCH …/signed/<id>` for its public key, kept as the hook's secret; callback scheme `sendgrid`): ECDSA P-256 over the timestamp header and body (`sendgrid.Verify`; no time window, since SendGrid retries for hours and events are idempotent); a post holds several events: delivered, bounce (`blocked` is `transient`), dropped (a suppressed address: a `permanent` bounce), spamreport, open, click; ids from `sg_event_id` |

A registration lost on our side is found by its URL and replaced (its secret is unknown here); Update changes the URL and event kinds, keeping the secret or key, and registers again when the provider lost it; Unregister ignores one already gone. Both schemes are in `connectors.Receivers` and verified by their types, so `connectors/hooks`' scheme test skips them as it skips `sns`.

**The simulators** (tests only): `postmark/pmsim` and `sendgrid/sgsim`, written from each API's reference, check tokens or the key and its scopes, keep domains (`Add`, `Verify`), webhooks and messages, answer as the service does, `Throttle`, and raise each message's events with the headers of the webhook that would carry them (`Records`/`Posts`, `Open`, `Click`; SendGrid's signed by each webhook's own key). Addresses act on their local part: `bounce` bounces, `complaint` is delivered then complained of; Postmark's `inactive` is refused with 406, SendGrid's `suppressed` is dropped and `blocked` blocked.

Wired from `features/wiring/mailbulk.go`. Tests: `go test ./features/mailbulk/...` (`postmark`, `sendgrid`: the suite, the send's shape, refusals, identities, registration and receipt, metadata).

## Built in forge 62c-1c

**The shared send allowance** (`features/mailbulk/pace`): `pace.Take(ctx, kv, connection, n, Limits{Daily, PerSecond}, now)` reserves up to `n` sends from a connection's daily cap (per UTC day) and pace in the tenant's KV bucket `mailbulk_pace_<tenant>`, by compare-and-set, so processes sharing a connection never exceed it (`TestSharedCap`: four connections taking at once get exactly the cap). It gives `Granted` and the `Wait` before sending; past `MaxWait` (4 minutes), or with the day's cap spent, it reserves nothing and gives `ResumeAt`. The node *Send allowance* (`mail.bulkPace`; stubbed in sandboxed runs) wraps it, and the Go to market app's send job uses it ([GTM.md](GTM.md) › *Built in forge 62c-1c*).

## Built in forge 62c-1d

**Check sending domain** (`mail.domainCheck`, `dnscheck.Contribute(reg, resolver)`): `dnscheck.Run` as a node for actions, handlers, functions and agents, given the domain and identity.status's `records`; gives the `report` and `ready`. It reads the system's resolver unless given another; `dnscheck.Static` is a resolver over fixed records for tests and fixtures (every fixture that seeds the gtm app contributes the node). Forge's Go to market app shows it on its Sending tab with the provider's answer and a test send.

## Built in forge 62d-1

**Email designs** (`features/text/emailhtml`): `emailhtml.Render(Design, Options)` draws a design (`blocks` in order, a `theme`, a `preheader` and a `title`) as the HTML mail clients show, tables with inline CSS that Outlook's Word engine and Gmail keep, with a hidden preheader, and a plain-text twin. Blocks are `header` (logo, title, a line), `text` (a small Markdown: paragraphs, `#` and `##` headings, `-` lists, bold, italics, links), `image` (src, alt, href, width), `button` (a bulletproof table cell behind a padded link), `columns` (two or three, of text, image, button, divider or spacer blocks, stacked on a phone by a media query), `divider`, `spacer`, `offer` (image, title, text, a coupon `code`, a button) and `footer`. Every email ends with a footer holding the merge fields `{{postalAddress}}` and an unsubscribe link to `{{preferences}}`; Render adds one when the design has none (`Options.NoFooter` only for a partial preview). Merge fields are kept for the send's merge, which escapes their values; all else is escaped here; a link must be `http(s)`, `mailto:` or a lone merge field and an image `http(s)` or a merge field, and theme colours `#rgb`/`#rrggbb`, else Render leaves them out and names them in `problems` (`blocks[2].href`). It never fails. Golden fixtures in `emailhtml/testdata` (`go test ./features/text/emailhtml -update` after a deliberate change), each checked for scripts, event attributes and unsafe addresses.

**Render email HTML** (`email.render`, in `textnodes.Contribute`, pure, every kind): pins `blocks`, `theme`, `preheader`, `title`; outputs `html`, `text`, `links`, `problems`, `ok`.

## Axiom's own bulk mail (forge 62c-3)

A deployment may hold one Amazon SES account and let tenants send their marketing email through it, without an account or keys of their own (`features/mailbulk/shared`, wired by `wiring/bulkmail.go`). A tenant's own provider goes on working beside it.

| Piece | What it is |
|---|---|
| The account | A `mail.ses` connection of the root tenant (*Infrastructure*), owned by the tenant; the first usable one by name. Its keys never leave the server |
| `mail.shared` | The connection type a tenant picks, *Axiom's servers*: `mail.bulk@1` with no settings. It passes `mailbulk/contracttest` over the SES simulator |
| `infraBulkMail` | A tenant's record in the root tenant: `access` (`plan`, `yes`, `no`), its own `monthly` limit or none, the token that proves its domains, domains `asked` for, and whether it is `paused`, by whom and why. The record *everyone* holds the limit for all |
| `infraBulkDomain` | Whose a domain is |
| `mailbulk_shared_3` | A KV bucket in the root tenant's JetStream: what each tenant sent and what came back, by UTC day, changed by compare-and-set |

**Who may use it**: a tenant whose plan has the `freelance` bundle (`wiring.AppIncluded`, so a subscription that stopped ends it), unless a super administrator said *yes* or *no* for it.

**Whose a domain is**: `identity.status` adds the domain to the account and answers with SES's DKIM records and a TXT record, `_axiom.<domain>` = `axiom=<the tenant's token>`. Only once that record is published is the domain the tenant's, and nobody else on the server can send from it. A domain whose mail Axiom keeps for the tenant (23k) needs no such record, and has all of its records published by `domains.SetNeeds`. A domain passes to another tenant when the new one's token is published and the former's is gone. A tenant has at most ten domains it asked for and did not prove.

**Kept apart at Amazon**: each tenant is an SES *tenant* `t<id>` with the *Standard* reputation policy, associated with its domains and the configuration set, and every message names it. So Amazon can stop one customer without stopping the account.

**The monthly limit** counts accepted emails in a calendar month (UTC). A batch reserves what it needs before it is sent and gives back what was refused, so several processes never pass the limit together. Recipients past it are `deferred`, and *Send allowance* (`pace.Left`) grants nothing until the first of the next month, so a campaign goes on then by itself. `DefaultMonthly` is 10,000 until a super administrator sets another.

**Bounces and complaints**: SES tells an SNS topic, which posts to `/hooks/bulk-mail` (outside `/api/v1`, verified as the `sns` scheme is). A notice reaches the tenant's connection by the message's tags, as an event of its own. Axiom pauses a tenant when, in the last seven days, at least 5 permanent bounces make 5% or at least 3 complaints make 0.1% of what it sent, and tells its Owners. Amazon stopping a tenant pauses it too. Only a super administrator resumes one, after which the week is judged afresh; when Amazon stopped it, it is asked first and may refuse.

**Refused**: a send to more than one person without `List-Unsubscribe` on each, a domain that is not proven, a paused tenant, and more than one recipient while Amazon has not approved the account (the sandbox).

**Reading and changing it**: `bulkMail.mine` is a live query for a tenant's people (`{allowed, ready, monthly, used, left, resetsAt, paused, pausedWhy, domains}`). `bulkMail.tenants` is one for who holds `bulkMail.manage` on `app` (super administrators), who also have the calls and tools `bulkMail.show`, `change`, `pause`, `resume` and `removeDomain`. In the browser: Administration › Tenants › a tenant › *Bulk mail* (`editors/tenants/BulkMailTab.tsx`, `services/BulkMail.ts`). Use is counted in Usage as `bulk-mail`.

`live/keywatch` is the watch of one KV bucket that all of a process's queries share.

Tests: `go test ./features/mailbulk/shared ./features/mailbulk/ses ./features/mailbulk/pace` (two tenants with one account, a domain proven, taken and passed on, the limit across the month's end, a week's bounces, Amazon's stop, the suite). Cold outreach never goes this way: sequences send from a person's own mailbox. Setting the account up is Forge's `scripts/bulk-mail-setup.sh` (forge `Deployment.md` › *Bulk mail*).
