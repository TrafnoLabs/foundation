# Usage: token and cost tracking, and the Dashboard

## Context
Every AI call costs money: chat replies, Chronicle's internal calls, and the embeddings the index makes in bulk. We want to see tokens and cost per day, level, model, feature and conversation.

Usage goes into SQLite, with a seam (`usage.Events`) for a log sink later. Prices come from the model catalog (`ai.models` in [Configuration.md](Configuration.md)).

Built: recording and DevTools' Usage tab (slice 2), the opt-in debug capture (slice 4), `Summary` and the Dashboard with its *Usage & cost* widget (slice 5), and attribution to Cognition runs and tool steps (slices 7 and 8). Budgets, retention, export, currency, more widgets and the Dashboard layout are in [plans/Usage.md](plans/Usage.md).

## Decisions
- **Prompt text in usage records** (Usage 2): references only in `usage_records`, plus an **opt-in debug capture** (slice 4). When the `usage.capture` setting is on, each chat call's system prompt, messages and reply go to a separate `usage_captures` table and expire after a short retention (24 hours by default). See [Built in slice 4](#built-in-slice-4). Logs never carry prompts or replies.

## Recording: `backend/features/usage`
**`UsageRecord`** (GORM, `db.Model`; the TSID also gives the time):

| Field | Notes |
|---|---|
| `Feature` | `chat`, `chat-stage1`, `memory-update`, `doc-chat`, `embed-index`, `embed-query`, … |
| `Provider`, `Model`, `Level` | `Level` is empty for calls outside the chat levels |
| `ConversationID`, `RoundID`, `FileID` | nullable references; no prompt or reply text is stored |
| `InputTokens`, `CachedTokens`, `OutputTokens`, `ThinkingTokens` | from the provider. For Gemini these are `PromptTokenCount`, `CachedContentTokenCount`, `CandidatesTokenCount` and `ThoughtsTokenCount` |
| `CostMicros`, `Currency` | priced **when the record is written**, from the model's pricing and tier, so later price edits never rewrite history. `int64` micro-units avoid float drift |
| `LatencyMs`, `Status` | `Status` is the `Common.Code` of the call, so failed calls that still billed are visible |
| `Tenant`, `User` | from `ServiceArgs` |

**Where it is recorded**
- A decorator wraps the chat and embed **providers** inside `chatservice`/`embedservice` impl. Every call is counted, whichever service or feature made it.
- The call's purpose travels in a small `features.Meta` that callers set on `ServiceArgs`: `Feature`, `Level`, and the conversation, round or file references.
- Writes go through a buffered channel and a batch writer, so recording never blocks a reply. They are flushed on shutdown.
- Each record is also published on an `events.Bus[UsageEvent]`.
  - A VictoriaLogs sink and budget checks can subscribe later without touching callers ([plans/Usage.md](plans/Usage.md)).

## `usageservice`
| Method | Purpose |
|---|---|
| `Summary{From, To, Bucket, GroupBy, Filters}` | Totals (requests, each token kind, cost) and one row per bucket and group; see [Built in slice 5](#built-in-slice-5). |
| `Records{From, To, Filters, Page}` | The raw records, paged, for drill-down. |

REST lives under `/api/v1/usage`, with a `vite.config.ts` proxy entry and a `src/services/Usage.ts` client.

## Dashboard
**Opening it**: a `DashboardObject` editor, opened from the AI Assistant sidebar section.

**Widgets**
- The Dashboard is a responsive grid of `dashboard.widget` contributions ([Contributors.md](Contributors.md)).
- Each widget declares its size (`full` or `half`).

**First widget: Usage & cost**
- Totals for today, 7 days and 30 days: cost, requests, input and output tokens.
- Cost per day, stacked by level (or by model or feature, through a toggle).
- Tokens in vs out, with cached tokens shown as a share of input.
- Top conversations by cost.
- The embedding cost of indexing, separate from query embeddings, so a reindex shows as a spike.

**Live updates**: the dashboard refreshes on focus and every minute. SSE is not needed for v1.

## Built in slice 2
- **`features/usage`**
  - **`usage.Record`**: table `usage_records`, with `db.Tenanted` and a plain `UserID` (0 for background work). Its fields are as above, plus two.
    - `EmbedTokens`.
    - `Estimated`: the Gemini API reports no token count for embeddings, so the decorator estimates about four characters a token and marks the record.
  - **Columns**: the model column is `model` (the Go field is `ModelName`, beside `db.Model`). `Currency` is empty, and the cost 0, when the model is not in the catalog.
- **Meta**: `features.Meta{Feature, Level, ConversationID, RoundID, FileID}` is a field of `ServiceArgs`.
  - `args.CallContext()` carries the principal and Meta down to the providers, and `features.CallFrom(ctx)` reads them back. `chatservice` and `embedservice` pass the call context to their provider.
  - The index sets `embed-index` and `embed-query`. Unset features default to `chat`, `embed` or `embed-query`.
- **The decorators**: `usage.ChatProvider` and `usage.EmbedProvider` wrap the provider `serve.go` hands to `WithProvider`, rather than living inside each service's impl. The effect is the same: every call is counted.
  - **Failed provider calls** are recorded with their status.
  - **Calls rejected before the provider** (validation, no API key) are not, since nothing was billed.
- **`usage.Recorder`**
  - **Pricing**: each record is priced as it is queued, from `ai.models` through `config.Read`, by `aisettings.Pricing.CostMicros`. Input includes cached tokens, and thinking bills as output. The tier with the highest threshold the prompt exceeds wins.
  - **Writing**: a queue of 1024, written in batches of 100 or every second. When the queue is full, a record is dropped with a warning rather than blocking. `Close` flushes on shutdown.
  - **Events**: every stored record is published on `usage.Events`.
- **`usageservice.Records`**: `POST /usage/records` (`from`, `to`, `feature`, `page`, `pageSize`), newest first, within the principal's tenant and, without `usage.viewAll`, only the caller's own records. The browser client is `src/services/Usage.ts`.
- **DevTools › Usage** lists the records with tokens, cost, latency and status.
- **Provider usage**: `chatservice.Usage` gained `CachedTokens` and `ThinkingTokens`, and `OutputTokens` no longer includes thinking. The chat REST responses carry both.

## Built in slice 4
The debug capture decided in Usage 2 (see [Decisions](#decisions)).
- **The setting**: the section **`usage.capture`** (Settings › System › Debug capture, app scope), declared by `features/usage/settings` (`usagesettings`). It holds `enabled` (off by default) and `retentionHours` (24, at most 168).
- **The table**: **`usage.Capture`**, table `usage_captures`, with `db.Tenanted`, `RecordID` (unique), `System`, `Messages` (JSON `[{role, content}]`) and `Reply`. The record gains `Captured`.
- **Only chat calls**: the decorator captures nothing else. Embedding input is volume text, which is already stored.
  - **Capturing**: when `Recorder.Capturing(ctx)` is true, `chatProvider` calls `RecordCaptured`. The record's TSID is assigned up front so the capture can name it.
  - **Writing**: the record and its capture are written in one transaction.
  - **Settings**: `NewRecorder` takes the capture settings as its fourth argument; nil captures nothing.
- **Retention**
  - The recorder deletes captures older than the retention when it starts and every 10 minutes.
  - Turning capture off stops new captures, and the existing ones still expire on time.
- **Reading a capture**: `usageservice.Capture` (`POST /usage/capture {recordId}`, action `usage.readCapture`) returns the text, or 404 `capture_not_found` once it has expired. In DevTools › Usage, a captured record has an icon that opens the prompt and reply.
- **Logs never hold the text**: the capture lives only in SQLite.
- **Verification**: covered by `usage/Providers_test.go`, including the purge.
- **Chat rounds** copy their tokens and cost from the call's response, priced like the record ([ChatCompletion.md](ChatCompletion.md#built-in-slice-4)). Their usage records carry `Level`, `ConversationID` and `RoundID`; title calls are `chat-title`.

## Built in slice 5
- **`usageservice.Summary`** (`POST /usage/summary`, action `usage.read`)
  - **Args**: `from`, `to`, `bucket` (`hour`, `day`, `month`), `groupBy` (`feature`, `model`, `level`, `conversation`), `feature`, `tzOffsetMinutes` and `limit`.
  - **Buckets are local days**: they are SQLite `strftime` over `created_at`, shifted by the viewer's offset.
  - **Limit** keeps the costliest groups, ranked by their total across the range.
  - **Response**: the range's totals (requests, each token kind, cost) and one row per bucket and group.
  - **Grouping** is one dimension at a time (the plan allowed several). `GroupBy` and `Bucket` are allow-listed, never interpolated from the request.
- **Cost is summed in micro-units whatever the currency.** Every catalog model is priced in USD, so this holds until the currency question is decided ([plans/Usage.md](plans/Usage.md)).
- **The Dashboard** (`src/editors/dashboard/`)
  - **The editor**: `DashboardObject` (`dashboard:main`) has an icon in the AI Assistant sidebar section, beside Chat.
  - **The grid**: a responsive grid of **`dashboard.widget`** contributions (`points.ts`: `{ title, size: 'full' | 'half', component }`, with props `{ refresh, registry }`).
  - **Refreshing**: on window focus and every minute.
- **Usage & cost** (`dashboard/usage/`)
  - **Tiles**: today, 7 days and 30 days, each with cost, requests, tokens in (with the cached share) and out. A fourth tile shows the 30-day cost and tokens of indexing (`embed-index`), apart from query embeddings.
  - **Cost per day over 30 days**, stacked by level, model or feature (a toggle).
    - It shows the seven costliest groups. The rest fold into a grey *Other*, so there is never a ninth colour.
    - The colours are the fixed order of a categorical palette validated for colour-blind separation, with separate steps for light and dark themes (`palette.ts`).
    - It has a legend, a per-day tooltip, and a **Table** view of the same numbers. Three light-theme colours are under 3:1 contrast, so the table matters.
  - **The costliest conversations**, with titles, requests and cost.
- **Tests**: `usageservice/impl/Summary_test.go` covers buckets, groups, the time zone shift, the limit and tenant isolation. The widget was seen in headless Chromium against a stub Gemini, with the chart, tooltip and table.

## Built in slice 6
Chronicle's calls are recorded like every other, under their own features: `chronicle-match` (stage 1), `chronicle-memory` (the memory update) and `embed-chronicle` (embedding entries), each with the round's conversation and round. The Dashboard's *Usage & cost* groups them by feature already; no widget is new.

## Built in slice 7
- `features.Meta` and `usage.Record` gain **`RunID`** (indexed) and **`NodeID`**: a Cognition node's calls carry its run and node.
- `cognitionservice.GetTrace` sums the records by node for the Log Viewer and the canvas badges. Chronicle's calls keep their features (`chronicle-match`, `chronicle-memory`), so the Dashboard is unchanged.

## Built in slice 8
- **Every step of a tool loop is a chat call**, and so its own usage record, attributed to the round (`Feature` `chat`) or to the Agent node's run and node (`Feature` `agent`). A round's tokens and cost sum its steps, each priced on its own.
- **A tool's own calls** (the query embedding of `kb.search`) carry `Feature` `tool.<name>`.
- **The debug capture** keeps each message's tool calls and results, and appends the reply's calls to the captured reply.

## Changed in forge 15b
- **A usage record keeps the call's temperature** (`Record.Temperature`, `temperature` in `usagedto.UsageRecord` and `Usage.ts`), since a model node may now set it; the model was already recorded.

## Changed in forge 67a

`usage.Recorder.Charge(ctx, feature, provider, op, status, start, costMicros, currency)` records a priced call to a paid service that is not a model (web searches, feature `web-search`), keeping the price its caller gives unless the model catalog prices that provider and operation ([WebSearch.md](WebSearch.md)).

## Changed in forge 23k-3

A record may carry a `Quantity` (`quantity` in `usagedto.UsageRecord` and `Usage.ts`): how much of something that is not tokens was used, such as a message's bytes or a day's mailboxes (feature `mail`, [MailService.md](MailService.md)). DevTools' Usage tab shows it. Such records have no price yet.

## Changed in forge 15l: what filled an input
- **Every chat call's record keeps what its input was made of**, in bytes and without any text: `SystemBytes`, `MessageBytes` (the messages and the calls they made), `ResultBytes` (tools' results), `ToolBytes` and `ToolCount`. Records from before have none.
- **A capture keeps the tools** the call offered (`Capture.Tools`: name, description, parameters), and its messages come back with their tool calls and results.
- **Another person's capture needs `usage.viewAll`.** `usage.readCapture`, which every member holds, let anyone in the tenant who knew a record's id read its prompt and reply. Test: `usageservice/impl/Capture_test.go`.
- **`Records` and `Summary`** cover the whole tenant for a caller with `usage.viewAll` (an administrator), else the caller's own usage. Test: `usageservice/impl/Records_test.go`.
- A chat reply's records now carry `RunID` and `NodeID`; the record DTO gives both.

## Changed in forge 250b-1: prepaid AI credits

A deployment with the Infrastructure tenant (`serve --control-plane`) lets a tenant use its AI keys only as far as the credits a super administrator gave it. `features/ai/credits`, wired in `features/wiring/aicredits.go`.

- **A credit is a cent of what the tenant pays**, 10 000 micros. The tenant's **margin** (50% until said otherwise) is the share of that not spent on AI, so at 50% a call that costs $0.01 uses 2 credits, and 2 000 credits ($20) cost the deployment at most $10.
- **Whose key**: `Deps.Whose` compares the provider's key and address as the caller sees them with the deployment's own. A key or a server of the person's or the tenant's own costs no credits and has no limit. `Record.KeySource` keeps the answer: `own`, `credits`, `free`, or empty.
- **The limit is hard.** `usage.Providers` asks a `usage.Meter` before each call (chat, embeddings, images). `Reserve` prices the most the call can cost (its input counted high, its longest answer), shortens the answer to what is left, and holds that much; `Settle` replaces the hold with what was used. Holds and use are one key per tenant in KV `ai_credits_3`, changed by compare-and-set, so processes sharing a tenant cannot overspend together. A hold whose process ended counts as used after an hour. A call cut off is counted from what was sent and received.
- **Refusals** are 402 with a `Reason`: `ai_credits_needed`, `ai_credits_used_up`, `model_not_priced` (a model with no price in the catalog cannot be paid with credits). When only calls under way are in the way, it is a busy 429, which is tried again.
- **Who is free**: the default tenant until it is given credits, the root and global tenants always, and a tenant set to *No limit*. Every other tenant starts with none.
- **What was given** is an `infraAICredit` record of the root tenant, written only by the `aiCredits.give` and `aiCredits.change` tools and calls (action `aiCredits.give` on `app`). The live query `ai.creditAccounts` gives them every account with what it can still cost; `aiCredits.show` is the same for a model.
- Giving credits also embeds what waited for AI, as setting a key does.
- **A new service that spends the deployment's money on AI** calls it through `usage.Providers`, never a provider itself, or it is outside the limit.

## Changed in forge 250b-2: credits, not dollars
- **A tenant never sees dollars where credits paid**, nor the margin. `Record.Shown`, and the SQL `ShownCost`, `ShownMicros` and `ShownCurrency`, give such records in the currency `credits`; only who may give credits sees the cost (`SeesCost`). Records, summaries, chat replies, *Debug round*, run traces and the dashboard follow it. A chat response carries `ChargedMicros` and `Currency`, which `usage.Cost` turns into what the tenant paid.
- **The live query `ai.credits`** gives anyone in a tenant what was given, what is left, what this month used and which providers they use with a key of their own.
- **Account…** has tabs: *Profile*, *Working time*, *Security*, *Tenants* and *AI*. All stay mounted, so what is typed in one is kept.
- The model catalog in Settings still shows providers' list prices to those who may edit it.
- **Tests**: `features/ai/credits/credits_test.go` (two processes over one JetStream never overspend, cut-off calls, own keys, the margin, a tenant told nothing in dollars), `usageservice/impl/Credits_test.go`.

## Changed in forge 250b-3: amounts as text

Where an app writes what AI cost as text, it says credits to whoever pays with them.

- **`aiAmount(usd, credits, of?)`** in every expression (graphs, prefabs, workflows' parameters): "$1.25" or "125 credits", and with `of` "$0.42 of $5.00" or "42 of 500 credits" (`features/ai/amounts`).
- **Who reads credits**: `amounts.InCredits(ctx, p)`. A prefab has it as `user.aiCredits` (looked up only when read), a graph as the pure node *AI amounts* (`ai.amounts`), output `credits`. `features/ai/credits` answers it (`Told`, kept 15 seconds per person): a tenant whose calls are counted, that is not free, and that has credits left or no key of its own. Without the Control Plane it is always dollars.
- **Stored amounts stay in dollars**, what the tenant pays. The `assignments` app's texts and history lines use it; its prompts and tools keep dollars, so a model has one unit to work in.
- **Tests**: `features/ai/amounts`, `features/text/textexpr`, `features/assignments` `TestStatusCardAndControlReplies`.

## Built in forge 250b-4: buying AI credits by card

Whoever may pay for a tenant buys credits in Account › *AI*: packs of 1,000 for $10, 1 to 20 at once, paid once. `features/ai/credits/buying`, wired in `features/wiring/aicredits.go`.

- **The switch** is the setting `ai.creditSales {sell}` of the whole server, off at first: *Sell AI credits by card* in Administration › Application catalog › *Subscriptions*. The seller is the tenant that sells the applications. `Deps.ready` says what is missing: no seller, no `--public-url`, a Billing that needs *Update*, no Stripe connection, or a currency other than US dollars (a credit is a cent).
- **`ai.creditShop`** (live) is what the caller may buy (`offer`, `may`), and for who gives credits the switch and its `problem`. A tenant without a limit is offered nothing. What changes in the seller's Billing shows within 20 seconds.
- **`aiCredits.buy {packs}`** is a live call and no tool, so no model spends money. It needs `app.install` on the tenant. It runs Billing's `fn-billing-sellCredits` as the seller's Billing and gives the address where to pay.
- **The payment page** `/api/v1/ai/credits/pay/<sale>` holds Stripe's form (`storehtml.PayForm`, `PayPolicy`, shared with the store) and opens only for whoever may pay for the tenant of that sale. What opens the form is read from Stripe at each load and kept nowhere. *Pay on Stripe's own page* closes the session and begins another sale there.
- **Paid is what Stripe says**: Billing's keyed job reads the session ([Billing.md](Billing.md#built-in-forge-250b-4-ai-credits-sold)). A follower of the seller's `billingCreditSale` events (`buying.Start`, in every process; one takes each event) hands the sale to `credits.Deps.Follow`, which gives the credits under `sale-<id>`, so once.
- **Money that goes back** takes its share of the credits, at most what is left (`refund-<id>`); a refund that failed after all gives back what it took. A lost dispute takes what is left (`dispute-<id>`).
- **Notices** to the tenant's owners and administrators: `ai-credits:<grant>:low` at a fifth of the last credits added, `ai-credits:<grant>:out` when none are left, both opening `workbench:account/ai`. None are sent while restored work is held.
- **Tests**: `credits/sales_test.go` (what a sale gives and takes, the levels) and forge's `TestBillingSellsCredits` (two processes, the pages, refunds, a dispute, the books). Forge's walk is `walks/250b-4.cjs`. Never tried with a real Stripe account.

## Built in forge 79b-5: the month's AI in a personal tenant

In a personal tenant each person who is paid for has some AI credits every month that are **theirs alone** (`credits/monthly.go`). How many is the setting `identity.personal.monthlyCredits` (Settings › System › Sign-in › Personal tenants, 100 at first, 0 for none).

- **Nothing is given.** What a person used is one key of theirs, `p<user>`, in the KV bucket `ai_credits_3`, by month in UTC. A new month begins at nothing used, so no job has to run, and no number of processes gives it twice. One key per person, whatever tenant they are in: two personal tenants, or a new one, never give more.
- **Used before what was bought.** `Meter.Reserve` holds the person's month first and only what does not fit of the tenant's credits, each by compare-and-set; `Settle` charges them in the same order. If the second hold is refused the first is given back.
- **A hold names its month** (`held.Month`), so a call begun on the 31st and done on the 1st uses the old month.
- **Who has it** is `Deps.Monthly`, which asks `appcatalogservice.Covers` (server only; `wiring` keeps the answer for 30 seconds): a member of a personal tenant who is paid for by a business, by themselves or by somebody in it, or whose free days after that last (79b-4). Not in a free trial, and never in a business's tenant.
- **Whose work.** A person's own calls, and those of an agent working for them (`OnBehalfOf`). Work that is nobody's, such as indexing or an app's own jobs, uses bought credits only. A guest has none.
- **Refused** with `ai_credits_used_up`, which says how many more there are and on what day.

The `ai.credits` query gives `mine: {each, left, next}`, which *Account › AI* shows first. An account that is deleted takes its key with it (`credits.Forget`, a `removal.PersonPart`).

## Changed in forge 73b-2: private calls are not captured

A model call made by a graph marked `private` (`Cognition.md` › *Changed in forge 73b-1*) carries `features.Meta.Private`, and `usage.capture` never keeps its prompt or reply, whatever the setting says. Its tokens and cost are recorded as ever.
