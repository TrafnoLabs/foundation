# AI services (embed + chat) and the hybrid search index

## Context
Foundation needs retrieval-augmented generation over the knowledge base, with chat on top of it. This document covers four things:
- **`ai`**: two provider-neutral services, `embedservice` (vector embeddings) and `chatservice` (chat completion), shaped so the OpenAI, Azure AI and Gemini APIs all fit. Gemini is the first provider.
- **`index`**: a feature that keeps every volume markdown file chunked, embedded and searchable. Its `Find` fuses vector similarity with BM25 keyword search.
- **`db`**: the relational database (SQLite through GORM by default) with TSID primary keys, migrated by `serve` at startup.
- **`scripts/build.sh` and `scripts/serve.sh`**: `build.sh` is the one entry point for builds, tests and vets (pure Go, `CGO_ENABLED=0`, since lancedb-go v0.2.0). `serve.sh` rebuilds and restarts the server on every Go change.

Chat in the UI is planned in [ChatCompletion.md](ChatCompletion.md), and its memory system in [Chronicle.md](Chronicle.md).

Status: implemented.

## Storage at a glance

| What | Where | Why |
|---|---|---|
| Markdown files | the kb root (`--kb-root`, `~/.foundation/kb`) | unchanged: the volumes' own files |
| Chunk meta for each file | dotted sidecar `.<name>.md.index.json` next to the file | moves with the content and can be inspected by hand; dotted entries are never listed |
| Chunk text, embeddings, BM25 index | LanceDB at `<data-dir>/lancedb` (`--data-dir`, `~/.foundation`), table `chunks` | vector search and full-text search in one store |
| Relational data | SQLite at `<data-dir>/foundation.db` (`--db`), via GORM | features' tables (the first are Chat's) |
| File-change notifications | in-process `events.Bus[volumeservice.FileEvent]` | no broker is needed in a single process |

**NATS is not used yet.** Nothing needs a KV or object store beyond the above. An embedded NATS server (core pub/sub in place of the in-process bus, plus JetStream KV/Object Store) comes in when services run as separate processes, as in the thin-client deployment. The `FileEvents` type is the one place that would change.

## `ai` feature: `backend/features/ai/`

### Provider-neutral services
Both services follow the CLAUDE.md service layout. The provider is passed in with `impl.WithProvider` and implements a small `Provider` interface declared next to each service. Errors carry an HTTP status through `providers.Error` (`features/ai/providers/Error.go`):
- 400: bad input
- 429: rate limited
- 502: any other upstream failure
- 503: no provider or no API key, or the provider rejected our key
- 504: timeout

**`embedservice`** (`/api/v1/ai/embed`, `/api/v1/ai/embed/describe`)
- `Embed{Texts, Purpose, Title, Model}` returns one **unit-length** vector per text, plus the model, the dimensions and token usage.
- Texts are batched to the provider's limit (`MaxBatch`; 100 for Gemini).
- `Purpose` is `document` (the default) or `query`. Gemini maps it to the `RETRIEVAL_DOCUMENT`/`RETRIEVAL_QUERY` task types, Cohere-style APIs have the same notion, and OpenAI and Azure OpenAI ignore it. `Title` is the source document's name, which Gemini uses with `RETRIEVAL_DOCUMENT`.
- `Describe` reports the default model, its dimensions and the batch size. The index records these in each sidecar, so a model change re-embeds everything.

**`chatservice`** (`/api/v1/ai/chat/complete`, `/api/v1/ai/chat/stream`)
- `Complete{Model, System, Messages, Temperature, MaxTokens, JSONSchema}` returns the assistant `Message`, the finish reason (`stop`, `length`, `safety`, ...) and usage.
  - `System` stays apart from `Messages`, which hold only `user`/`assistant` roles and must end with the user. That maps cleanly onto Gemini's `systemInstruction`, OpenAI's and Azure's system message, and Anthropic's `system`.
  - `JSONSchema` asks for structured JSON output. Chronicle's stage 1 depends on it.
- `Stream` is the CLAUDE.md async pattern: `StreamRequest{Deltas <-chan Delta, Response chan *CompleteResponse}`. Over REST it is Server-Sent Events: a `delta` event `{text}` for each piece, then `done` (a `CompleteResponse`) or `error` `{code, message}`. A request that fails before generation starts gets a plain JSON error with its status.

### Gemini provider: `providers/gemini/`
- Built on `google.golang.org/genai` (Gemini API backend).
- One `Provider` type implements both provider interfaces.
- The key comes from Settings (AI › Providers, stored encrypted since slice 2; see [Configuration.md](Configuration.md#built-in-slice-2)). `--gemini-api-key` or `$GEMINI_API_KEY` wins over the stored key. Without any key, `serve` still runs and every AI call fails with 503.
- Defaults (each a `serve` flag):

  | Flag | Default | Notes |
  |---|---|---|
  | `--embed-model` | `gemini-embedding-001` | |
  | `--embed-dims` | `768` | the size asked of a model whose catalog entry names none; sent to Gemini as `outputDimensionality`. Gemini normalizes only at its native 3072, so the provider L2-normalizes smaller vectors |
  | `--chat-model` | `gemini-3.8-flash` | |

- Chat maps `assistant` to Gemini's `model` role. `JSONSchema` becomes `responseMimeType: application/json` plus `responseJsonSchema`.
- **Configuration**: these flags become bootstrap fallbacks once the `config` feature exists. The API key, the model catalog with its pricing, the chat levels and the embed model then live in configuration sections (`ai.providers`, `ai.models`, `ai.chat.levels`, `ai.embed`; see [Configuration.md](Configuration.md)). Every provider call is recorded with its tokens and cost ([Usage.md](Usage.md)).
- **Adding a provider** (OpenAI, Azure AI) is a new `providers/<name>/` implementing the same two interfaces, selected in `serve.go`. Nothing else changes.

### Thinking on Gemini 3
Gemini 3 models think in levels (`thinkingLevel`) and refuse a `thinkingBudget` of 0 with a bare 400 *Request contains an invalid argument*. The provider (`thinking` in `gemini/Provider.go`) sends a level's budget of 0 to a Gemini 3 model as its least thinking, `MINIMAL` on Flash models and `LOW` on the others; Gemini 1 and 2 models, and every other budget (-1 included), keep the budget.

## `index` feature: `backend/features/index/`

### Change notification
- `volumeservice.FileEvents` is an in-process bus (`features/events/Bus.go`). Delivery is synchronous, so subscribers must not block.
- `collabservice` publishes `FileChanged` after each successful save, and `volumeservice.CreateFile` publishes `FileCreated`. The index subscribes and **debounces** each file (`WithDebounce`, default 5s): collab autosaves every second while someone types, and only the settled text is worth embedding.
- One worker goroutine indexes files one at a time.
- At startup `CreateService` runs `Reindex`, which queues every volume `.md` whose sidecar is missing or stale. That covers edits made while the server was down or outside the app. It also deletes the chunks and sidecars of files that no longer exist.

### Chunking: heading-anchored (`impl/chunker.go`)
1. The file is split into **sections at ATX headings** (`#`–`######`, ignoring fenced code). A section's heading is its heading path, e.g. `Guide > Install`. A section under 256 bytes merges into the next one.
2. Each section is windowed into chunks of **at most 4096 bytes with 512 bytes of overlap** (`WithChunkSize`, `WithOverlap`). A cut falls after the last blank line, else the last newline, else the last space in the second half of the window, and always on a UTF-8 boundary. The overlap's start moves forward to the next line or word.

Why sections: fixed 4 KB windows over the whole file would shift every later chunk after a single insertion, so one typo would re-embed the whole document. Chunks never cross a heading, so an edit only changes the chunks of its own section (`TestChunkEditStaysInSection`).

### Sidecar meta (`indexservice/Meta.go`)
`note.md` gets `.note.md.index.json`, written atomically through a dotted temp file:

```json
{
  "version": 1,
  "model": "gemini-embedding-001",
  "dimensions": 768,
  "fileHash": "…",
  "indexedAt": "2026-10-22T15:04:05Z",
  "chunks": [
    { "hash": "…", "start": 0, "end": 3921, "startLine": 1, "endLine": 58,
      "heading": "Guide > Install", "head": "# Install\n\nRun the installer…", "tail": "…and restart." }
  ]
}
```

- **`hash`** is the first 128 bits of the chunk text's SHA-256 (CRC32 collides too easily at knowledge-base scale). A chunk whose hash is unchanged keeps its embedding: vectors are reused from LanceDB by hash, and only new texts go to the embed service. `fileHash` short-circuits a file that has not changed at all.
- **Version, model or dimensions** that differ invalidate every chunk.
- **Markers** come in both forms:
  - `start`/`end` (UTF-8 byte offsets) and `startLine`/`endLine` jump straight to the chunk while the file is unchanged since it was indexed.
  - `head`/`tail`, the first and last 48 characters of the trimmed chunk (exact substrings), find it again after the file has drifted. The frontend must convert byte offsets to string indices, for example with `TextEncoder`, or simply search for `head`.
- The sidecar is written **last**, after LanceDB, so a failure part way leaves it stale and the file is redone next time.

### LanceDB store (`store/lancestore/`)
- Each embedding model has its own table (*Changed in forge 099-073*), `chunks_<dimensions>_<model>`, with the columns:

  | Column | Type | Notes |
  |---|---|---|
  | `volume_id` | string | JSON query results cannot carry a 64-bit TSID as a number |
  | `path` | string | relative to the kb root, `/`-separated, with its extension |
  | `ordinal` | int32 | |
  | `hash` | string | |
  | `text` | string | |
  | `vector` | `fixed_size_list<float32>[dims]` | |

- `Replace(path, chunks)` deletes the file's rows and adds the new ones.
- **Vector search** uses LanceDB's default L2. The vectors are unit length, so L2 order equals cosine order.
- **BM25 keyword search** uses LanceDB's native FTS index on `text` (English, stemming, no positions).
  - The index is created once the table has rows; LanceDB cannot build one on an empty table.
  - After writes, a debounced (10s) `Optimize` folds new rows into the index. LanceDB also searches rows that are not yet indexed.
- **lancedb-go version:** v0.2.0 (2026-11-30), the first official release with FTS, is pure Go: it loads LanceDB's published native library (`lancedb-c`) with purego from a companion module go.mod requires (`go.lancedb.io/lancedb-go/artifacts/<target>`, about 90 MB each in the module cache; only the build's own target is linked). The first `Connect` extracts it into the user cache directory, or `$LANCEDB_C_CACHE_DIR` (the serve units set it under `/var/cache/axiom`); `$LANCEDB_C_LIBRARY_PATH` names a library file instead. It needs glibc 2.35+ and drops Intel macOS. The legacy `ITable.Select` refuses FTS, so the keyword searches call `contracts.ITableQueryV2.SelectV2`; index creation and `Optimize` are on `ITableIndexManagement` and `ITableOptimize`. Predicates use the SDK SQL dialect: single quotes for strings, which `quote` already writes. (Until forge's release fix, go.mod pinned a `main` commit and `build.sh` compiled the library from Rust.)

### `Find`: weighted Reciprocal Rank Fusion (`impl/Find.go`, `impl/fuse.go`)
Since slice 5 the fusion itself is `features/retrieval/fuse`, shared with the retrieval engine ([ContextRetrieval.md](ContextRetrieval.md#built-in-slice-5)); `impl/fuse.go` only groups chunks into documents. Search results (`indexservice.Match`) now carry each chunk's `Hash`.

Inputs:
- `query`
- `weight` ∈ [0, 1]: the vector search's share, with keyword search getting `1 - weight`
- `count`: at most 100 documents, default 10
- optional `volumeIds`

1. Fetch `K = max(5·count, 50)` candidate chunks from each search: vector search on the query embedded with `purpose=query`, and BM25. With `weight = 1` the keyword search is skipped, and with `weight = 0` the vector search and its embed call are skipped.
2. Score each chunk as `weight/(60 + vectorRank) + (1 − weight)/(60 + keywordRank)`. A search that missed the chunk adds 0.
3. Group by document. A document scores its best chunk and carries its top 3 chunks. Return the best `count` documents.

The response is `hits[]` of `{volumeId, path, type, score, chunks[]}`. Each chunk has the sidecar markers, a ~240-character snippet around the first query term, its fused score and both ranks.

Why not take `weight·count` results from one search and the rest from the other: cosine distances and BM25 scores are on incomparable scales, so neither raw scores nor a split list can be merged meaningfully. RRF works on ranks, keeps `weight` as a dial between the two, and rewards chunks both searches agree on.

### REST
- `POST /api/v1/index/find`
- `POST /api/v1/index/files/index` indexes one file now, forcing it.
- `POST /api/v1/index/reindex` takes `{force}` and returns once the files are queued. It reindexes Chronicle entries and searchable records too, and needs `config.write` on `app`.
- `GET /api/v1/index/status`, with the same permission, gives the model in use and each part's `running`, `waiting` and `problem`.

Frontend clients: `src/services/Index.ts`, `Embed.ts` and `Chat.ts` (`Chat.stream` parses the SSE stream with `fetch`).

## Database: `backend/features/db/`
- `db.Model` is the base of every table:
  - `ID uint64` primary key, with `autoIncrement:false`. `BeforeCreate` assigns `features.NewTSID()` when the ID is zero; never use an auto-increment number.
  - `CreatedAt` and `UpdatedAt`.
- TSIDs stay below 2^63 until about 2165, so SQLite and Postgres signed BIGINTs hold them. In JSON they travel as strings, like every uint64.
- `db.Open(db.WithPath(...))` opens SQLite through `github.com/glebarez/sqlite` (pure Go, so no second C library in the CGO link), with WAL, `foreign_keys`, a busy timeout and transactions that take their turn to write when they begin (`_txlock=immediate`, forge 099-034), so one that reads and then writes waits instead of being refused; do not wrap plain reads in a transaction. Since forge 23d-5 a `postgres://` URL given to `WithPath` opens PostgreSQL instead (`gorm.io/driver/postgres` over pgx). Its password comes through `db.WithPassword`, never in the URL. A database that does not sort in the `C` collation is refused, because records' sort tokens compare bytes. `serve`'s `--db` and `--app-db` take such URLs, the password coming from Vault's `server/postgres-password` or `$FOUNDATION_DB_PASSWORD`. SQL that differs between the two dialects asks `db.Dialect(gdb)`: usage's time buckets are `to_char` on PostgreSQL. With `FOUNDATION_TEST_POSTGRES` set to a PostgreSQL URL, every SQLite path a test opens becomes a schema on that server named after the path, so a feature's tests run unchanged on PostgreSQL.
- `db.Migrate(gdb, models...)` runs `AutoMigrate`. `serve` calls it at startup before creating any service; each feature adds its models there.

## Scripts: `backend/scripts/`
- **`build.sh [-o out/cli] | --test [pkgs] | --vet [pkgs]`** builds `./cli` (or `./cmd/axiomd` for `-o …/axiomd`), tests or vets with `CGO_ENABLED=0`. Nothing native is compiled.
  - `third_party/` and `out/` are git-ignored.
- **`serve.sh [serve flags…]`**:
  1. Builds `out/cli` and starts `out/cli serve` in the background.
  2. Watches `backend/` with `inotifywait`, ignoring `out/`, `third_party/` and `.git`, for `*.go`, `go.mod` and `go.sum` changes. Without inotify-tools it polls every second.
  3. On a change it builds to `out/cli.next`. If that succeeds, it stops the server (SIGTERM, then a 5s grace period, during which `serve` shuts down cleanly and closes LanceDB), deletes `out/cli`, renames `out/cli.next` to `out/cli` and restarts. A failed build leaves the running server alone.

### Since slice 13
`POST /ai/chat/stream` is gone: streaming is the `ai.chat.stream` call on the live connection ([Live.md](Live.md)), with the same `delta` and `done` events, a failure ending the call with its status. `Chat.stream` keeps its signature.

### Changed in slice 43
Gemini's 503 (overloaded) and 429 (rate) are kept with their status and marked `providers.Error.Busy`, so their error code is `providers.BusyCode` (`provider_busy`) and the tool loop tries them again ([Tools.md › Changed in slice 43](Tools.md#changed-in-slice-43)). Before, an upstream 503 was reported as 502. A missing or wrong key stays 503, not busy.

### Changed after slice 43
For Forge's golden tests (part 6h, [forge GoldenTests.md](../../forge/documentation/GoldenTests.md)): `gemini.WithBaseURL(url)` sends the provider's calls to another address speaking the Gemini API, such as a test's stub server (`$GOOGLE_GEMINI_BASE_URL` still works without it), and `chatimpl.New(opts...)` makes a chat service apart from the `CreateService` singleton, for tests that run several stacks in one process.

## Verification
1. `cd backend && scripts/build.sh` produces `out/cli`. `scripts/build.sh --test` runs every test, including LanceDB's (`lancestore`) and the index service's (with in-memory fakes).
2. `GEMINI_API_KEY=… scripts/serve.sh`. On startup it migrates the database and queues existing volume files, and `.…md.index.json` sidecars appear.
3. `curl -XPOST localhost:8080/api/v1/ai/embed -d '{"texts":["hi"],"purpose":"query"}'` returns 768 dimensions. `…/ai/chat/complete` and `…/ai/chat/stream` reply (`curl -N` shows the SSE events).
4. Edit one section of a note in the Markdown Editor. About 5 seconds after the save, only that section's chunks change hash in the sidecar.
5. `POST /api/v1/index/find` with weights 1, 0.5 and 0 returns documents whose chunk markers point at the matching text.
6. Touch a `.go` file while `serve.sh` runs: it rebuilds, swaps the binary and restarts. With a syntax error, the old server keeps serving.

## Changed in forge 15b
- **`CompleteArgs.ModelRef`** names an `ai.models` id (a chat model) in place of the level's model; `Model` (the provider's id) still wins over it, and an unknown or embedding model fails with 400 `unknown_model`.
- **`CompleteArgs.ThinkingBudget`** wins over the level's; the level fills it only when nil. Temperature and max tokens already worked this way.

## Built in forge 64f-1
Model choice, part 1 (forge plan `064f-ModelChoice.md`): chat calls go to more than Gemini.

- **Providers.** `features/ai/providers/anthropic` speaks Anthropic's Messages API and `providers/openaicompat` the Chat Completions and Embeddings APIs, both on the HTTP API with the standard client (no SDK), returning `providers.Error` (`providers.FromStatus`: 429, 503 and Anthropic's 529 are busy, so `tools.Loop` retries them; a refused key is 503; 400, 404, 413 and 422 keep their status; the rest 502). One `openaicompat.Provider` is one endpoint with a flavor: `OpenAI` (api.openai.com by default, bearer key, `max_completion_tokens`, `reasoning_effort` and the `developer` role for o-series and GPT-5 models, which get no temperature), `Azure` (the `api-key` header, `?api-version=` when set, `{model}` in the base URL for a deployment's path) and `Local` (vLLM, Ollama, LM Studio: a key only when set, `max_tokens`).
- **Anthropic's rules by model**, read from the model's id (`version`): before 4.6 a thinking budget is `thinking.budget_tokens` (at least 1024, `max_tokens` raised above it); from 4.6 thinking is adaptive and a budget becomes `output_config.effort` (0 → `low`, ≤2048 `low`, ≤8192 `medium`, ≤32768 `high`, else `xhigh`; -1 the model's default); a temperature is sent only to a model before 4.7 that is not thinking; `tool_choice: any` only below Opus/Sonnet 5.5 and Fable/Mythos 5.1, the newer ones being asked for a call in the system text instead; a JSON reply is `output_config.format` with every object closed (`additionalProperties: false`); requests carry top-level `cache_control` (automatic prompt caching). A reply with thinking and tool calls rides whole on its first call's `Signature` (prefixed `anthropic-content:`; before forge 099-052 only its thinking, `anthropic-thinking:`, still read) and goes back exactly as it came, block by block; another provider's signature is left out. Usage: input counts cache reads and writes, cached the reads; cache writes are priced as input.
- **Thinking is bound to what came before it** (forge 099-052): the newest Claude models refuse an earlier thinking block (400, *bound to a different conversation*) once the system text, the tools or a message before it has changed. So nothing sent may change within a run: a tool added partway has `ToolSpec.Found` and is sent with `defer_loading: true`, and the `ToolResult` whose search found it names it in `Found`, sent as `tool_reference` blocks (Claude 4.5 and later; other providers ignore both and read `Result`). Should a block be refused all the same, the request is sent once more without any thinking and the refusal is logged as a warning: treat that warning as a defect. `anthropictest.Server.Thinks` has the stand-in refuse as the API does.
- **Call IDs.** `providers.WithCallIDs` gives every tool call and result an id from its place when the history came from a provider that gave none (Gemini), so a conversation can move between providers.
- **Routing.** `ChatInput.Provider` is the catalog's provider of the model: `chatservice` sets it from the level's or `ModelRef`'s model, and for a `Model` named by its own id from the first catalog entry with that id. `providers/route.Chat` sends each call to the provider by that id (empty is Gemini, the default); `route.Providers(gemini, settings, wrap)` is serve's router, each provider wrapped by `usage.ChatProvider` under its id, so usage is priced from `ai.models` per provider.
- **Settings.** `ai.providers` has `anthropic`, `openai`, `azure` (with `apiVersion`) and `local` beside `gemini`, each an API key (secret) and a base URL; the URL and API version are app and tenant settings only, so a user can set their own key but never send the server's calls elsewhere. `$ANTHROPIC_API_KEY` and `$OPENAI_API_KEY` win over stored keys, as `$GEMINI_API_KEY` does. A catalog model's `provider` is `gemini`, `anthropic`, `openai`, `azure` (the model is the deployment's name) or `local`. The default catalog adds Claude Haiku 5.5, Sonnet 5.5 and Opus 5.5; the levels still use Gemini.
- **Embeddings** stay Gemini's: `openaicompat.Provider.Embed` is built and tested, and choosing the embedding model is part 64f-3.
- **The contract.** `providers/contracttest.Run` is one contract every chat provider passes against a stand-in for its own API: text, streaming, a stopped stream, tool calls (whole and streamed) with the result paired back by id, calls without ids, a JSON reply, finish reasons, busy and other errors, and no key. The stand-ins are `anthropic/anthropictest`, `openaicompat/compattest` (also `/embeddings`) and `gemini/geminitest`, written from each API's reference and refusing what the API refuses (a result answering no call, empty text blocks), so they also serve a smoke test of `serve` without a key: set a provider's base URL to one.

## Built in forge 64f-2
Model choice, part 2 (forge plan `064f-ModelChoice.md`): which models may read which data.

- **Data classes.** `features/dataclass` orders `public` < `internal` < `confidential` < `mnpi`. A Volume's marker holds its `class` (empty is `internal`, `dataclass.Default`), set with `volumeservice.SetClass` (`POST /api/v1/kb/volumes/class {path, class}`, action `volume.classify`, class `admin`: a tenant's Owner and Administrators) and shown and changed in place in the Volumes editor; `ListFolder` gives each Volume's `class` and the listed folder's. `volumeservice.ClassOf(root, dir)` is the class of the Volume holding a folder.
- **What a run holds.** A `dataclass.Holder` on the context collects the classes of what a piece of work read: a chat round makes one (`conversationimpl.Send`) and every graph run ensures one (`engine.Run`), shared with the graphs it calls. `retrieval.Segment.Class` is a library chunk's Volume's (`indexsource`), and `retrieval.Hold(ctx, segments)` notes them where segments meet a model: `retrievalservice.Retrieve` (what it returns), `tools.Loop` (each tool result's segments), and both hosts' `AddContext`. Identical text found in two Volumes takes the more sensitive class. `features.Meta.Classes` (a `dataclass.Set`, its JSON the names) carries them on a call: `chatservice` and `embedservice` add what the context holds, and `services.Client` adds it to the `Svc-Meta` header, so a call over NATS is checked against the classes its caller's run holds.
- **Model terms.** Each `ai.models` entry has `terms {runsIn: vendorCloud | firmCloud | firmNetwork, retains, trains, region}` and the limits `noTools` and `noJSONSchema`; the default catalog's models run in their vendor's cloud and keep prompts for a while (abuse monitoring) without training on them. A call needing tools or a JSON Schema is refused for a model that lacks them before it is sent (400 `model_lacks_tools`, `model_lacks_json`).
- **The policy.** `ai.policy` (app and tenant scopes; `aisettings.Policy`, read with `aisettings.ReadPolicy`): `allowedModels` (catalog ids; empty is every model) and `rules`, one per class, `{class, models?, runsIn?, noRetention?, noTraining?, fallback?}`; `runsIn` is the least contained place allowed (`firmCloud` also allows `firmNetwork`). `chatservice` checks every call against the allowed models and the rule of each class it holds, most sensitive first (`Policy.Decide`): a refused model fails the call with 403 `model_not_allowed`, naming the class in its message, unless the refusing rule's `fallback` (a model of the same kind) is allowed, when the call goes there, `Meta.Fallback` says `<model> (<class>)` and the debug log says so. A model outside the catalog counts as running in a vendor's cloud, keeping and training. Embedding calls are checked the same way with no fallback (`Policy.Check`: another model's vectors would not match the index), given the catalog and policy by `embedimpl.WithConfig(reader, provider)`; the index's embedding of a file holds its Volume's class, so a policy that keeps a class from the embedding model makes that Volume keyword-only (forge 64f-3, below), and a run's query embedding refused that way falls back to keyword search (`VectorSkipped`).
- **Usage.** `usage.Record` has `Classes` (comma separated) and `Fallback`, also in the usage DTO.
- **Tests.** `providers/route` › `TestPolicyKeepsClassesFromModels` (an mnpi passage refuses a vendor-cloud model before anything is sent and is served by a local model in the firm's network; a confidential call carried in `Meta` falls back and its usage record says so; the limits), `aisettings` › `TestPolicyDecides`, `embedimpl` › `TestEmbedPolicy`, `volumeimpl` › `TestVolumeClass`, `dataclass`.

## Built in forge 64f-3
Model choice, part 3 (forge plan `064f-ModelChoice.md`): the embedding model from the catalog.

- **The setting.** `ai.embedding` (app scope; `aisettings.Embedding {model}`) names a catalog model of kind `embed` of any provider with embeddings: Gemini, OpenAI, Azure OpenAI or the firm's server (`local`). Empty, or a name that is not an embedding model of the catalog, is the server's default (`--embed-model`, Gemini). A catalog model's `dimensions` is the one size it makes (most models a firm runs); 0 means it makes the size it is asked, as Gemini and OpenAI's `text-embedding-3` do.
- **The router.** `route.Embedders(gemini, settings, route.Chosen(read), dims, wrap)` is the `embedservice.Provider` `serve` gives `embedimpl`: `EmbedModel()` is the chosen model with its `Provider` (a new field of `embedservice.ModelInfo`), and each call goes to the provider of `EmbedInput.Provider` (Gemini, or the `openaicompat` endpoint of `openai`, `azure` or `local`, with their `ai.providers` addresses and keys), each recorded by `usage.EmbedProvider` under its own name. A model that makes any size is asked for the stores' size (`--embed-dims`, `EmbedInput.Dimensions`); one of a fixed size is asked none, and has tables of its own size (*Changed in forge 099-073*). `openaicompat` scales vectors to unit length, as the stores' L2 search assumes. `embedimpl` checks the policy against the chosen model's provider.
- **Reindexing.** The index's sidecars record the model (`Meta.Model`), so a new model embeds every file again; Chronicle's stored hash is now `Entry.HashWith(model)` (`<hash>@<model>`, `Entry.Indexed()` for the DTO), so `Reindex` embeds every entry again. Both reindex at start and whenever `ai.embedding`, `ai.models`, `ai.policy` or `ai.providers` changes.
- **Keyword-only chunks.** The index's LanceDB table has an `embedded` column (`MetaVersion` 2, so every file is chunked and embedded once more after the upgrade): a chunk whose `Vector` is nil has a zero vector and `embedded = false`, found by keyword search alone (`VectorSearch` and `Vectors` read only embedded rows). When the policy refuses a file's embedding (403 `model_not_allowed`, its Volume's class), `IndexFile` stores all its chunks without vectors and marks the sidecar `keywordOnly`; such a file is stale at every reindex, so it is embedded once the policy or its Volume's class allows it. Chronicle entries already worked this way.
- **Not covered.** A tenant's own embedding model would need stores of its own size per tenant.
- **Tests.** `providers/route` › `TestEmbeddingModelFollowsTheSetting` (the default, the policy refusing mnpi on Gemini, the firm's model asked the stores' size, a fixed-size model asked none, a chat model ignored), `indeximpl` › `TestRefusedClassIsKeywordOnly`, `lancestore` › `TestKeywordOnlyChunks`, `chronicleimpl` › `TestNewEmbeddingModelReindexes`.

## Changed in forge 170j-10: keywords until embedded
A file whose text cannot be embedded yet is stored at once without the missing vectors, marked `keywordOnly` in its sidecar, so BM25 finds it; chunks embedded before keep their vectors. Before, nothing of it was stored.

- **No AI key for the server** (`provider_not_configured`): it waits for one. Setting a provider's key reindexes, and so does the next start. The global Volumes are embedded with the default tenant's key, as all background work is, so a tenant with only a key of its own searches them by keywords until the server has one.
- **The model was busy, limited or out of reach** (429, 502, 503, 504): the worker tries the file again after 1, 2, 4, 8, 16 and 32 minutes, then leaves it for its next change or the next reindex. `IndexFile` still answers with the failure.
- Test: `indexservice/impl` `TestKeywordsUntilEmbedded`.

## Built in forge 55f-2: pictures for a model
A user's message may show pictures (`chatservice.Message.Images`, `Image{MIME, Data}`): PNG, JPEG or WebP, at most four and 380 KB together in a call, so that the call still travels as one NATS message. `chatservice` refuses others with 400.

- **Providers.** Gemini, Anthropic and the OpenAI-compatible ones all send them; `providers/contracttest` checks each. A catalog model that cannot see has the limit `noImages` in `ai.models`, and a call with pictures is refused for it, or moved to the policy's fallback, as with `noTools`.
- **Graphs.** *Ask model* has the pin `pictures`. Only what a child process wrote belongs there (*Read receipt*), never a stranger's file as it came.
- **Cost.** The credits' estimate before a call counts each picture (`usage/Meter.go`), and `usage.capture` stores each picture's kind and size, never the picture.

## Changed in forge 099-073: a table per embedding model
Switching to a model that makes vectors of another size (Azure's `text-embedding-ada-002`, 1536) failed: the stores held `--embed-dims` (768) vectors. Two models of one size shared a table, so their vectors were compared with each other until every row was embedded again.

- **`features/db/lancetable`** names a table by its use, its dimensions and the model (`chunks_1536_text-embedding-ada-002`), for the index's chunks, Chronicle entries and searchable records. `lancetable.Tenants` opens the one of the model in use (`Current`, in `serve` `lancetable.InUse(embedService)`) at every call, so switching needs no restart. A new store of embeddings uses it, with a `Settle` once everything is embedded.
- **An upgrade embeds no Volume or Chronicle entry again**: a table from before (`chunks`) whose vectors have the model's size is copied with its index. It stays as it is, for a server that goes back a release: files indexed since have a sidecar of version 3, which the older release indexes again. After going back and forward again, use *Reindex everything*. Searchable records now keep the model beside their text's hash, so they are embedded once more at the first start.
- **Search answers during a reindex**: a new table starts with the rows of the one it follows, without their vectors, so keywords find everything at once, and meaning finds what is embedded already. A query vector of another size than the table's finds nothing rather than failing, so the keywords' ranking is used alone.
- **The old tables are dropped** (`Settle`) once a reindex has gone through, and only if its model is still the one in use; switching back embeds again.
- **Writing while the model changes**: a file, entry or record embedded by the old model is not stored in the new one's table; it is embedded again. While the settings cannot be read, `route.Chosen` keeps the last choice.
- **`indexservice.Reindex` reindexes everything search covers**: the Volumes, and the parts `serve` gives with `indeximpl.WithPart` (`chronicleservice.ReindexAll`, `search.Index.ReindexAll`), each one run at a time, tried again after 1, 2, 4… minutes while it fails, for what is still missing. `Force` embeds everything again, for a deployment whose model changed under the same name. It and the new `Status` need `config.write` on `app`; the REST route had no check of its own before.
- **Settings › AI › Embedding model** shows the model in use, each part's state and *Reindex everything* (`EmbeddingStatus.tsx`, on the new point `settings.sectionFooter`: something drawn under a section's form, its id the section's).
- **A model of one size needs its *Dimensions* in the catalog** (1536 for `text-embedding-ada-002`): it refuses to be asked for a size. A wrong number fails indexing with `dimension_mismatch`, whose message names the right one.
- **Tests.** `lancestore` › `TestSwitchingTheEmbeddingModel` (the upgrade, another size, another model of the same size, settling, back again), `records/search` › `TestSwitchingTheEmbeddingModel`, `chronicleimpl` › `TestReindexSettles`, `indeximpl` › `TestReindexEverything`, `TestReindexNeedsSettings`, `providers/route` › `TestChosenKeepsTheLastChoice`.

## Changed in forge 81c-1: closed to AI

A Volume may be **closed to AI** (`closed` in its marker, set by `volumeservice.SetClosed`, a service call with no tool), whatever its data class. Its class is then `dataclass.Closed`, above all others, and the model policy refuses it for every model, one's own server too, for chat, embeddings and images, with no fallback: `403 model_not_allowed`. It cannot be chosen as a class or allowed by a rule.

The policy is the last door. Before it:

- **The index** embeds nothing of it and drops the vectors it had; search finds it by its words alone.
- **Retrieval, `kb.*`, `docs.*`, `records.*` and `chronicle.*` tools** leave it out, or answer `dataclass.ErrClosed`, for whoever asks through a model. `retrievalservice` leaves it out unless a person searches for themselves (`Closed` in its arguments).
- **What is said around it**: the workbench snapshot and recent activity sent with a chat name nothing of it (`dataclass/things`: `things.Closed` tells whether something open, or done, is closed; `things.Of` what a tab shows).
- **A chat's own memory**: each round keeps what it drew on (`Round.Drew`: the tab the person came from, the Volumes and entries its passages were from, and what the rounds before it had drawn on), and a round that drew on something closed since is not sent as history. Opened again, it is.
- **Speech and image generation, and captured prompts**, refuse it or keep nothing.

A new way for text to reach a model goes through one of these, and gives its kind of place to `app/leak_test.go` in `features/manuscript`, which listens in the place of a provider.
