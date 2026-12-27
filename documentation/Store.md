# The Store

The `store` library app (forge iteration 74, `backend/features/store/app`) is a small shop for things to download, things to post and services, sold on the seller's own Stripe account. It requires the `billing` library app: prices, currency, the Stripe connection and the books are Billing's. Forge's starter seeds it after Billing. Buyers see it at a public address ([74a-2](#built-in-forge-74a-2-the-storefront)); a buyer pays in [74b-1](#built-in-forge-74b-1-cart-and-checkout); the pages for the shop's own people come with a later part.

## Built in forge 74a-1: products

**Records**, all written only by the app's own commands (`access.commands`):

| Type | What it is |
|---|---|
| `storeShop` | The shop, one record with the id `main`: name, address, introduction, email, returns, shipping and privacy policies, the countries it sells to, the unit weights are typed in, `saves` |
| `storeProduct` | A product: title, address (`slug`), description (Markdown), `kind` `digital`, `physical` or `service`, `status` `draft`, `active`, `soldOut` or `hidden`, pictures with `alts` (by file id), tags, collections, the names of its options, `from` and `to` (kept by the app), tax code, the note after buying, days to make, how a service is arranged, `rank`, `publishedAt`, `saves` |
| `storeVariant` | What is really sold: one combination of the options, with price, *was* price, SKU, weight in grams and stock. A product with nothing to choose has one. Everything after this reads variants only |
| `storeCollection` | A group of products, ordered by `rank` |
| `storeFile` | A file people buy, of a digital product, at most 10. The shop's own people open it; no public page or public route names it |
| `storeAddress` | An address a product or collection has or had, its id made of the shop, what it is of and the address, so two can never share one. An old one stays, `now: false`, and leads to where the thing is now |

**Commands**: `store.shop.save`, `store.product.save` (the product, its variants, Billing's items and its address in one commit), `store.product.setStatus`, `store.product.move`, `store.product.delete` (only what was never on sale), `store.file.save|remove`, `store.collection.save|move|remove`. Only a person sends them: an agent or an app is refused. `store.variant.follow` is the app's own.

**One price.** A variant's price is the rate of a Billing item, `store-<variant id>`, made with the variant's first price and written in the same commit as every change. The trigger `onItem` sends `store.variant.follow` when the rate is changed in Billing; the command reads the item itself, so one that arrives late does no harm, and an equal price is written nowhere, so a change does not go round.

**Before it can be sold.** `store.product` gives `missing`, and `product.setStatus` refuses with the same list: a price of at least 0.50 on every variant, a picture, words for every picture, a file for a download, a weight for something posted, a booking page for a service whose buyer picks a time, and the shop's returns policy. While something is on sale, a change that would leave it without one of these is refused too.

**Variants are kept.** `product.save` takes the whole list of `variants` in order, matched by id or by their choices; one left out becomes inactive, its item too, and comes back with its id when its choices are given again.

**Two people at once**: `saves` counts a product's saves, and `expect` refuses a save over what the sender did not see.

**Queries**: `store.shop`, `store.products {status?, kind?, collection?, text?, limit?, cursor?}`, `store.product {id}`. **Tools**: `store.findProducts`, `store.getProduct`, `store.draftProduct`, which makes and changes drafts only: no tool changes a price somebody can pay, or puts anything on sale.

**Roles**: *Shop owner*, *Shop helper* (looks; orders and stock come with their parts), *Shop viewer*, and the app's own *keeper*. The keeper's reads do not leave out drafts, so whatever serves visitors must itself give only products that are `active` or `soldOut`.

Tested by `go test ./features/store/...` and, with Billing beside it, forge's `starter/crm` `TestStoreProducts`.

## Built in forge 74a-2: the storefront

**Public pages** (`features/store/public`, `wiring/store.go`), drawn on the server, with no session and no script of their own, at `<base>/s/<tenant>/<shop>`:

| Address under it | What |
|---|---|
| (nothing) | The front page: its published sections, or, before anything was published, the shop's name, introduction, first products and collections |
| `/all?page=n`, `/c/<collection>` | Everything, and one collection |
| `/p/<product>` | Pictures, what it comes in with prices, what happens after buying, the policies, the description, `Product` structured data |
| `/policies/returns`, `shipping`, `privacy` | The policies that are written |
| `/i/<product>/<file>?w=480` | A picture of a product that is on sale, made small by a child process (`text/picture`) and kept 30 days in `store_pictures_<tenant>` |
| `/a/<asset>` | A marketing image the published front page names |
| `/sitemap.xml` | Every page there is |

- **Only what is on sale is found.** The routes read as the app, whose reads hold drafts, so every read here goes through `shop.products`, which asks for `active` or `soldOut`; a draft, a hidden product, their pictures, a closed shop and another tenant's number are all the same *not found*. A new route must read through it too.
- **Old addresses** of a product, a collection or the shop itself lead (301) to where it is now, by the `storeAddress` claims.
- **Safe**: a seller's text is the small Markdown of landing pages, everything else escaped; the pages have a landing page's policy (`gtmlanding.Headers`), so no script runs but the visits' counter when Go to market has it on. No cookie is set until something is put in the cart. Requests are limited per address (`store_rate_<tenant>`).
- **Never half a page**: when something could not be read, the page answers 503.

**The front page** is a landing page's sections and theme on `storeShop` (`home`, `theme`), changed with `store.shop.design` and shown only once `store.shop.publish` copies them into `published`, which refuses what the page would leave out, naming it. **`store.shop.setOpen`** opens and closes the shop; it opens only with an email address, a returns policy and something on sale, and only by a person. `store.shop` gives `url`, `open`, `openMissing`, and `changed` while the front page differs from what was published.

**Two sections for every landing page**: `products` (`products`: ids in order, or the first of the shop; `count`) and `collection` (`collection`, `count`), drawn from what is on sale at the moment the page is asked for (`storepublic.Goods`, given to `gtmlanding.Deps.Goods`). A page naming a collection that is gone, or products none of which is on sale, cannot be published. So that whoever designs a landing page can choose them, every member of the tenant may read the products on sale and the collections (the role *Shop member*).

**Nodes**: *Render shop page* (`store.render`: any page of the shop, drafts too, for its own people, marked `noindex`) and *Shop address* (`store.address`). `features/text/storehtml` draws the pages; its golden files hold a product with script in its title and description.

**Needed on a server**: the web server in front must pass `/s/` to Axiom; forge's `scripts/deploy/host/lib.sh` does.

Tested by `go test ./features/text/storehtml ./features/text/picture` and forge's `starter/crm` `TestStoreFront`.

## Built in forge 74b-1: cart and checkout

A buyer puts things in a cart, pays on Stripe's page, and has a page of their own for the order. Axiom never sees a card, and every step works with no script.

**The cart** (`store/public/cart.go`) is a cookie (`shop_cart`): the variants, how many of each, the state the buyer named and whether they ticked the box to hear from the shop. It holds no price. At most 30 different things, 20 of each, one of a download. What it costs is worked out when it is shown, and again by the command that makes the order, which is what counts: when the two differ the buyer is sent back to look. The shop has a cart only once Billing has a Stripe connection; before that a product page says to write to the shop.

| Address under the shop | What |
|---|---|
| `POST /cart/add`, `GET` and `POST /cart` | One more of a variant; the cart, and what was changed in it |
| `POST /checkout` | Makes the order and sends the buyer to Stripe. The same cart again goes to the same open payment page; a changed one closes the first |
| `/o/<order>` | The buyer's page of an order, at its long random id, with no account: waiting, on its way, paid, not paid or given back. It shows the town and not the address, and the email address shortened. It looks again by itself every 4 seconds, 15 times, while it is not paid |

Forms are taken only from the shop's own pages (`Origin`, `Sec-Fetch-Site`), the cookies are `HttpOnly`, `SameSite=Lax` and the shop's path alone, one buyer's pages are `no-store`, `noindex` and never counted as visits, and going to pay is limited to 8 at once and then one every two minutes from one address.

**An order** is a `storeOrder`, its id 26 random characters. Its lines are kept as sold, so nothing changed in the shop later changes it.

| Command | What it does | From |
|---|---|---|
| `store.checkout.start` | Checks what is on sale, prices, stock, tax and the total; makes the order `pending` and takes what is counted out of stock, in one commit. Two buyers of the last one are told apart by the variant's expected sequence | |
| `store.checkout.opened` | Keeps the Stripe page it is paid on | `pending` |
| `store.order.wait` | `processing`: the buyer is done, their bank is not | `pending` |
| `store.order.paid` | `paid`, with the number (from 1001), who bought it and where it goes, from the session as Stripe gives it | any unpaid |
| `store.order.release` | `dropped`, and what it held back in stock | `pending`, `processing` |

Only the app sends them, and each does nothing the second time. A payment that arrives after the order was let go still makes it paid, taking the goods out again. What a person should look at is written in the order's `check`: another amount than expected, an address in another state than the one taxed, a payment after its time with too little left.

**Paid only because Stripe says so.** The triggers on *Checkout completed*, *Checkout expired*, *Payment succeeded* and *Payment failed* only ask the job `store-settle` to look; it reads the session from Stripe and does what that says. The order's page changes nothing. Jobs of one order run one at a time (their key), and one is enqueued with the order for a minute after its time (32 minutes), which closes a page still open, so stock comes back even if no event ever arrives.

**Sales tax** (`storeShop.tax`): `none`; `rates`, where the buyer names their state in the cart and the shop's `taxRates` (`{place, rate}`, a Billing tax rate) are charged as a line of their own, leaving out products marked `noTax`; or `stripe`, Stripe Tax, which works it out from the address on the payment page. Registering and filing are the seller's.

**For later parts**: postage has no price yet (74c-2 gives `checkout.create` its `shippingOptions`); a paid order is not in the books, gives no download and starts no work (74b-2, 74c); the ticked box is kept on the order with its words (`news`, `newsWords`) and becomes a consent in 74b-2.

`storeShop.themeFrom` keeps which made theme the shop's colours were copied from, set with `store.shop.design` and never counted as a change to publish (forge 82g-3).

Tested by `go test ./features/store/... ./features/text/storehtml` and forge's `starter/crm` `TestStoreCheckout`, which buys against the Stripe test server.
