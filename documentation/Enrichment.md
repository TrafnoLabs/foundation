# Enrichment

Data providers that fill in what is known about a person or a company (forge 62k): a contact's title, seniority, LinkedIn profile, location and company; a company's industry, size, location and description; a likely work email; whether an address takes mail. Providers are the tenant's own accounts behind one contract, so the CRM enriches the same way through each, and nothing is ever enriched without being asked.

## Built in forge 62k-1

- **`crm.enrichment@1`** (`features/enrichment`): `person.enrich {key, email | linkedinUrl | name+domain}`, `company.enrich {key, domain}`, `email.find {key, name, domain}`, `email.verify {key, email}` and `check`. Every lookup is `read` and keyed (`key`), so a retried call is answered from the first and pays once. Results say `found` (false, at no cost, when the provider knows nothing), a `confidence` of 0 to 100 and the `cost` in the provider's credits. Verification statuses are `valid`, `invalid`, `catchAll`, `disposable`, `webmail` and `unknown`, with a plain `reason`. `enrichment.CheckPerson` checks `person.enrich`'s arguments the same way in every type; `enrichment.Domain` normalizes a domain, website or address to its domain; `enrichment.SizeBand` gives a size band (`1-10` to `5001+`) from a head count.
- **Verify email without a provider** (`enrichment.VerifyEmail`, node *Verify email*, `enrich.verifyEmail`): syntax, throwaway and webmail domains, and the domain's MX records through an `MXResolver` (the system's resolver in a server, `enrichment.StaticMX` in tests). It never opens an SMTP conversation from Axiom's addresses. The node takes `email` or up to 500 `emails`, caches each domain's MX answer for the run and checks 8 at a time.
- **The Enrichment test server** (`enrichment/enrichtest`): the builtin type `enrichtest.data` answers from a pretend provider's population in memory (connections naming the same `account` share it), seeded with Northwind Robotics (`northwind.test`, three people), Blue Fern Café (`bluefern.test`) and the catch-all `catchall.test`. It is scripted through `enrichtest.control@1` (`addPerson`, `addCompany`, `fail`, `state`) and keeps a log of the calls it answered with their cost (person, company and find 1 credit, verify 0.5, a repeated key free). `enrichtest.call` and the live query `enrichtest.state` drive it, for `forge enrichtest`.
- **The suite** (`enrichment/contracttest.Run`): check; a known person found by email with their company, the same key answering the same bytes, a stranger found false at no cost, no input refused as `invalid`; a known company found and a stranger not, a non-domain refused; the known person's address found by name; a valid mailbox told from a missing one; confidences within 0 to 100 and no negative cost. Every type passes it.
- **Wiring**: `wiring/enrichment.go`.

## Built in forge 62k-2: Hunter.io

- **`enrich.hunter`** (`enrichment/hunter`, simulator `hunter/huntersim`, written from Hunter's API v2 reference): the tenant's Hunter.io API key (a secret setting), sent as `X-API-KEY`, never in a URL. `check` is `GET /account`; `person.enrich` is `GET /people/find` by email or by LinkedIn handle (taken from the profile URL), or `GET /email-finder` for a name and domain (its answer carries the position, LinkedIn and company); `company.enrich` is `GET /companies/find` (industry from `category`, size from `metrics.employeesCount`, else its band); `email.find` is `GET /email-finder` with `full_name`; `email.verify` is `GET /email-verifier`, Hunter's `accept_all` being `catchAll`.
- Hunter's 404 (nothing known) costs no credit and is `found: false`; its 451 (`claimed_email`: the person asked Hunter to stop processing their data) is `found: false` too, and nothing about them is kept. 401 is `auth`; 403 and 429 `rateLimited`; 202 (a verification still running), 222 and 5xx `unavailable`, so a job tries again; other refusals `invalid`. Hunter has no idempotency key: a session answers a key it already looked up with its first answer, and the connector ledger keeps keyed results across processes.
- Costs are Hunter's credits: 1 for a search or enrichment that found something, 0.5 for a verification.
- **Lookups are counted in Usage**: every request to Hunter is a usage record of feature `enrich`, provider `hunter`, the operation as its model and Hunter's HTTP status (so Usage tells found from not found), unpriced. Types get an `enrichment.Meter`; serve passes the usage recorder through `wiring.Env.Usage`, and `usage.Recorder.Lookup` writes the record.
- Real accounts are not recorded yet (they wait for the tenant's key).

## Built in forge 62k-3: enrichment in the CRM

The `crm` library app's enrichment settings, commands, jobs, tools and verified imports are in [CRM.md](CRM.md) › *Built in forge 62k-3*. The CRM calls the contract only from its jobs, as the app, through the connection its `crmEnrichSettings` record holds.

## Changed in forge 62k-4
- **`enrichtest.Resolver(next)`** is an `MXResolver` that gives the Enrichment test server's seeded domains (`northwind.test`, `bluefern.test`, `catchall.test`) the MX `mx.<domain>.` and asks `next` for any other; `wiring/enrichment.go` hands *Verify email* `enrichtest.Resolver(net.DefaultResolver)`, so a server's imports verify the test server's people without DNS while real domains still go to DNS.
- **The CRM's enrichment jobs retry a refused save**: `crm-enrichContact` and `crm-enrichCompany` fail retryably (`jobs.fail`, after 2 s) when `saveEnrichment` is refused, up to four attempts, since a save can lose a race with an import's other writes to the same record; before, the job ended `done` and the contact stayed *running*.
- **Browser uploads**: `Records.upload` (`frontend/common/src/services/Records.ts`) sends its form as `multipart/form-data`. The shared client's default `Content-Type: application/json` made axios send the form as JSON, so every upload from the browser (file fields, the composer's attachments, a profile photo, CSV imports) was refused with 400 `send the file under file`. The icon map gained `upload` and `fact_check`.

## Changed in forge 099-086: more profiles

`person` and `company` have `xUrl`, `githubUrl`, `facebookUrl` and `instagramUrl` beside `linkedinUrl`, whole addresses, left out when not known. Hunter.io gives handles, which the adapter makes addresses of.
