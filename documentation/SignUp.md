# Signing up

`features/signup` is how a stranger gets a workspace: public pages at `/start`, and the *places* that limit how many free trials run at once. The design and its reasons are in forge's plan 88k.

## The pages and the places (forge 88k-2)

### What is on the page

The Application catalog's *Subscriptions* (`app_sales`, [Apps.md](Apps.md)) say what is sold. A row (a Billing item) has four more columns:

| Column | Means |
|---|---|
| `SignUp` | It is on the sign-up page |
| `Trial` | It may be had with a free trial |
| `Preset` | The invitation preset (`invitationservice.Preset`) that sets its workspace up |
| `Plan` | It pays for a person's plan rather than an application, so nobody needs a bundle to have it |

`appcatalogservice.SignUpOffers`, for service principals only, reads them with their names and rates from the seller's Billing: a bundle is one offer with a price for a month and one for a year, and the plans are beside it. A plan is never on trial. A bundle is one price for the whole company; the plan of the person signing up is added, billed as often as the bundle when it can be, and the page gives a total only when both are.

### The pages

They need no script, set only what a visitor typed in a signed cookie, and are drawn from `templates/start.html` in light and dark.

| Address | What it is |
|---|---|
| `/start` | What can be had. Closed: that Axiom is not open, and the waiting list |
| `/start/<bundle>?plan=trial\|subscribe&from=` | The form: name, email, a name for the workspace, by the month or the year |
| `/start/code`, `/start/again` | The six digits mailed to the address |
| `/start/pay` | What will be paid, when, and that it renews |
| `/start/offer/<token>` | A place given by hand; the link proves the address, so no code is asked |

- **The code** is `guest.IssueCode` and `CheckCode` with a `Purpose` of its own (`guest.Deps.Purpose`): a code for signing up is no use for signing in as a guest, and the other way round.
- **The page never says whether an address has an account.** It says so once the address is proved.
- **One trial for a mailbox**, whatever dots or `+` it is written with (`signup.Mailbox`), asked only after the address is proved.
- `identity.SignUp` (`sign_ups`, the application database) keeps each sign-up; one that came to nothing is deleted after a week (`signup.Purge`, hourly in every process).
- `/start/offer/…` is cut out of the logs that leave a host (`controlplane/ship`), as other addresses that hold a token.

### Places

`signup.Places` is one key in the services account's JetStream KV, changed only with its expected revision, so twenty people in several processes never get the last place twice. A place is `offered` (until `offerDays` are over), `card` (kept 45 minutes while a card is given, then back to the offer or free) or `running`. A place given by hand works while trials are closed and counts beyond the number.

Whoever finds no place gets a page with a button to the trial list's form, filled in with what they typed. A giving also marks the person's record on that list *offered* (`wiring`'s `markListed`, over the Waiting lists app's `wlTrial`).

### Who decides

- Settings › System › **Sign-up** (section `signup`, the application's scope): `trials`, `places`, `offerDays`, `trialDays`, `aiDollars`, `subscribe`, `tenantsPerDay`, `list`. Everything starts closed.
- Administration › **Sign-ups** (`editors/signups`), from the live query `signup.places`: who holds a place and until when; *Give a place*, *Send again*, *Take back*. Also the tools `signup.show`, `signup.give` and `signup.takeBack`. The link is only mailed, never shown.
- Both need `signup.manage` on `app`, which a Super Administrator holds.

Tests: `go test ./features/signup` (two processes over one JetStream; the pages; also on PostgreSQL) and `appcatalogservice/impl`'s `signupoffers_test.go`.

## From a card to a workspace (forge 88k-3)

`/start/pay` takes the yes to being charged and goes on to Stripe's form, `/start/card`; `/start/done` waits for the workspace and leads into it. A visitor without script uses Stripe's own page.

### What is promised, and kept

The yes is a checkbox of its own with the amounts, the day of the first charge and how to cancel. `sign_ups` keeps the words (`Agreed`), the prices in words (`Charges`), when and from which address it was given. It stays when the workspace is deleted for good (`removal`'s `kept`), for `signup.KeepYes`, three years; the workspace's name is cleared.

### The steps

A sign-up's `State` goes `proved` → `card` → `paid` → `done`, or `undo` → `undone` when it is taken back. `signup.Work` goes on with one as far as it gets; `Sweep` does so every 20 seconds in every process for whatever is due (`next_at`), and the page the visitor is on asks for it at once. One process at a time holds a sign-up (`Worker`, `LeaseUntil`, changed only where they still name the holder), and every step may be done again:

1. **The customer** is a CRM company in the selling tenant, made or found by the proved address through Billing's tool `billing.signUpCustomer`, so Billing keeps the subscription as it keeps any other. The tool also says why items cannot be paid for yet.
2. **The card**: a Checkout session in `subscription` mode, cards only, with the trial's days. What became of it is read from Stripe, never believed from the browser coming back.
3. **One trial a card and a mailbox**: each is a `SignUpClaim`, whose key is a keyed hash of the card's fingerprint or of the mailbox, unique in the database, so that of two sign-ups at once one has it. It is deleted after 24 months (`KeepClaims`, as the privacy policy says), and the card or mailbox may then have another trial. A card that had its trial is canceled uncharged and the page offers *Subscribe*.
4. **The person's plan** is a second subscription of the same customer, on the same card and with the same days (`subscription.create`), since Billing keeps one item a subscription. If Stripe refuses it, the workspace is made all the same and the administrators are told.
5. **The workspace** is `invitationservice.SignUp`: an invitation without an inviter, for service principals only, set up from the bundle's preset. Its address is proved already. Somebody who has an account gets one more workspace.
6. **The join**: `appcatalogservice.Reserve` notes for whom something is being bought before it is paid, and `JoinPurchase` joins the subscription to the tenant that was reserved for, to that one alone, once. This is the rule by which code may join a subscription; a person still needs to be a Super Administrator. Both are for service principals only.
7. **The credits**: `aiDollars` of AI once (`credits.Give`, key `trial:<tenant>`), for a trial.
8. **The place** runs until Stripe's day of the first charge, and the setup starts. The page leads into the workspace, and the same link is mailed.

### When something fails

It is tried again after 5 seconds, then 10, and so on up to 5 minutes. After an hour (and three tries, so a server that was off has its own) everything is taken back: the subscriptions are canceled, a charge is refunded, the workspace is removed, the place is freed, the person is mailed and the administrators are notified. A workspace whose setup has begun is never taken back.

- **Sign-ups** shows at once who gave a card and waits, since when, and what is wrong; and why the page takes no cards at all, such as an item without a price in Stripe, or a Billing whose books were never set up, which could not record what is paid (since forge 88k-12). A visitor only reads that Axiom cannot take a card now.
- `tenantsPerDay` counts new workspaces of the last 24 hours, before a card is asked for.
- Work held after a restore (`Work.Held`) holds this too.

### Where somebody came from

`/start?from=` or a link's `utm_campaign`, `utm_source` and `utm_medium` are kept on the sign-up (`Campaign`, `Source`, `Medium`); a link that has both is counted under its `utm_campaign`, since a website's button says with `from` only which page it stood on.

### Terms and privacy

The `signup` settings `terms` and `privacy` are the addresses of the terms of service and the privacy policy. Each is linked above the button that goes to the card once it is filled in, and nothing stands there while it is empty.

### Not yet

- A discount for new subscribers ([Apps.md](Apps.md)) is not taken off on the sign-up page.

Tests: `card_test.go`, over `stripesim`: every way through and every failure, two processes, the browser closed, a server that was off. `appcatalogservice/impl/purchases_test.go` for the join.

## Told to Go to market (forge 88k-12)

- **The form asks two things nobody has to answer**: *How did you hear about Axiom?* (`SignUp.Heard`, 300 letters) and a box for news, never ticked beforehand (`News`). Signing up is not agreeing to news.
- **`signup.Tell`** says each sign-up whose address is proved to the Go to market app of the tenant that sells, once for each state it is in (`SignUp.Told`, kept without touching `updated_at`, which decides when a sign-up that came to nothing is deleted). It runs with the sweep every 20 seconds in every process. An address nobody proved is never told.
- **The wiring sends `gtm.signup.record`** as the app, with the id `signup-told-<sign-up>-<state>`, so two processes tell it once. It names the person, the bundle, source, medium, campaign, news, what they heard, their record on the trial list, the Billing customer (the CRM company) and both subscriptions. Someone who came through the waiting list and by no link of their own keeps the campaign their waiting-list record has.
- **An older Go to market app** that has no such command yet is asked again later, so nothing is lost before *Update* is pressed. Without the app nothing is told and signing up works the same.
- **Two subscriptions, one sign-up**: the plan's is `gtmSignup.planSubscription`. *Count sign-ups* adds its money to the bundle's row, and the funnel and the ROI count one trial for a company however many subscriptions it began with.

## A plan alone (forge 88k-12)

`/start/<plan>` sells the $5 Personal plan alone, while subscribing is open and personal tenants are on (Settings › System › *Personal tenants*, `identity.personal`, off at first). It leads to a **personal tenant** ([MultiTenant.md](MultiTenant.md)): the form asks for no workspace name, and the page says that it is theirs alone.

- `invitationservice.SignUpArgs.Personal` makes the tenant, named by the person's first name, and an account whose address is **private**: `User.Email` stays empty.
- **Whoever has an account already** pays for a personal tenant in it (*Account › Tenants*), not here. They are told so once the address is proved and before a card is asked for, in the same words whether or not they have a personal tenant, and asked again when the tenant is made; then what was paid is canceled and refunded and they are mailed.
- **Those who run the server never see it**: *Invitations* and *Sign-ups* say *A personal tenant*, never its name, and `invitationservice.Link` refuses to give its link (403 `personal_side`).

Tests: `tell_test.go`, `card_test.go`'s `TestPlanAlone`, `invitationservice/impl`'s `TestSignUpPersonal`, `gtm/signups`' `TestPlanBesideABundle`.

## Stopping sign-ups
Built in forge 88k-5a. *Stop sign-ups* in Administration › Sign-ups sets `signup.stopped`, whatever else is set there:

- The page says it is closed and offers the waiting list; a link to a place that was given does not work, and no new place can be given (`signups_stopped`).
- Somebody who proved their address is not asked for a card any more. **Whoever has the card form open can finish**, since they may have paid already, and what was paid for is made.
- Workspaces and trials that exist go on. *Allow again* puts everything back as it was set.

One tenant is stopped by [suspending it](MultiTenant.md#suspending-a-tenant).

## What a trial may do
Built in forge 88k-5b. A stranger's card costs them nothing for thirty days, so what costs others something is bounded until the first payment. `tenancy/trial` is the one place that knows: `signup.KeepLimits` tells every process, each minute and at each change of a subscription, which tenants are in their trial (`trial.Set`), and each feature asks before it does the thing.

| What | In a trial | Asked in |
|---|---|---|
| Members | 3 | `identity.Admit`, whoever makes the `Membership` |
| Guests, reviewers | 20 | the same |
| Invitations mailed by the deployment | 20 a day | `signup.Invite`, through `wiring`'s `sendForTenant` |
| Mail from Axiom's own servers, bulk mail through `mail.shared` | none | `mailservice.Sender`, `mailbulk/shared` |
| Files, uploads, a game's files and Volumes together | 1 GB | `trial.Room`, before anything is stored |
| Jobs at once | 5 | `jobs.Runner` |
| Turns of agents' assignments at once | 2 | `jobs.Runner` |

The numbers are the `signup` section's settings (`members`, `guests`, `invites`, `storageGB`, `assignments`, `jobs`); 0 is no limit. When the plan of the trial is one whose people take seats (forge 79b-1, `MultiTenant.md`), a member needs a seat as well, and the smaller number is what holds.

- **A tenant that pays has none**, and neither has one that was invited or made by hand. The first `active` subscription sets `SignUp.LiftedAt` for good, so a payment that fails later brings no limit back.
- **A refusal is a sentence** that says the limit and how to lift it (`trial.Refuse`, codes `trial_members`, `trial_guests`, `trial_invites`, `trial_storage`, `trial_mail`). A stranger at a public page is only told that it is full.
- **Jobs over the limit wait**, they do not fail. The two numbers for work are for each server process.
- **Storage is measured** at most every 30 seconds, plus what was added since. If it cannot be measured, the file is let through and it is logged. A document that is open goes on being saved in a full tenant, so nobody loses what they typed.

A feature that sends something, stores something or runs something for a tenant outside these asks `trial` too.

### Start now
*Start now*, in Administration › Tenants › *Applications*, ends the trial and charges the card at once. The notice there says until when the trial runs, what is charged then and what it limits (`apps.standing`'s `trial`; whoever may not pay sees no price).

- `appcatalogservice.StartNow` (`POST /apps/catalog/start-now`, `app.install` in the tenant, a person only) has the seller's Billing change each trialing subscription, the bundle's before the plan's, with Stripe's `trial_end=now`. The month begins that day. A trial that was canceled goes on after it.
- It is keyed, so pressing it twice charges once; a tenant with nothing on trial is told so (409 `no_trial`).
- **A card that refuses** leaves the subscription unpaid with its days of grace, as any failed payment does, and the page says so within seconds. The limits stay until it is paid.

Tests: `limits_test.go`, `tenancy/trial`, `tenantservice/impl/Trial_test.go`, `jobs/trial_test.go`, `appcatalogservice/impl`'s `TestStartNow`, `payments/contracttest`; forge's `TestBillingStartNow` and walk 88k-5b.

## A trial's public pages
Built in forge 88k-5c. Anybody with a card can put a page under Axiom's own address, so a trial's pages say what they are.

- **Every page says** *Trial workspace, made with Axiom. Report this page* at its foot, and its answer carries `X-Robots-Tag: noindex, nofollow`, pictures and files too. `wiring`'s `onTrial` does it around every route of `Feature.Routes` whose address holds the tenant's id, as all of them do: the feature that draws a page knows nothing of it. With the first payment both are gone.
- **`/report?page=<path>`** (`signup/report.go`) asks a visitor what is wrong and for a few words if they like, never for an address. The page of any tenant can be reported by its path. Five a day from one visitor, twenty open ones for one tenant; more are thanked for and not kept.
- **Those who give places are told** by one notification a day for each tenant, and see the reports in Administration › Sign-ups (`identity.PageReport`). *Done* (`signup.reportSeen`) takes one off the list and does nothing to the page: a bad one is closed by [suspending its tenant](MultiTenant.md#suspending-a-tenant). A report looked at is deleted after a year.

## How signing up goes
Administration › Sign-ups also shows (`signup.places`' `figures`, `signup/figures.go`): trials running, who waits, new workspaces of the last 24 hours against the day's limit, trials and subscriptions of the last 30 days, by day in UTC, and who proved their address and gave no card within the hour, for the week their sign-up is kept.

- The alert `signupsFull` opens when the day's limit turned somebody away (`axiom_signup_full_total`).
- **A trial that is paid for early frees its place** at once (`Places.Paid`), so *running* counts trials only.

Tests: `report_test.go`, `limits_test.go`, `wiring`'s `trialpages_test.go`; forge's walk 88k-5c.

## The end of a trial
Built in forge 88k-4a (`signup/ending.go`). A trial's thirty days end in a charge or, once canceled, in nothing.

**A week before**, `signup.Trials`, which the wiring runs every 20 seconds in every process, writes to whoever pays (`SignUp.RemindedFor` is the end it told of, so a server stopped over that day still sends it, and each mail's id lets it go out once).

- They are a business's Owners and Administrators, at their accounts' addresses. Of a personal tenant, or one with neither, it is whoever signed up, at the address they gave for it; that address is in no log and no error.
- The mail says what is charged, when, and to which card. If Stripe cannot be asked for the card it waits until five days before, then goes out without it.
- `TrialLink` is a page of the payer's own, `/start/trial/<token>`, which cancels without signing in and takes that back. It works while they may pay for the workspace; it is only ever mailed to them.

**Canceling** is `appcatalogservice.CancelTrial` (`POST /apps/catalog/cancel-trial`, `app.install` in the tenant, a person only; `keep` takes it back; `reason` and `text` say why). It changes every subscription in its trial, the plan's beside the bundle's, answers once the entitlements say so, and is what the page and *Applications* both call. `apps.standing`'s `trial` has the `subscription`, for *Change card*, and `ends`. On Stripe's page each subscription is canceled by itself: then `stops` names what is canceled, `charges` and `total` are what is still charged, and `StartNow` starts only that. In the last week the main menu says *Trial ends in N days* to who may pay (`TrialChip.tsx`).

**When it is over unpaid**, `Entitlement.TrialOver` makes `Standing` stopped at once: no days of grace, since nobody meant to pay. What is left of the trial's AI credits is taken back (`credits.TakeBack`, `SignUp.EndedAt`), and given back by the first payment after it. The words say *over*, never *unpaid*, and whoever may pay is offered *Subscribe*.

### After it ended unpaid
Built in forge 88k-4b (`signup/removals.go`, `appcatalogservice/impl/Again.go`).

**Its workspace is kept for 60 days** (`KeepEnded`) from `SignUp.EndedAt`, then deleted. `signup.Removals`, run every hour in every process, warns whoever may pay 30 and 7 days before, by mail.

- The day (`SignUp.RemoveOn`) is kept before anybody is told it, and `Warned` once somebody was. Each step is a compare-and-set on both, and each mail has an id, so several processes warn and delete once.
- There are at least 30 days after the first warning and 7 after the last, whatever was off meanwhile: the day moves on. When no mail reaches anybody nothing goes on, and the administrators are told.
- `opened` decides whether it goes at all. Anything that is paid, in its grace or offered to the tenant keeps it, so does suspending it, and the warnings begin anew should it stop again. A new reason to keep a workspace belongs there.
- What still waits for money at Stripe is canceled first; then `tenantservice.Delete` runs as the service principal with `RemoveAt` now, which only a service may give. A deletion that is refused (others are in a personal tenant) is told to the administrators and tried again.
- `apps.standing`'s `goes` is the day, which everybody in the workspace reads.

**Coming back**: `appcatalogservice.Again` (`POST /apps/catalog/again`, `app.install` in the tenant) says what a subscription that is over costs today with whatever ended beside it, within 48 hours, and which card pays. `StartAgain` (`/start-again {total}`, a person only) starts each on the old one's customer and card, and joins it to the tenant.

- Each is `Reserve`d first under `again-<old subscription>-<n>`. While that is open it is the same try, so pressing again after no answer charges once; a refusal closes it, and the next try has a new key.
- `subscription.create` is asked with `orNothing`: a refused card (402 `card_refused`) starts nothing. Other refusals: `offer_changed`, `not_sold`, `no_card`, `not_ended`, `subscribed_already`, `till_away`.
- `PayLink {card: true}` opens Stripe's page to give another card though the subscription is over.

In the browser it is `SubscribeAgain.tsx`, wherever `stopped[].ended`.

### Changing it, and canceling what is paid
Built in forge 88k-4c (`appcatalogservice/impl/Change.go`). For whoever may install the tenant's applications, and only a person; each is `POST /apps/catalog/…`.

- **What it can change to** (`changes`) is what is sold on the sign-up page (`SignUpOffers`), another bundle or another interval, counted in people as this one is.
- **At once, or later**: in a free trial everything changes at once and nothing is charged. A bundle that costs more a month, or the same one by the year, begins at once for the difference. Anything else begins when the paid period ends, and until then can be taken back by naming the item it has.
- **What it does** is read first (`preview-change`): what is charged today, by Stripe's own figures, what it costs from which day on, which applications open and which can only be read, a discount that ends with it, and the card. `change-bundle` is given back the amount and the moment, and is refused (409 `offer_changed`) when they no longer hold. Asked again after no answer it first reads whether it was done, so it charges once. A refused card (402 `card_refused`) changes nothing.
- **Refused** while its last payment is missing (`unpaid`), once it is canceled (`ends`), while another change waits (`change_planned`) and while extra people are paid beside it (`has_extra`).
- **What it leaves** (`catalog.Left`, written in the transaction that takes in Stripe's event) is held as a stopped subscription's applications are, at once and without days of grace, until something the tenant has includes it again. `apps.standing`'s `left` names them.
- **Canceling** (`end-subscription`) has it end with what is paid, or with `keep` go on. The last bundle takes along what the same customer pays beside it; the plan alone cannot be canceled while there is a bundle (`beside_bundle`). In a personal tenant each person's plan is theirs, looked after in *Account › Tenants* (forge 79b-3), so it neither stands here nor ends with a bundle. Why is asked, and kept where a trial's is.
- `apps.standing`'s `has` is what the tenant subscribes to, only for who may pay.

In the browser: `YourSubscription.tsx` above the tenant's applications, and `ChangeSubscription.tsx`, also in a trial's notice.

Links to Stripe made in Axiom come back to it (`selling.PayLink`'s return address), whatever Billing's own return page is.

**On Stripe's side**: switch off Stripe's own mail before a trial ends, and let the customer portal change cards and cancel at the end of the period.

Tests: `ending_test.go`, `removals_test.go`, `appcatalogservice/impl`'s `TestCancelTrial` and `again_test.go` and `change_test.go`, `credits`' `TestTakeBack`, `payments/stripe`'s `TestPortal`; forge's walks 88k-4a to 88k-4c.
