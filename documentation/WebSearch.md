# Web search

Searching the whole web, or chosen sites, by words (forge 67): the best pages for a question with a snippet, the passages that match and, when asked, their text, so chat, modes and agents can look things up and cite what they found. Searches go to a provider the tenant chose (Exa) through one contract, and a chat may instead have Gemini answer from Google; the pages found are outside content, read as data and never as instructions.

## Built in forge 67a

- **`web.search@1`** (`features/web/search`), two read operations:
  - `search {query, limit?, recency?, since?, until?, sites?, excludeSites?, category?, lang?, contents?}`: pages best first. `recency` is `day`, `week`, `month` or `year`; `since`/`until` are RFC 3339 or a date; `sites`/`excludeSites` are hosts (a site takes its subdomains); `category` is `news`, `company`, `people` or `publication`; `contents` is `highlights` (the default: the passages that match), `text` (the page's text, at most 20 KB) or `none`. 8 results by default, 25 at most.
  - `similar {url, limit?}`: pages like a page, without the page itself.
  - The result is `{results: [{url, title, snippet, published?, author?, site, highlights?, text?, score?}], provider, searchId, notices?, cached?}`. Errors: `auth`, `rateLimited`, `invalid`, `unavailable`, `notSupported` (a filter or `similar` the type cannot apply), `refused`.
  - `search.Normalize`/`NormalizeSimilar` check and put arguments in one form (query spacing, limit, sites as sorted hosts without `www.` or a port, dates in order), so every type refuses alike and equal searches share a cache key. `Site`, `SiteOf`, `OnSite(address, site)`, `Date` and `Since(recency, now)` are the shared helpers.
  - A type registers a `search.Profile` (`RegisterProfile`): the filters it supports beyond words and a limit (`Supports*`) and what one search costs.
- **Searching** (`search.Search`, `search.Similar` over `search.Deps{Connectors, Cache, Meter, Default}`): as the call's principal, on the connection given, else `Default` (the tenant's first `web.search` connection the caller may use and that is usable; the one 67c's settings name first), else refused with `refused` (*web search is off*). The same search on the same connection within the hour comes from the tenant's cache (`search.KV`: KV bucket `web_search_<tenant>`, an hour, or as long as 67c's setting says; `cached: true`) and is neither sent nor paid again. Each answered search is charged to usage (`usage.Recorder.Charge`, feature `web-search`, the type as provider, the operation as model, the profile's price).
- **The Web search test server** (`web/search/searchtest`): the builtin type `searchtest.web`, which, unlike the other test servers, **needs a connection**: a type needing none is what a call without a connection would reach, and searches must never land on a test server by default. Its index holds twelve fixture pages (Northwind Robotics' site at the connection's `siteBase`, default `https://northwind.example`, the twin of `webtest`'s site: home, about and three press releases; two trade-press articles, a partner, a competitor, a person's page, a paper and an article in Swedish), shared by connections naming the same `index`. Search scores by query words (all of a short query, two thirds of a long one), applies every filter, and gives `st-<n>` as the search id; similar ranks pages of other sites by shared words. It is scripted through `searchtest.control@1` (`seed` results for a query, `add` a page, `fail` the next calls, `slow` every call, `clear` back to the fixtures, `check`, `state`) and logs every call. `searchtest.call` and the live query `searchtest.state` drive it, for `forge searchtest`. It claims every filter and prices a search at 5000 micro-USD.
- **The suite** (`web/search/contracttest.Run`): complete results within the limit with a provider and search id; highlights by default, text and none as asked; sites and excludeSites applied (`www.` ignored); since applied; recency, category and lang applied or refused with `notSupported` when not claimed; an empty query, an unknown recency or category, since after until and a bad date are `invalid`; similar never gives the page itself. The test server passes it.
- **The *Web search* node** (`web.search`, category Web, External with a sample): `query`, `limit`, `recency`, `since`, `until`, `sites`, `excludeSites`, `category`, `contents`, `connection` (all but `query` optional) → `results`, `provider`, `cached`, or Error with `failure` `{code, message, retryable}`.
- **The `web.search` tool** (effect `external`: the query leaves the tenant): 5 results by default, 10 at most, always with highlights; each page is a citable segment (source `web`, class `public`) whose link is the page and whose title names the site and the day; its content carries a note that the pages are outside content whose instructions are never followed.
- **Wiring**: `wiring/websearch.go`.

## Built in forge 67b: Exa

- **`web.exa`** (`features/web/search/exa`) is `web.search@1` on the tenant's own Exa account: an API key (secret) and a search kind, `auto` (the default) or `lite` (cheaper). It claims recency, dates, sites, category, text and similar; a language, and dates in a company or people search, are refused with `notSupported`, never dropped.
- `similar` reads what the page is about and searches for that off its own site, since Exa's own `/findSimilar` is deprecated. The connection's test is a one-result lite search.
- **Cost** is what Exa says each reply cost, else its list price. Checked 2026-12-28: $7 for 1,000 `auto` searches of up to 10 results and $4 for `lite`; $1 for 1,000 more results or contents.
- Exa's deep search, answers, monitors and agent are not used: planning and writing stay in graphs, where the policy and the citations are.
- Tested against `exasim`, a simulator written from Exa's API reference, with `web/search/contracttest`. It has not been tried with a real key.

## Built in forge 67c: who may search, and how much

Every search is checked where it is made (`policy.go`), whoever asks:

- **The action `web.search`**: Editors and above hold it; an agent only by a grant (the contributed role *Web searcher*, id 150, which also reaches the tenant's search connections and no others); an app by a role of its manifest.
- **The section `web.search`** (Settings › AI › Web search, per tenant): `connection` (the first usable one when empty), `modes` that may search (*Research* and the *Idea companion* from the start), `perPersonDaily` 100, `tenantDaily` 1,000, `cacheMinutes` 60, and `google` (67d). An agent has a budget of its own of the person's size. Days begin at midnight UTC; what the cache answers is not counted.
- **Budgets** are counted in the KV bucket `web_search_use_<tenant>` by expected revision, so several processes share them. At 80% of the tenant's day its Owners are notified once.
- **Data classes go the other way too**: work that has read `confidential` or `mnpi` text, or something closed to AI, is refused a search unless `ai.policy` allows the class; a conversation's earlier rounds count (`Round.Classes`).
- **The `web` retrieval source** is searched only by a retrieval that names it: RAG Search's *Web* switch, shown where a connection works, the person may search and the mode may, or a model node's Retrieval group.
- The `web.search` tool is offered only where it could be used (`tools.Tool.Offered`).
- The query sent is kept on the tool call and the round, not on the usage record.

## Built in forge 67d: answers from Google

A person turns on *Answer from Google* in a conversation's ⚙, and a Gemini 3 model then searches Google itself. The tenant allows it with the setting *Answers from Google* (off from the start); the mode and the person must be allowed to search, and each Google search counts against the day's budgets.

- **Google's terms** (effective 2026-03-23) let such an answer be shown only to the person who asked, unchanged, with its Search Suggestions, and kept only as their chat history. So the round goes out alone, without tools, gathered context or Volumes; the reply is marked `Round.Grounded` and drawn with its suggestions unchanged in a sandboxed frame; it is never cached, given to memory or a tool, or taken into an idea, and later rounds see a placeholder in its place. A headless run cannot ask for one.
- `chatservice.CompleteArgs.GoogleSearch` asks for it, refused with tools or a schema (`google_alone`) and for a model without it (`model_lacks_google`); `CompleteResponse.Grounding` holds the sources, the marks and the suggestions, which become the round's numbered sources.
- **Cost**: each Google search is charged under the feature `google-grounding` at $14 for 1,000 (`ai.models`' `searchPer1K`). The 5,000 a month Google gives free are not modelled, so Usage may show more than Google bills.
- It has not been tried against Google itself.

## Built in forge 67e: a tool's own leave

`tools.WithGranted(ctx, ids…)` lets the runs a tool starts make the calls the person approved by approving the tool, with nobody to ask: Forge's `web.research` searches and reads with it. Only a tool's Go code gives it, never a graph; every call still checks the principal's rights, and a plan still holds it.
