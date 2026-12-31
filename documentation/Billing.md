# Billing

The `billing` library app (`features/billing/app`, forge iteration 55): invoicing, payments and expenses for a small business, on a small ledger that is always right. Forge seeds it into every tenant after `gtm`. Its parts are built in slices (forge `plans/055-Invoicing.md` › *Slices*); this document grows with them.

## Built in forge 55a: exact money and the ledger

**Exact decimal** (`features/decimal`): values are exact rationals (`math/big`), written as decimal strings and rounded only where a scale and a mode are named (`halfUp`, the default, `halfEven`, `down`, `up`, `floor`, `ceiling`). Expressions get the functions `dec(x, scale?)`, `decAdd(a, b, …)`, `decSub`, `decMul(a, b, scale?, mode?)`, `decDiv(a, b, scale, mode?)`, `decRound(a, scale, mode?)`, `decSum(list, field?)`, `decCmp`, `decNeg` and `decAbs` (`decimal.Functions`) in the Expression node and every graph expression, workflows' `{{ }}` parameters and prefabs' `=` expressions; each returns a decimal string, so `decAdd(0.1, 0.2)` is `"0.3"`. Records keep decimal fields as strings already; a record formula still reads them as numbers.

**Entity types** (all `owner: app:billing`):

| Type | Id | What it is |
|---|---|---|
| `billingAccount` | its code (`4000`) | the chart of accounts: name, `type` (asset, liability, equity, income, expense), `active`; made from the template by the `billing.setup` tool |
| `billingPeriod` | `YYYY-MM` | a month: `status` open or closed, `entries` posted in it, who closed it and when |
| `billingEntry` | the command's target | a posted entry: date, period, memo, `total`, source (`sourceKind`, `sourceId`), `status` posted or reversed, `reverses`, `reversedBy` |
| `billingLine` | `<entry>-<n>` | a debit or a credit (scale 2) to one account, with the period and date |
| `billingBalance` | `<account>-<period>` | an account's debits, credits and net in a month |

Entries, lines, balances and periods are written only by the app's commands (`access.commands`, below); lines are never updated and no ledger record is deleted.

**Posting** (`billing.entry.post`, `cmd-billing-entry-post`): target the entry's id; args `{date, memo?, lines: [{account, debit?, credit?, memo?}], sourceKind?, sourceId?}`, or `{date, reverses, memo?}` to post the opposite of an entry's lines and mark it reversed. It is refused, with nothing written, when the entry exists, the date is not `YYYY-MM-DD`, there are fewer than two lines or more than 15, an amount is not a decimal, an account is missing or inactive, a line is not exactly one of a debit or a credit above zero, the debits and credits differ (exact decimal) or the month is closed. The entry, its lines, each account's balance in the month and the period (opened, or its `entries` counted up) commit as one batch: every posting changes its period, so a posting and the month's close are strictly ordered (plan question 1).

**Closing** (`billing.period.close`, target `YYYY-MM`): only the billing Owner (`owner` role) or the tenant's Owner; nothing posts in a closed month afterwards.

**Roles**: `owner` (everything, closing months; the installer's), `bookkeeper` (everything but closing), `viewer` (reads). **Tools**: `billing.setup` (the small-business chart, 20 accounts, 24 since 55f-1, where missing), `billing.trialBalance` (a month's balances, totals and whether they balance). **Query**: `billing.trialBalance {period}`.

**Tests**: Forge's `starter/crm` `TestBillingLedger` (posting, refusals, records written only by the command, reversal, closing) and `TestBillingLedgerProperty` (400 random entries, a quarter unbalanced by a cent or three, from eight workers across three months while one month closes: every trial balance is exactly zero, balances equal their lines, period counts equal their entries, nothing posts after the close); `decimal` `TestRound`, `TestFunctions`.

**Limits** (★): a command graph runs within 2 s and 200 steps (`livenodes.commandLimits`), so an entry holds at most 15 lines (one per account), and very many postings to one month at the same instant, can be refused by the time limit; postings to one month are decided one after another.

## Built in forge 55c: quotes, invoices and payments

**Entity types** (all `owner: app:billing`; customers are the CRM's companies and contacts, so `billing` requires `crm`):

| Type | Id | What it is |
|---|---|---|
| `billingSettings` | `business` | one record made by `billing.setup`: name, address, billing email, home `currency` (usd), `termsDays` (30), `quoteDays` (30), `incomeAccount`, `stripeConnection` (a `payments.stripe@1` connection), `payReturnUrl` (where a customer lands after paying), `footer`; only the billing Owner or the tenant's Owner changes it |
| `billingItem` | any | a product or service: name, rate, unit, default tax rate, income account, `active` |
| `billingTaxRate` | any | a tax: name, `percent`, the liability account it credits (2100), `active` |
| `billingQuote` | any | a quote: `number` (`Q-1001…`, autoNumber plus formula), customer, contact, date, `expires`, lines, totals, `status` (draft, sent, accepted, declined, expired), the `invoice` its acceptance made (an id, not a relation: the invoice already relates back) |
| `billingInvoice` | any | an invoice: `number` (`INV-1001…`), customer, contact, date, `due`, lines, `subtotal`, `tax`, `total`, `paid`, `credited`, `balance`, `status` (draft, open, partial, paid, void), `quote`, `entry`, `issuedAt`, `paidAt`, the Pay now link (`checkoutUrl`, `checkoutSession`), `reminders`, `remindedAt` |
| `billingPayment` | `p-<key>` (or a new id) | money received: invoice, customer, amount, date, `method` (stripe, bank, cash, check, other), reference, the account it debited, its entry |
| `billingCreditNote` | any | an amount taken off an issued invoice, with its reason and entry |

Invoices, quotes, payments and credit notes are written only by the app's commands (`access.commands`).

**Lines and totals** (`billing.invoice.save`, `billing.quote.save`): a line's rate, description and tax rate default from its item; its amount is quantity × rate and its tax amount × percent, each rounded to the cent half up in exact decimal; the totals are their sums; the due date is the date plus the terms. A save is refused when the document is no longer a draft, the customer is missing, a line names a missing or inactive item or tax rate, a number is not a decimal, or there are more than 50 lines. `billing.quote.accept` makes a draft invoice `<quote>-inv` with the quote's lines in the same commit, and `billing.invoice.void` voids a draft (an issued invoice is credited instead).

**Posting** goes through `billing.entry.post` with `effects`, so a document and its journal entry commit as one batch: `issue` (the tool `billing.issueInvoice`: Accounts receivable 1100 debited by the total against each line's income account and each tax rate's account, the invoice opened with its balance), `apply` (a payment or a credit lowers the balance and sets the status to partial or paid, refused above what is owed) and `record` (the payment or credit note record). `billing.recordPayment` debits Bank (1000), or Stripe balance (1050) for method stripe; with a `key` it is recorded once (`p-<key>`, asked again it answers `duplicate: true`). `billing.issueCreditNote` debits the income account and credits receivables.

**Pay now** (55c-2): while the settings name a Stripe connection and a `payReturnUrl`, the trigger `onInvoiceOpen` (an invoice issued, or its balance moved by a payment or credit) enqueues `billing-checkoutLink` as the app, one job per invoice and balance in cents. That job makes a payment-mode Checkout session through `payments.stripe@1` `checkout.create`, keyed by the invoice and the balance, with the invoice as `clientReference`. It keeps the session on the invoice with `billing.invoice.setCheckout`, which refuses a link made for a balance that has since moved. The trigger `onCheckoutCompleted` takes a paid one-off session and enqueues `billing-checkoutPaid` once per session. That job records the payment through `fn-billing-recordPayment` (method stripe, key the session's id), and only for the connection the settings name. A session that comes twice therefore records one payment.

**Reminders**: `billing.sendReminder` drafts a polite reminder for an open or partly paid invoice: to its contact, with what is owed, how late it is and its Pay now link. A person reviews and sends it. Called again with `sent: true`, it counts the reminder (`billing.invoice.remind`: `reminders`, `remindedAt`). Once a day, `onReminders` notifies the maker of each overdue invoice not reminded in the last seven days, once per invoice and week late. Nothing goes to a customer without a person.

**Tools**: `issueInvoice`, `recordPayment`, `issueCreditNote`, `findInvoice` (by number, customer or status, overdue included, with the balance owed), `createInvoice` (a draft from a customer's name and lines, items by name), `sendReminder`.

**Tests**: Forge's `starter/crm` `TestBillingInvoices` covers drafts priced from items, refusals, issuing, keyed and duplicate payments, overpaying, a credit note, the trial balance, quotes, voiding and the viewer. `TestBillingPayNow` covers the Pay now link, a payment on the Stripe test server recorded once, a link that follows a partial payment, and reminder drafts.

**Limits** (★): the daily reminder pass reads at most 5 000 invoices. Stripe Checkout takes the invoice's whole balance in one line, without its tax broken out. A refund on Stripe is posted back since 55f-1.

## Built in forge 55d: subscriptions and recurring invoices

**Subscriptions through Stripe** (55d-1):

- **Items billed every period.** A `billingItem` now has `interval` (`none`, `day`, `week`, `month`, `year`). The trigger `onItemChanged` fires when a recurring item is made, or when its rate or period changes. It enqueues `billing-itemPrice` as the app, one job per item, rate in cents and period. That job makes the item's Stripe product once (`product.create`, keyed `billing-prod-<item>`). It then makes a recurring price for the rate (`price.create`, keyed by item, cents and period). It keeps both on the item (`stripeProduct`, `stripePrice`, `stripeRate`, `stripeInterval`) with `billing.item.setStripe`, which refuses a price whose rate or period has since moved. Stripe prices never change, so a new rate gets a new price on the same product.
- **The subscribe link.** The tool `billing.subscribeLink {customer, item, quantity?, trialDays?, email?}` runs as the caller. It makes a subscription-mode Checkout session on the item's current price, with seats and an optional trial (at most 730 days). It is keyed by customer, item, price, quantity, trial and day, so asking again the same day gives the same link. Its metadata `{company, item}` carries onto the Stripe subscription. It refuses an item sold once, or one whose price is still being made.
- **Subscriptions.** `billingSubscription` (id Stripe's `sub_…`) holds customer, item, status (`trialing`, `active`, `pastDue`, `unpaid`, `canceled`, `incomplete`, `incompleteExpired`, `paused`), quantity, price, `stripeCustomer`, `currentPeriodEnd`, `cancelAtPeriodEnd`, `trialEnd`, `endedAt` and `lastEventAt`. Only `billing.subscription.apply` writes it.
- **Applying Stripe's events.** The triggers `onSubscriptionCreated`, `onSubscriptionUpdated` and `onSubscriptionDeleted` enqueue `billing-subscriptionApply` as the app. Each event is a job of its own (id `billing-sev-<event>`), and the jobs are keyed by subscription (`billing-sub-<id>`), so one subscription's events run in turn. The job counts only events on the settings' connection. It takes the company and item from the metadata, or else finds the item that has the subscription's price. `billing.subscription.apply` refuses an event older than `lastEventAt`, and never brings back a canceled subscription. So an event that comes twice or out of order changes nothing.
- **Paid periods.** `onStripeInvoicePaid` takes a paid Stripe invoice of a subscription for more than nothing (a trial's first invoice is for 0). It enqueues `billing-stripeInvoicePaid` once per Stripe invoice, keyed `billing-sin-<subscription>` (since 55f-1; before, it shared the key of the subscription's own events, and when it came first it held them back until it gave up, so the period was never invoiced). That job waits, retrying, until the subscription is kept. It then drafts invoice `si-<in_…>` (one line: the item and period at the amount Stripe took), issues it (`fn-billing-issueInvoice`) and records Stripe's payment on it (`fn-billing-recordPayment`, method stripe, key `stripe-<in_…>`). Steps already done are passed over, and an invoice not yet readable to issue retries the job.
- **The customer portal.** `billing.portalLink {subscription}` opens Stripe's customer portal for the subscription's Stripe customer. Changes made there come back as events.

**Recurring invoices** (55d-2), billed by Axiom, not Stripe:

- **Schedules.** A `billingRecurring` record holds a customer, contact, lines (as `billing.invoice.save` takes them), notes, `rrule` (RFC 5545), `start`, `autoIssue` (on by default) and `active`. The app keeps `next`, `made`, `lastInvoice`, `lastDate` and `askedAt`.
- **The run.** `billing-recurringRun` expands the rule with *Expand recurrence* from `next` (the start, before the first run), so COUNT and UNTIL count from the series' start. The first date on or after it is the one due. A date still to come is only kept as `next`. A due date becomes invoice `rec-<schedule>-<yyyymmdd>`, issued when `autoIssue` is on. Then `billing.recurring.advance` moves `next` on: it refuses a schedule that has already moved on, and a rule that has ended makes the schedule inactive.
- **When it runs.** Once a day, `onRecurringDue` enqueues the run for each active schedule that is due, once per schedule and date (`billing-rec-<schedule>-<date>`) and one at a time per schedule. A schedule behind by several dates catches up one date a day. `billing.invoiceRecurring` (through `billing.recurring.billNow`, which enqueues in its own commit) bills the due date now with the same job id, so the date is billed once whoever asks first.

**Tests**: Forge's `starter/crm` `TestBillingSubscriptions` runs against the Stripe test server. It covers prices made and remade, refusals, the subscribe link, a trial, a renewal invoiced and paid once, a failed renewal, a stale event, the portal, and cancel at the end of the period. `TestBillingRecurring` covers a monthly schedule with COUNT billed date by date (asked twice, billed once) until it ends, drafts with `autoIssue` off, and nothing billed before it is due.

**Limits** (★):
- A subscription has one item. A Stripe invoice becomes one line at the amount taken, with no tax broken out.
- A failed renewal only marks the subscription past due; nobody is told yet.
- The subscribe and portal links run as the caller, who needs to be able to use the Stripe connection.
- Since 62i-1 a subscription also keeps its price's `rate` and `interval`, for the Go to market app's MRR.
- Recurring dates are days in UTC.

## Built in forge 55e: invoice and quote PDFs

**Render PDF** (`features/text/pdfdoc`, node `pdf.render`, wired in `features/wiring/pdf.go`):

- **A simplified layout, not HTML.** A document is `{size: letter|a4, title, author, accent: #rrggbb, footer, blocks}`. The blocks are `heading` (level 1 to 3), `text` (with line breaks, `bold`, `muted`, `size`, `align`), `link` (an `https://`, `http://` or `mailto:` URL only), `columns` (1 to 4 side by side, holding headings, text, links, rules and space), `table` (`head`, `rows`, relative `widths`, `aligns`; the head row repeats on each page), `totals` (right-aligned label and value lines, some bold), `rule` and `space`. `pdfdoc.Check` refuses anything else, and also more than 2000 blocks or rows, 12 columns, or 10 000 characters of text. Pages are numbered in the footer.
- **Drawn in a child process.** The drawing uses go-pdf/fpdf (MIT) with the core fonts, so characters outside cp1252 print as `?`. It runs in a child of the same binary, as charts do: `FOUNDATION_PDF_CHILD`, the layout as JSON on stdin, the PDF on stdout, 10 seconds, 256 MB of heap and two children at a time (`pdfdoc.Child`; `pdfdoc.InProcess` in tests). Both `cli/main.go`s check `pdfdoc.ChildRequested()` first. The node gives the PDF as base64 for *Upload file* (encoding base64), a file name made from the title, and `problem` when the layout is refused. It never fails the run.

**The billing app's documents**:

- **Fields.** `billingInvoice` and `billingQuote` have `pdf` (a file), `pdfOf` (what the PDF shows) and `pdfAt`. `billingSettings.brandColor` colours headings, rules and table heads.
- **Drawn again on every change that shows.** `pdfOf` is a fingerprint: the JSON of the fields a PDF prints (status, number, customer, contact, dates, lines, amounts, currency, notes and the Pay now link). The triggers `onInvoiceDoc` and `onQuoteDoc` (with `ownChanges`, so payments and issuing by the app count) enqueue `billing-renderPdf` as the app whenever the record's fingerprint differs from its `pdfOf`. Each change gets its own job (id `billing-pdf-<id>-<seq>`), keyed by the document so they run in order. Keeping a PDF changes nothing the fingerprint covers, so it never starts another job.
- **The layout.** `billing-renderPdf` reads the document, its CRM company and contact, and the business settings. It skips a document whose PDF is already current. Otherwise it lays out the business's name, address and email; INVOICE or QUOTE with the number, dates and a stamp (DRAFT, PAID, VOID, ACCEPTED, DECLINED, EXPIRED); Bill to or Prepared for; the lines as a table; subtotal, tax and total, and for an invoice what was paid and credited and the balance due; the Pay now link while an invoice is open or partly paid; the notes; and the settings' footer. It draws the PDF, uploads it for the document's type and keeps it with `billing.invoice.setPdf` or `billing.quote.setPdf` `{file, of, at}`. Those commands refuse a drawing whose `of` no longer matches the record, so an old PDF never replaces a newer one, and a later job draws the change.
- **For people and Mail.** The tool `billing.documentPdf {document}` (as the caller) answers with `pdf {url, name, drawnAt, current}` (the URL is served only to those who may read the document) and an email `draft {to, subject, body, attachments}`. The draft goes to the contact and names the total or the balance due, with the Pay now link for an unpaid invoice. The PDF is attached as a file held by the document (`heldBy {entity, record, field: "pdf"}`), so Mail may send it.

**Tests**: Foundation's `text/pdfdoc` tests cover a one-page and a many-page document, refused layouts, and the child process. `text/nodes` `TestRenderPDF` covers the node. Forge's `starter/crm` `TestBillingPdf` checks that a draft, then the issued and the paid invoice, each get a new PDF, that a stale `setPdf` is refused, `documentPdf`'s link, freshness and draft, and a quote.

**Limits** (★):
- No logo, only the brand colour. The core fonts have no characters past Western European ones.
- Every drawing keeps a new file, and older ones are not deleted.
- A change to the customer's name or the business settings does not redraw existing PDFs.
- The `download` action and the PDF in the billing app's pages come with the Billing app (55g).

## Built in forge 55f-1: money in and money out

What a business spends and earns without an invoice, what it moves between its own accounts, and what Stripe takes and pays out.

**Entity types** (all `owner: app:billing`):

| Type | Id | What it is |
|---|---|---|
| `billingVendor` | `v-<name>` | who is paid: name, website, usual `category`, notes. A name typed on an expense finds one, whatever its case, or makes one |
| `billingExpense` | any | date, vendor, `amount`, `tax` included in it, `category` (an expense account), `paidFrom` (1000 Bank, 1050 Stripe, 2200 Credit card, or 3000 for the owner's own money), memo, `receipt`, `status` draft, posted or reversed, its `entry` |
| `billingIncome` | any | money that came without an invoice: date, `from`, amount, `tax` included in it, `category` (4000 or 4900), `paidInto`, memo, `receipt` (what shows it), status, entry |
| `billingTransfer` | its key | money between the business's own accounts, or put in (from 3000) or taken out (to 3200) by the owner: neither income nor an expense |
| `billingStripeTxn` | Stripe's `txn_…` | one change of the Stripe balance: category, amount, fee, net, currency, `status` posted, noted (nothing to post) or check (a person says what it is), a note, its entry `st-<id>` |
| `billingStripeSync` | the connection's | how far the balance is read: the cursor, the day reading began, when it ran, why it stopped |

`billing.setup` also makes 3200 Owner's draws, 4800 Refunds (income's opposite), 6700 Postage and packing and 6800 Marketplace fees, where missing, so a business set up before runs *Set up* again. Stripe's fees go to 6600.

**Drafts and posting.** `billing.expense.save` and `billing.income.save` make or change a draft, which counts nowhere and may be deleted. The tools `postDocument {kind, id, date?}`, `reverseDocument {kind, id, date?}` and `transfer {from, to, amount, date?, memo?, key?}` send `billing.entry.post`, whose `effects` gained `document {entity, id}`: the expense or income is marked posted in its entry's own commit, and refused when the entry does not move the document's amount. A posted document is never edited: reversing its entry marks it reversed, whoever reverses it. An income's tax goes to 2100, not to income. An expense's tax is kept for the record and counts in its category. A draft may lack a category, but cannot be posted without one. Nothing is posted into a closed month.

**What Stripe does.** Once a day, `onStripeDaily` enqueues `billing-stripeSync` as the app for the settings' connection, and `billing.stripe.sync {from?}` does it now, or again from a day. The job reads `balance.list` ([Payments.md](Payments.md)) from its cursor and posts each change once, by the entry id `st-<txn>`, moving the cursor with `billing.stripe.advance`. The first run starts at the earliest Stripe payment in the books, else today.

| Change | Entry |
|---|---|
| a payment the books know (by its payment intent, or by the subscription invoice it paid) | its fee: 6600 up, 1050 down |
| a refund of one | 4800 up by the refund, 2100 down by its share of the invoice's sales tax, 1050 down |
| a payout, or one that came back | 1050 to 1000, or back |
| Stripe's own fee | 6600 up, 1050 down |
| anything else: a payment the books do not know, a dispute, an adjustment, another currency | none: kept as `check` |

`billing.settleStripe {transaction, account?, ignore?}` posts one of those as a person says: a payment the books do not know counts as income (4000 when no account is given), anything else needs an account, and `ignore` notes it. A refund whose payment is settled later is posted by the next run. A change from a month since closed is posted today, with its own date in the memo. Payments themselves stay `billing.recordPayment`'s, so none is counted twice; with everything settled, 1050 holds exactly what Stripe holds.

**Tools for the chat**: `addExpense` and `addIncome` keep drafts that a person posts (accounts by code or name), and `moneySummary {from?, to?}` gives income and expenses by category and the profit, worked out in exact decimal by the graph, never by the model. The summary is accrual: an invoice counts when it is issued.

**Tests**: Forge's `starter/crm` `TestBillingMoney` (each kind posted, the owner's money, refusals, a closed month, reversals), `TestBillingMoneyProperty` (60 random documents over three months, a third reversed: every month balances and each account holds what was left standing) and `TestBillingStripeBalance` (a payment, a partial refund, a subscription, fees, a dispute and a payout on the Stripe test server, read again from the start: 1050 equals Stripe's balance and nothing is posted twice); `payments/stripe` `TestBalancePagesOldestFirst`.

**Limits** (★):
- What Stripe held before the first run is not in 1050; enter it once as a journal entry.
- A dispute waits for a person. Changes in a currency other than the business's own are only kept.
- Receipts are attached, not read (55f-2). There are no pages yet (55g, 55h).
- Reports by when money came in (cash) come with the books' pages (55l-2).

## Built in forge 55g-1: what the Billing app reads

The figures and settings behind Forge's Billing app (`billingapp`). The library itself still has no pages.

- **The business settings** (`billingSettings`, id `business`) gained `zone` (IANA; UTC while empty), `sells` (`services`, `goods`, `both`), `invoicePrefix`, `invoiceOffset` and `startedAt`. Where a date is left out on an invoice, an accepted quote or a reminder, it is today in `zone`.
- **Invoice numbers.** An invoice keeps the `prefix` and `offset` it was first saved with, and its number is the prefix (`INV-` while empty) and the offset (1000 while empty) plus its own sequence. `billing.numbering.set {prefix?, next}` (target `business`, the owner) sets both for invoices to come; a number already given with that prefix is refused with the lowest that is free.
- **Queries**, all live:
  - `billing.me {}`: `ready` (set up), `own` (may change settings), `change` (may keep the books), the business's `name` and `currency`. A page offers its buttons by these; the commands check again.
  - `billing.owed {bucket?}`: the `total` and `count` of unpaid issued invoices, `buckets` (`current`, `to30`, `to60`, `over60`: an invoice 30 days late is in `to30`, one 31 days late in `to60`), and up to 200 `invoices`, longest late first; the late ones alone when `bucket` is left out. It runs again at the business's midnight. The total is account 1100's balance.
  - `billing.moved {month?, way?}`: what came into and went out of the money accounts (10xx and 22xx) in a month, with the `entries`. Transfers, the owner's own money, and an entry reversed in the same month are left out.
- **Tool** `billing.testPayment`: whether the Stripe connection answers, and in test mode a Checkout page of 1.00. A live account gets no page, since it would take real money.

Test: forge's `starter/crm` `TestBillingHome`.

## Built in forge 55g-2: saves that notice each other

What Forge's quote and invoice pages needed of the library.

- **`saves` and `savedBy`** on `billingInvoice` and `billingQuote`: how often a document was saved by a person, and who did last. `billing.invoice.save` and `billing.quote.save` take `expect`, the `saves` the page began from; when it is stale they refuse, and the page names who saved from `savedBy`. Drawing the PDF or making a *Pay now* link does not count as a save. Without `expect` a save goes through as before.
- **Lines keep their ids** across saves, and `savedBy` is empty after a save by an app.
- **`fn-billing-addCustomer`** makes a CRM company, and the person invoices go to, in one go; the bookkeeper and owner roles may create both.
- **`billing.me`** also gives `today`, the business's own day, and runs again at its midnight.
- *Record a payment* and *Give a credit* without a date take the business's today, not UTC's.

Test: forge's `starter/crm` `TestBillingDocuments`.

## Built in forge 55f-2: receipts to draft expenses

A photo, a PDF or an email becomes a **draft** expense, only from words printed on it. A person posts it.

- **The inbox** is `billingReceipt`: the file, how it arrived, what was read with the words it was read from (`read`), what a person must look at (`notes`), the draft it became (`expense`) and its `status`: `reading`, `proposed`, `failed`, `used` once the expense is posted, `dismissed`. Its id comes from the file's SHA-256 (`rc-…`), so the same file is one receipt however often and however it arrives; an email that is itself the receipt is `rm-<mail id>`.
- **Commands**: `billing.receipt.file {file, hash?, source?, from?, subject?, mail?, receivedAt?}`, `billing.receipt.again` (read once more), `billing.receipt.dismiss` (its draft goes with it). `setRead` and `settle` are the app's own.
- **Reading** is the job `billing-receiptRead`, keyed by the receipt: *Read receipt* (`receipt.read`) opens the file in a limited child process (`features/text/receipt`, `FOUNDATION_RECEIPT_CHILD`, checked first in `cli/main.go`), which gives a PDF's text line by line, or up to three small pictures of a photo, a scan or a long till roll, turned upright and written again, so nothing of the stranger's file reaches the model but pixels or text. Files up to 15 MB; JPEG, PNG, WebP and PDF.
- **The editable agent graph** `billing-readReceipt` asks a model, which has no tools, for vendor, date, total, tax and currency, each with a quote. *Check receipt* (`receipt.check`) then keeps a value only when its quote holds it and, where the file has text, the text holds the quote; a date still to come or over ten years old, a total that is no amount or a tax not below the total is left out, and what is missing is said in `notes`.
- **The draft** takes the vendor's usual category. Another expense for the same shop and amount within three days is named as `likely`, never hidden. Without a total or a date, or in another currency, there is no draft until a person gives what is missing; nothing is converted, and the printed amount goes in the memo.
- **Tool** `billing.proposeExpense {file | receipt, amount?, category?, …}`: files a receipt, or makes the draft of one that needs a person's word. It never posts.
- **Another app may have a receipt read**: Staff's expense claims call `billing-readReceipt` with a file of their own, and what is paid back comes here as drafts ([Staff.md](Staff.md)).
- **When it fails**: a broken or locked file says so on the receipt. A model that does not answer is asked again up to four times.

Not tried with a real model yet. Tests: `features/billing/receipts` (twelve receipts), `features/text/receipt`, forge's `starter/crm` `TestBillingReceipts` and `starter/mail` `TestReceiptsByEmail`.

## Built in forge 55h-1: what was spent

- **`billing.spent {month?}`** is live: a month's posted expenses by category, and its year's by vendor with the category each usually has, the totals added in exact decimals. It counts what a person entered or took from a receipt; a draft and one taken back count nowhere, and Stripe's fees are in `billing.moneySummary` instead.
- **A date left out is today where the business is** (`billingSettings.zone`) in every command and tool that takes one: expenses, income, transfers, take-backs, *Bill now* and the month summary. In UTC an evening's expense fell on tomorrow, and on the 31st in the next month.

Test: forge's `starter/crm` `TestBillingExpensePages`.

## Built in forge 55l-2: simple books

Reports for a month, a quarter or a year, from the ledger, read live as the viewer. An invoice counts either on the day it is paid (`cash`, the default) or on the day it was sent (`accrual`): `billingSettings.basis`, or a query's `basis`. The ledger holds both; nothing is posted differently.

| Query | What it gives |
|---|---|
| `billing.books {unit?, day? \| from?, to?, basis?}` | income less expenses by account, against the span before |
| `billing.bookLines {account, from, to, basis?}` | the records behind one figure; something taken back shows both entries |
| `billing.salesTax {unit?, day? \| from?, to?, basis?}` | tax by rate, sales without tax, what was paid to the tax office and what is held for it |
| `billing.closing {month?}` | what waits before a month is closed, whether its books balance, and every month's status |

- ***Split payments*** (`billing.splitPayments`, `features/billing/books`) is how a payment becomes income and tax: money fills an invoice's accounts and taxes evenly in the order it was entered, each share to the cent, so the parts of a payment add up to it and those of a settled invoice to what it was sent for. Give it all of an invoice's payments and credit notes, then keep the dates you want. A property test compares it with sums made at random.
- **A credit note** gives back its share of the invoice's sales tax and of each income account, by the same node. Before, all of it came off the first income account.
- **`billing.period.reopen`** opens a closed month, for the billing Owner or the tenant's Owner.
- **Files for the accountant**: `billing.export.ask {from, to}` makes a `billingExport`; its trigger has the app's job `billing-makeExport` write ten CSV files and a README, with the receipts named by their expense, into a zip (*Zip files*), keep it with `billing.export.keep` and notify who asked. It says when a range is too large rather than leaving rows out.
- `billing.moneySummary` takes `basis`, and answers by the business's own when it is left out.

What is due where, and any income tax, is never said: these are figures of what was collected and earned.

Tests: `features/billing/books`, and forge's `starter/crm` `TestBillingBooks`.

## Built in forge 55l-1: a bank's statement

A CSV file from a bank or a card company becomes `billingStatementLine` records of an account, each matched by a person with the entry it is. No model is asked.

| Piece | What it does |
|---|---|
| *Read bank statement*, *Match bank lines*, *Check bank statement* (`features/billing/statement`) | pure nodes: the columns and lines of a file; what each line may be, by exact amount within five days, then by the rules; what every cent between the bank and the ledger is |
| `billing.importStatement`, `settleLine`, `matchLines`, `removeStatement`, `startBalance`, `bankLines` | tools, run as the caller; `keep: false` only shows how a file reads |
| `billing.statement {account?, show?}`, `billing.statementCheck {account?, month?}` | live queries: the lines with their candidates, files and rules; a month's check |
| `billing.statement.add\|remove\|match\|unmatch\|ignore\|check`, `billing.rule.save` | the commands; the records are written by nothing else |

- **A line's id** is a hash of its account, date, amount, description and place among identical lines of that day, so files may be read twice or overlap.
- **An entry is on one line only**: the match's id names the entry and the account. `billing.entry.post` takes `effects.statement`, the line an entry is, and commits both; reversing an entry frees its line.
- **Amounts are above zero for money in**, on a card too, where what is owed is below zero.
- **The check starts from the balance the oldest file begins with**, else from the first month's balance somebody typed. Its difference is always `start + missing + open + ignored + later - earlier - extra`, which a property test holds.
- `billing.startBalance` puts what an account held before its first line into the books against 3000 Owner's equity, once the lines of its first five days are matched.
- `billing.closing` counts `bank`, the month's lines still to match.

Limits: CSV only, 10,000 lines a file, one entry a line.

Tests: `features/billing/statement`, and forge's `starter/crm` `TestBillingStatement`.

## Changed in forge 55k-1: the business's day, and tools a model can call

- **Money from Stripe is dated by the business's day** (`billingSettings.zone`), not by the UTC one: a paid Checkout session, a subscription's paid period, and each balance change, so an evening's sale on a month's last day stays in that month. The first sync starts at midnight in that zone. Entries posted before keep their dates.
- **`billing.me` gives `zone`** beside `today`, for a page that shows the day of a stored time.
- **`billing.createInvoice` takes a line's `tax`** as a person says it: a percent (`8.25`, `"8.25%"`), a rate's whole name in any case, or `0`. A rate that does not exist is refused with the names of those that do.
- **Only what a tool cannot do without is required.** Every other input of Billing's tools is an `optional` pin, so a model may leave it out as its description says.

Which recurring invoice or late notice is due is still decided by the UTC day, once a day.

Tests: forge's `starter/crm` `TestBillingPayNow`, `TestBillingStripeBalance`, `TestBillingSubscriptions` (in a zone where it is another day than in UTC), `TestBillingInvoices`, and its golden test `billing-month`.

## Changed in forge 82g-3: a theme's colour

`billingSettings` keeps `themeFrom`, the theme `brandColor` was taken from (`Themes.md` › *Themes on public pages*). The colour is the theme's accent, darkened until it reads on white paper.

## Changed in forge 74b-2: money another app takes

An app that takes money through Billing's Stripe connection itself, as the Store does, posts it with `billing.entry.post` and `effects.record {entity: "billingTaking", id, values}`: the id is Stripe's of the payment or refund, the values `{label, kind: sale | refund, payment, amount, taxed, tax, taxRate or taxName, taxPercent}`, and what the entry moves on 1050 must be the amount. Then:

- the reading of Stripe's balance knows the payment and posts only its fee; a refund of such a payment that has no taking of its own waits (`check`) until the app posts it, and a taking arriving later makes the reading look again (`onTaking`);
- `billing.salesTax` counts it, by its rate, or as *Worked out by Stripe*, with an empty percent, when Stripe Tax did.

`billing.setup` makes one more account, 4200 *Postage charged*; a business set up before gets it by pressing set up again, and until then postage counts as income. An entry's lines are written by one node, since a loop came near the 200 steps a run may take.

## Built in forge 88m-2: discounts on subscriptions

A `billingDiscount` takes a percentage (1 to 100, 100 being free) off monthly bills for 1 to 36 months, of all items or those named. It is a Stripe coupon, which cannot change, so a discount is made and stopped and never edited; only `billing.discount.save` and `billing.discount.stop` write one.

- **Making one** is `fn-billing-saveDiscount` (the tool `billing.saveDiscount`), which makes the coupon first, keyed by the discount's id. `offered`, with `from` and `until`, gives it by itself to whoever subscribes to one of its items for the first time in that time.
- **`billing.subscribeLink`** finds the largest one offered to the customer now and puts it on the Checkout session. Its answer says so in words (`discount`), for whoever sends the link.
- **Giving one to a subscription there is**, how many it is for, and whether it ends, are `fn-billing-changeSubscription` (the tool `billing.changeSubscription`). A discount replaces the one it had and counts from the next bill. A different number of people is charged for from today, the difference on the next bill.
- **What a subscription has** (`discount`, `discountName`, `discountPercent`, `discountUntil`) comes from the metadata Stripe sends back with it.
- **Yearly items take none**: Stripe takes a coupon off a whole bill, so *the first month free* would be a free year.
- **The books** need nothing: an invoice is for what Stripe took, and a free month makes none.
- **MRR in the Go to market app** stays at the price without the discount. A free month counted as nothing would read as a customer lost, and start what is meant for one.

### Changed in forge 88m-3: when a discount begins and ends

Every discount has `from` (when it begins; empty is at once) and `until` (when it is over; empty is until it is stopped), and is given only in between, to chosen tenants as to new subscribers. What happens to those who have it at `until` is `lasts`:

| `lasts` | Who has it at `until` | The coupon |
|---|---|---|
| `untilEnd` | pays the whole price again; needs `until` | forever, taken away by a job |
| `forever` | keeps it for as long as they subscribe | forever |
| `months` (also a discount from before this) | keeps it for `months` months from when they got it | those months |

- **The end** is the job `billing-discountTurn`, keyed by the subscription, the discount and the turn, which `billing.subscription.apply` enqueues for `until` in the commit that takes the discount in. The time comes back from Stripe in the subscription's metadata (`discountLasts`, `discountUntil`), so somebody who opens a payment link during the special and pays after it has it taken away at once.
- **One that has not begun**, given to a subscription there is, is planned: `billing.subscription.plan` keeps it as `nextDiscount` and enqueues the same job for `from`. What the subscription has until then stays. Giving another one, or taking the discount away, drops what was planned.
- The job decides by the records as they are when it runs, so running twice, a stopped discount or a subscription that ended does nothing wrong, and it tries again while Stripe does not answer.
- `fn-billing-changeSubscription` takes `discount: over`, which takes away the one there is and leaves the planned one; `none` takes away both.
- A subscription with a `discount` and no `discountUntil` keeps it while it lasts.

**A payment that met another** (88m-1): `billing-stripeInvoicePaid` ended when recording a payment was refused, also when only something posted at the same moment stood in its way, and the invoice stayed unpaid though Stripe had the money. It now tries again.

## Changed in forge 88k-7: which subscription an invoice is for

`billingInvoice.subscription` names the subscription an invoice was made for (set when Stripe's invoice is taken in), so that what a subscription has paid can be read; older ones are told by their note.

## Built in forge 250b-4: AI credits sold

The tenant that sells the applications also sells AI credits to the others ([Usage.md](Usage.md#built-in-forge-250b-4-buying-ai-credits-by-card)); Billing keeps its side.

- **`billingCreditSale`**: the tenant, who bought, the credits, the amount, Stripe's session and payment, `status` (`open`, `paid`, `closed`), `givenBack`, `refunds` and a lost `dispute`. Only Billing itself makes or changes one (the type's own rules), because a sale that says it is paid gives credits. `sellCredits` is a tool only so that a version carries its graph: anybody else who calls it is refused.
- **The session** carries the sale's id as metadata and no `clientReference`, which belongs to invoices.
- **`billing-creditSettle`** (keyed; asked for by Stripe's events, and a day after the sale began for an event that never came) reads the session and commits the sale, its entry (Stripe balance / the income account, or 4000) and its `billingTaking` at once, on the day it was paid. No sales tax is worked out.
- **`billing-creditRefund`** does the same for a refund made at Stripe, and takes its entry back when the refund failed.
- **After an upgrade** the tenant that sells presses *Update* on Billing before it can sell credits.
## Changed in forge 099-125: *Billing* in My day

`billing.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): for the Billing owner, bookkeepers and the tenant's Owner: invoices past their due date, quotes that expire today or tomorrow, and one row each with how many receipts, expenses, payments received and card payments are to be finished.

## Changed in forge 40n and 40l: a quote's deal, and merged customers
- **`billingQuote.deal`** (a relation to `crmDeal`, index `by_deal`) and `deal?` of `billing.quote.save`, kept when left out and emptied by `""`. An invoice names its quote, and so the deal. Accepting a quote does not move the deal; a deal that is deleted leaves its quotes.
- **`billing.merge.follow`**: when two customers or contacts are merged in the CRM, invoices, quotes, recurring invoices, subscriptions, payments and billed hours name the one that was kept ([CRM.md](CRM.md)). For it alone, the app may change a payment's customer; people still change payments only by the named commands.

## Built in forge 55m-1: billable hours on an invoice

Billable time from [Time tracking](TimeTracking.md) goes on an invoice, each entry once. Billing works without Time tracking and Tasks (`optionalApps`); `billing.hours` then says `on: false`.

- **`billingHours`** has the time entry's id as its own, so two people billing at once cannot both have it: `status` (`billed`, or `left` out), `invoice`, `line`, `customer`, `project`, `item`, `rate`, `by`, and a copy of the entry's `title`, `user`, `date` and `minutes`. Changing or deleting an entry later changes no invoice and nothing it says is behind it. Billing never writes on the time entry. When a person deletes their account these records stay, by *Deleted person*, as their time entries do.
- **`billing.invoice.save`** takes `hours: [{entry, line}]` (at most 400), committed with the draft. Each entry must be billable, finished, approved where the business approves timesheets, and neither billed nor left out. The id of a line of hours begins `hours-`. A line taken off the draft gives its hours back in the same commit, and cannot be brought back, since they may be on another invoice by then.
- **`billing.invoice.void`** gives back all the invoice's hours. A credit gives none back by itself.
- **`billing.hours.leave {entries}`** leaves hours out; **`billing.hours.free {entries | invoice}`** puts back what was left out, or frees the hours of an invoice that is void or credited in full. These four are the only commands a person writes `billingHours` with; `billing.merge.follow` changes its customer after a merge.
- **`billing.hours {from?, to?}`** is what is not billed yet: by project and then by work (the task, or the title where there is none), with the customer, item and rate each project was last billed with, the hours that wait for approval, and those left out. The last twelve months when no dates are given; at most 5,000 entries, and `more` says when there were more. A project the caller may not open has no name.
- **Tools**: `billing.unbilledHours` reads that query; `billing.billHours {project?, customer?, from?, to?, entries?, item?, rate?, per?}` drafts an invoice for a person to check, with a line per task or one for the project, and the customer's first contact on it. A line's quantity is its minutes in hours, rounded once to two decimals.
- **Who reads whose time**: the Billing owner and Bookkeeper read every entry that is billable, and no other ([TimeTracking.md](TimeTracking.md#changed-in-forge-55m-1-hours-that-are-billed)).

Tests: Forge's `starter/crm` `TestBillingHours`.
