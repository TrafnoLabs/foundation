# The Store

The `store` library app (forge iteration 74, `backend/features/store/app`) is a small shop for things to download, things to post and services, sold on the seller's own Stripe account. It requires the `billing` library app: prices, currency, the Stripe connection and the books are Billing's. Forge's starter seeds it after Billing. Its pages, for buyers and for the shop's people, come with later parts.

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
