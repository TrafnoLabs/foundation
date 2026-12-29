# Signing up

`features/signup` is how a stranger gets a workspace: public pages at `/start`, and the *places* that limit how many free trials run at once. The design and its reasons are in forge's plan 88k.

## Built in forge 88k-2

What stops at the card: taking it, and making the workspace, is forge 88k-3. Until then the last page says that cards are not taken yet.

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

`signup.Places` is one key in the services account's JetStream KV, changed only with its expected revision, so twenty people in several processes never get the last place twice. A place is `offered` (until `offerDays` are over), `card` (kept 30 minutes while a card is given, then back to the offer or free) or `running`. A place given by hand works while trials are closed and counts beyond the number.

Whoever finds no place gets a page with a button to the trial list's form, filled in with what they typed. A giving also marks the person's record on that list *offered* (`wiring`'s `markListed`, over the Waiting lists app's `wlTrial`).

### Who decides

- Settings › System › **Sign-up** (section `signup`, the application's scope): `trials`, `places`, `offerDays`, `trialDays`, `aiDollars`, `subscribe`, `tenantsPerDay`, `list`. Everything starts closed.
- Administration › **Sign-ups** (`editors/signups`), from the live query `signup.places`: who holds a place and until when; *Give a place*, *Send again*, *Take back*. Also the tools `signup.show`, `signup.give` and `signup.takeBack`. The link is only mailed, never shown.
- Both need `signup.manage` on `app`, which a Super Administrator holds.

Tests: `go test ./features/signup` (two processes over one JetStream; the pages; also on PostgreSQL) and `appcatalogservice/impl`'s `signupoffers_test.go`.
