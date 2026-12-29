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

## Built in forge 74b-2: orders, refunds and the books

**In the books in the commit that marks it paid.** `store-settle` sends `store.order.paid` and `billing.entry.post` together (*Send commands together*, `live.sendCommands`): both happen or neither. A sale debits Stripe balance (1050) with the total and credits income by account (the item's, else Billing's `incomeAccount`, else 4000; one entry whatever the number of lines), *Postage charged* (4200, else income) and sales tax payable (the rate's account, else 2100). The entry keeps a `billingTaking` with the payment's id, so Billing's reading of Stripe's balance posts only the fee, and its sales tax report counts the sale; a paid order is never also an invoice. When the month is closed the sale counts on the first day of the next. When the books refuse, nothing changes, whoever is told of orders reads why, and the job tries again; `store.checkout.start` takes no order while Billing lacks the two accounts a sale needs.

**Refunds** are `storeRefund` records, started only by a person (`store.refund.start {order, all | lines | amount, shipping?, restock?, reason?, note?}`, the role *Shop owner*).

- The order's `back` holds what of its goods, postage, tax and taxed goods was given back *or is on its way*, so two people cannot give the same money back. Tax goes back in proportion, and the refund that takes the last of something takes its last cent.
- The job `store-refund` asks Stripe, keyed by the refund; then `store.refund.done`, the entry (Refunds 4800, tax, postage, 1050) and the stock that came back commit together. An order's refunds run one at a time.
- Stripe refusing it, or the buyer's bank sending it back days later, makes it `failed`: the money can be given back again, the order's `check` says so, and a posted one is posted the other way.
- One made on Stripe's own pages is found by its event (`store-refundHeard`) and split over tax and goods in proportion.

`payment` (`paid`, `partRefunded`, `refunded`) and `fulfilment` (`none`, `todo`, `partly`, `done`) are two fields, since one order may hold a download and a parcel; what is sent sets the second (74c).

**A dispute** is kept on the order (`dispute {id, status, reason, amount, dueBy}`) and told to the shop when it opens and when it is decided. What Stripe took for it waits in Billing for a person to say what it is.

**After paying**, the job `store-follow` does four things, each once however often it runs: the buyer becomes a CRM contact or is found by their email address (`buyer`); a receipt is drawn as a PDF (`receipt`); the buyer is written to, with the receipt, when the shop has a mail connection (`storeShop.mail`, `mailFrom`); and the people in `storeShop.tell` (whoever set the shop up, until changed) are notified. A refund is written to the buyer too. Mail that is refused is said in `mailProblem` and stops nothing else.

**The buyer's page** says what was given back and gives the receipt at `/o/<order>/receipt`.

**The box to hear from the shop** becomes a consent in Go to market when that app has a topic with *Offered in the shop* (`gtmTopic.shop`): with the words the buyer was shown, pending until confirmed by email when the topic asks for that, and never in place of a consent that counts already ([GTM.md](GTM.md)).

**Tools**: `store.findOrder` and `store.salesSummary` read; `store.refund` always asks. An order's id opens its page, so no tool gives it: orders are named by number.

Tested by forge's `starter/crm` `TestStoreOrders` (sales, thirds, a race, refusals, refunds made and failed at Stripe, after each of which 1050 equals Stripe's balance and 2100 the tax collected less what went back) and `TestStoreBuyers`.

## Built in forge 74d-1: what the Store app asks

The pages are forge's app `storeapp`; what they may show and do is decided here, so a tool or another page gets the same answer.

| Query | Gives |
|---|---|
| `store.me` | What the caller may do: `change` (owner), `work` (owner or helper), and whether they may see Billing's fees |
| `store.home` | Orders with something to do, each with its `next`; this month's sales, with fees for those who may see them; what is running out (3 or fewer); what is missing before opening |
| `store.orders`, `store.order` | The orders by tab and words; one whole, with what may still be given back |
| `store.preview` | A product's or the front page as visitors would see it, drawn by the public shop's own code |
| `store.golive` | Each step with whether it is `done` and `required` |

| Command | Does | Who |
|---|---|---|
| `store.order.send {order, note?}` | A paid order is `done`; the note is for the shop alone | owner, helper |
| `store.order.looked {order}` | Clears its `check` once a person looked, keeping what it said | owner, helper |
| `store.variant.setStock {variant, stock, expect?}` | A new count, refused when it moved meanwhile | owner, helper |
| `store.products.change` | Up to 50 products at once, all or none: on sale or hidden, a price by percent or amount, a sale and its end | owner |

- **Opening** needs a product on sale, the policies, card payments, and an answer about sales tax: either how it is charged, or `taxSaid`, the seller's word that they know what they must collect. A test order and leaving Stripe's test mode are said and not required. The mode is known from a paid order's session, or asked of Stripe by `fn-store-stripeMode`; the key is never read.
- **A buyer no longer waits five seconds at checkout.** The cart waited for the projection to reach its command's sequence, which is the last event of the batch and belongs to another record, so the wait on the order always ran out. It waits for any version of the new order now. `Projections.WaitFor` on one key takes the sequence of that key's own event.

Tested by forge's `starter/crm` `TestStorePages`, `TestStoreApp` and `TestStoreAppSells`.

## Built in forge 74c-1: what is not posted

A digital product may have **files**, **licence keys**, **something to copy** (`storeProduct.snippet`, such as the code that puts a widget on a page), or several of them; one is enough to put it on sale.

**Handing over.** Once an order is paid, `store-follow` first sends `store.order.deliver` for each digital line, then writes to the buyer. It is not done in the commit that marks the order paid, since having too few keys must never stop a payment from being recorded. What was given is on the order (`delivered [{line, download, keys, short}]`, a key's last 4 characters only). Mail links to the order's page and never to a file, because mail scanners open links and would use the downloads up.

**A download** is `/s/<tenant>/<shop>/d/<token>/<file>`. The token is the id of a `storeDownload`, one for each line.

- It works `storeProduct.downloads` times (10) for each thing bought, for each file, and for `downloadDays` (365). A new version of a file starts its own count.
- It counts before the first byte. The same visitor starting again within 10 minutes counts once, and going on where a download broke off is free for a day (`Range`, `If-Range`). A `HEAD` never counts.
- Whether the money was given back, for the order or that line, or a dispute was lost, is asked of the order at each request, so a refund ends the links and hides the key at once and nothing has to be switched off.
- A file is streamed from the object store in pieces and sent as a download that no page can run.
- Somebody whose downloads are used up presses *Ask the shop to let me download again*: `store.download.ask` puts it on the order's `check` and tells the shop once. The owner or a helper gives them back with `store.download.renew`.

**A new version** is `store.file.save` with a new file: whoever bought it gets that one from then on. Its buyers are written to only when a person asks (`store.file.tell`), once for each version, by the jobs `store-tell` (a hundred buyers at a time) and `store-news` (one mail each).

**Keys** are `storeKey` records, which only the app and the shop's owner may read; the owner's pages show how many are left, never a list.

- `store.keys.add` makes a variant `keyed`: its stock is then the number of free keys, so the last key sold makes it sold out, and nobody sets that stock by hand.
- Every key given is taken in the same commit as the variant's stock, with `expect`, so two buyers never get the same.
- A key given back with a refund is not sold again: the buyer has seen it.
- An order that was paid late, after its key went to somebody else, is `short`. Its buyer's page says so, and `store-handOver` gives it the next key added, first paid first, and writes to them.

Files up to 2 GB go up in pieces ([Records.md](Records.md) › *Changed in forge 74c-1*).

Tested by `go test ./features/store/public` (what a `Range` asks for, when a line is over) and forge's `starter/crm` `TestStoreDownloads` (limits, resuming, asking, a refund, a new version, two buyers and one key, late keys).

## Built in forge 74c-2: what is posted

**What posting costs** is `storeShop.postage`, set whole by `store.postage.set` and put in order by *Check postage* (`store.checkPostage`): zones `{name, to, ways}` and `pickup {on, words, state}`. A zone goes to states (`US-TX`), countries (`GB`) or `*`, everywhere else the shop sells to. A state's own zone comes before its country's, and that before `*`; no place is in two. A way costs one `price`, or goes by `steps [{upTo, price}]` in grams, the step's own weight included, and may be free from an amount of the goods that are posted (services and downloads do not count, forge 74f-1). The rules are Go in `features/store/postage`, asked by the shop's pages and by *Work out postage* (`store.postage`) in the command that makes an order, so what a buyer is shown is what they pay.

- **The buyer says where it goes in the cart**, before paying: the total there is the total Stripe takes. Stripe gets that one country and that one way. Somebody who gives an address on Stripe's page in a state that has another zone, or other sales tax, is not stopped; the order asks the shop to look at it.
- A place in no zone, or an order heavier than the last step, is told so in the cart and cannot pay.
- **Collecting** costs nothing and says where and when. With the shop's own tax rates it is taxed where the shop says it is collected. With Stripe Tax it is taxed by the buyer's address, since Stripe offers nothing else.
- Nothing that is posted goes on sale before the shop has said what posting costs (`store.golive`, `store.product`).
- `taxRates` items say with `postage` whether that state taxes it. In the books postage is income of its own (4200), and giving it back takes it from there.

**Sending** is `store.order.send {lines?, carrier?, tracking?, tell?, note?, expect?}`: one parcel, with every thing to post that is left when `lines` is not given, or, once nothing is, the services still to do (forge 74f-1). A parcel never holds a service. An order is `partly` sent until nothing is left. `expect` is how many parcels the page showed, so two people who press at once make one. The buyer is written to once for each parcel (`mailed["sent-<n>"]`), and their page has a link to follow it for USPS, UPS, FedEx and DHL. For an order that is collected the same command says it is ready.

**Printing**: the function `fn-store-papers` lays out packing slips (letter) or address labels (4 by 6 inches, `pdfdoc`'s size `label`), at most 50 orders at a time. A page draws them with *Render PDF* and keeps the last ones a person printed in their own `storePrint`, which nobody else reads. An address has its country in full (`countryName`, *Country name*): CA alone could be California. Postage is not bought here.

**Stock has a history.** Every command that changes `storeVariant.stock` writes a `storeStock` in the same commit: by how many, what was left, why (`held`, `back`, `returned`, `received`, `corrected`, `gone`), whose order, who. The changes of a variant add up to its stock. Read them with `store.stock`. A sale that takes a variant to 3 or to none tells the owner once.

Tested by `go test ./features/store/...` (places, steps, what is refused) and forge's `starter/crm` `TestStoreShipping`.

## Built in forge 74c-3: services

A service says in `serviceHow` what a buyer does: `book` (choose a time, then pay) or `contact` (pay, then say what they need). `deposit` is the part paid now, in percent (1 to 99); `notice` is until how many hours before it a time can be moved or called off (24 when left out); `brief` is what the shop asks, one question on a line, at most 8 (*What do you need?* when left out).

**A time** comes from a booking link in Calendar (*Built in forge 28n-5*, below) or from a booking page of the Go to market app (`GTM.md` › *Built in forge 74c-3*), as here.

- `/p/<product>/times` shows the free times, seven days at a time, in a zone the buyer can change. The server draws it; it runs no script. A press puts the product in the cart with that time, one time for each option.
- *Go to payment* holds each time first (`gtm.slot.hold`). When somebody else has it, the buyer is asked for another and Stripe is not asked for anything. The hold lasts 65 minutes, longer than Stripe's page, and ends by itself.
- When the order is paid, the Go to market app books the held time (`onShopTimes`) and tells the order (`store.order.timed`): `line.time {page, rep, start, minutes, zone, notice, booking, state, off?}` with the state `booked`, `lost` or `off`. A time can only be `lost` when a payment that takes days arrives after its hold; the buyer may then choose another, and the shop is asked to look.
- From the order's page a buyer moves it (the same person, another time) or calls it off (`store.order.callOff`). **Before the notice their money goes back by itself** (`onTimeOff`, once); later the order asks the shop to decide. That is the only refund a person does not start.

**A brief** is asked on the order's page once the order is paid, kept by `store.order.brief` with the questions as they were when it was bought, and can be sent again. Whoever is told of orders is told.

**A deposit is the price of the order's line**, so sales tax, refunds and the books need nothing new; `line.full` is the whole price of one and `line.rest` what is left for all of them. *Invoice the rest* (`store.billRest`, a person's press) makes the Billing invoice `rest-<order>-<line>` once and issues it. With Stripe Tax it stays a draft, since only Stripe can work out its tax. The order's page then has *Pay the rest*, which needs Billing's *After paying, customers go to* setting. Deposit and invoice add up to the price to the cent.

**A project**: `store.makeProject` makes a Tasks project of a line, holding the answers, once (`store.order.linked`).

Tested by `go test ./features/store/... ./features/gtm/book ./features/text/storehtml` and forge's `starter/crm` `TestStoreServices`.

## Built in forge 74e-1: listings from Etsy

A seller brings their shop from the files Etsy gives them; there is no connection to Etsy and no password. `features/store/etsy` reads the files (`Listings`, `Orders`, pure) and its nodes are contributed with the shop's own (`storepublic.Contribute`, `Deps.Bring`).

- **`store.readEtsy {file, as?, bare?}`** looks and changes nothing. Each row is `new`, `again` (a draft nobody touched since it was brought), `here` (changed by a person, on sale, or made by hand with the same SKU or title) or `needs` (no title, a price that cannot be read, or one in another currency than Billing's, unless `bare` leaves such prices out). A listing is known by its SKU, else its title, and its product's id comes from that (`etsy-` and 20 hex digits), so bringing a file twice makes nothing twice.
- **`store.import.start`** (a person with `import` rights; the target a new `storeImport`) enqueues the job `store-bringEtsy`, which runs as that person, makes 20 drafts a run through `store.product.save`, and tells `store.import.step`, whose commit asks for the next 20 and for the pictures. Both jobs are in the queue `bring`, so orders never wait behind three hundred listings.
- **`storeProduct.brought`** says where a product came from. Its `saves` moves along with the product's own only while nothing but the import has saved it; that is how *untouched* is known, with no flag anybody has to clear.
- **Pictures** come through *Bring picture* (`store.bringPicture`, on `web.Fetcher.Picture`, see `Web.md`), are drawn again as JPEG in the child process, at most 2400 pixels, and are appended, never replacing. A busy site is asked again up to four times; what cannot be fetched is in `brought.failed` with why, until a person changes the pictures.
- **What the file does not say is said**: each option gets the listing's price, and how many there are is left for the person; Etsy lists no files of a download.
- **`store.etsyIncome {file, keep?}`** adds an orders file up by month and makes one draft of income in Billing a month (`i-etsy-2026-11`), before Etsy's fees and without the sales tax Etsy collected. No order, name or address is read out of the file.
- **`store.imports`** follows the last imports, the pictures got, left and failed, and what is worth a look.

Making a product again under the id of a deleted one now takes the Billing item that was kept, in place of being refused.

Not tried with a seller's real export: the columns are those Etsy's help and other tools' documentation name. Tested by `go test ./features/store/etsy ./features/web` and forge's `starter/crm` `TestStoreEtsy`, `TestStoreEtsyIncome`.

## Built in forge 74e-2: the shop helper

The 🛍️ **Shop helper** (`shopHelper`, `features/store/mode`, an editable built-in mode graph) helps a seller with their shop in the chat. It is chosen for a conversation begun on the Store app and offered everywhere. Its tools are the library app's: `findProducts`, `getProduct`, `lookAtPictures`, `proposeListing`, `draftProduct`, `compareFees`, `salesSummary`, `findOrder`. It has none that sets a price, puts something on sale or gives money back without the seller's own press.

- **Nothing is invented, and the prompt is not what sees to it.** *Check listing* (`store.checkListing`, `features/store/listing`) holds what a tool is about to keep against what the seller said in this conversation and what the product already says: care, safety, origin, material, promises, sizes, prices and counts, and weight. A question (*is it dishwasher safe?*) and a denial count as such, not as the claim. It knows words, not things: it cannot say that a claim is true, only that the seller never made it. A refusal names the claims, and the model leaves them out or asks.
- **Somebody else's listing is not copied**: ten words in a row from a message of 120 words or more are refused, unless the tool is told that the text is the seller's `own`, which the seller sees on the approval.
- Outside a chat (a graph, a client) there is no conversation to hold it to: `checked` is false and nothing is refused.
- **A better listing is a proposal** (`storeProposal`, its id the product's; `store.proposal.make`, `store.proposal.drop {parts?}`): title, description, tags and a line for each picture, never a price. `store.product` gives it as `proposal` beside what the product says now (`older` when the product changed since), and `better`, what would help a product that lacks nothing.
- **Pictures** (`lookAtPictures`): *Show product pictures* (`store.showPictures`) makes the first six at most 1024 pixels wide in the child process, and the agent graph `store-describePictures` says what each plainly shows. It has no tools, and says nothing of materials or sizes.
- **What is left of a sale** (`compareFees`, *Compare fees*, `features/store/fees`): exact arithmetic over a table of Etsy's and Stripe's fees for a seller in the United States, each with its source and the day it was read. From `ReviewBy` on it says that the fees may be out of date: read the sources again, change what changed and move both dates.
- **A tool's reason goes in `error`**: an installed app's tool gives the model its result without `summary`, which is the line on the chat's card. `draftProduct` and `refund` said why they refused only there; they now give both.

Not tried with a real model. Tested by `go test ./features/store/listing ./features/store/fees ./features/store/mode` and forge's `starter/crm` `TestStoreHelper`, `TestStoreAppHelper`.

## Changed in forge 74f-1: the whole of it, tried hard

- **An order with a print and a lesson** sends the print; the lesson is done by itself, later. `store.orders` and `store.order` say `next: send` while something is to be posted and `serve` when only services are left, and give `parcel` (something was posted already) and `sentTimes` (what `store.order.send` expects).
- **Only what is posted counts toward free postage**, in the cart and in the order.
- **Many buyers at once**: a command that others keep getting in front of is sent up to twelve times, and a buyer who still loses is told to try again, never how the records are numbered. Fifty people paying at the same moment for ten prints make ten orders; forty are told that it has just sold out, before anything is charged.
- **A draft is never named**: putting a draft service with a time into a cart by its id led to its page's address; it is *not found* now.
- **What stands between a shop and a stranger**, tried for every route by forge's `TestStoreLocked`, which fails for a new route until it is tried too:
  - every form refuses another site's request (`Origin`, `Sec-Fetch-Site`) and more than 32 KB;
  - an order's address is 130 random bits and a download's 256; either works only in its own tenant, spelled exactly, and says nothing to search engines, caches or the pages it links to;
  - a download asks the order again each time, so a refund ends it at once;
  - an old address of the shop leads only to its new one, whatever is written after it;
  - Stripe's events prove themselves by their signature, and an order is paid by the session read back from Stripe;
  - limits count a visitor by the address the server's own proxy saw (`rest.Visitor`), below.
- **What a limit cannot stop**: somebody with many addresses can hold stock they never pay for, for 32 minutes at a time. A shop that meets this can stop counting the stock of what it can make again.

**Who a visitor is** (`features/rest/Router.go`, every public page of the server): `X-Forwarded-For` is believed only from a proxy on the server's own machine or private network. Until this part anybody could write a new address into each request and never meet a limit, and all of a form's visitors behind the proxy shared one limit. Whoever counts visitors uses `rest.Visitor(c)`, which takes an IPv6 network as one visitor.

## Changed in forge 74g-1: paying in the shop's own page

With a publishable key on Billing's Stripe connection ([Payments.md](Payments.md) › *Changed in forge 74g-1*) *Checkout* leads to `GET /o/<order>/pay` (`store/public/pay.go`, drawn by `storehtml.PayPage`), Stripe's form in a page of the shop. It asks Stripe for what opens the form each time it is loaded, so a reload works and nothing of it is kept, and leads to the order once that is paid or let go. `POST` to the same address, *Pay on Stripe's own page*, is for a browser that does not open the form: the order is let go, its goods come back, a cookie (`shop_pay`) remembers it for an hour, and the same cart is paid on Stripe's page. Only the browser that made the order can do that.

This is the one page of the shop that may run anybody else's script. Its policy (`payPolicy`) names Stripe's addresses and the hash of the page's own script (`storehtml.PayScriptHash`), which is the same for every order: what differs is in attributes, never in the script.

## Changed in forge 74g-2: a sandbox beside the live shop

A shop has two sides. The **sandbox** is where products are made and changed and where orders are tried with test cards, on a Stripe connection of its own; the **live** shop is what buyers see. *Go Live* carries what is on sale in the sandbox to the live shop.

**One field decides**: `shop` on `storeProduct`, `storeOrder` and `storeAddress` is `main` for live, as it always was, and `sandbox` for the other side. Collections, the front page, the look, policies, postage and tax are one for both, since the shop's record (`storeShop`, `main`) is one. That record gains `sandboxConnection`, `sandboxOrders` (order numbers of the sandbox's own), `sandboxKey` and `goLive {at, by, n}`.

**Every product starts in the sandbox**, whoever makes it: `store.product.save` for an id that does not exist writes `shop: sandbox`, so the Etsy import, the shop helper and an idea made into a product need to know nothing about it.

**What Go Live does.** `store.shop.goLive` only counts the press (a person's, never a tool's or an agent's). `store-onGoLive` starts `store-goLive`, which starts one keyed `store-carry` job for each product that differs, and each sends `store.product.carry`, one commit with the product, its variants, Billing's items, pictures, files and address. One product that cannot be carried holds up no other. Pressing twice changes nothing twice:

- The live product's id is `live-<sandbox id>`, a variant's `live-<sandbox id>-<n>`, a file's `live-<file id>`. `source` and a file's `from` name where it came from.
- `carried {as, at, files}` keeps what the sandbox's product was then, as one text, which is how `store.changes` knows what differs, and which copies of pictures and files are there already, so only new ones are copied (*Copy files*, of any size the field takes: [Records.md](Records.md) › *Changed in forge 74g-2*).
- A live product sorts by `place`, the sandbox's rank written so that it sorts the same.
- What was taken off sale in the sandbox is hidden live, with `hid`, and comes back with it. One that a person hid live stays hidden.

**What belongs to the live shop**: how many there are, whether something is sold out or hidden, licence keys, and orders. The first carry takes the sandbox's stock, since that is what the seller typed; later ones leave the live count alone. Keys are never carried: one tried in the sandbox must not reach a real buyer, so a product sold with keys is sold out live until it is given keys there, and `store.changes`' `waiting` names it. Words, prices, pictures and files of a live product are refused everywhere but in the sandbox.

**Which side somebody looks at** is their own (`storeSide`, `store.side.set`, on their own user id): what they chose, else the live shop once anything went live, else the sandbox. Queries take `shop` and say `side`; without it they give the side the caller looks at.

**The sandbox's public address** is the shop's with a key nobody can guess, `/s/<tenant>/<slug>~<key>`, made once by a trigger. It is open whether or not the live shop is, for whoever is given it; every page says *Sandbox* in its lower right corner, is kept out of search engines and caches, and counts no visits.

**Nothing pretended reaches anything real.** An order of the sandbox is paid on `sandboxConnection`, which `fn-store-connectSandbox` refuses when Stripe says its keys are live. It makes no journal entry and no Billing taking, CRM contact, consent, touch in Go to market or booked time, and the rest of a deposit cannot be invoiced. Its mail, receipt and notifications say *Sandbox*. Orders do not count the sandbox's stock down, since trying is not selling. `TestStoreSandbox`.

**For later parts**: read products and orders with a `shop`, never all of them; a new effect of a paid order asks whether `shop` is `main` first; give a product a new field and it is carried only when `store.product.carry` and the text in `carried.as` know it.

## Built in forge 28n-5: times without Go to market

Built 2026-12-28. A service somebody chooses a time for can take its times from a person's booking link in Calendar (`Calendar.md` › *Built in forge 28n-5*), so a shop needs no Go to market app.

- **`storeProduct.bookingPage`** and an order line's **`time.page`** are `calendar:<calBookingPage id>` for such a link, and the plain id of a `gtmBookingPage` otherwise, so products made before stay as they are. In Go, `public/source.go` is the one place that tells them apart: ask a `source` for its times, a hold, a booking or a move, never either app directly.
- **The Store keeps these times itself**: the checkout holds them, `store-onTimes` books them once the order is paid (booking `shop-<order number>-<line>`) and calls them off with it, and `store-onBooking` tells the order what became of a booking, whoever changed it. The order's id opens the buyer's page, so it is never part of a booking's id.
- **`store.order.timed`** takes `of: "calendar"`, and does not believe a `lost` for such a time that comes without it, which a Go to market app from before this would send.
- Everything else is as for the other times: the 65 minutes' hold, the notice, the money back by itself, the deposit, another time when a payment comes too late.

Tested by `go test ./features/store/...` and forge's `starter/crm` `TestStoreOwnTimes`, in a tenant with no Go to market app.

## Changed in forge 099-125: *Orders* in My day

`store.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): for whoever runs the shop, orders of the live shop: a payment the buyer's bank asks about (due when Stripe wants the answer), something to look at, things to send or get ready, services on their day.
