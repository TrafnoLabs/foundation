# Go to market

The go-to-market library app (forge iteration 62, `forge/documentation/plans/062-GoToMarket.md`): who the business sells to and how. Foundation holds the `gtm` library app: entity types, roles, command and tool graphs. Forge seeds it into every tenant right after `crm`, which it requires, and holds the *Go to market* app's pages (62a-2).

## Built in forge 62a-1: the `gtm` library app

`features/gtm/app` (`gtmapp`, app id `gtm`) is laid out as the CRM's library app is: `files/app.json`, `files/entities/*.json` and `files/graphs/*.json`, embedded as `gtmapp.Files` and given as an export document by `gtmapp.Document()`. Forge's `starter.LoadApps` loads it after `crmapp.Files`. It requires `crm` (a segment's ideal customer profile is a CRM saved view) and names `tasks` as an optional app. `TestDocument` checks that every manifest part has a file and every graph is used.

- **Entity types** (owner `app:gtm`; every type but the plan has a required `plan` relation and a `by_plan` index):
  - *Plan* (`gtmPlan`): `name`, `period`, `status` (`draft`, `active`, `archived`), `owner`, `summary`, `positioningPage` and `messagingPage` (workbench links to Docs pages).
  - *Segment* (`gtmSegment`): `name`, `description`, `icp` (a `crmSavedView`), `pains` and `triggers` (markdown).
  - *Persona* (`gtmPersona`): `segment`, `name`, `role`, `goals`, `objections`.
  - *Offer* (`gtmOffer`): `name`, `price` (money in USD), `stripePrice` (text until billing links it), `value`.
  - *Channel* (`gtmChannel`): `name`, `kind` (`outbound`, `email`, `social`, `search`, `paid`, `events`, `partners`, `community`), `owner`, `notes`.
  - *Competitor* (`gtmCompetitor`): `name`, `website`, `battlecardPage`, `strengths`, `weaknesses`.
  - *Goal* (`gtmGoal`): `name` (the metric), `target`, `period`, and what measures it: `measure` (`count` or `sum`), `entity`, `where`, `filter`, `field`.
  - *Budget line* (`gtmBudgetLine`): `name`, `channel`, `campaign`, `amount`, `period`.
  - *Campaign* (`gtmCampaign`): `name`, `channel`, `goal`, `status` (`idea`, `planned`, `active`, `done`, `cancelled`), `position` (rank scoped by status, for a board), `start`, `end`, `budget`, `utm`, `segments` (to-many), `owner`. Later go-to-market parts hang their work on it.
  - *Decision* (`gtmDecision`): `question`, `choice`, `decidedBy`, `decidedAt`.
- **Roles**: *Marketer* (the installer's) holds every action on every type; *GTM viewer* holds `read` on every type only. The types have no row rules: the roles decide, and the fence keeps the records from tenant Editors.
- **Commands** (installed as `gtm.<type>`):
  - `plan.draft {name, period?, summary?, segments?, personas?, offers?, channels?, competitors?, goals?, decisions?}` makes a draft plan at the target id with all its records in one commit, at most 12 of each. Each record's id is the plan's with a suffix (`<plan>-seg0`, `-per0`, `-off0`, `-chn0`, `-cmp0`, `-goal0`, `-dec0`), and a persona names its segment by name. Decisions are made as decided by the sender, now.
  - `plan.adopt` makes a draft plan active.
  - `plan.discard` deletes a draft plan and every record that names it, those added after the draft too, in one commit. Record writes are not ops, so this is how a proposal is undone whole.
- **Tools** (`gtm.<name>`, read as the caller):
  - `describePlan {plan?}`: the plan and every list of its records, without bookkeeping fields but `_id`; the newest active plan, else the newest, when none is named.
  - `findCampaign {utm?, name?}`: by UTM code or part of the name, with channel and goal expanded.
  - `segmentCount {segment}`: counts the records of the segment's saved view (`records.aggregate` over its `entity`, `where` and `filter`), refused for a reader who may not read the CRM.
  - `metrics {plan}`: each goal's value over the records its reader may read (a quiet *Query*, at most 5000 records), with `readable`, `progress` (percent of the target) and a `note` such as `you may not read crmDeal`.
  - `draftPlan` (write) sends `gtm.plan.draft` with a new id; `discardDraft {plan}` (write) sends `gtm.plan.discard`.
- **Tests**: Forge's `starter/crm` fixture runs `TestGTMRoles`, `TestGTMDiscard` and `TestGTMGoalProgress`.

## Built in forge 62a-3: the 🧭 GTM strategist
- **The mode**: `features/gtm/mode` (`gtmmode`) registers the editable built-in graph `gtmStrategist` (kind `mode`, `strategist.json`) and its `chat.mode`: label *GTM strategist*, icon 🧭, chosen in the Go to market app's tabs (`app:gtmapp:*`, `app:gtm:*`) and offered everywhere. `wiring/gtm.go` contributes it in both serves.
- **What it does**: it gathers the workbench and RAG context and offers the `gtm` app's tools (`gtm.describePlan`, `gtm.findCampaign`, `gtm.segmentCount`, `gtm.metrics`, `gtm.draftPlan`, `gtm.discardDraft`; the node `toolList`). Its instructions (the node `instructions`) have it read the plans there are, interview the owner in rounds of at most three questions (the offer and price, who buys and who decides, why now, what they use today and its cost, how buyers hear of tools, one result that would show the plan works), then propose the whole plan with one `gtm.draftPlan` call. A change is a discard and a new whole proposal; *take it back* is `gtm.discardDraft`. Prices are decimals in US dollars, and goals count CRM records with a `where`.
- **Tests**: `go test ./features/gtm/mode` resolves the graph and checks the mode's registration. Forge's golden test `gtm-strategist.json` plays an interview, the draft and its discard on the stub model.

## Built in forge 62m-2c: the living plan page

- **`gtm.planPage {plan, volume}`** (the function graph `fn-gtm-planPage`, a write tool of the app) makes a plan's living page in Docs once: *Plan: <name>* in the Volume named, from Markdown with *Where it stands* (the plan's summary, as the strategist wrote it), *Launch order* (a bound table of the plan's campaigns in their order, with status, dates and owner), *Decisions* (a bound table of `gtmDecision`), *Start now* (the next five planned campaigns by start), *Links* (the positioning and messaging pages) and *Still open*. It then sets a page keeper (*Plan keeper*, owning *Where it stands*, *Links* and *Still open*, suggesting, daily at 8, with the plan's records as sources and instructions for each section) and stores the page on the plan's new `planPage` field. Called again, it gives the page it made. It refuses a missing plan or Volume.
- **The *Plan reader* role** (`planReader`, an app role with an agent warning) reads one plan and the records that name it. The trigger `onPlanPage` grants it to the page's keeper on the plan when `planPage` is set, as the app, so the keeper reads the plan without a person's grant.
- **The strategist** offers `gtm.planPage` and makes the page when asked, asking which Volume when not told.
- Tests: Forge's golden test `gtm-living-plan.json` (the strategist makes the page and its keeper once, and a second call makes nothing more).

## Built in forge 62h-1a: content items and social posts

- **Types.** `gtmContentItem` (a post, thread, newsletter, article or video on the plan's calendar: `title`, `kind`, `status` (`idea`, `proposed`, `draft`, `approved`, `scheduled`, `published`, `cancelled`), a `rank` `position` per status, `date` as a UTC `dateTime`, `campaign`, `channel`, `company` (a `crmCompany`, empty for the business's own marketing), `owner`, a `markdown` `body`, an article's Docs `page`, the proposal `batch` and the published `url`) and `gtmSocialPost` (an item's text for one network: `item`, `network` (`bluesky`, `mastodon`, `linkedin`, `x`), `text`, `images` (a list of Volume files), `status`, `scheduledAt`, `company`, `batch`, `url`). Both carry `plan`, so the Marketer, GTM viewer and Plan reader roles reach them as the plan's other records.
- **Proposals.** `gtm.content.propose` (target: the batch's id, which is also its first item's; the others are `<batch>-<n>`, an item's post `<item>-<network>`) makes up to 20 proposed items with their posts in one commit; `gtm.content.approve` makes an item and its posts `scheduled` at its date, or `approved` without one; `gtm.content.discard` deletes the batch's items still proposed with their posts, keeping those already approved or reworked. Record writes are not ops, so a batch is taken back whole this way, as a draft plan is.
- **Tools.** `gtm.contentCalendar {plan, from, to, company?}` (the items in a UTC range, oldest first, each with its posts; `company` a client's id, `own`, or empty for all) and `gtm.proposeContent {plan, company?, items}` (sends `content.propose` with a new batch id and gives it).
- Tests: Forge's `starter/crm` `TestGTMContent`.
- Changed in forge 62h-1b: `gtmContentItem.color`, a formula giving the theme colour the content calendar draws an item in by its kind.

## Built in forge 62h-1c: the 🖋️ Content writer

- **The mode** (`gtmmode`, `contentwriter.json`, id `gtmContentWriter`, the plan's content agent): an editable built-in mode graph like the strategist's, chosen on the Go to market app's content calendar and content item tabs (`app:gtmapp:content`, `app:gtmapp:item`; its order is before the strategist's, whose `app:gtmapp:*` would otherwise be chosen there first) and offered in the app's other tabs. It reads the plan (`gtm.describePlan`) and the weeks' calendar (`gtm.contentCalendar`), the messaging and social media strategy pages (`docs.read`, `docs.search`), and proposes posts, threads, newsletters, articles and video scripts as one batch with `gtm.proposeContent`, each with its text per network within the network's length; it takes a batch back with the new tool `gtm.discardContent {batch}`, and makes an approved article a Docs page (`docs.createPage`) and a draft pull request on a Hugo site (`docs.publishHugo`). It never publishes.
- **Why a mode, not a job**: every proposal is reviewed by a person anyway, and a mode needs no agent record or grants; a scheduled content agent can follow when 62h-2 publishes.
- Tests: `go test ./features/gtm/mode`; Forge's golden test `gtm-content-writer.json`.

## Built in forge 62h-2c: scheduled posts publish

- **Fields.** `gtmSocialPost` gains `connection` (a `social.publishing@1` connection: the account it is published through), `needsApproval`, `alts` (each image's alt text, in order), `postId` (what `post.create` returned, kept whole), `publishedAt`, `problem` (why it failed or is held), the counts `likes`, `reposts`, `replies`, `impressions`, `clicks` with `metricsAt`, the status `held`, and the index `by_status`.
- **Commands.** `gtm.post.schedule {at?, connection?, needsApproval?}` sets a post `scheduled` at `at` (else its `scheduledAt`) through its connection, refused for a proposal, a published post, or one with no time, no connection or no text, and enqueues `gtm-publishPost` at that time with the job id `gtm-pub-<post>-<unix time>`, so scheduling it again at the same moment enqueues nothing more; `gtm.post.unschedule` makes a scheduled, held or failed post `approved` again. `gtm.content.approve` enqueues the job for each post it schedules that has a connection.
- **Publishing** (`gtm-publishPost`, a job run as the person who scheduled it): does nothing unless the post is still scheduled at that time; when `needsApproval`, asks `approvals.gate` and holds the post (`held`, with the reason) unless its latest request is approved; reads its images from their Volumes with *Images for a post* (`social.images`, `features/social/nodes`: the run's principal must read the Volume; PNG, JPEG, GIF or WebP up to 16 MB, as base64 with the alt text); calls `post.create` under the key `gtm-<post>`, so a retry or a restart publishes once; a refusal makes it `failed` with the network's reason. Published, it keeps `postId`, `url` and `publishedAt`, and its item becomes `published`.
- **Metrics.** The trigger `onMetricsHour` runs hourly as the app and reads `post.metrics` for the posts published in the last 30 days through each post's connection (an app may use a connection its own record holds), writing the counts and `metricsAt`.
- `requires.optionalApps` now names `approvals`.
- Tests: Forge's `starter/crm` `TestGTMPublish` (against the Social test server); `go test ./features/social/nodes`.

## Changed in forge 66d-3: client accounts

`clients` is among the app's optional apps: the publish job (`gtm-publishPost`) asks the clients app's account gate (`fn-clients-accountGate`) right before publishing, and a post whose connection is another client's account (or a client's account, for a post of no client) fails with the reason ([Clients.md](Clients.md) › *Changed in forge 66d-3*). Without the clients app every post passes.

## Built in forge 62b-1: audiences and consent

- **Types.** `gtmProfile` (id the CRM contact's): the lifecycle `stage` (subscriber, lead, qualified, opportunity, customer, churned) with `stageAt`, the lead `source`, first and last touch with their times, `score`, `fit` and `fitReason`. `gtmTopic`: something people subscribe to, with its consent text `shown`, `doubleOptIn` (on by default) and `status` (active or retired). `gtmConsent`: one piece of evidence, never changed or deleted (its access rule refuses `update` and `delete` to everyone): contact, topic, `state` (granted, withdrawn, pending), `basis` (consent, or legitimateInterest, which never counts for a topic's bulk email), `how`, `source`, the words `shown`, `at`, `by`. `gtmSuppression`: a lowercased address or a domain with its reason (unsubscribed, bounced, complained, manual).
- **Consent is read when it is asked.** A contact's consent for a topic is its latest `gtmConsent` with basis consent; nothing keeps a copy. `gtm.mayEmail {contact, topic}` gives `{ok, reason, email, consent}`: the contact has an address, its latest consent is granted, and neither its address nor its domain is suppressed. `gtm.segmentCount` takes an optional `topic` and gives `consented` for a contacts view (over at most 5000 contacts).
- **Commands.** `gtm.consent.record` (target the new consent's id; the topic's consent text when none is given; refused for a missing contact or topic, an unknown state or basis, or a grant of a retired topic), `gtm.suppress` (target a new id; the value lowercased and trimmed, `@` makes an address; refused when malformed or already suppressed), `gtm.profile.stage {stage, source?, force?}` (target the contact's id; makes the profile when missing; only forward, and backwards or `churned` only with `force`). Tool `gtm.addConsent` sends `consent.record` with a new id.
- **Lifecycle triggers**, as the app: `onContact` makes a new contact's profile (a `subscriber` when its source is `newsletter`, else a `lead`); `onDealStage` makes a deal's contacts `opportunity` on an open stage and `customer` on a won one, never backwards. The app reads contacts, deals and stages through the role `lifecycleKeeper`, which only the app holds; a Marketer still needs a CRM role to read contacts, and so to record their consent.
- Tests: Forge's `starter/crm` `TestGTMConsent`.

## Built in forge 62b-2: sign-ups and the preference centre

- **Sign-up forms.** `gtmTopic` gains `forms` (the forms whose submissions subscribe), `consentField` (a form field that must be ticked; empty means every submission), `connection` (an outgoing `mail.transport@1` connection) and `from`. The trigger `onFormSubmission` (as the app, which reads submissions through `lifecycleKeeper`; `forms` is among the optional apps, and Forge's starter seeds forms before gtm) records, for each active topic naming the form, the consent of the CRM contact the submission made: `pending` when the topic asks for double opt-in, else `granted`, `how: form`, with the topic's consent text. A pending sign-up gets an email with its confirm link through the topic's connection.
- **Signed links** (`features/gtm/prefs`): `p<tenant>_<contact>_<expiry>_<signature>`, an HMAC-SHA256 with the tenant's key in its JetStream (bucket `gtm_keys_<tenant>`), working for a year (`gtmprefs.TTL`) and only for that contact; `gtmprefs.Make`/`Parse` refuse forged, edited, expired and malformed tokens. The node *Preferences link* (`gtm.preferencesLink {contact, topic?}`) gives the address at the forms' public address, or with a topic the confirm link.
- **The preference centre** at `/prefs/<token>` (outside `/api/v1`, `wiring.Feature.Routes`): the contact's topics with their state, *Save my choices* and *Unsubscribe from everything*; `/prefs/<token>/confirm/<topic>` shows a Confirm button (a GET changes nothing, since mail scanners open links) and its POST grants the topic; `POST /prefs/<token>/unsubscribe` is RFC 8058's one-click unsubscribe. Every change is a new consent through `gtm.consent.record` as the app (`how: preferences` or `confirmation`); unsubscribing from everything withdraws every topic and suppresses the address (`unsubscribed`), and subscribing again lifts that suppression only (never a bounce, complaint or a Marketer's).
- Tests: `go test ./features/gtm/prefs` (tokens); Forge's `starter/crm` `TestGTMPreferences`.

## Built in forge 62b-3: audiences, segments and a contact's marketing

- **Segment rules.** `gtmSegment` gains `rules` (json: `stages`, `minScore`, `source`, `topic`) beside its contacts view (`icp`); a segment is its view's contacts narrowed by the rules, kept on the record so everyone looking follows one edit.
- **Queries**, all as the viewer and following the records they read: `gtm.contactMarketing {contact}` (a contact's profile, whether its address or domain is suppressed, and each active topic with its latest consent and whether marketing email may go to it now); `gtm.segmentMatches {segment}` (`count`, `consented` for the rules' topic or -1, `capped` past 5000 contacts, a `sample` of 10, or a `problem`); `gtm.topicCounts` (per topic the contacts whose latest consent is granted, pending and withdrawn, and `reachable`: granted and not suppressed).
- Forge's Go to market app draws them as its Audiences page, the Segment builder and the CRM contact page's Marketing panel.
- Tests: Forge's `starter/crm` `TestGTMAudiencesApp`.

## Built in forge 62b-4: lead scoring and the AI fit score

- **Scoring rules.** `gtmScoreRule` (name, `on` one of `form`, `activity`, `stage`, `consent`, `match` (empty for any, else the form id, activity kind, stage or topic), `points`, `active`), kept by Marketers. Each source a rule matches scores once: the app's triggers `gtm-onScoreForm` (form submissions), `gtm-onScoreActivity` (`crmActivity`, when it is done: a planned follow-up scores nothing before that, forge 099-119), `gtm-onScoreStage` (a profile's stage) and `gtm-onScoreConsent` (a granted consent) create a `gtmScoreEvent` (contact, rule, points, `because`, at) whose id is `<rule>-<source>`, so a retry or a second trigger adds nothing. Only the app makes score events (`create` rule `principal.kind == 'app'`, `update` never).
- **The score** is the sum of a contact's score events, written on its `gtmProfile` by `gtm-onScoreEvent`, which also moves `lastTouch`/`lastTouchAt` forward and sets `firstTouch` once. Retiring a rule (`active: false`) stops it scoring; what it scored stays as evidence.
- **The AI fit score** is off until the app setting `fitScoring` is on. Then `gtm-onFitAsked` enqueues the keyed job `gtm-fit-<contact>-<seq>` when a contact is made or its name, title, email or company changes; `gtm-fitContact` reads the contact, its company, the segments and personas as the app, asks the agent graph `gtm-fitter` (feature `gtm-fit`, JSON `{fit, segment, reason}`, fit kept to 0–100 and the segment one of those given) and writes `fit` and `fitReason` (*Fits <segment>. <reason>*). A contact without a profile yet is retried after 10 s.
- **Tools**: `gtm.topics` (the topics with their status, double opt-in and the consent text shown). The 🧭 GTM strategist now has `gtm.topics`, `gtm.mayEmail` and `gtm.addConsent`: it checks `mayEmail` before saying a marketing email may go and records consent a person states in the conversation (`how: conversation`, their words as the note; `legitimateInterest` only for one-to-one outreach).
- The app role `lifecycleKeeper` reads `crmActivity`, `crmCompany`, rules, consents, segments and personas and writes score events, so a Marketer gains no CRM reads.
- Tests: Forge's `starter/crm` `TestGTMScoring`, golden `gtm-audiences`.

## Built in forge 62c-1c: email sends

**Records**: `gtmSend` (name, campaign, topic, segment, a `mail.bulk@1` connection, from, from name, reply-to, subject, HTML and text bodies with `{{name}}`/`{{firstName}}`, `status` draft → scheduled → sending → sent, or paused or cancelled; `sendAt`, `generation`, `prepared`, `startedAt`, `finishedAt`, `problem`, `bounceLimit` 5 % and `complaintLimit` 0.1 %) and `gtmSendTo`, one per contact of a send, matched on `key` `<send>-<contact>` (also the provider's per-recipient key): queued, then sent with its `messageId`, skipped or rejected with the `reason`, then delivered, bounced or complained, with `openedAt`, `clickedAt` and `lastUrl`. Marketers hold both; viewers read them.

**Commands** (marketers): `gtm.send.schedule {at?}` checks the topic, connection, from address, subject and body, raises the generation and enqueues the first batch; `gtm.send.pause {reason?}`, `gtm.send.resume` (a new generation, the next batch now) and `gtm.send.cancel`.

**The batch job** `gtm-sendBatch {send, generation, batch}` runs as whoever scheduled or resumed the send, keyed `gtm-send-<send>` so batches run one at a time, its id `gtm-send-<send>-g<generation>-b<n>`; a job of an older generation, or for a send no longer scheduled or sending, does nothing. Without the app's `postalAddress` setting it pauses the send. The first batch lists the audience (the segment's saved view narrowed by its rules, else every contact; those with an address and a granted consent for the topic) as queued rows by `record.upsert` in lists of 500, then enqueues the next. Each later batch takes up to 50 queued rows and **checks each again now**: latest consent for the topic granted with basis consent, address and domain not suppressed; the rest are skipped with the reason. It takes the connection's share of the **Send allowance** (`mail.bulkPace`, Foundation's `mailbulk/pace`: the `dailyCap` and `perSecond` settings, 10 000 and 10 by default, shared through the tenant's KV by every process), waiting for the pace or enqueueing itself again for when the day's cap resets. Each email gets `List-Unsubscribe: <…/prefs/<token>/unsubscribe>` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click` (RFC 8058) from the contact's preferences link (*Preferences link* now takes `contacts` and gives `urls`), and a footer with the postal address and *Unsubscribe or choose what you get*. `mail.bulk`'s `send` goes under the job id as its key and each row's key, so a retry sends nobody twice; sent rows keep their message ids, rejected ones the reason, deferred ones stay queued; a refused batch pauses the send. When nothing is queued the send is sent.

**Events**: the triggers `onBulkDelivered`, `onBulkBounced`, `onBulkComplained`, `onBulkOpened` and `onBulkClicked` (any connection's `mail.bulk@1` events) enqueue `gtm-sendEvent` as the app, once per event, keyed by the message. It marks the row (delivered never replaces bounced or complained; a transient bounce keeps only the reason), suppresses the address at once on a permanent bounce or a complaint, from any send, and after one, once 100 emails of the send went, pauses the send past its bounce or complaint limit. An event that comes before its batch kept the message id tries again, up to five times.

Test: crm `TestGTMSends` (forge).

## Built in forge 62c-1d: link tracking

**The redirector** (`features/gtm/prefs/track.go`, served beside the preference centre at `/t/<token>`, no session): a token `t<tenant>.<row key>.<base64url(address) or o>.<mac>` is signed with the tenant's preferences key for one `gtmSendTo` row and one address, so the redirector leads only where the email linked (never an open redirect) and a token moved to another row is refused (404). A GET notes the click as the app (`openedAt` and `clickedAt` once, `lastUrl` each time; a click is also an open) and answers 302 to the address, or a 1×1 GIF for the open image (`o`); a HEAD (link checkers) notes nothing; a row that is gone still leads on. Only `http`/`https` addresses of up to 2 000 characters are tracked.

**Track links** (`gtm.trackLinks`, `gtmprefs.Track`): an HTML body's links become merge fields `{{track1}}`… (links holding a merge field such as `{{preferences}}`, `mailto:` and links past the 50th stay as they are), with each row's signed links as its merge values, plus `{{trackOpen}}`, the open image, when asked. The send job tracks links unless the send's new `trackLinks` is off, and adds the image only when `trackOpens` is on (off by default: many readers block it and privacy proxies open everything). Clicks are kept on the recipient row; the touch records of 62f will read them from there.

**The Sending tab** is Forge's (`gtmapp`, `/sending`, documented in forge's `GoToMarketApp.md`).

Fixed: `gtm-sendEvent`'s limit check called `sprintf`, which `expr` lacks, so a send's first bounce or complaint event died after marking its row; and a batch that read recipients as still queued just after the batch before it sent them (projection lag) wrote them back to *sent* over *delivered*: the provider answers `duplicate` for those (the per-recipient key), and the batch now leaves such rows alone (seen in the 62c-1d walk).

Test: crm `TestGTMSends` (a tracked link redirects, notes the click, and refuses another row) and `TestGTMSendingApp` (forge); `go test ./features/gtm/prefs -run 'TestTrack'`.

## Built in forge 62d-2: email campaigns

**A campaign is a send with a design** (no new type: one send job, one report). `gtmSend` gains `blocks` and `theme` (Foundation's `emailhtml` design, `BulkMail.md` › *Built in forge 62d-1*), `preheader`, `subjectB` and `splitB` (the share, 1 to 99 %, 50 by default, that gets subject B), `designed` and `testTo`; `gtmSendTo` gains `variant` (`a` or `b`).

**Scheduling draws it**: `gtm.send.schedule` runs *Render email HTML* over the blocks, theme, preheader and subject; with a design it refuses while Render leaves anything out (`fix its design first: blocks[2].href: …`), then writes the drawn `html` and `text` and `designed: true` in the same commit. A designed send's batches send that HTML as it is (its footer is the design's, with `{{postalAddress}}`, filled from the setting with its lines joined by commas, and `{{preferences}}`), tracked as before; a send without a design keeps 62c-1c's appended footer.

**A/B subjects**: when `subjectB` is set, each batch gives each recipient A or B by *Stable bucket* (`data.bucket`, Foundation's cognition data nodes: FNV-1a of the send's id and the recipient's key, 0 to 99, B under `splitB`), so a retry, another process or a resumed send gives everyone the same subject; the subject goes as the merge field `{{subject}}` with `{{firstName}}` and `{{name}}` filled first, and the row keeps its `variant`.

**Queries**: `gtm.sendReport {send}` counts the recipients by status and, per variant, those that went, were delivered, opened, clicked, bounced, complained or rejected, with rates over those that went, and the topic's withdrawals since the send started, all with *Aggregate*, so it stays light for large sends; `gtm.emailPreview {send}` draws the design as it stands (html, text, links, problems), again on every change.

**Tools**: `gtm.emailDraft` makes a draft send from a design (name, topic, blocks, theme, preheader, subject, subject B and its share, campaign, segment) or changes a draft one's, and gives the problems Render found; `gtm.sendTest {send, to?}` sends the send as it stands to one address (else its reply-to or from), once per subject, marked `[Test]`, with sample merge values and a placeholder unsubscribe link, under a new key, writing no recipient rows, and keeps the address as `testTo`. The 🖋️ Content writer mode drafts campaigns with `gtm.emailDraft` (and has `gtm.topics` and `gtm.sendTest`).

Test: crm `TestGTMCampaigns` (forge).

## Changed in forge 62d-4
- `gtm.emailDraft`'s inputs are all optional in its schema (On call pins with `optional`), so a model changing a draft passes only `send` and what changes; the graph still refuses a new draft without blocks, topic or name.
- `gtm.emailPreview` fills `{{postalAddress}}` (HTML-escaped in the html, newlines as ", ") from the app's `postalAddress` setting when it is set, so a preview's footer reads as the email goes.

## Built in forge 62g-1: demo booking pages

**A booking page** (`gtmBookingPage`) offers times with its reps (user ids, in the order ties go): length, buffers before and after, notice in hours, days ahead, a daily limit per rep, up to six questions (`{id, label, kind text|longText|choice, options, required}`), a meeting link per rep (`links {userId: https://…}`) with a page default, the mail connection and from address confirmations go through, whether a booking opens a deal, and `active` or `paused`. The tool `gtm.bookingPage` makes or changes one (only the fields given change) and says what is still missing before it can take bookings.

**Free times**: `gtm.bookingSlots {page, from?, to?, count?}` reads each rep's busy time (occurrences of the calendars they own, not Planner ones, plus their bookings and People away time) and working hours (People profile, else Availability, else the calendar section's defaults), and gives every half hour one rep is free, after the notice and within the days ahead, with buffers and the daily limit, through *Open slots* (`time.openSlots`, `Calendar.md` › *Changed in forge 62g-1*), each to the free rep with the fewest bookings in the next 14 days. It reads calendars, so it runs as the app (the public page, 62g-2); a Marketer calling it is refused by the calendar's access.

**Booking** (`gtm.booking.make`, target the new booking, sent as the app by the public page): checks the page, the rep, the half-hour grid, notice and days ahead, name, email and required answers, and that the rep has no booking or busy calendar event then (with buffers); it makes the booking (`gtmBooking`, with the visitor's zone, answers and cancel token) and, in the same commit, the claim `gtmBookingSlot` with id `<rep>-<YYYYMMDDHHMM UTC>`, so of two visitors claiming one time only one commits. The loser is refused with `slot_taken`, or, when both decided before either committed, by the claim's own create (`there is already a record`): treat both as "taken, choose another time". `gtm.booking.cancel {token?, reason?}` cancels: the app must pass the booking's `cancelToken`, a Marketer needs none; it frees the claim.

**Follow-up**: the trigger `onBooking` (with `ownChanges`, since the app books) enqueues `gtm-bookingFollow` keyed `gtm-booking-<id>-<booked|cancelled>`. Booked: the contact matched by email or made (`bk-<booking>`, owned by the rep), a deal in the default pipeline's first open stage when the page makes deals (`bk-<booking>`), the event on the rep's first calendar with the meeting link and the visitor invited (`bk-<booking>`), all kept on the booking; the confirmation from the page's connection in the visitor's zone with a REQUEST invitation (*Compose iCalendar*), `confirmedAt` kept; a reminder job (`…-remind`) a day before; the rep notified (key `gtm:booking:<id>:booked`). Cancelled: the event cancelled, a CANCEL mailed, the rep told. A refused email keeps its reason in the booking's `problem`. The app's role `bookingKeeper` holds the calendar and CRM access this needs, and reads People's `peopleProfile` and `peopleAway` (`people` is among its `requires.optionalApps`), so a rep's hours set only in their People profile are honoured (Forge's starter seeds People before the gtm app; before 2026-12-21 the app could not read them and offered times from 09:00 UTC); grant it to no one.

Test: crm `TestGTMBooking` (forge).

## Built in forge 62g-2: the public booking page

`features/gtm/book` serves a booking page to visitors without an account, through `wiring.Feature.Routes` beside the preference centre, acting as the gtm app (as `/prefs` does), since free times and bookings read the reps' calendars.

**The link**: `/book/<token>`, token `b<tenant>.<page>.<mac>` (HMAC-SHA256 over the tenant and page with the tenant's preferences key in KV `gtm_keys_<tenant>`, `gtmprefs.Key`). It never expires; a paused page shows that it takes no bookings, and a deleted one is gone. *Booking link* (`gtm.bookingLink`, `{page}` → `url`, `embed`, `problem`) gives it at the forms' public address (Settings › Forms › Public address), with an iframe snippet (`?embed=1`, which alone lets other sites frame the page; otherwise `frame-ancestors 'none'`).

**The page** (`GET /book/<token>`) shows the name, introduction and questions; its script (with a CSP nonce, nothing from elsewhere) picks the visitor's zone from the browser (changeable, every IANA zone) and reads `GET /book/<token>/times?zone=` (the `gtm.bookingSlots` tool run as the app, grouped into days in that zone, each time labelled there). **Booking** (`POST /book/<token>`, JSON `{start, rep, name, email, company?, zone, answers, website}`) books only a time the tool offers now with that rep, sending `gtm.booking.make` as the app with a new id, a random cancel secret (`cancelToken`) and the visitor's cancel link (`cancelUrl`, `/book/<token>/c/<booking>.<secret>`), which the confirmation and reminder emails carry; a time just taken (`slot_taken`, or the claim's `there is already a record`) answers 409 `{taken: true}`, and other refusals a sentence. The hidden `website` field answers as if booked and books nothing. **Cancelling** (`GET`/`POST /book/<token>/c/<booking>.<secret>`) checks the secret in constant time and sends `gtm.booking.cancel` with it.

**Limits**: per page and visitor address in KV `gtm_book_rate_<tenant>` (a token bucket by compare-and-set, so every process shares it): times 2 a second (burst 30), bookings and cancels one per 10 seconds (burst 5), answering 429 with `Retry-After`.

Test: crm `TestGTMBooking` (forge: the page, times in Berlin, a missing answer, the hidden field, a booking and a lost race, the confirmation's cancel link, cancelling by it, tampered links).

## Changed in forge 62g-3

A booking page keeps a **preview** of its next free times (`gtmBookingPage.preview` `{at, slots: [{start, person}], problem}`), written by the trigger `onBookingPageChanged` (`gtm-onBookingPageChanged`) as the app whenever a person makes or changes the page, through `fn-gtm-bookingSlots` (eight times), so Forge's booking page tab shows what the public page offers without a Marketer reading the reps' calendars; a person asks again by setting `previewAsk` (*Refresh*). The app's own write does not start the trigger again (no `ownChanges`), so a booking made by the public page leaves the preview until the page changes or someone refreshes it.

## Changed in forge 62g-4

The trigger `onBookingTaken` (`gtm-onBookingTaken`, with `ownChanges`, since the app writes bookings) reads a booking's page's preview again through `fn-gtm-bookingSlots` when a booking is made or its status changes (not on the follow-up's own updates), so the preview never offers a time just taken; it writes only the page, which `onBookingPageChanged` (no `ownChanges`) does not answer. The 🧭 GTM strategist makes booking pages: it has `gtm.bookingPage` and `people.findPeople` (reps are user ids, found by name, never guessed) and says what a page still lacks before it takes bookings. `mui.table` columns take `type: "person"`: a user id drawn as the member's name, opening their card (`ServerUI.md`).


## Built in forge 62f-1: landing pages

**The renderer** (`features/text/landinghtml`, as `emailhtml` is for emails): `landinghtml.Render(Page{Title, Description, Sections, Theme}, Options{FormBase, Script, Nonce, Canonical, NoIndex})` → `Result{HTML, Text, Links, Forms, Problems}` draws a whole page from JSON sections (`hero`, `benefits`, `pricing`, `testimonials`, `faq`, `form`, `cta`, `text`, `image`, `footer`; at most 40, 24 items each), with the theme as CSS variables after it is checked (colours, fonts from a list, width). Every link must be `https:`, `mailto:` or `#id`, every image `https:`; a `form` section embeds only a Forms public link under `FormBase` (an iframe with `?embed=1`), and the page holds no script unless `Options.Script` asks for one (62f-2's snippet). What it leaves out is a problem at a path (`sections.2.items.0.href`). Golden files are in `testdata` (`-update`). *Render landing page* (`gtm.landingRender`) is the node.

**The type**: `gtmLandingPage` (name, slug, title, description, `sections`, `theme`, campaign, `status` draft/published/unpublished, and what the public sees: `published` (a copy of the design), `publishedSlug`, `publishedAt`, `publishedBy`), Marketers writing and GTM viewers reading; `gtmLandingSlug` is an address's claim, its id the slug, so two pages never hold one address. `gtm.landing.publish {slug?}` checks the address, its claim, a title and sections and that the renderer leaves nothing out, then copies the design into `published` and claims the address in one commit (freeing the page's old address); editing the draft afterwards changes nothing visitors see until it is published again. `gtm.landing.unpublish` frees the address.

**The public page**: `features/gtm/landing` serves `GET /p/<tenant>/<slug>` through `wiring.Feature.Routes` as the gtm app (tenants have no slugs yet; custom domains wait for 70): the claim, then the page if it is published at that address, drawn from `published` with a strict CSP (no script, frames only from the forms' origin), cached a minute, a 404 page otherwise, rate-limited per visitor address in KV `gtm_land_rate_<tenant>` (`gtmbook.Take`, shared with the booking page). Its public address is the forms' (Settings › Forms › Public address).

Test: forge crm `TestGTMLanding` (bad addresses and designs refused, a viewer refused, publish, the served page with its canonical link and form, 404s, drafts not shown, a taken address, moving and freeing an address, unpublish).

## Built in forge 62f-2: first-party tracking and first and last touch

**Settings** (the gtm app's section): *Track visitors* (`trackingOn`, off by default), *Sites that may send views* (`trackingDomains`, host names with their subdomains; landing pages always may) and *Wait for consent* (`trackingConsent`, on by default).

**The snippet**: `features/gtm/track` serves `GET /gtm.js?k=<site key>` (key `s<tenant>.<mac>` over the tenant's gtm signing key, public by design; *Tracking snippet*, `gtm.trackingSnippet`, gives the address, the tag to paste, the allowed domains and the consent setting, or a problem while tracking is off). Landing pages carry it themselves while tracking is on (their CSP then allows that one origin's script and connections). The script keeps a random visitor id in a first-party cookie `_axv` (a year, `SameSite=Lax`), never a fingerprint; while consent is required it keeps no cookie and sends nothing until the site calls `axiom('consent', true)`, sets `window.axiomConsent = true` before it loads, or dispatches `axiom:consent` (`axiom('consent', false)` forgets the cookie). It sends a view on load and on each route change of a single-page site (`history.pushState`, `popstate`) with `navigator.sendBeacon`, and adds `axv=<visitor>` to every iframe and link to the forms' `/f/` address, which the public form keeps as `source.visitor` on the submission (`forms/public`).

**Collection**: `POST /gtm/c` (a text/plain JSON body, no preflight) checks the key, that tracking is on, that the `Origin` (else `Referer`) host is the page's host and is allowed, the visitor and event ids, and rate limits per visitor, address and site in KV `gtm_track_rate_<tenant>`; then `gtmtrack.Record` writes a `gtmTouch` as the app, once per event id (the command id), with the page, referrer (no query), UTM codes, `source` (UTM source, else the referring site, else `direct`), `label` (`source / medium / campaign → path`), the campaign whose `utm` code matches and the landing page whose address it is. Touches are created and changed only by the app (the type's rules); Marketers read and may delete them.

**Attribution**: the trigger `onVisitorSignedUp` (a form submission with a visitor id that made or updated a contact) keeps a form touch (id `form-<submission>`), gives the visitor's earlier touches the contact, and calls `fn-gtm-attribute`, which sets the profile's first touch when it has none or an earlier touch exists, its last touch when a later one does, and its lead source when blank; it tries again while the profile is not made yet. The trigger `onTouch` gives a new view the contact its visitor already has, and keeps the profile the same way. A first touch set earlier (by a score event) is replaced only by an earlier touch.

Test: forge crm `TestGTMTracking` (the landing page's snippet, the snippet's settings, allowed and refused hits, the touches' campaign and landing page, tracking off, a sign-up joining earlier touches with first and last touch and source, a later view).

## Built in forge 62f-3: the landing page queries

Two queries for the Forge app's Pages tab and landing page designer: `gtm.landingPreview {page}` (`qry-gtm-landingPreview`) draws a page's draft with *Render landing page* as the viewer, run again whenever the page changes, giving `html`, `problems`, `url` (its public address under its draft slug, or the published one once published), `status` and `forms`; `gtm.landingStats` (`qry-gtm-landingStats`) counts this month's touches (since the first of the month, UTC): `views`, `signups` and per page `{id, views, signups}`, a sign-up being a form touch whose path ends with the page's published slug. Generator `/mnt/project-files/gtm-builder/f3/gen_f3.py` with `f3/specs/`. Test: forge crm `TestGTMLandingApp`.

## Changed in forge 62f-4: drafting landing pages, and sign-ups that name their page

**Drafting**: the tool `gtm.landingDraft` (`fn-gtm-landingDraft`, effect write, the 🖋️ Content writer has it) makes a draft landing page from sections, an address (made from the name when left out), title, description, theme and campaign, or changes a page's draft, as the caller, and gives back what *Render landing page* left out, to fix on the same page; it never publishes. The Content writer's instructions say how to build one and to ask for the sign-up form's link rather than make one up.

**Sign-ups name their page**: an embedded form posts with its own address as the referrer, so the snippet now adds `axp=<the page's origin and path>` beside `axv=` to the form links it marks, the public form keeps it as `source.page` (http or https only, no user, query or fragment, at most 500 bytes; `forms/public` `pageOf`), and `onVisitorSignedUp` labels the form touch with that page's path (never a query), taking its `landingPage` and `campaign` from the visitor's last view of that path, so `gtm.landingStats` counts it and the page's visits list it. Test: forge crm `TestGTMTracking` (an embedded sign-up's touch names the landing page) and the walk `walks/062f.json`.

## Built in forge 62e-1: sales sequences, enrollments and mailboxes

A **sales sequence** is a workflow (`Workflows.md`) whose trigger is `trigger.sequence`: it runs once for each contact enrolled in it, so its emails, waits and branches are the workflow's steps. Generators: `gtm-builder/e1` (gtm) and `workflows-builder/e1` (workflows) in the project files.

- **Types**: `gtmSequence` (id = its workflow's numeric id; `name`, `workflow`, `campaign`, `topic` (a `gtmTopic` id, `sales` by default), `status` active or paused, `exitOnReply`, `exitOnMeeting`); `gtmEnrollment` (id `<sequence>-<contact>`; `sequence`, `contact`, `email`, `owner` (the rep whose mailbox sends), `status` active, paused, finished or exited, `why`, `round`, `run`, `step`, `sent`, `enrolledAt`, `enrolledBy`, `endedAt`; indexes by sequence and status, by contact, by owner and status); `gtmMailbox` (id = the rep's user id; `owner`, `name`, `from`, `transport` (`mail.transport@1`), `mailbox` (`mail.mailbox@1`), `dailyCap` 50, `days`, `startHour`, `endHour`, `zone`, `signature`, `status`). Marketers hold all three; Viewers read sequences and enrollments.
- **`gtm.enroll`** (target `<sequence>-<contact>`, args `{sequence, contact, owner?}`): refused when the sequence is gone or paused, the target is not `<sequence>-<contact>`, the contact is gone or has no address, the address or its domain is suppressed, the contact's latest consent to the sequence's topic is withdrawn, or the contact is already active or paused in it. Cold outreach does not need a granted consent (unlike 62d's campaigns); a withdrawal or a suppression always keeps the contact out. Each enrollment is a new `round` and names its run `<sequence>-<enrollment>-<round>` (the workflows app's run id is `<workflow>-<source>`, the source `<enrollment>-<round>`), so enrolling again after an exit starts a fresh run.
- **`gtm.enrollment.exit`** (args `{why?}`: replied, meeting, unsubscribed, bounced, manual (the default) or a reason): ends an active or paused enrollment as exited.
- **Tools**: `gtm.newSequence {name, campaign?, topic?}` (`fn-gtm-newSequence`, write; as the caller, who needs Marketer and Workflow builder): `workflows.workflow.create` with `trigger.sequence`, the trigger's `params.sequence` and a sample contact, then the `gtmSequence` of the same id; `gtm.enroll {sequence, contacts, owner?}` (`fn-gtm-enroll`, write, at most 500, each refusal with its reason); `gtm.sequences {campaign?}` (`fn-gtm-sequences`, read, each with its enrollments counted by status).
- **The workflows side** (`Workflows.md` › *Built in forge 62e-1*): `trigger.sequence`, the triggers `onEnrollment` and `onSequenceRunEnded`, and the role *Sequence keeper*.
- **Measured** (`TestGTMSequencesWaiting`, the in-memory fixture on the 7 GB cloud container, one process): 1 000 enrollments in 6.4 s (157 a second, 16 senders), all 1 000 runs waiting in a three-day `wf.delay` 95 s after the last enrollment (about 10 runs a second through start, trigger and delay steps). At 10 000 enrollments the runs' first steps queue behind every enrollment's trigger job, so none waited in the delay within 25 minutes on that container: ★ measure 10 000 on real hardware (Dec 15), with SQL storage (62e-5).

## Built in forge 62e-2: sequence emails from the rep's mailbox

- **`gtmSequenceSend`** (id `sq-<the workflow step's call key>`): `enrollment`, `sequence`, `contact`, `owner`, `round`, `to`, `subject`, `body`, `status` (queued, held (62e-4), waiting, sent, skipped, failed), `why`, `scheduledFor`, `messageId`, `sentAt`, `day` (YYYYMMDD in the mailbox's zone); indexes by owner and day, enrollment, Message-ID, status. `gtmEnrollment` gains `thread` (the round's first Message-ID), `threadSubject`, `lastMessageId` and `lastSentAt`.
- **The email step** `gtm.sequenceEmail {enrollment, subject?, body}` (`fn-gtm-sequenceEmail`, write), run by the sequence's workflow as its agent (`gtm.newSequence` now gives the workflow the `gtm:marketer` role, granted when a Marketer publishes it): for an active enrollment it creates the send named by the call's key (`installs.CallKeyInput`, `Apps.md` › *Changed in forge 62e-2*), so a step tried again queues it once; a contact no longer active gets `{status: skipped, why}`. Its body's merge fields are the workflow's `{{ }}` expressions (`{{ $trigger.contact.name }}`); an empty subject replies in the thread.
- **Sending** (`gtm-onSequenceSend` enqueues `gtm-sequenceSend` as the app on a send queued or queued again, job id `gtm-seqsend-<send>-<seq>`, keyed `gtm-mailbox-<owner>` so one mailbox sends one email at a time and its daily count holds without a counter): skipped when the contact was taken out (a finished run still sends what its last steps queued) or has no address; when the address or domain is now suppressed or the topic's consent withdrawn, skipped and the contact taken out (`unsubscribed` or `suppressed`); failed when the owner has no active `gtmMailbox` with `from` and `transport`; outside the window (`days`, default Monday to Friday, `startHour` to `endHour` in `zone`) or with `dailyCap` sends already `sent` that day, `waiting` with `scheduledFor` and the job enqueued again at the next opening (the next day's for the cap). Otherwise `mail.transport@1` `send` through the mailbox's connection: from its `name` and `from`, the body with its `signature`, Message-ID `<send>@<from domain>`, `In-Reply-To` the round's last email and `References` its first and last, subject `Re: <first subject>` when empty. A retryable connector error retries the job; another fails the send.
- **Role** *Sequence sender* (`sequenceSender`, the app's own): sends, enrollments (read, update), mailboxes, sequences, contacts, consents and suppressions (read).
- **LinkedIn steps** are `tasks.create` steps, and so are call steps made before forge 63d-2b, which go on as they are.
- **The call step** `gtm.sequenceCall {enrollment, subject?, notes?}` (forge 63d-2b; `fn-gtm-sequenceCall`, write) queues a `gtmSequenceCall` (id `sq-<the step's call key>`: `enrollment`, `sequence`, `subject`, `notes`) for an active enrollment. `gtm-onSequenceCall` then writes, as the app, a `crmActivity` of the same id: a follow-up of type call for the enrollment's owner, due now, so it is in their follow-ups and their dialer ([CRM.md](CRM.md#calling-sessions-the-dialer-forge-63d-2)). The step does not write it itself, since a sequence's agent may not write another person's follow-up. The sequence goes on without waiting for the call.

## Built in forge 62e-3: replies, the reply classifier and exits

- **`gtmSequenceReply`** (id `rp-<connection>-<UIDVALIDITY>-<UID>`): `send`, `enrollment`, `sequence`, `contact`, `owner`, `from`, `subject`, `snippet`, `messageId`, `receivedAt`, `class` (interested, notNow, notFit, unsubscribe, outOfOffice, bounce), `until`, `reason`. `gtmSequence` gains `exitStage` (a `crmStage`), `gtmEnrollment` `resumeAt`, `gtmMailbox` the index `by_mailbox`.
- **Reading replies**: `gtm-onSequenceReply` (*On connector event* `mail.mailbox@1` `messageArrived`, every connection) enqueues `gtm-sequenceReply` as the app, one job per message (`gtm-reply-<connection>-<UIDVALIDITY>-<UID>`), for an INBOX message of a connection some `gtmMailbox.mailbox` holds. The job fetches it, matches its In-Reply-To and References (angle brackets dropped) to a `gtmSequenceSend.messageId`, and does nothing more when none matches; else it keeps the reply, classifies it and acts.
- **The reply classifier** `gtm-replyClassifier` (an editable agent graph, *Ask model* with a JSON schema, feature `gtm-reply`): `{facts: {subject, text, from, autoSubmitted, today}}` → `{class, until, reason}`; a sender `mailer-daemon@`/`postmaster@` or an undeliverable subject is a bounce without the model; an unknown class is read as interested, `until` kept only as YYYY-MM-DD for notNow and outOfOffice.
- **Acting**, on an enrollment still active or paused: interested → exit `replied`, notFit → `not a fit`, notNow → `not now` (only when the sequence's `exitOnReply` is on), with `resumeAt` the date named at 09:00 UTC and `gtm-sequenceResume` enqueued then (it enrolls the contact again through `gtm.enroll`, a new round, only while the enrollment is still exited as not now); unsubscribe → exit `unsubscribed` and `gtm.consent.record` withdrawn for the sequence's topic (how `conversation`), or `gtm.suppress` the address when the topic is not a `gtmTopic`; bounce → exit `bounced` and the enrolled address suppressed (`bounced`); outOfOffice changes nothing. The owner is notified (*Notify*, key `gtm:reply:<reply>`, linking the contact) of interested, not-now, not-a-fit and unsubscribe replies.
- **Other exits**: `gtm-onSequenceBooking` (a `gtmBooking` booked with its `contact` set, also by the app) takes the contact out of the sequences with `exitOnMeeting` (`meeting`), and so does `gtm-onSequenceCalled` when a call's `result` becomes `meeting` (forge 63d-2b); `gtm-onSequenceDeal` (a `crmDeal` made in or moved to a stage) takes the deal's `contacts` out of the sequences whose `exitStage` it is (`deal stage`). Since forge 099-129 a deal moved because its stage was deleted takes nobody out, and `exitStage` follows a deleted stage to where its deals went (`gtm-onStageDeleted`).
- A wait (`wf.delay`) delays the step after it, so a sequence that should stay running after its last email ends with a wait and a step after it; once its run ends the enrollment is finished and a later reply is kept and told but takes no one out.
- *Sequence sender* also creates enrollments, consents, suppressions and replies and reads topics, bookings and deals.

## Built in forge 62e-4: the SDR agent and the review queue

- **`gtmSdrAgent`** (one a sequence, its id a new TSID, named on the sequence as `gtmSequence.sdrAgent`): `sequence`, `name`, the `principal` field that makes the record an agent, `autonomy` (`review`, the default: every draft waits for a person; `send`: drafts go as written), `instructions`, `level`, `enabled`, `setBy`, `lastRunAt`, `lastProblem`. Its id is not the sequence's, since the sequence's workflow is already an agent with that id.
- **Commands.** `gtm.sdr.set` (target the sequence; a Marketer) makes the agent the first time and later changes only the fields given; `onSdrAgent` then grants it the app role **SDR agent** (`sdr`) on the sequence, once. The role reads the sequence, its agent, enrollments and emails and updates its emails, each by the row rule `principal.hasRole('sdr', record.sequence)`, nothing else. `gtm.sequenceSend.draft` (args `subject?`, `body`) is the agent's own: refused from anyone but the sequence's SDR agent and once the email is no longer `drafting`; it keeps the step's text as `brief`, keeps a follow-up's empty subject, records `draftedBy` and holds the email (`held`, why *waiting for review*) or queues it, as the autonomy says. `gtm.sequenceSend.approve` (args `subject?`, `body?`) queues a held email again with the reviewer's changes, `reviewedBy`, `reviewedAt` and `edited`; `gtm.sequenceSend.discard` (args `why?`) skips it (*discarded in review*). `onSequenceSend` sends an email queued after any other status, so approved and agent-sent drafts go the 62e-2 way.
- **Drafting.** `gtm.sequenceEmail` queues the email as `drafting` while the sequence has an enabled agent. `onSequenceDraft` enqueues `gtm-sdrDraft` (`gtm-sdr-<send>`, as the app): it reads the email, enrollment, contact, sequence and company, the company's research through `crm.callPrep` and the emails already sent this round, and calls **`gtm-sdrAgent`** (kind `agent`, editable: the Agent node with `gtm.sdrDraft` as its only tool, the contact, research and earlier emails marked untrusted) **as the agent**, its reach the email alone. `gtm-sdrSettle` then holds an email still `drafting` (the agent wrote nothing or failed) for a person with the reason, and stamps the agent's `lastRunAt` and `lastProblem`. An email whose agent was turned off or removed goes as the step wrote it.
- **The review queue** `gtm.sequenceReview {sequence?}`: held emails oldest first, each with its contact and sequence names, round, owner, subject, body, brief, `draftedBy` and why.
- `gtmSequenceSend` gains the status `drafting` and `brief`, `draftedBy`, `reviewedBy`, `reviewedAt`, `edited` and the index `by_sequence_status`; *Sequence sender* also reads the company, its news, deals and activities (for `crm.callPrep`) and updates the agent.
- ★ The agent is a gtm record, not one of the Agents app's agent types: it has no Agents app page, run history or test panel yet.

## Built in forge 62e-5: sequence counts, segment enrollment and SQL storage

- **`gtm.sequenceStats {}`** (`qry-gtm-sequenceStats`, a Viewer): one row per sequence with `enrolled`, `active`, `finished`, `replies`, `sent`, `held` and the like, nine aggregates grouped by sequence, rerun as the records change. Forge's Sequences tab draws it.
- **`gtm.enrollSegment {sequence, segment, owner?}`** (tool, `fn-gtm-enrollSegment`, as the caller): the contacts of the segment's ideal customer profile (a CRM saved view of contacts, or of companies, whose contacts are taken), at most 500, each enrolled through `fn-gtm-enroll`, so a contact that may not be emailed or is already in the sequence is refused alone; it gives how many were enrolled and each refusal. It reads the saved view with *Get record* (a query `where {_id}` on another app's type gave nothing).
- **SQL storage** (`storage.projection: sql`) on `gtmEnrollment`, `gtmSequenceSend` and `gtmSequenceReply`: a busy tenant has more than the 10 000 records a KV aggregate may scan.
- `gtm-sdrSettle` holds an email still `drafting` only with `expect` its sequence as read, so a draft that lands while the projection catches up is kept (seen under load).
- Call and LinkedIn steps make tasks, so the workflow needs `tasks:user`; since forge 099-022 a publisher who holds it (and `gtm:marketer`) passes it on to the workflow's agent without `grant.write`, and one who does not sees it named as not given (`RBAC.md` › *Changed in forge 099-022*).

## Built in forge 62e-6: the strategist drafts sequences

- **`gtm.sequenceSteps`** (`fn-gtm-sequenceSteps`, a write tool): adds steps (`email` with subject and body, `wait` in days, `call` with a title and notes, `linkedin` with a title) to the end of a sequence's chain, through `workflows.step.insert`, one after another; a LinkedIn step adds the Tasks app's `user` role to the workflow's roles. Returns `{added, error}`.
- The 🧭 GTM strategist lists `gtm.newSequence`, `gtm.sequenceSteps` and `gtm.sequences`, and its instructions say how to make a sequence (a draft, then its steps in one call; it never enrolls anyone, and the person publishes, turns it on and enrolls on the Sequences tab).
- `gtm.sequenceReview` sorts by `_createdAt`, so the queue keeps its order while a draft is edited.
- Icons `forward_to_inbox`, `group_add` and `logout` in the MUI icon map.

## Built in forge 62i-1: subscription MRR and movements

- **Built on billing's subscriptions.** 55d's `billingSubscription` is the subscription; 62i never calls Stripe. `billing` is now among the gtm app's optional apps, and Forge's starter seeds billing before gtm. Billing keeps the price's `rate` and `interval` on the subscription whenever it applies an event whose price is the item's current one.
- **Types.** `gtmMrr` (id the subscription's) holds the name, company, item, currency, status, `mrr`, `trialMrr`, `everCounted`, `cohort` (the month it first counted), `firstCountedAt`, `trialStartedAt`, `trialOutcome` (open, converted or lost), `trialEndedAt`, `churnedAt`, `movements` and `lastEventAt`. `gtmMrrMovement` (id `<subscription>-<n>`, never changed) holds `kind` (new, expansion, contraction, churn, reactivation), `from`, `to`, `delta`, `fromTrial`, currency, `at`, `month`, `cohort`, the company and item, and a `label`. Only `gtm.mrr.apply` writes either; Marketers and GTM viewers read them.
- **MRR** is rate × quantity made monthly: a day's rate ×365/12, a week's ×52/12, a year's ÷12, to 2 decimals. It counts while the subscription is `active` or `pastDue`. `trialing` gives `trialMrr` instead, and any other status counts 0.
- **In order, once.** The trigger `onSubscriptionMrr` (on billing's subscriptions, which the app reads through the role `revenueKeeper`, held only by the app) enqueues `gtm-mrrApply` once per change, keyed by subscription. The job reads the subscription as it is now and sends `gtm.mrr.apply` with the time of the Stripe event behind it. The command decides the movement against `gtmMrr` and writes both in one commit. It refuses a change older than `lastEventAt` (stale), and one that moves neither status nor MRR (unchanged), so a retry writes nothing twice. A movement is new the first time a subscription counts (`fromTrial` when its trial was open), reactivation when it counts again, churn when it stops, and otherwise expansion or contraction.
- **Reading.** The tool `gtm.revenue {from?, to?}` (months, yyyy-mm; this month by default) answers per currency (none converted): `mrr`, `arr`, `trialMrr`, `paying`, `trialing`, `accounts`, `arpa`, the movements by kind (`count` and `mrr`), `netNewMrr`, `logosChurned`, and `trials {converted, lost, conversion}` for trials that ended in those months. `gtm.cohorts {months?}` (12 by default, at most 36) groups subscriptions by cohort month. It gives each cohort's starting subscriptions and MRR (each one's first MRR) and, for each month since, how many still count and what they bring at that month's end.

**Tests**: Forge's `starter/crm` `TestGTMRevenue` runs against the Stripe test server. It covers a trial with no movement, conversion as new MRR from a trial, more seats and fewer, past due still counting, a yearly price at a twelfth, churn at the end of the period, `gtm.revenue` before and after, a stale apply refused, and the cohort.

**Limits** (★):
- The tools read at most 5 000 subscriptions and movements.
- Currencies are not converted.
- A price older than the item's current one keeps the rate it had when last seen.

## Built in forge 62i-2: lifecycle and workflows from revenue

- **Lifecycle.** The trigger `onRevenueMovement` (on the app's own `gtmMrrMovement`s, `ownChanges`) moves every contact of the movement's company with `gtm.profile.stage` and `force`: `new` and `reactivation` make them `customer`, and `churn` makes them `churned` once none of the company's `gtmMrr` counts any more. Expansions and contractions change nothing.
- **Workflows.** The Workflows app has the trigger `trigger.revenue {on}` (`new`, `expansion`, `contraction`, `churn`, `reactivation`, `pastDue`, or `any`, the default). Its trigger `onRevenue` fires on each movement with `{event, id, company: {id, name}, movement}`. `onPastDue` fires when a billing subscription turns `pastDue` with `{event, id, company, subscription}`. Both read through the role `revenueReader`, held only by the app, and run only while gtm or billing is installed.
- **Templates.** *Failed payment follow-up* (pastDue → a task to reach out) and *Win back a churned customer* (churn → wait 30 days → a task).

**Tests**: `TestGTMRevenue` also checks that the contact becomes a customer on conversion and churned on churn, and that a pastDue and a churn workflow each run once with the company's name.


## Built in forge 62i-3: revenue queries and widgets

- **Queries.** `revenueStats {months?}` (`qry-gtm-revenueStats`) is live and runs as the viewer. It gives this month's summary per currency, as `gtm.revenue` does, plus each of the last months' movements per currency (`months`) and chart rows `{x, series, y}` of the first currency's movements by kind. `revenueCohorts {months?}` gives `gtm.cohorts`'s cohorts plus a row per cohort: started, MRR then, still counting, MRR now, and `kept`, the share of the starting MRR kept. Forge's Revenue tab reads both.
- **Dashboard widgets.** Dashboards' `gtm` template adds *MRR now*, *Net new MRR by month* and *MRR movements by kind* over `gtmMrr` and `gtmMrrMovement`.


## Built in forge 62i-4: the strategist reads revenue

- **The 🧭 GTM strategist** (`features/gtm/mode/strategist.json`) has `gtm.revenue` and `gtm.cohorts` among its tools, and its prompt tells it to answer revenue questions from them, never from Stripe.
- **Charts.** `mui.chart`'s `stackedBar` stacks negative values below zero (Recharts' `sign` offset), so churn and contraction show as losses. The icon `paid` joins the icon map.

## Built in forge 62j-2: goals and the campaign analyst

- **Dashboard widgets.** Dashboards' `gtm` template adds *Newsletter sign-ups by week* and *Opt-outs by week* (`gtmConsent` granted and withdrawn) and a stat per goal of the plans (up to 12), counted or summed over the goal's own entity, where, filter and field, its note naming the target and period. The template reads the goals as the caller (`records.query` on `gtmGoal`, quiet when Go to market is not installed).
- **The campaign analyst** is not a new agent: it is the Go to market dashboard's weekly scheduled report with Dashboards' written summary, posted to a Nexus channel. The tool `gtm.analyst {channel, weekday?, hour?, zone?}` (`fn-gtm-analyst`) finds the channel by id or name among those the caller may read, takes the caller's latest dashboard made from the `gtm` template (else makes one through *Call graph* of `fn-dashboards-fromTemplate`) and schedules the report through `fn-dashboards-scheduleReport` (title *Campaign analyst*, Monday 9:00 by default, `summary` on). `dashboards` is among Go to market's optional apps. A manifest tool's graph cannot `tools.call` a write tool (it needs a person's approval): call the other app's graph instead.
- **The strategist** has `gtm.analyst` and `dashboards.fromTemplate`, reads goals' progress with `gtm.metrics`, and asks for a channel before setting the analyst up.

## Built in forge 62j-3: the funnel

- **`gtm.funnel {from?, to?, by?}`** (`fn-gtm-funnel`, read, as the caller): for the contacts first reached between `from` and `to` (dates; the last 90 days), visitors (distinct `gtmTouch` visitors in the range), contacts, leads, qualified, opportunities and customers, with each step's conversion, in total and per group of `by`: `source` (the profile's source, else the first touch's, else the contact's), `campaign` (the first touch that names a campaign) or `channel` (that campaign's). A contact counts at every step up to its stage (`churned` as a customer); a deal with the contact or its company makes it an opportunity, and a won deal or a `new` MRR movement at its company a customer. No stage history is kept.
- **Dashboard.** The `gtm` template adds *Contacts by stage*, a funnel over `gtmProfile` (15 widgets before goals).

## Built in forge 62j-4: CAC, payback and the forecast

- **`gtm.roi {from?, to?}`** (`fn-gtm-roi`, months; the last three): spend from budget lines, a month's (`yyyy-mm`) whole and a quarter's (`yyyy Qn`) or year's (`yyyy`) in proportion to the months it shares with the range (other periods listed as `unpriced`); new customers are companies whose first `new` MRR movement falls in the range, else, with no subscriptions at all, companies with a deal won in the range; CAC is spend over customers and payback CAC over new MRR per customer, in months; by channel, a line's channel (or its campaign's) and a customer's first-touch campaign's channel, else `unattributed`.
- **`gtm.forecast {months?}`** (`fn-gtm-forecast`, 6 by default, at most 24): MRR month by month in the main currency from MRR now plus the average net new MRR of the last three full months, the open pipeline (deals in an `open` stage, not proposed) by close month with its value weighted by the deal's `probability` or its stage's, overdue deals, and the plans' goals over `gtmMrr`, `gtmMrrMovement` or `crmDeal` to read against. Other currencies are named in `note`, never converted.
- **The strategist** has `gtm.funnel`, `gtm.roi` and `gtm.forecast`, and calls a forecast a projection.

## Built in forge 62j-5: the growth query

- **`growthStats {months?}`** (`qry-gtm-growthStats`, live, as the viewer) gives `{funnel, roi, forecast}`: `gtm.funnel` for the last 90 days by first source, `gtm.roi` for the last three months and `gtm.forecast` for `months` ahead (6). It is composed from the three tools' graphs (`gtm-builder/j5/gen_j5.py` prefixes their nodes), so the tab and the tools never disagree; a data query cannot *Call graph*. Forge's Revenue tab reads it.
- **Months.** `gtm.roi`'s default range and `gtm.forecast`'s months now take the integer year (`int(i / 12)`): expr's `/` gives a float.

## Built in forge 62j-6: ad spend

- **`gtmAdAccount`**: an `ads.reporting@1` connection the record holds, the account's id at the network and the plan channel its spend counts for; `status` (`active`, `error` with `problem`), `currency`, `lastDay`, `readAt`. Marketers make them; viewers read them.
- **`gtmAdSpend`**: one ad campaign's day (`key` `<ad account>-<campaign>-<day>`, `amount` decimal, impressions, clicks, conversions, `month`), written only by the job. A day counts for the account's channel, else for the channel of the go-to-market campaign whose UTM (or name) the ad campaign's name carries, which it also links as `campaign`.
- **`gtm-adSpendSync`** (`server.action`, as the app under the *Ad spend keeper* role) reads `spend.daily` through the account's connection and upserts the days 400 at a time, so a retry or a later read writes each day once. `onAdAccount` enqueues it for the last 30 days when an account is made or moves connection, account id or channel (job ids name the account, connection and change); `onAdSpendDay` every day at 06:30 UTC for the last 7 days (ids name the account and day). A refusal puts the account in `error`; a busy network fails the run and the job retries.
- **`gtm.roi`** (and so `gtm.growthStats`): a channel's month with ad spend counts that actual spend in place of its budget lines for that month; each row also gives `adSpend`, the part read from ad accounts. Budget lines over a quarter or year now spread evenly over their months. No currency conversion.

## Built in forge 62j-8: no CAC without spend

`gtm.roi` (and so `gtm.growthStats`) gives `cac` and `payback` as `null` for a row whose counted spend is `0.00`, such as `unattributed` customers or a range with no budget lines or ad spend, rather than a CAC of `0.00` and a payback of `0.0` months. Part 62j is built; its golden test and walk are Forge's (`gtm-roi`, `walks/062j.json`).

## Built in forge 62l-1 and 62l-2: campaigns in a drafted plan, bookings join the visit

- **`gtm.plan.draft` takes `campaigns`** (`name`, `channel` and `goal` by name, matched without case against the same draft's channels and goals, `start`, `end`, `budget`, `utm`): each becomes a `gtmCampaign` `<plan>-cam<i>`, `planned`, owned by the drafter, in the draft's one commit, and `gtm.plan.discard` takes it back with the rest. A name matching no channel or goal leaves that link empty. The `gtm.draftPlan` tool passes them.
- **A booking joins the tracked visit.** The tracking config gives `b`, the tenant's booking address, and the snippet adds the visitor id `axv` to links starting with it; the booking page sends it as `visitor`, which `gtm.booking.make` keeps on `gtmBooking.visitor` when it looks like a visitor id (16 to 64 of `[A-Za-z0-9_-]`). The trigger `onVisitorBooked` (on the app's own changes, once the booking's contact is set) keeps a touch `booking-<booking>` of kind `booking` (*demo booking*, with the source, landing page, campaign and address of the visitor's last view), gives the visitor's earlier touches to the contact and attributes again through `fn-gtm-attribute`, retrying while the profile is not made yet.
- **`gtm-onContact` runs on the app's own changes**, so contacts the app makes (a booking's) get a marketing profile.

## Changed in forge 62l-3: the Sequence runner role

A sequence's email steps run as its workflow's agent, which `workflows.publish` gives only the roles its publisher may grant; a Marketer without `grant.write` published a sequence whose every email failed (*no grant gives record.read on gtmEnrollment*). The role **`sequenceRunner`** (*Sequence runner*: read `gtmSequence`, `gtmEnrollment`, `gtmSdrAgent`, `gtmSequenceSend`, create `gtmSequenceSend`, each row rule naming the sequence) is granted by the trigger **`onSequenceRunner`** (on a `gtmSequence` made or changed, the app's own changes too) to the agent of the workflow with the sequence's id, on that sequence, once, as the app; it retries while the workflow's agent is not made yet. Grant it to no one.

## Changed in forge 68u-1: joining a space from a landing page

A landing page may also show what the tenant's shop sells, with a `products` or a `collection` section (forge 74a-2, [Store.md](Store.md) › *Built in forge 74a-2*).

A landing page may hold a **join section** (`landinghtml.Join`, `{type: "join", title, text, label, invite}`): a button to a Nexus space's open invite, named by the invite's record id. The page never stores the link: *Render landing page* and the public page ask `gtmlanding.Deps.Joins` (`gtmjoin.Links`, wired in `wiring/gtm.go`) for the join links of the invites its sections name, and only an open invite of the page's tenant that is not revoked, used up or expired gets one (`invites.JoinURL` on the deployment's guest hosts); any other is a problem, so publishing refuses a page whose invite stopped working. The button carries `data-axiom-join`, so the tracking snippet adds `axv` and `axp` to it as it does to form links.

The join page (`Nexus.md` › *Changed in forge 68u-1*) hands a join that came with a visitor or ticked topics to **`gtmjoin.Record`**, which sends **`gtm.join.record`** as the app, keyed by the space membership (`gtmjoin-<space>-<user>`), so a second join of the same person does nothing. The command, which only the app may send, writes a **`gtmJoin`** (email, name, user, space, invite, visitor, page, status, the topics asked and the consents ticked among them). Its trigger `onJoin` enqueues **`gtm-joinFollow`** (keyed `gtm-join-<id>`), which:

- matches a CRM contact by email or makes `jn-<join>` (source *Joined <space>*) and sets the join's `contact`;
- with a visitor, keeps a `join` touch (`join-<join>`, the landing page and campaign of the visitor's view of that path), gives the visitor's earlier touches the contact, and calls `fn-gtm-attribute` (retrying while the contact has no profile yet);
- records a granted consent per ticked topic (`jc-<join>-<topic>`, basis `consent`, how `page`): the address was proved by the emailed code, so no confirmation is sent.

The app-only role `joinKeeper` holds what the job writes; Marketers and Viewers read `gtmJoin`. Tested by `TestJoinFromLandingPage` (`nexus/landingjoin_test.go`) and forge's `TestGTMJoin`.

## Changed in forge 62f-6: Axiom's own consent banner

With *Wait for consent* on, the snippet used to send nothing until the site's own banner called `axiom('consent', true)`, so Axiom's landing pages, which have no banner of their own, were never tracked. The gtm app's settings now include `trackingBanner` (*Show Axiom's consent banner*, off by default), `bannerText` (empty for `gtmtrack.DefaultBannerText`, cut to 400 characters) and `bannerPolicy` (an https address of the privacy policy). While consent is needed and the banner is on, `gtmtrack.Config` puts `banner: {text, policy}` into the snippet's configuration (`Settings.Banner`).

The snippet then draws a bar at the bottom of the page, in a Shadow DOM so the site's CSS and the banner's never meet, with `role="dialog"`, *Accept* and *Decline*. The text is set with `textContent`, never as HTML. The bar appears only while the visitor has not chosen. The choice is kept in the `_axc` cookie (`1` or `0`, a year, no identifier). *Accept* grants consent as `axiom('consent', true)` does, and *Decline* keeps nothing. A site's own consent call still wins and removes the banner.

Tested by `TestBannerConfig` and by `TestBannerInBrowser` (`track/banner_test.go`, a Playwright walk in `testdata/banner.cjs`, skipped without node and Playwright).

## Changed in forge 62f-5: uploaded images on landing pages

A section's `image` (a hero's picture, an *Image* section, a benefit's icon, a testimonial's photo) may name an uploaded image as **`asset:<id>`** in place of an `https://` address. The id is a **`gtmAsset`**: `name`, `file` (a `file` field) and `alt`. Its create and update rules keep only PNG, JPEG, WebP or GIF files of at most 5 MB, never SVG. Marketers make and change them; Viewers read them.

`landinghtml.Options.Assets` gives the address of each asset a page names (`landinghtml.Assets`, `AssetID`). An asset it does not give is a problem, so publishing refuses it.

- *Render landing page* (`gtmlanding.ContributeLinks`, `Links.Assets`, wired with `gtmlanding.ReadAssets`) draws assets from the records' own file route (`PreviewURLs`), which a designer's preview may show.
- The public page draws them at `/p/<tenant>/<slug>/i/<id>` (`PublicURLs`). That route serves an asset only while the page's **published** copy names it. It reads the record and file as the service principal (`Deps.Assets`, `Deps.Files`, the record files store's `Open`), checks the stored content type and size again, and answers with `nosniff`, `default-src 'none'; sandbox` and an hour's cache; anything else is 404.

Tested by the `assets` golden, `TestAssets`, and forge's `TestGTMLandingImages`.

## Changed in forge 099-040: one plan, updated
- **`gtm.plan.update`** and the tool **`gtm.updatePlan {plan, name?, period?, summary?, segments?, personas?, offers?, channels?, competitors?, goals?, decisions?, campaigns?}`** add to and change a draft or active plan in one commit. A record is matched by `id`, else by name (a decision by its question) whatever its case: a match has the given fields changed, anything else is added, and nothing is removed. A persona's segment and a campaign's channel and goal are named as in a draft, among the plan's records and the call's; an unknown name or id is refused.
- **`gtm.draftPlan`** is refused while there is a draft or active plan, naming it, unless `separate` is true. `gtm.describePlan` also gives `plans`, every plan with its id, name, period and status.
- **`gtm.plan.delete`** and the tool **`gtm.deletePlan {plan}`** delete any plan with every record that names it, content items and posts included, and the tool removes its living page's keeper (the page stays). Both it and `gtm.plan.discard` are refused while content or posts are scheduled or published, or email campaigns, sequences, landing pages, touches or ad accounts name the plan's campaigns, channels or segments; the refusal counts them. A plan in use is archived (`status`).
- **The strategist** works on the plan there is, and drafts one only when there is none or the person asks for another. It can bring two plans together and remove one when asked.
- Tests: Forge's `starter/crm` `TestGTMUpdatePlan` and `TestGTMDeletePlan`, and the golden test `gtm-strategist-update.json`.

## Changed in forge 82g-3: a theme's look

`gtmLandingPage` and `gtmSend` keep `themeFrom`, where their look was copied from (`Themes.md` › *Themes on public pages*). A landing page's theme takes `headingFont`, for its headings alone.

## Changed in forge 74b-2: buyers who want to hear from the shop

A topic with *Offered in the shop* (`gtmTopic.shop`) is what the box in the shop's cart subscribes to. When a paid order's buyer is in the CRM and had ticked it, the trigger `onShopBuyer` records their consent (`source` *shop, order 1042*, the words they were shown) once per order, pending with the topic's confirmation email when it asks for double opt-in; somebody whose consent counts already is left alone. The Store is an optional app of Go to market.

## Built in forge 74c-3: times sold in the shop

A booking page's times can be sold by the `store` app (`Store.md` › *Built in forge 74c-3*). `features/gtm/book` reads them for the shop's pages (`Read`, `Times`, `Zone`) as the Go to market app.

- `gtm.slot.hold {page, rep, start, for, until}` claims every half hour of a time for a buyer who is paying, in one commit, so of two who want it one is refused. Held again with the same `for` it is kept longer. A hold whose `until` is over counts as free everywhere; nothing has to clean it up. `gtm.slot.release {for}` ends it early.
- `gtm.booking.make` takes `heldFor`: that buyer's own hold becomes the booking, even when the page's notice has begun meanwhile.
- `gtm.booking.move` moves a booking to another time of the same person in one commit; the app then changes the calendar event and writes to the visitor with the invitation again.
- The *Booking times* function leaves out held times, and `rep` gives one person's only.
- The trigger `onShopTimes` keeps times as their orders are, and `onShopBooking` tells the order what became of a booking, whoever changed it.

## Changed in forge 28n-1: booking pages on Calendar's engine

Built 2026-12-28. Free times, claims, the calendar event, the mails and the public page are Calendar's now (`Calendar.md` › *Built in forge 28n-1*). Go to market keeps `gtmBookingPage` and `gtmBooking`, which rep takes a booking, and the contact, deal and tracking. Nothing a person sees changed: links, event ids and tokens are the same. Claims are `calBookingSlot`s; `gtmBookingSlot` stays a type and is no longer written, and holds made in it before the update are still read. After going back a release, a booking made on the newer server and cancelled on the older one leaves its claim, so that one time is not offered again.

`gtm-onShopTimes` leaves alone the times that come from a booking link in Calendar (`calendar:<id>`), which the Store books itself.

## Built in forge 88k-7: who signs up, and who pays

Built 2026-12-28. **A subscription counts from its first payment**, not from the end of its trial.

- **`gtmMrr`** gains `firstPaidAt`, `paidTotal`, `monthly` (its price made monthly, whatever its state), `interval`, `trialEndsAt`, `canceling`, `canceledAt`, `endedAt` and `trialEndingAt`. The job `gtm-mrrApply` reads them from the subscription and its paid `billingInvoice`s (by the invoice's `subscription`, new; older ones by their note), so `mrr` stays 0 while a first card payment is refused. The trigger `onSubscriptionInvoice` has it run again when billing records money on one.
- **`trialOutcome`** is `converted` once it is paid for, however late; `open` while the card is still tried; `lost` when it ends unpaid.
- **Subscriptions kept before this** are worked out again once, by the hourly trigger `onTrialHour`, from their invoices. One that was counted as paid and never was leaves the MRR with a movement to 0.
- **`gtmSignup`** is a sign-up of the website: who, what they took, source, medium, code, campaign, page, when the email was confirmed and the card accepted, news ticked or not, and the subscription, company and contact it became. Written only by `gtm.signup.record`, sent by an app and keyed by the sign-up (sent again it changes only what it names), and `gtm.signup.leaveOut`, by which an administrator takes a row out of every figure with a reason.
- **`gtm.subscribers`** (query and tool) gives a row for each sign-up and each subscription without one, their state, and the figures; **`gtm.signupTotals`** gives the figures alone, with no name, email or id in them, and a group of fewer than five as *Other*. Both answer only the Owner and administrators (`entity:gtmSignup.read`, which no role of the app gives a person). The figures are counted by *Count sign-ups* (`gtm.countSignups`, `features/gtm/signups`), never in an expression, so the page and the totals agree.

## Built in forge 88k-8: from a campaign to a customer

Built 2026-12-28.

- **The stage *Trial*** (`gtmProfile`), between *Opportunity* and *Customer*. The trigger `onTrial` moves a company's contacts there when a trial begins, and back to *Qualified* when it ends unpaid, with *Left in the free trial* on their timeline (`crmActivity` `tr-<subscription>-<contact>`). *Customer* comes with the first payment. Someone who only tried is never *Churned*.
- **The funnel** (`gtm.funnel`) counts `trials` and `trialToCustomer`; **the ROI** (`gtm.roi`) `trials` and `costPerTrial`, and has a row for each campaign (`campaigns`) beside the channels.
- **A sign-up becomes a contact**: the trigger `onSignup` enqueues `gtm-signupFollow`, one at a time per sign-up. It finds the CRM contact by email, who keeps their name, owner, company, history and **first** campaign, or makes one and a company (ids `su-<signup>`); finds the campaign by its code (a code that is no campaign's stays as text); keeps a touch of the kind `signup`; sets the stage its subscription is in; and writes contact, company and campaign back on the sign-up.
- **Signing up is not agreeing to news.** Only with `news` ticked is a consent recorded, for each topic with `signUp` (*Offered at sign-up*).
- **A form opened from a campaign's link** keeps the campaign too, with tracking off and no visitor id: the public form keeps the link's `utm_*` as `source.utm` (`Forms.md`), and `onVisitorSignedUp` makes the form touch with it, under a visitor of the submission's own.
- **Workflows** may start on a trial: see `Workflows.md`.

The sign-up page sends `gtm.signup.record` at each step ([SignUp.md](SignUp.md) › *Told to Go to market*) with the Billing customer as its `company`, so the subscription, the contact and the campaign are one person's.

**Changed in forge 88k-12**: a bundle is paid beside the person's own plan, as two subscriptions of one customer. `gtmSignup.planSubscription` names the second. It has no row of its own among the subscribers, its money is in the sign-up's row, and `gtm.roi` and `gtm.growthStats` count a company's trial once.
## Changed in forge 099-125: *Go to market* in My day

`gtm.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): the person's own content due by the end of tomorrow and still an idea or a draft, their posts held or failed, and sales emails that wait for their yes.

## Changed in forge 40l: merged contacts
`gtm.merge.follow` is what the CRM's merge calls for ([CRM.md](CRM.md) › *Built in forge 40l*): bookings, joins, enrollments, sequence mails and replies, sends, score events, sign-ups, touches and revenue name the one that was kept; the profiles become one, with the later stage and the scores together; a sequence the merged contact is in ends (*merged*). Consent is never loosened. A link in an old mail to the preference page of a merged contact opens that of the one kept. The app alone may change `gtmMrrMovement` and `gtmScoreEvent` for this.
