# Payments

Taking money through the tenant's own Stripe account: one contract, `payments.stripe@1`, its Stripe type `stripe.api`, the Stripe simulator and the Stripe test server. Invoices, subscriptions and the ledger use it through the connector bus; nothing calls Stripe any other way.

## Built in forge 55b

### The contract: `payments.stripe@1`

`features/payments` (`payments.Contract()`, registered by `wiring/payments.go`). Amounts are integers in the currency's smallest unit (`unitAmount: 2900` is $29.00), currencies lowercase ISO codes (`usd`), times RFC 3339, enums camelCase (`requiresPaymentMethod`, `pastDue`, `noPaymentRequired`). Every operation that makes or changes something takes a `key`, which reaches Stripe as its `Idempotency-Key`, so a retried job makes one customer, one session, one refund.

| Operation | Effect | What it does |
|---|---|---|
| `check` | read | Whether the key works, and `livemode` |
| `customer.create`, `customer.get` | write, read | A customer for someone who pays (keep its id on the CRM company) |
| `product.create`, `price.create` | write | Products and their prices, once or recurring each day, week, month or year; prices never change, make a new one |
| `checkout.create`, `checkout.get` | write, read | A Checkout session, Stripe's payment page: `payment` mode for a one-off payment (an invoice's *Pay now*), `subscription` mode to start a subscription (with `trialDays`); `clientReference` is our id for what is paid for, given back on `checkoutCompleted` |
| `payment.get` | read | A payment intent |
| `payment.invoice` | read | The Stripe invoice a payment paid, such as a subscription's; empty when it paid none (forge 55f-1) |
| `balance.list` | read | What changed the Stripe balance, oldest first: each payment with the fee Stripe took, refunds, payouts, Stripe's own fees, disputes (forge 55f-1) |
| `refund.create` | send | Money back on a payment, all of it or `amount`; it asks before it runs |
| `invoice.get` | read | A Stripe invoice, such as a subscription's for a period |
| `subscription.get`, `subscription.update`, `subscription.cancel` | read, write | A subscription; its one item's `quantity` (seats) or `price` (a plan change), prorated unless `prorate: false`; `cancelAtPeriodEnd` (false takes a cancel back); `cancel` ends it now |
| `portal.create` | write | A customer portal session's URL (change card or plan, see invoices, cancel) |

`payments.CheckCheckout` checks a session's arguments the same way in every type (a priceless line needs a name, an amount and a currency, and only in payment mode; `trialDays` only in subscription mode).

Events (`payments.Events`) carry a notice `{id, type, at, object}`, `object` normalized like the operations' results; delivery is both `watch` and `callback`, and each event's subscription name is its Stripe type, which is what a hook registration asks Stripe for:

| Event | Stripe type |
|---|---|
| `checkoutCompleted`, `checkoutExpired` | `checkout.session.completed`, `checkout.session.expired` |
| `paymentSucceeded`, `paymentFailed` | `payment_intent.succeeded`, `payment_intent.payment_failed` |
| `refundUpdated` | `refund.updated` |
| `invoicePaid`, `invoicePaymentFailed` | `invoice.paid`, `invoice.payment_failed` |
| `subscriptionCreated`, `subscriptionUpdated`, `subscriptionDeleted` | `customer.subscription.created`, `.updated`, `.deleted` |

### Stripe: `stripe.api`

`features/payments/stripe`: Stripe's REST API with the standard HTTP client (no SDK), every request naming API version `stripe.APIVersion` (`2026-11-18.endive`), form encoded with bracketed keys. Settings: `secretKey` (a secret; `sk_` or `rk_`, test or live) and an optional `webhookSecret` for an endpoint made by hand in Stripe's dashboard. Errors map to connector codes: 401/403 `auth`, 404 `notFound`, 409 and `idempotency_error` (a key used again with other arguments) `conflict`, 429 `rateLimited`, 5xx `unavailable`, other 4xx (a declined card too) `invalid`. Replies are read in both shapes Stripe has used since 2024: a subscription's period end from its items (since basil) or itself, an invoice's subscription from `parent.subscription_details` or itself, and any id given as an expanded object.

Events arrive two ways, and a trigger may listen to either:

- **Pushed**: the type has `Receives: stripe`. Its `Registrar` makes a webhook endpoint for the connection's hook with `enabled_events` (the listened Stripe types) and the pinned API version, and returns the signing secret Stripe gives only then; Foundation keeps it as the hook secret. Asked again for the same URL, it deletes the old endpoint and makes a new one (the old secret cannot be read back). `Receive` verifies `Stripe-Signature` with that secret, or the `webhookSecret`, within five minutes.
- **Watched**: `Watch` polls `/v1/events` (kept 30 days) for the contract's types every 30 s, newest first, and emits oldest first with `{"after": <event id>}` as the cursor. A source with no cursor starts at the newest event; a cursor older than 30 days starts again from now.

### The simulator and the test server

`stripe/stripesim` is Stripe's API in memory, written from Stripe's reference for the requests `stripe.api` makes: one account per secret key, `Idempotency-Key` replayed (and refused with other parameters), events listed newest first with `ending_before`/`starting_after`, pushes signed with the scheme `Receive` checks (`Pushes`, or `Deliver` to send them). `Pay`, `FailPayment` and `Expire` do what a customer does on a Checkout page (subscription mode makes the subscription and its first invoice, paid, or trialing), `Renew` and `FailRenewal` move a subscription to its next period (past due when unpaid; one cancelling at period end ends), `Fault`/`FaultFor` fail the next requests. `Transport()` answers in process.

`payments/stripetest` is the **Stripe test server**, type `stripe.test`: `stripe.api`'s own code over the simulator's `Transport`, an account per tenant and `account` setting (`stripetest.Key`). Its contract `stripetest.control@1` has `pay`, `failPayment`, `expire`, `renew`, `failRenewal`, `trialLeft`, `portalCancel`, `portalCard`, `payout {amount?}`, `adjust {category, amount, description?}`, `fail {operation, times, kind}` and `state`; the live call `stripetest.call` and query `stripetest.state` drive it (Forge's `forge stripetest`). Its state lives in the process serving the type.

`payments/contracttest.Run` is the suite every type passes: `stripe.api` against the simulator through pushed and through watched events, and `stripe.test`.

## Changed in forge 74b-1

`checkout.create` takes more, all of it optional: a line's `description`, `images` and `taxCode`; `shippingAddress {countries}`, which has Stripe ask for an address; `shippingOptions` `[{name, reference, amount, minDays, maxDays}]`; `automaticTax`; and `expiresAt`, from 30 minutes to 24 hours ahead. A session gives back the customer's name, email and phone, `billingAddress`, `shipTo`, the `shipping` chosen, and `amountShipping`, `amountTax` and `amountDiscount`. `checkout.expire` closes an open session, and answers `conflict` when it is finished already. The test server's `pay` takes `email`, `name`, `phone`, `country`, `state` and `option`; its Stripe Tax charges 8.25% in Texas and nothing in Oregon. Every payments type passes the contract test's new parts, *something sent, with tax* and *a session closed*.

## Built in forge 55f-1

`balance.list {after?, from?, limit?}` answers `{transactions, cursor, more}`: at most 100 [balance transactions](https://docs.stripe.com/api/balance_transactions/object), oldest first, each `{id, category, type, amount, fee, net, currency, createdAt, availableAt, description, source, paymentIntent}`. `category` is Stripe's reporting category in camelCase (`charge`, `refund`, `payout`, `payoutReversal`, `fee`, `dispute`, `disputeReversal`, `refundFailure`, `otherAdjustment` and the rest); `net` is what the balance changed by, and all of them add up to the balance. Keep `cursor` and ask `after` it; without one, `from` is where to start. Stripe lists newest first, so a start at a time pages back to it, at most 10 000 transactions, and is refused (`invalid`) past that. `payment.invoice {id}` answers the Stripe invoice a payment intent paid (Stripe's invoice payments), which is how a subscription's charge is matched to the invoice it paid. A restricted key needs read access to *Balance* and *Invoices* for them.

The simulator charges 2.9% and 30 cents on each payment, keeps the transactions of payments and refunds, and `Payout`, `Adjust` and `Balance` pay it out, change it and give what it holds. Billing's ledger reads it daily ([Billing.md](Billing.md) › *Built in forge 55f-1*).

### Test

```
go test ./features/payments/...
```

## Changed in forge 74b-2: refunds and disputes are told

`payments.stripe@1` has the events `refundCreated`, `refundUpdated`, `refundFailed` (`object` `{id, amount, currency, status, paymentIntent, reason}`), `disputeOpened` and `disputeClosed` (`{id, amount, currency, status, reason, paymentIntent, dueBy}`). The Stripe test server fails a refund that was made (`failRefund`), disputes a payment (`dispute`, with Stripe's fee) and decides it (`closeDispute`), each moving the balance as Stripe does.

## Changed in forge 74g-1: a form in one's own page

`checkout.create {embed: true}` asks for Stripe's payment form inside a page of the caller's. The session then has `clientSecret` and `publishableKey` in place of `url`, and the buyer comes back to `successUrl` when done. It needs the connection's `publishableKey` (setting, public, beside the secret key); **a connection without one gives a `url` as ever**, so a caller handles both, and `check` says which in `embeds`. `checkout.get {id, embed: true}` gives the two again while the session is open: ask each time the page is shown, and keep the secret nowhere, since it opens this buyer's payment.

`stripe.api` makes the session with `ui_mode=embedded_page` and registers the page's domain with Stripe once, for Apple Pay, Google Pay and Link; a restricted key needs write access to *Payment Method Domains* for that, and takes cards without it. A publishable key that is none, or is of a sandbox beside a live secret key, is refused without being repeated. The test server has the settings `embeds` (a publishable key) and `live` (a live key); its form is not real, so a browser test answers `https://js.stripe.com/**` itself. Every payments type passes *a form in one's own page*.

## Changed in forge 88m-2: discounts

`coupon.create {key, name, percentOff, months}` makes a percentage off for a number of months (Stripe's `duration=repeating`); `checkout.create` takes a `coupon` in subscription mode, and `subscription.update` a `coupon`, which replaces the discount there is from the next bill on, `removeDiscount` and `metadata`. A restricted key needs write access to *Coupons*. Every payments type passes the contract test's part on them.

Since forge 88m-3 `coupon.create` without `months` makes one that never runs out by itself (`duration=forever`); `removeDiscount` takes it away.

## Changed in forge 88k-3: a second subscription on one card

- `checkout.create {cardOnly: true}` takes only a card, or a wallet holding one, so that what is started has a card that can be told from another.
- `subscription.create {key, customer, paymentMethod, price, quantity?, trialEnd?, orNothing?, metadata?}` starts another subscription for a customer who gave a card before, without asking them again. With `orNothing` (forge 88k-4b) a card that is refused is an `invalid` error and leaves no subscription. `subscription.get` of one that is over gives the card its customer gave last, on the portal too, since that is what another would be charged to. Take `customer` and `paymentMethod` from a subscription of theirs. Signing up uses it for the plan beside the bundle, with one end of the trial for both ([SignUp.md](SignUp.md)).
- A subscription has `paymentMethod` and `invoice` (its latest), and, only where it was read or created, never in an event, `card {fingerprint, funding, brand, last4}`. The fingerprint is the same each time one card number is given in a Stripe account; `funding` tells a prepaid card.
- `invoice.payment {id}` gives the payment that paid an invoice, for `refund.create`, or an empty `payment` when nothing was paid.

Every payments type passes the contract test's part on them. The Stripe test server takes `card` when a buyer pays: any words, the same words being the same card, and words ending in *refuses* a card that pays now and refuses later.

## Changed in forge 88k-4a: what a customer does in the portal

- **Canceling there** may come back as `cancel_at`, a time, rather than `cancel_at_period_end` ([Stripe's flexible billing mode](https://docs.stripe.com/billing/subscriptions/billing-mode/compare)). `cancelAtPeriodEnd` is true for both, and `subscription.update` with it false clears both.
- **A card given there** is the customer's own default, while a subscription made by Checkout keeps its own and is charged on that. So `portal.create` first gives the customer the card of their newest subscription, when they have none, and has every subscription on that same card follow the customer's. One paid with another card keeps it. If that fails, the portal is not opened.
- A subscription without a card of its own gives the customer's as its `card`.
- The Stripe test server has `trialLeft {subscription, days}`, which brings a trial's end near, `portalCancel {subscription}`, and `portalCard {subscription, card, last4?}` (forge 88k-4b), another card given on the portal; a card whose name ends in *refuses* is declined.

## Changed in forge 88k-4c: changing what is subscribed to

- `subscription.preview {id, price, quantity?, removeDiscount?, prorateAt}` answers `{amountDue, currency, prorateAt}`: what changing the price would charge at that moment, with what is left of the paid period taken off. It changes nothing.
- `subscription.update` with `price`, `orNothing` and the same `prorateAt` changes it at once and charges just that. A card that is refused is an `invalid` error, and the subscription stays as it was.
- `subscription.plan {key, id, price?, quantity?, metadata?}` changes the price when the paid period ends (a [subscription schedule](https://docs.stripe.com/billing/subscriptions/subscription-schedules) that is released once it is over). Without a price it takes a planned change back.
- **A planned change is never lost by accident**: a new quantity is refused (`conflict`) while one waits, and a new price or canceling gives it up.
- A restricted key also needs write access to *Subscription schedules*.

Every payments type passes the contract test's part on them. The Stripe test server makes the planned change when `renew` begins the next period, and a year's price begins a period of a year.
