# Web pages

Reading public web pages: what company research (forge 63l) and later the Prospector (63i) use to learn about a company from its own website. Fetching outside pages goes through one contract, `web.pages@1`, and one type, `web.fetch`; nothing else in Axiom fetches a page a person or a model names.

## Built in forge 63l-1

### The contract and the type

`web.pages@1` (`features/web/Contract.go`) has four operations, all `effect: read`:

| Operation | Args | Result |
|---|---|---|
| `read` | `{url}` | the page read: `url`, `finalUrl` (after redirects), `status`, `fetchedAt`, `title`, `description`, `lang`, `published`, `modified`, `text`, `markdown`, `headings`, `links` (`{url, text, rel, area}`, area `nav`, `header`, `main`, `footer`), `feeds`, `meta` (`og`, `jsonld`), `truncated` |
| `discover` | `{site, limit?}` | the site's pages sorted by kind (`about`, `products`, `services`, `pricing`, `customers`, `press`, `news`, `blog`, `careers`, `contact`, `other`), its feeds and sitemaps |
| `feed` | `{url}` | an RSS 2.0, RSS 1.0 or Atom feed's `title`, `link` and `entries` (`{title, link, date, summary}`) |
| `check` | `{}` | that the type answers |

`web.fetch` is a builtin type with `noConnection`: it runs in process (`features/wiring/web.go`), and every call still goes over the connector bus.

`discover` reads the home page's links and the sitemaps robots.txt names (else `/sitemap.xml`, an index's children with news, press, post or page in their names first, at most four sitemaps). `web.Classify` sorts a page by the last path segment naming a kind (`/company/news` is news, `/newsroom/launch` a press *item*), else by its link text. Each kind keeps up to three section pages and the newest `limit` items. A sitemap page of no kind is dropped, since a site has many of those, and a page the home links to takes the date its sitemap gives.

### Fetching politely and safely

`web.Fetcher` (`Fetch.go`):

- **Addresses** (`Guard.go`): only `http` and `https` on ports 80 and 443, no user info, no `localhost`, `.local`, `.internal` or dotless names, no private or reserved IP literals (`web.Public`: loopback, private, link-local including `169.254.169.254`, CGNAT, the TEST-NETs, multicast, `240/4`, NAT64, 6to4, documentation ranges). The dialer resolves each name itself and refuses it when **any** of its addresses is not public, then dials the checked addresses in turn, and `net.Dialer.Control` checks again as the socket connects. Redirects are followed by hand, at most five, each checked the same way. There is no proxy. `FOUNDATION_WEB_ALLOW_HOSTS` (comma-separated `host` or `host:port`) lets development reach local test sites; never set it in production. `web.Transport(allow)` is the same dialer as an HTTP transport, on any port, for a client that is no page fetcher: a connection whose settings name its server uses it through `Connect.go` ([Connectors.md](Connectors.md) › *Changed in forge 099-184*); `web.Refused(err)` tells its refusal from another failure.
- **robots.txt** (`Robots.go`): the group naming `AxiomResearch`, else `*`; the longest match wins (Allow on a tie), with `*` and `$`; `Crawl-delay` up to 30 s widens the per-site gap. A missing file allows everything. A 401, 403, 429 or 5xx denies everything and is not cached, so a later read asks again. The user agent is `AxiomResearch/1 (+https://codeandcastles.com/bot)`.
- **Turns**: one request per site at a time, at least a second apart (`HostGap`), booked across processes in the tenant's KV by compare-and-set (`Store.Turn`). A wait of more than two minutes fails as `rateLimited`.
- **Size and types**: at most 2 MB of a page is kept (`truncated` says so). Only HTML, XML, feeds and plain text are read; a PDF or an image is `refused`.
- **Cache**: pages and robots.txt are kept a day in KV `web_<tenant>` (`web.KV`), so research run again tomorrow refetches, and two reads today fetch once.

Errors are connector codes: `refused` (robots.txt, a private address, a type that is not read), `notFound`, `rateLimited`, `unavailable` (retryable), `invalid`.

### Reading in a child

A page is a stranger's file, so it is parsed only in a child process of the server (`read.Child`, `FOUNDATION_WEB_CHILD`, checked first in `cli/main.go`), at most two at once, killed past 10 s or 256 MB (`features/web/read`). `read.HTML` keeps the main content (`<main>`, `role=main` or a lone `<article>`, else the body) without navigation, cookie banners, hidden elements, scripts or forms, as Markdown (headings, lists, tables, code, links, bold) and plain text, with the head's dates, Open Graph properties and JSON-LD of organizations, articles and products. `read.ParseFeed` and `read.ParseSitemap` read feeds and sitemaps.

### Nodes and the tool

- *Read web page* (`web.read`), *Find site pages* (`web.discover`, config `limit`) and *Read feed* (`web.feed`), category Web: External with samples, so sandbox runs stub them; a failure leaves by Error with `failure` `{code, message, retryable}`.
- The `web.read` tool (effect `external`): the page's title, description, date, text (24 KB) and first 60 links; its text is a citable segment (source `web`) whose `link` is the page, which chat opens in a new browser tab.

### Testing

`features/web/webtest` is the Web test site: Northwind Robotics' website (about, products, a newsroom of three dated press releases, an RSS feed, a sitemap) with traps (a path robots.txt forbids, a 3 MB page, a PDF, redirects to `169.254.169.254`, to `localhost` and in a loop). `go test ./features/web/...` covers the guard, robots.txt, the cache and turns, cutting and refusals, discover's kinds, the reader in a child (and a child that crashes or hangs) and the tool over the bus with the KV store. Forge's `forge webtest serve` runs the site for walks.

## Changed in forge 63m-1

- **`web.Fetcher.API`** reads one answer of a public JSON API for an adapter (Hacker News, `Community.md`) with the same address, redirect, robots.txt and per-site turn checks as a page, taking only `application/json`, never caching (an API's lists change by the minute) and keeping up to 8 MB (`MaxAPI`; a longer answer is `unavailable` rather than cut). `Fetch` still refuses JSON.
- **`read.KindFragments`**: the reader takes a JSON array of up to 500 short HTML snippets (a forum's posts) and gives each as plain text (paragraphs and line breaks on their own lines, scripts and styles dropped, entities decoded) with its absolute `http(s)` links, in the child like a page.
- **`discover` sorts a kind `team`** (team, people, leadership, management, founders, board pages), which `about` no longer takes, for 63m-3's decision makers.

## Changed in forge 74e-1

`Fetcher.Picture(ctx, tenant, url)` fetches one picture (JPEG, PNG, WebP or GIF, at most 15 MB) with the same guard on every address and redirect, and a shorter turn per site (0.3 s). It does not ask robots.txt, since it is only for addresses a person gave of their own pictures, one at a time, such as those in their Etsy export: never use it for a page's pictures or an address a model chose. Whatever it returns is a stranger's file: draw it again with `text/picture` in its child process before keeping it.

## Changed in forge 099-086: profiles

- **`features/web/social`** is pure: `Recognize(address)` gives the profile an address is, in one form per network (LinkedIn, X, GitHub, Hacker News, Bluesky, Mastodon, Facebook, Instagram, YouTube, TikTok); share links, posts and searches are none, and a repository gives its owner. `Company` and `Person` pick from one page the profiles that are the company's own, or one person's: those in its structured data (`sameAs`) first, then links whose handle, words or surroundings fit the name. A site maker's link, a colleague's, or two that fit equally give none. Nothing is guessed and no profile is read.
- The nodes ***Company's profiles*** (`web.companyProfiles`) and ***Person's profiles*** (`web.personProfiles`) run them on a read page; `have` carries what earlier pages gave, so a loop over pages keeps the best.
- A page's links to other hosts have **`near`**, the words around them (at most 300 characters), which the `web.read` tool leaves out.
- `webtest`: the site links its own `Profiles` and its leaders' (`People`), beside a share link and its makers' own; its newest release came out ten days ago whenever it is read.
