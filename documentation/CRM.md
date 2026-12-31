# CRM

The CRM library app (forge iteration 40, `forge/documentation/plans/040-CRM.md`). Foundation holds the `crm` library app: entity types, roles, command, query and tool graphs. Forge seeds it into every tenant and holds the CRM app's pages (40e), Mail's interactions (40f) and the golden test (40h). Invoicing, Support, the Nexus and Forms use its companies and contacts.

## Built in forge 40d: the `crm` library app

`features/crm/app` (`crmapp`, app id `crm`) is laid out as Calendar's library app is: `files/app.json`, `files/entities/*.json` and `files/graphs/*.json`, embedded as `crmapp.Files` (Forge's `starter.LoadApps` appends `LoadDir(crmapp.Files)`) and given as an export document by `crmapp.Document()`. `TestDocument` checks that every manifest part has a file and every graph is used.

- **Entity types** (owner `app:crm`):
  - *Company* (`crmCompany`): `name`, `domain` (lower case), `industry`, `size`, `owner` (user), `tags`.
  - *Contact* (`crmContact`): `name`, `email` (lower case, what imports match on), `phone`, `title`, `company`, `owner`, `tags`, `source`.
  - *Pipeline* (`crmPipeline`): `name`, `default`.
  - *Stage* (`crmStage`): `pipeline`, `name`, `position` (rank scoped by pipeline), `probability` (0 to 100), `category` (`open`, `won`, `lost`).
  - *Deal* (`crmDeal`): `name`, `amount` (money in USD), `pipeline`, `stage`, `position` (rank scoped by stage), `closeDate`, `probability`, `company`, `contacts` (to-many), `owner`, `state` (`active`, `proposed`).
  - *Activity* (`crmActivity`): `type` (`call`, `email`, `meeting`, `note`, `message`), `subject`, `body` (markdown), `due`, `done`, `contact`, `company`, `deal`, `source` (`{link, title, kind}`), `at`, `owner`.
  - *Saved view* (`crmSavedView`): `entity`, `name`, `where`, `filter`, `sort`, `owner`, `shared`.
  - Companies, contacts, deals and activities are large tables (`storage: {projection: "sql"}`). The indexes cover owner, domain, email, company, name, stage with position, pipeline, and activities by contact, company and deal with `at`.
- **Roles and rules**:
  - Both roles hold every action on every type. *Sales manager* is the installer's role; *Sales rep* is the other.
  - The types' own `create`, `update` and `delete` rules decide who writes what. A company, contact, deal or activity is written by the app, the tenant's Owner, a Sales manager (`principal.hasRole('manager', 'tenant')`), or a person whose id is its `owner`, before and after the change. One with no owner is shared, so any rep may change or claim it.
  - So a rep cannot give a deal away by `record.update`. Pipelines and stages are written by managers alone. A saved view is read by its owner, or by everyone when `shared`.
  - The queries' action is `record.read` on the tenant, as every app's is, so CRM users are also tenant members (Editors, `identity.DefaultMemberRole`). The fence keeps the records themselves to the CRM roles.
- **Commands** (installed as `crm.<type>`):
  - `deal.moveStage {stage, after?, before?}` on the deal:
    - Checks the stage is in the deal's pipeline.
    - Moves the deal with the new *Move record* node (Records.md › *Built in forge 40d*), at the end of the column when no neighbour is given, and sets the probability to the stage's when it was the old stage's or empty.
    - Logs a note activity in the same commit. Two moves at once both commit in turn, the later winning, both logged.
  - `deal.accept` and `deal.dismiss` act on a proposed deal: accept activates it, dismiss deletes it.
  - `pipeline.create {name, default?, stages?}` makes a pipeline with its stages, Lead, Qualified, Proposal, Won and Lost when none are given, at most 11. With `default`, it takes the default from the others.
  - `record.reassign {entity, owner}` is for Sales managers only, checked with *Has role*, on the target company, contact, deal or activity.
- **Queries**:
  - `pipelineDeals {pipeline}`: the stages in order, each with its active deals in order, their count and total.
  - `timeline {contact | company | deal}`: activities newest first, at most 200.
  - `pipelineTotals {pipeline, groupBy: stage | owner}`: count, total and weighted amount per group, with totals.
- **Tools** (manifest `tools`, as the caller):
  - `crm.findContact {email | name}`: contacts with their company and open deals.
  - `crm.logActivity`
  - `crm.createDeal`: the default pipeline's first open stage when none is given, at the end of its column. It makes a proposal when `propose` is set or the calling agent's `autonomy` is `suggest`. A run confined to some records (its reach) may make a deal only for a company or contact among them, or with `source` naming one of them (`workbench:<entity>/<id>`, such as a Mail thread; forge 40f).
  - `crm.updateDeal`: refuses `stage` and `owner`.
  - `crm.moveDeal`: through `deal.moveStage`.
  - `crm.importContacts`: up to 500 rows through `record.upsert`, matched on the trimmed, lower-cased email.
  - `crm.agentOptions`
  - The write tools keep to the run's `reach`.

Tests: Forge's `go test ./features/starter/crm`, over the full stack with a policy and the large tables.
- A rep changes their own deals, not others', and cannot give one away or reassign.
- A manager reassigns, and the rules follow the new owner.
- A move lands between its neighbours and is logged; the probability follows the stage unless set by hand; another pipeline's stage is refused.
- Two people moving one deal at once end in one stage, both logged.
- 1 000 contacts imported twice are updated, not duplicated.
- One owner's page among 10 000 contacts is read from the table in milliseconds.

Not built:
- A default pipeline seeded per tenant: a library app has no seed records yet, so 40e's first open or a manager makes one.
- A per-tenant currency: amounts are USD.
- An `entity:<type>.read` action for an app's queries.

## Built in forge 63l-2: company research from its website

A company's website fills in what it does and its recent news, for sales calls. Everything is blueprints in the `crm` app; pages are read only through `web.pages@1` ([Web.md](Web.md)).

- **Fields on `crmCompany`:** `website`, `summary`, `offerings` (tags), `headquarters`, `founded`, and the research's own: `researchState` (idle, running, done, failed), `researchedAt`, `researchNote`, `researchRuns`, `researchPages`, `researchSources` (per field: the value research wrote, the page it came from and when) and `researchSuggestions` (values research found for fields a person had typed).
- **`crmCompanyNews`:** a press release, news item, blog post, event or hiring post found on the site (`company`, `title`, `url`, `date`, `kind`, `summary`, `whyItMatters`, `source`, `foundAt`, `announce`), indexed by company and date.
- **`crm.company.research {website?}`** (command): sets the website (and the domain when empty) and marks the company running; refused without a website or domain. The trigger `crm-onResearchAsked` then enqueues the job `crm-researchCompany` **as the app**, keyed `crm-research-<company>-<day>-<run>`, so a second press while it runs starts nothing.
- **The job** finds the site's pages (`web.discover`), reads at most 8 (home, about, products, services, customers, pricing, the newsroom), reads its feed, gathers dated news items from the feed, the sitemap and the newsroom's links (reading up to 4 that lack a date or text), and calls the agent graph `crm-researcher` (`llm.complete`, feature `crm-research`, a JSON schema). The agent's output keeps only facts whose source URL is a page it was given and news whose URL was among the items; the rest is `dropped` and named in `researchNote`.
- **`crm.company.saveResearch`** (command, only the app may send it) writes a field when it is blank or still holds the value research last wrote (`researchSources`); otherwise the value becomes a suggestion and the person's value stays. News is created once per URL. A press release dated in the last 30 days, found on a company researched before, is marked `announce`, and the trigger `crm-onCompanyNews` notifies the company's owner once (key `crm:<company>:news:<item>`).
- **Triggers:** `crm-onCompanyCreated` researches a new company that has a website or domain (setting `researchOnCreate`, on by default); `crm-onResearchDay` researches, daily at 06:00, up to 50 companies with active deals whose research is over 30 days old (setting `researchMonthly`). `researchMonths` (12) is how far back news counts.
- **Tools:** `crm.researchCompany {company?, name?, website?}` finds the company (by id, else by domain) or makes one owned by the caller, and starts research; `crm.callPrep {company}` gives the summary, facts, news of the last 90 days, open deals and the latest activities, with passages the chat cites (each fact links to the page it came from).

Tests: Forge's `TestCompanyResearch` in `go test ./features/starter/crm`, against Foundation's Northwind Robotics test site (`webtest`) and a scripted model: two research rounds, a fact with no page behind it dropped, robots.txt honoured, news kept once, the rep's own value kept with a suggestion, the owner notified of a new release, call prep's passages, refusals without a website and for a person sending `saveResearch`.

Forge 63l-3 draws it in Forge's CRM (its `CRMApp.md` › *Built in forge 63l-3*): *New company* with a website, the *Research* card, and *Accept* on a suggestion, which sets the field and its `researchSources` entry (so research may refresh it later) and drops the suggestion.

## Built in forge 62k-3: enrichment

The CRM looks people and companies up at the tenant's data provider through `crm.enrichment@1` ([Enrichment.md](Enrichment.md)), never on its own: a person presses *Enrich*, asks the chat, or ticks *Enrich* on an import.

- **Settings and budget**: `crmEnrichSettings`, one record with id `enrichment` (made by a Sales manager or the tenant's Owner): `connection` (a `connection` field for `crm.enrichment@1`, so the app may use it), `monthlyBudget` (500 lookups by default), and this month's `month`, `lookups` and `credits`, counted only by the save commands. The budget is checked before each lookup; jobs running at once may pass it by a few.
- **Fields**: contacts gain `emailStatus` (valid, invalid, catchAll, disposable, webmail, unknown), `linkedinUrl`, `seniority`, `department`, `location`; companies `employees`, `linkedinUrl`, `location`, `description`; both `enrichState` (idle, running, done, failed), `enrichedAt`, `enrichNote`, `enrichConfidence`, `enrichSources` and `enrichSuggestions`.
- **Commands**: `crm.contact.enrich` and `crm.company.enrich` (refused without an email, LinkedIn profile or company to look a contact up by, or without a domain or website for a company) mark the record running. The triggers `onContactEnrichAsked`/`onCompanyEnrichAsked` enqueue `crm-enrichContact`/`crm-enrichCompany` **as the app**, keyed `crm-enrich-<contact|company>-<id>-<seq>`; that id is also the provider lookup's key, so a retried job pays once. The contact job checks the email with *Verify email* (free) and calls `person.enrich` (by email, else LinkedIn, else name with the company's domain); the company job calls `company.enrich`.
- **Saving**: `crm.contact.saveEnrichment` and `crm.company.saveEnrichment`, sent only by the app (refused for anyone else), write each field while it is blank or still holds what enrichment wrote last (`enrichSources`), and put a different value a person typed in `enrichSuggestions`, as research does. A contact's `emailStatus` comes from the check of its own email; a contact with no company is linked to the CRM company with the domain found. A company size band becomes the `size` option. A company never researched, with a domain, is marked for research (`researchState` running) in the same commit, so 63l reads its website next. The lookup is counted on the settings record in the same commit.
- **Tools**: `crm.enrichContact {contact | email}` and `crm.enrichCompany {company | domain}` (write; the chat asks first), and `crm.importContacts` gains `verify` (each email checked by *Verify email*; invalid and throwaway rows skipped and returned as `skipped` with why, the rest keeping `emailStatus`) and `enrich` (each imported contact marked running, so each gets its own keyed job).
- Tests: Forge's `TestCRMEnrichment` against the Enrichment test server. Every fixture that seeds Forge's starter registers `enrichment.Contribute`, `enrichtest.Contribute` and `enrichment.ContributeVerify`.

## Built in forge 63m-2: prospect watches and triage

A watch finds companies that could buy in public posts (Hacker News through `community.posts@1`, [Community.md](Community.md), and feeds through `web.pages@1`). Everything is blueprints in the `crm` app.

- **`crmProspectWatch`:** `name`, `owner`, `brief` (who we sell to, in the rep's words), `buyerRoles` (tags; the plan named Go to market's segments and personas, but a relation from `crm` to `gtm` would make a cycle, so 63m-3 reads 62a's personas by name), `keywords` (a cheap filter), `hnKinds` (launch and show when empty), `queries` (at most three searches), `hiring` (this month's Who is hiring thread), `feeds` (at most five), `connection` (a `community.posts@1` connection in place of Hacker News, which is how tests reach the Community test server), `dailyBudget` (100 posts a run), `minFit` (60), `active`, and the job's own `runState`, `runs`, `lastRun`, `lastFound`, `lastNote`, `cursors` (`{recent}`) and `seen` (the last 3000 post keys). Owner-based rules like companies; reps change their watches with `record.*`.
- **`crmProspect`:** `kind` (company; person from 63m-3), `name`, `website`, `domain`, `handle`, `watch`, `foundBy` (community, search, hiring, feed), `posts` (`[{site, id, url, postedAt, kind, title, quote}]`, newest first, at most 20), `signals`, `fit`, `whyFits`, `state` (new, kept, dismissed, added), `dismissReason`, `decidedAt`, `foundAt`, `lastSeen`, `matchedCompany`, `owner` (the watch's), `basis` (legitimate interest). No email or phone field exists. Its `access.commands` lets only `crm.prospect.save`, `keep`, `dismiss` and `purge` write it.
- **Running:** `crm-onProspectDay` (07:00 UTC) enqueues `crm-prospectWatch` as the app for each active watch, keyed `crm-prospectWatch-<watch>-<day>`; `crm.prospect.watch.run` marks a watch running and `crm-onWatchRunAsked` enqueues it keyed `…-<day>-r<runs>`. Both use the job key `crm-watch-<watch>`, so one watch's runs go one at a time.
- **The job** reads *Recent posts* from the watch's cursor (100 a run), its searches since its last run, the hiring thread's direct replies and its feeds; drops posts already seen and (with keywords) posts without one; sends at most `dailyBudget` posts in batches of 20 to the agent graph `crm-prospectTriage` (`llm.complete` at the Fast level, feature `crm-discover`, a JSON schema) with the rep's last 20 keeps and dismissals and their reasons as examples. The agent keeps a prospect only when its quote is found, word for word (case and spaces aside), in the post it names. Prospects below `minFit` are left out. A company already in the CRM (by domain, then by name) is not a prospect: its owner (else the watch's) is notified (`prospectSignal`, key `crm:watch:<watch>:<company>:<post>`). A company the watch found before gets the post as evidence. Prospect ids are `p-<watch>-<domain or name>`, so two processes make one.
- **`crm.prospect.save`** (only the app) writes the run in one commit: new prospects, evidence on known ones, and the watch's cursors, seen posts, `lastRun`, `lastFound`, `lastNote` and `runState` done. It is refused when the watch's `lastRun` is not the one the job read, so a retried or overlapping run never saves twice. Then a digest goes to the watch's owner (`prospectDigest`, key `crm:watch:<watch>:<day>`, linking to the watch).
- **Keep and dismiss:** `crm.prospect.keep` and `crm.prospect.dismiss {reason?}` set the state and `decidedAt`. They are refused for a prospect already added.
- **Retention:** `crm-onProspectRetention` (03:00 UTC) sends `crm.prospect.purge` (only the app; refused for kept or added prospects and for ones younger than the setting) for new and dismissed prospects found more than `prospectRetentionDays` (90) ago, at most 500 a day.
- **Tools:** `crm.prospects {watch?, state?, limit?}` (read; `state` any for every state) and `crm.discoverProspects {watch? | brief, query, kinds?, since?}` (write: runs a watch now, or searches Hacker News and triages against a brief, returning candidates with their quotes and saving nothing).

Tests: Forge's `TestProspectWatch` in `go test ./features/starter/crm`, against the Community test server (its Go helpers `Post`, `Reply`, `Calls`) and a scripted model: a launch and a hiring reply become prospects with their quotes, a made-up quote and an unknown post are dropped, a company in the CRM notifies its owner, the digest; keep and dismiss, refusals for a rep saving or changing a prospect and for purging a kept or new one; a second run reads on from the cursor, triages only the new post with the rep's decisions in its prompt, and adds it to the kept prospect; both tools. Every fixture that seeds Forge's starter registers `community.Contribute`, `communitytest.Contribute` and `community.ContributeNodes`.

## Built in forge 63m-3: decision makers

A company prospect with a fit of 60 or more gets the people who decide there, found in its posts and on its own site. Everything is blueprints in the `crm` app.

- **Fields:** `crmProspect` gains `role`, `companyName` and `company` (a person prospect's company prospect), and on a company `peopleState` (running, done, failed), `peopleRuns`, `peopleFound` and `peopleNote` (who was dropped and why). Person prospects have `kind` person and ids `<company prospect id>-<name slug>`. Still no email or phone field.
- **Starting:** the watch job creates a prospect with `fit` ≥ 60 with `peopleState` running; `crm.prospect.findPeople` (Sales rep and up; refused for a person, or a company with neither website nor posts) does the same by hand and counts `peopleRuns`. `crm-onPeopleAsked` enqueues `crm-findDecisionMakers` as the app, keyed `crm-people-<id>-<peopleRuns>`.
- **The job** reads again up to three of the prospect's posts (*Thread* through the watch's connection, or *Read web page* for a feed post) and up to three of the company's pages (*Find site pages* with kind `team`, else `about`), and gives them to the agent graph `crm-decisionMakers` (`llm.complete` at the Fast level, feature `crm-discover`, a JSON schema) with the watch's `buyerRoles` (else its brief) as the roles that decide. The graph keeps a person only when the source is one of the pages given, the quote is found in that page word for word (case and spaces aside), the quote holds the name, the name has no `@` or digits and is at most 80 characters, and the agent says they decide. Dropped people are named in `peopleNote`.
- **`crm.prospect.savePeople`** (only the app) writes the people in one commit: a person prospect each (`role`, `companyName`, `company`, `watch`, `foundBy`, the source as a post entry with its quote, the company's `fit` and `whyFits`, `owner`, `basis` legitimate interest), updating people found before, and the company's `peopleState`, `peopleFound` and `peopleNote`.
- **Add to CRM:** `crm.prospect.toCrm {prospect, people?}` (Sales rep and up; refused for a person prospect or one already added) uses the CRM company with the prospect's domain, else creates `crm-<prospect id>` (name, website, domain, owner the caller; research starts when `researchOnCreate` is on), creates a `crmContact` `<person id>-c` per chosen person (all when `people` is left out) with name, title (the role), company, owner and a `source` naming the prospect and the post, never an email, and marks the prospects added with `matchedCompany` and `matchedContact`. There is no tool for it: agents only propose it, a person presses it. A suppression check is not needed, since nothing reachable is stored.
- **Tool:** `crm.prospects` takes `kind` (company by default, person or any) and lists each company's people (`{id, name, role, state}`).

Tests: Forge's `TestDecisionMakers` in `go test ./features/starter/crm`, against the Community test server, the web test site and a scripted model: a launch post and the company's about page give three people, each with a quote; a person who does not decide, a made-up source, an email for a name and a quote without the name are dropped and named; the refusals; *Add to CRM* with two of them makes the company and two contacts without an email; the tool lists the people under their company.

## Built in forge 7r-3: groups of contacts

A group is who a person writes to, or works through, together: beta testers, the customers of one city. Everything is blueprints in the `crm` app.

- **`crmGroup`:** `name`, `description`, `kind`, `view`, `owner`, `shared`, `keptBy`, `changedAt`. A `picked` group holds people put in one by one, each a **`crmGroupMember`** (`group`, `contact`, `addedBy`, `at`, `ref`, and the group's `owner` and `shared`; its id is `<group>-<contact>`, so putting someone in twice is once). A `rule` group holds nobody: whoever its saved view over contacts (`view`) matches when it is read.
- **Who reads and changes one:** its owner, or everyone in the CRM once `shared`; its owner and managers change it. Of its people a reader sees only the contacts they may read. A group by a rule can be shared only when its view is.
- **Kept by an app:** a group with `keptBy` (an app's id) is changed only by an app; the app hands it to people by emptying it. Forge's waiting list keeps four this way.
- **Commands**, the only ones that write either type: `crm.group.create|update|delete`, `crm.group.add {contacts?, people?: [{name, email, source, ref}], from?}` and `crm.group.remove {contacts?, refs?}`, at most 500 of each at once and 900 people picked into one group. `people` finds the contact with the address, which keeps its own name and owner, or makes one; `from` takes them out of other groups in the same commit, so nobody is seen in two; `ref` is what an app knows a person by, and a changed address for the same `ref` replaces them.
- **`crmContact` gains `noGroupMail`** (when) and `noGroupMailWhy`: they asked not to be written to as one of a group. It holds for every group and mail account.
- **Queries:** `crm.groups` (each with its count and whether the caller may change it) and `crm.groupPeople {group}`: the people, each with `skip`, why an email to the group leaves them out (no address, asked not to be written to, the same address twice), and `count`, `reach` and `skipped`. Whatever writes to a group reads who from here.
- **Tools:** `crm.groups`, `crm.addToGroup {group, contacts?, people?, create?}`, and `crm.importContacts` takes a `group`.
- ***Query* and *Aggregate* read a request made with `fromPairs`**: they ignored one before, filter and all, and read every record. A request that is not an object is now an error.

Tests: Forge's `TestGroups` in `go test ./features/starter/crm`; `TestRequestFromPairs` here.

## Changed in forge 099-085: archiving and deleting

- **Archived**: `crmContact` and `crmCompany` have `archived` (when), and a `crmDeal` the state `archived`. Set them with `record.update`; clear the date, or set the state to `active`, to bring one back. Lists leave archived records out, `crm.groupPeople` skips archived people, and whatever sums deals asks for `state` `active`. `crm.findContact` still finds them and says `archived`.
- **Deleted**: `record.delete`, by whoever may change the record. The triggers `onContactDeleted`, `onCompanyDeleted` and `onDealDeleted` then send **`crm.record.unlink {entity}`** (the app only, refused while the record exists) until nothing names it, 150 records of each kind at a time: deals and contacts lose the reference, group members go, prospects lose their match, activities lose it or, when about nothing else, are deleted, and so is a company's news. Records of other apps, such as an invoice, keep the id and show no name. A new type in this app that names one of the three is added there.

Tests: Forge's `TestNewAndDelete` in `go test ./features/starter/crm`.

## Changed in forge 099-086: profile links

- **Fields** of `crmContact` and `crmCompany`, beside `linkedinUrl`: `xUrl`, `githubUrl`, `hackerNewsUrl`, `blueskyUrl`, `mastodonUrl`, `facebookUrl`, `instagramUrl`, `youtubeUrl`, `tiktokUrl`; text with `format: "url"`, as `website` now is.
- **`crm-researchCompany`** passes each page it reads through *Company's profiles* (`Web.md` › *Changed in forge 099-086*) and gives `crm.company.saveResearch` the links with the page each is on. They need no model, so a research whose agent failed keeps them.
- **`crm-enrichContact`** reads, after the provider's lookup, the company's home page, up to two team pages and an about page (the CRM company's website, else the domain the provider gave, else that of a working address), with *Person's profiles* for the contact's full name. The provider's links win; `enrichSources.<field>.url` is the page a link came from.
- **`crm.prospect.toCrm`** sets a company's `hackerNewsUrl` to the account that launched or showed it on Hacker News, and a contact's when the quote that names them has them introduce themselves in a post there. `crmProspect.posts` keep their `author`.
- A typed link is kept and another offered as a suggestion; addresses are compared without scheme, `www.`, a last `/`, and with `twitter.com` as `x.com`. Research may replace a link enrichment wrote.
- **One enrichment per request**: `crm-onContactEnrichAsked` and `crm-onCompanyEnrichAsked` read what the change set (`values`, `seq`), not the record as it is when they run. Before, a change made just before *Enrich* was pressed could start a second enrichment, which counted a second lookup.

Tests: Forge's `TestCompanyResearch`, `TestCRMEnrichment` and `TestDecisionMakers`.

## Changed in forge 099-087: letting go of any number of records

`crm.record.unlink` wrote its records in loops, four steps each, and a command graph runs at most 200 steps, so deleting a contact that about 45 or more records named failed on every retry and left them all. It now writes them with *Write records*, and so do `crm.group.add`, `remove`, `update` and `delete`, which failed for groups of the same size. A group of 900 people is near the other limit, a command's 2 seconds.

**What a failed clean-up left behind** is cleaned up by retrying its job (Administration › Jobs, the CRM's dead *A contact was deleted*, *A company was deleted* or *A deal was deleted*) once the CRM is updated: a dead job is kept, and a retry runs the installed version's graph.

Tests: Forge's `TestDeleteWhatManyName` in `go test ./features/starter/crm`.

## Changed in forge 099-123: notes on a contact

`crmContact` has `notes` (`longText`): what somebody keeps about a person that no other field holds. The Import page puts a lead list's comments there (Forge's `CRMApp.md`). What was said or done on a day is still an activity.

## Changed in forge 099-119: follow-ups

A follow-up is a `crmActivity` with a `due` that is not `done`: the fields were there, and nothing read them. It is planned with `record.create` or the `crm.logActivity` tool, moved and removed with `record.update` and `record.delete`, and shows on the timeline once it is done.

- **The reminder.** The trigger `onFollowUp` reads what the change set (`due` or `done`) and, while the follow-up is open and due no more than 24 hours ago, enqueues `crm-followUpDue` at that time, its id naming the activity and the change. The job reads the activity again and does nothing when it was done, moved or deleted meanwhile. Otherwise it notifies the owner, or whoever planned it, with a link to the contact, else the deal, else the company, and a *Done* button. The notification's key is `crm:followup:<activity>:<due>`, so a retry notifies once, and moving it notifies again. An import of old activities reminds nobody.
- **`crm.followUp.done {id}`** marks it done and sets `at`, when it happened, to now. Sent twice, it changes nothing.
- **`crm.followUps {contact?, company?, deal?, everyone?}`** is the open ones, soonest first, each `overdue`, `today` or `later` by the viewer's profile zone, with the names of what it is about, and their counts. It runs again by itself when the next falls due and at midnight. With a contact, company or deal they are everybody's on it, else the caller's own unless `everyone` is set. The `crm.followUps` tool gives a model the same.
- **Go to market** scored an activity when it was created, so planning a call scored it as made. `gtm-onScoreActivity` now scores one when it is done, once.

Tests: Forge's `TestFollowUps` and `TestFollowUpPages`.

## Changed in forge 099-124: something to do first

A follow-up may begin with something to do before the person is reached. The activity's own `type` (which gains `linkedin`, *LinkedIn message*) and `subject` are the message; what comes first is in two more fields, so the two stay one record with one `due`.

- **Fields**: `todo`, what is to be done first; `todoAt`, when it was done; `task` and `taskProject`, the ids in Tasks when it is a task there too. The library only keeps those two: whoever makes the task sets them and keeps the two in step, as Forge's CRM app does.
- **`crm.followUp.ready {ready?}`** ticks off what comes first, or opens it again with `ready: false`; it is refused where nothing comes first. `crm.followUp.done` finishes the whole and sets `todoAt` too.
- **The reminder** names what is still to be done first and has no *Done* then. When somebody else, or an app, ticks the first part off, the owner is told it is time for the message (`crm-onFollowUpReady`, key `crm:followup:<id>:ready:<todoAt>`); who ticks it off themselves is not.
- **`crm.followUps`** gives `todo`, `todoAt`, `first` (still to be done), `task` and `reach {contact, name, phone, email, linkedin}`: the contact's, a deal's first contact's, or a company's LinkedIn page. `crm.timeline` gives `todo`, and `crm.logActivity` takes it.
- **`crm.myDay`** leaves out one whose first part is an open task in Tasks, which My day lists under Tasks.

Tests: Forge's `TestFollowUpFirst`.

## Changed in forge 099-130: things to do, from a note

- **The type `todo`** of `crmActivity` is a thing to do about somebody, with no message after it. It needs a `due`, is finished with `crm.followUp.done`, and is on the timeline, in `crm.followUps` and in `crm.myDay` like any follow-up; its `task`, when it is one in Tasks too, is the thing itself. Go to market does not score it.
- **Fields** of any planned activity: `about`, the words of the note it came from; `from`, the activity it was planned from; `list`, shared by the things to do planned together (the id of the first; index `by_list`).
- **`crm.todo.add {items: [{title, task?}], due, contact?, company?, deal?, about?, from?, taskProject?}`** plans up to 50 in one commit. Its target is the first one's id, and the others are `<target>-2` and on.
- **The reminder** comes once for a list, an owner and a time, naming the first five; it has *Done* only when one is left. `crm.followUps` and `crm.timeline` give `about` and `from`, and `crm.logActivity` takes `about` and the type.
- **Ways out**: each is changed with `record.update` and deleted by itself; deleting the first of a list leaves the others.

Test: Forge's `TestFollowUpFromANote`.

## Changed in forge 099-120: follow-ups in My day

`crm.myDay {tomorrow, zone?}` is the CRM's section of *My day*, *Follow-ups*: the caller's own activities with a due time by the end of tomorrow that are not done, late ones first, each opening its contact, else its company, else its deal. Forge's `TestMyDaySection` tests it.

## Changed in forge 099-121: a person's own choices

*Preference* (`crmPreference`) is what one person chose in the CRM, its id theirs: `person`, `startHere` (`shown` or `hidden` for the *Start here* list on Forge's Dashboard; empty shows it until its steps are done) and `imported` (whether they have imported contacts). Only that person reads or changes it, not even a Sales manager. Deleting it goes back to the defaults. Forge's `TestStartHere` tests it.

## Changed in forge 099-129: changing pipelines and stages

Sales managers change what `pipeline.create` made. Every one of these is a command of the `crm` app, and none of them deletes a deal:

| Command | What it does |
|---|---|
| `crm.pipeline.update {name?, default?}` | Renames it, or makes it the one new deals go to |
| `crm.pipeline.delete {moveTo?}` | Deletes it with its stages. Holding deals, it needs `moveTo`, another pipeline: each deal goes to the stage there of the same name, else the first of the same kind (open, won or lost). The default passes to `moveTo`, else to the first of the others by name. An empty one may go even when it is the last |
| `crm.stage.add {pipeline, name, probability?, category?, after?}` | At most 20 stages, no name twice |
| `crm.stage.update {name?, probability?, category?}` | Deals whose chance was the stage's get the new one, those set by hand keep theirs. The kind changes only while no deal is in the stage |
| `crm.stage.move {after?, before?}` | Its place among the stages |
| `crm.stage.delete {moveTo?}` | Holding deals, it needs `moveTo`, a stage of the same pipeline and kind. The last open, won and lost stage stay |

- **Nothing is won, lost or reopened by it**: a deal only ever goes to a stage of its own kind. Archived deals move too, since bringing one back needs a stage. No activity is logged on a deal moved this way.
- **Hundreds of deals**: at most 300 move in one commit (400 for a change of chance). With more, the stage or pipeline keeps where the rest go in its field `into`, and the app's triggers `onStageClosing`, `onPipelineClosing` and `onStageChance` send the command again until it is done. A record with `into` is being deleted: leave it out of what people choose from, and make no deal in it.
- **A deal put in a stage while it was deleted**, or left by a raw `record.delete` of a stage, is taken out by the trigger `onStageDeleted` (`crm.stage.rehome`). A raw delete of a pipeline is not put right.
- **What listens to deals changing stage takes none of this for a sale's progress**: `workflows-onDeal`, `clients-onDealWon` and `gtm-onSequenceDeal` pass over a deal whose old stage is gone or has `into`, and Workflows passes over a chance that only followed its stage. A new listener does the same. A deal a person moved by hand moments before its old stage is deleted may be passed over with them.
- **A sequence that ends at a stage** (`gtmSequence.exitStage`) follows it: the Go to market app's trigger `onStageDeleted` names the stage the deals went to, or clears it.

Forge's `TestChangePipelines`, `TestDeleteStagesOfHundreds` (720 deals), `TestSequencesOutliveTheirStage` and `TestPipelinePage` test it.

## Built in forge 40j: deals imported
- **`crm.deal.import {rows}`**, on any new id: at most 500 deals of one pipeline in one commit, each `{name, pipeline, stage?, amount?, closeDate?, probability?, company?, contacts?, owner?}` and any other field of the type. A stage left out is the first open one, a probability left out the stage's, and they go to the end of the pipeline in the file's order. A row it refuses is named, `args.rows.<n>.<field>`.
- **`crmDeal.imported`** says when. Nothing has just happened to such a deal, so `workflows-onDeal` and `clients-onDealWon` pass over its making; a later move of it counts. A new listener does the same.

## Built in forge 40l: duplicates merged
- **`crm.record.merge {entity, from, values?}`** on the contact or company that is kept: `values` holds the chosen value of each field where the two differ; what only `from` has is taken, tags are put together, and both notes are kept unless one is chosen. The person needs the right to change both. `from` is archived, named *… (merged)*, with `mergedInto`, `mergedAt` and no address (`emailWas` says what it was). It cannot be taken back. A record that took one in less than two minutes ago cannot be merged away yet.
- **Other addresses**: `crmContact.otherEmails` and `crmCompany.otherDomains`, filled by a merge and edited by people. `crm.findContact`, `crm.importContacts`, `crm.group.add` and what matches tickets, bookings and sign-ups find a contact by them; so does whatever is built to find one by address.
- **What named the merged one follows, in each app by itself**: a trigger on `mergedInto` being set (`onContactMerged`, `onCompanyMerged`) sends that app's `<app>.merge.follow {entity, into}`, as the app only and until nothing is left. `crm`, `billing`, `support`, `followups`, `clients` and `gtm` have one. **A new app whose records name a contact or company adds its own.** In Billing the PDFs already made stay as sent. In Clients a client's id stays, so a client is looked up by its company as well. In Go to market the two profiles become one, a sequence the merged contact is in ends, and consent is never loosened: what either withdrew is withdrawn, and what the merged one granted counts only for the same address.
- **`crm.duplicates {entity, id?}`** and the tool `crm.findDuplicates`: groups of `{why, records}` by the same address or name, at most 10,000 of each compared. A model finds and does not merge.
- **Deleting** the record that was kept deletes those merged into it.

## Built in forge 40m: why a deal was lost
`crmDeal.lostReason` (`price`, `competitor`, `budget`, `timing`, `silent`, `fit`, `other`) and `lostNote`. `crm.deal.moveStage` and the tool `crm.moveDeal` take `reason` and `note` with a move to a stage of the kind *lost*, and refuse them for another; the logged move holds them. A page may write the two fields after the move with `record.update`. A move to any other stage empties both.

Forge's `TestDealImport`, `TestImportedDealsStartNothing`, `TestMergeContacts`, `TestMergeCompanies` and `TestLostReason` test these.

## Changed in forge 57a: fields of a business's own

Contacts, companies and deals take fields people add ([Records.md › Fields people add](Records.md#built-in-forge-57a-fields-people-add)), up to 100 shown on each. A Sales manager adds, changes and removes them (`entity:crmContact.define` and the like in the role); everybody who may change the record fills them in, with `record.update`. An update of the CRM leaves them alone.

**With forge 57c** the CRM's own parts know them:
- `crm.ownFields {entity?}` lists them with their choices, and `crm.setOwnFields` fills them in by name, as the person who asks; `null` clears one. A name or choice there is none of is refused with those there are. Neither makes, changes or removes a field.
- `crm.findContact` gives them as `own` on each contact, company and deal, and `crm.callPrep` adds the company's.
- `crm.record.merge` treats them as any field, and leaves out removed ones.

## Built in forge 63c-2: phone calls

The CRM's own records of the calls its people make through `voice.calls@1` ([Voice.md](Voice.md)).

- **`crmCall`**, written only by the `crm.call.*` commands: `who`, `contact`, `company`, `deal`, `owner` (the caller), `connection`, `carrierCall`, `client` (the browser window that has the sound), `from`, `to`, `extension`, `state` (`starting`, `ringing`, `answered`, `ended`), `held`, `outcome` on the line, `reason`, `result` (what came of it, as the caller says), `notes`, its times, `seconds`, `recorded`, `announcement`, `recording`, `activity` and `wrapped` (the caller is done with it). Every sales rep reads them.
- **`crmCallSettings`**, one record `calls`: the phone carrier `connection`, the `number` calls come from, `record` (off) and the `announcement`. A Sales manager's. Emptying the connection, or deleting the record, turns calling off.
- **`crmCallLine`**, one a person, with their user id as its id: the `number` they call from in place of the shared one. Theirs or a manager's to set and delete.

**How a call goes** (its steps since forge 63c-3), each a person's own press or their window's:

1. `fn-crm-startCall {contact?, company?, deal?, to?}` sends `crm.call.start`, which reads the number, refuses a second call at once and writes the call. Nobody is rung yet.
2. `fn-crm-joinCall {call, window}`, from a window that has the microphone, sends `crm.call.join`: the first window has the sound, as `client` `u<user>-<window>`. It answers `{provider, client, token, expiresAt}`, given to that window alone.
3. `fn-crm-placeCall {call}`, once the window has joined, has the carrier ring that client and then the number, with the key `crm-<call>`, and keeps the carrier's id with `crm.call.placed`.

`crm.call.failed {reason, canceled?}` ends a call that never got there: no microphone, the carrier refused, or, with `canceled`, the caller hung up first, which also lets go of it. From then on only the carrier's events move it: four triggers send `crm.call.heard` as the app, by the event's key. Never write a call's state from a page.

- `fn-crm-hangUp`, `fn-crm-holdCall {on}`, `fn-crm-pressKeys {digits}` and `fn-crm-callNumbers {connection?}` are the other presses. They are no tools: only a person may.
- **When it ends**, one `crmActivity` of type `call`, id `call-<call>`, is made in the same commit, such as *Called Ada Byron · 4 min*. A failed call, or one to a bare number, has none.
- **`crm.call.save {notes?, result?, done?}`** writes on the call and the activity together, during the call or after.
- **`crm.myCall`**: the caller's call until they are done with it, and whether they can call (`ready`, `why`).
- **A call that got lost**: every five minutes `crm-onCallsCheck` asks the carrier about each call going on for over two minutes. One it never had, or does not know, ends as failed.

**Deleting.** `crm.call.delete` (the caller's own, any for a manager, never while it goes on) takes the activity too, and its recording (below). Deleting a contact deletes the calls with them, since a recording is their voice; deleting a company or deal only lets go of it. A merged contact's or company's calls follow the merge.

Forge's `TestCalls`, `TestCallsLookedAt` and `TestCallBar` test these.

### Whom not to call (forge 63d-1)

`crm.call.start` refuses a call, saying why, in three cases, whichever page asks. There is no way past it.

- **A contact who asked not to be called**: `crmContact.noCalls` (since when) and `noCallsWhy`, set and lifted by `crm.contact.noCalls {on, why?}` (whoever may change the contact). Marking also lists their number, unless it has an extension, which is a switchboard's; lifting takes that number off again. Merging keeps either's mark. The result `noCalls` (*Asked not to be called*) of `crm.call.save` marks the contact, if the caller may change them, and lists the number.
- **A number on the business's list**: `crmNoCall`, its id the number's digits: `number`, `shown`, `why`, `contact`, `at`. `crm.noCalls.add {numbers, why?}` (every sales rep) reads up to 500 from pasted text; adding one again changes its reason. `crm.noCalls.remove` is a Sales manager's. An entry follows its contact's merge, and stays when the contact is deleted. The national do-not-call register is not read.
- **Outside the calling hours**: `crmCallSettings.hoursFrom` (08:00), `hoursTo` (21:00; `24:00` is midnight), `callDays` (`every`, `notSunday`, `weekdays`), by the clock where the number is ([Voice.md](Voice.md)). An area in several time zones must be inside the hours in each. A number that does not say goes by the settings' `zone`, else the caller's, which `fn-crm-startCall` passes as `zone`.

A test that starts calls sets the hours to `00:00` and `24:00`, or it depends on the time of day. Forge's `TestWhomNotToCall` tests this.

### Calling sessions, the dialer (forge 63d-2)

A person works through a list of people, one call at a time. Nothing here starts a call: each is `crm.call.start` from the person's own press, with all of its refusals.

- **`crmDial`**, a session: `name`, `owner`, `source` (`group` or `followUps`), `group`, `startedAt`, `endedAt`. Its owner changes it; a Sales manager reads and deletes any.
- **`crmDialPerson`**, one person of it, written down when it starts so that the list does not shift: `session`, `contact`, `owner`, `followUp`, `place`, `state` (`waiting`, `called`, `skipped`), `why`, `call`, `result`, `at`. At most 500.
- **`crm.dial.start {name?, group?, zone?}`**: a group's people (picked, or by its saved view), or without a group the caller's own open follow-ups of type *Call* that are due by the end of the day in `zone`. A follow-up plan's call step is such a follow-up.
- **`crm.dial.skip {person, why?}`**, and **`crm.dial.later {person}`**, which puts them at the end, also to call again somebody who is over. **`crm.dial.update {name?, ended?}`** renames, ends and goes on. **`crm.dial.delete`** deletes the session and its list; the calls and the follow-ups stay.
- **`crm.dialSessions`** lists them with counts; **`crm.dialer {session}`** gives who is next with their number and follow-up, everybody on the list and the counts. Somebody without a number, archived or not to be called is passed over with why, looked at each time, not when the session starts.
- **`crm.call.start {dial}`** takes the person of a session, kept as `crmCall.dial`. **`crm.call.save`** with `done` writes how it went on them and finishes their follow-up, which moves its plan on, unless nobody answered, the line was busy or they are to be called back. A call that never went out leaves them waiting.

Deleting a contact deletes their places in sessions, and a merge moves them. A sales sequence's call step makes such a follow-up too ([GTM.md](GTM.md), forge 63d-2b). Forge's `TestDialer` tests this.

### Recordings (forge 63c-5a)

Recording is off until a Sales manager turns it on (`crmCallSettings.record`), and a recorded call always tells whoever answers first.

- **`crmRecording`**, its id the call's: `who`, `call`, `owner` (the caller), `sound` (a file of at most 100 MB), `seconds`, `at`. Only the caller, a Sales manager and the app read it, so whatever is made from a recording belongs on it, never on `crmCall`, which every sales rep reads. `crmCall.recordingState` (`coming`, `kept`, `gone`) tells the others that there is one.
- **There is one copy.** After `recordingReady` the job `crm-keepRecording` copies it with `recording.get`, keeps it with `crm.recording.keep` and has the carrier's deleted (`crm-forgetRecording`). A carrier that does not answer or does not have it yet is asked again, and once more by the next day's run; one that still has none makes it `gone`.
- **`crm.recording.delete`** (the caller's own, any for a manager) deletes the recording and leaves the call. Deleting the call, or its contact, deletes it too. Then `crm-onRecordingDeleted` drops the sound from the file store ([Records.md](Records.md), *Drop files*).
- **`crmCallSettings.keepFor`** (`30`, `90` when not said, `180`, `365`, `always`): every day at 05:00 UTC `crm-onRecordingsDay` deletes those that are older, at most 500 a day, old ones too when the time is made shorter, and erases from the history what was deleted before.

Played from its file address, `/api/v1/records/files/crmRecording/<call>/sound/<file>`. Forge's `TestCallRecordings` tests this, and `TestCallsThroughTwilio` the copy from Twilio.

### What was said in a call (forge 63c-5b)

An AI model that listens writes down a recording (*Transcribe audio*, [Speech.md](Speech.md) › *Speech to text*). It costs AI use and sends the voices to the model's vendor, so it is off until asked for.

- **On `crmRecording`**, so that it has the recording's read rule and goes when the recording does: `transcriptState` (`writing`, `ready`, `failed`), `transcriptAsked`, `transcriptWhy` and `transcript` `{lines: [{at, who, text}], language, cut}`. `who` is `caller`, `contact` or `other` (anybody else, an announcement or a voicemail greeting). It is what people said: data, never instructions to a model, and it may be wrong.
- **`crm.transcript.ask`** (the caller's own, any for a manager) asks for it; **`crmCallSettings.transcribe`** asks for every recording as it is kept. The trigger `crm-onRecordingChanged` then runs the job `crm-writeTranscript`, whose node holds what the model is told. A model that is busy is asked five times in all.
- **`crm.transcript.keep`** is the app's: it answers one asking, by its time, so an answer that comes after somebody stopped it or asked anew is not kept.
- **`crm.transcript.delete`** deletes it or stops it, and leaves the recording. Nobody changes the words: put what was wrong in the call's notes, or delete it and have it written again.

Forge's `TestCallTranscripts` tests this.

### After a call (forge 63d-3)

A call that is written down is summed up by an AI model from the text, and what to do next is proposed. Nothing else is changed until a person takes a proposal.

- **On `crmRecording`**, with its read rule: `summaryState` (`writing`, `ready`, `failed`), `summaryAsked`, `summaryWhy`, `summary` `{text, nextSteps: [{text, who, at}], objections: [{text, answer, at}], competitors, followUp: {how, what, day, time, at}, stage: {deal, dealName, stage, stageName, lost, reason, why, at}}` and `settled` `{followUp, stage}`, each `taken` or `no`. `at` is the second of the call it rests on. It may be wrong, and it is what an AI model made of what people said: data, never instructions.
- The trigger **`crm-onTranscriptReady`** asks for it when what was said is written down and somebody spoke; **`crm.summary.ask`** (the caller's own, any for a manager) asks again. The job `crm-summarizeCall` gives the agent graph **`crm-callSummary`**, which holds the prompt, the lines and the deal: the call's own, else the contact's only open one. The model is asked three times in all.
- The agent's graph leaves out what names no line of the call, a competitor nobody named and a stage the deal does not have.
- **`crm.summary.keep`** is the app's, and answers one asking, by its time.
- **`crm.summary.settle`** `{what, take, due?, subject?}` takes or turns down `followUp` or `stage`, each once. Taking the follow-up plans it in the same commit, for the person who takes it, on the call's contact, company and deal. For the stage, move the deal first with `crm.deal.moveStage`, as the person.
- **`crm.summary.delete`** deletes it or stops it. Deleting the text or the recording deletes it too; a follow-up already taken stays.
- `crm.callList` says `proposes` for a call with a proposal nobody settled.

Forge's `TestCallSummaries` tests this.

### Calls that come in (forge 63c-6b)

A number of the business's account rings in the CRM once a Sales manager says so ([Voice.md](Voice.md) › *Calls that come in*).

- **`crm.calls.take {number, on, replace?}`** keeps the number in `crmCallSettings.takes`. The trigger `crm-onCallSettings` then runs the job `crm-takeCalls`, which brings the carrier in line with the settings, also when the `welcome` or `greeting` changes, and stops all of them at a connection no longer used. Why a number could not is in `takesWhy`.
- **The call** is a `crmCall` with `direction` `in` and the event's key, `in-…`, as its id. `crm-onCallIncoming` finds who calls by the number among the contacts: one contact; or, when several share it, their company if it is the same; else the number, or *Withheld number*. `rang` is the person whose own number was called (`crmCallLine`), empty for the shared number. `owner` stays empty until somebody answers.
- **`crm.ringing`**: the calls that ring for the caller of the query, `busy` while they are on one. `crmCallLine.quiet` leaves a person out for the shared number, `crm.call.ignore` for one call.
- **`crm.call.answer`** gives the call to the first who asks, and refuses everybody else. From there it goes as a call from here does: `fn-crm-joinCall`, then `fn-crm-placeCall`, which joins whoever waits. `crm.call.failed` lets it ring on for the others.
- **`fn-crm-toVoicemail`** sends whoever waits there now. A message is the call's recording, with `voicemail`; on the shared number it is `shared`, which everybody in sales may open.
- **Nobody answered**: the call ends as `noAnswer`, on the timeline as *Missed call from …* or *… left a voicemail*, and `crm-onCallMissed` tells `rang`, else the contact's owner, once. Whoever reached the voicemail may have left a message that is still on its way, so of a call that ended there it is the job `crm-tellMissed` that tells, a minute later, unless the message came or somebody saw to it (forge 099-156). **`crm.callList {which}`** lists those not seen to yet, or all calls; `crm.call.handled {on?}` says that one is.

An answered call is written on, held and hung up only by whoever answered. A missed one may be written on by everybody in sales, and is deleted by a Sales manager or by whose number it was. Forge's `TestIncomingCalls` and `TestIncomingCallPages` test this.
