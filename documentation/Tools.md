# Tools: function calling for chat and agents

## Context
The chat composer's **Tools** switch ([ChatCompletion.md](ChatCompletion.md)) and Cognition's `Agent` node ([Cognition.md](Cognition.md)) both need the model to call functions: search the KB, read a file, update a Chronicle entry, write to a Nexus stream.

Built in slice 8: tool calling in `chatservice`, `tools.Loop`, the first server tools, confirmation cards, the client tools and their pause and resume, and the `Agent` node. MCP, web tools, tenant policies, the Nexus tools and the rest are in [plans/Tools.md](plans/Tools.md).

## Decisions
1. **The first tools**: all the candidates except Nexus's: `kb.search`, `kb.read`, `kb.createNote`, `kb.edit`, `chronicle.search`, `chronicle.getEntry`, `chronicle.updateEntry` and `time.now`, plus the client tools `workbench.getState`, `workbench.open` and `chat.askChoice`.
2. **Confirmation is per call**: each `write` or `external` call shows a card (*Approve*, *Deny*, *Always allow for this conversation*). Unattended runs with pre-approved write tools wait for background runs and RBAC policies.

Question 3 (citing tool results, built on its proposal) and question 4 (MCP) are open; see [plans/Tools.md](plans/Tools.md).

## Tool definition
Tools are a backend extension point, `tools.tool` (`tools.Tools`, [Contributors.md](Contributors.md)). A tool is a struct with function fields, like Cognition's node types:

```go
type Tool struct {
    extensions.Descriptor            // ID: the tool's name, e.g. kb.search
    Title       string               // the card's name, e.g. "Search Volumes"
    Description string               // for the model
    Input       json.RawMessage      // the arguments' JSON Schema
    Effect      Effect               // none | read | write | external | ui
    Location    Location             // server | client
    Wait        time.Duration        // client tools: how long to wait; WaitForUser waits for the user
    Run         func(call Call) (Result, error)
}
```

- **`name`**: dotted and stable, for example `kb.search` or `chronicle.updateEntry`. It is sent to the model with `.` as `_` (`kb_search`), which every provider allows.
- **`Effect`** drives confirmation. `none` and `read` run directly; `write` and `external` ask the user unless the conversation allows them. `ui` (client tools only) changes only what the user sees and runs directly.
- **Location**: `server`, or `client` for tools that run in the browser and return their result through `POST /conversation/answer` ([WorkbenchContext.md](WorkbenchContext.md)). The loop pauses for a client tool the same way it pauses for a confirmation.
- **`Call`**: the arguments (checked against `Input` first), plus the `ServiceArgs` (tenant and user) with `Meta` naming the round or run, and `Feature` set to `tool.<name>`.
- **`Result`**: `Content`, a JSON object for the model; `Summary`, one line of markdown for the card; and `Segments`, which make the result citable.
- **Per-call limits**: a timeout, and a maximum result size (a larger result is cut, with a note to the model), both in the `tools` section.

## Provider support
- **`chatservice`**:
  - `CompleteArgs` has `Tools []ToolSpec` and `ToolChoice` (`""` auto, `none`, `required`).
  - `Message` has assistant `ToolCalls` and a `tool` role carrying `Results`.
  - The response's `Message.ToolCalls` are the calls the model asked for. Tool calls are not streamed: each step's text streams, and its calls come whole at the end.
- **Provider mappings**:
  - Gemini: `FunctionDeclaration` (with `ParametersJsonSchema`), `FunctionCall` and `FunctionResponse`, with each call's thought signature sent back with it. Built.
  - The service stays provider-neutral.

## The tool loop
- **Where it lives**: one implementation, `tools.Loop`, run by chat's `Send` and by Cognition's `Agent` node.
  1. Call the model with the allowed tools.
  2. Run the returned calls. Consecutive calls that neither ask nor run in the browser run in parallel; the rest run one at a time.
  3. Append the results and repeat. The loop stops when the model answers without calls. After `maxSteps` steps with calls, the model is called once more with `ToolChoice: none` and must answer.
- **What it records**: every call is a `ToolCall` record (tool, arguments, effect, status, approval, summary, result, duration, citations), linked to the round or the Cognition run and node. It is stored when the call ends.

## Permissions and confirmation
- **The switch**: the composer's ⚙ **Tools** control turns tools off for a conversation. A mode or agent graph lists the tools it may use (the `Agent` node's `tools`).
- **Confirmation**: `write` and `external` calls pause the loop and show a confirmation card in the transcript, with the arguments rendered (an edit as the text it replaces and the text that replaces it). The choices are *Approve*, *Always allow here* (for the rest of the conversation) and *Deny*.
- **Policy**: the `tools` section's `disabled` list turns tools off for everyone (app or tenant scope).

## The first tools
| Tool | Effect | Backed by |
|---|---|---|
| `kb.search` | read | `retrievalservice.Retrieve` over the `library` source; cites its passages |
| `kb.read` | read | a Volume file, a line range (at most 400 lines) or, of a PDF, `pages` (`"14-16"`, forge 84b-3); cites what it read |
| `kb.createNote` | write | `volumeservice.CreateFile` with its content |
| `kb.edit` | write | find/replace edits through `collabservice.EditFile`: applied to the open document by its writer, else to the file |
| `sheets.read` | read | cells of a spreadsheet with their formulas (forge 80b-3, `Sheets.md`); cites what it read |
| `sheets.propose` | write | changes to cells, which wait in the sheet for a person; never asks, since it changes nothing |
| `chronicle.search` / `chronicle.getEntry` | read | `retrievalservice.Retrieve` over the `chronicle` source; `chronicleservice.Get` |
| `chronicle.updateEntry` | write | `chronicleservice.Update`, recording the round with the summaries it replaced |
| `time.now` | none | – |
| `workbench.getState`, `workbench.open`, `chat.askChoice` | read, ui, ui | client tools ([WorkbenchContext.md](WorkbenchContext.md)) |

## Built in slice 8
**Backend**
- **`chatservice`** (`features/ai/services/chatservice`): `ToolSpec`, `ToolCall` (with the provider's opaque `Signature`), `ToolResult`, the `tool` role and `ToolChoice`.
  - The last message may be the user's or tool results, and tool results must follow an assistant message with calls.
  - Gemini maps them as above. The usage debug capture keeps each message's calls and results, and the reply's calls.
- **`features/tools`**:
  - `Tool.go`: the point and the types.
  - `Args.go`: `CheckArgs`, a small JSON Schema check (types, required, enums, lengths, ranges) whose message tells the model what to correct; `Decode[T]`.
  - `Models.go`: the `ToolCall` table (tenanted and owned).
  - `Loop.go`: `Loop{DB, Chat}.Run(RunArgs)` returns an `Outcome` with the reply (every step's text, joined by a blank line), the calls, and one `Usage` per model call. A stopped or failed step keeps the text it streamed. A tool with no `Run`, or one that panics, fails its call, not the round.
- **The `Gate`** pauses a call. `Approve` waits for the user and `RunClient` for the browser.
  - Chat's gate lives in `conversationservice`: a call that pauses is registered (by round and call ID, with its owner) before its `tool` event is sent. `Answer` hands it the approval or result.
  - Approval has no timeout; it ends when the round is stopped, which denies the call. A client tool waits `clientTimeoutSeconds` (30), or until stopped for `chat.askChoice`.
  - The waiting calls are held in memory, so a round must be answered on the server that runs it.
  - A run without a gate (the `Agent` node) denies writes and has no client tools.
- **`tools/settings`** (`toolssettings`): the `tools` section (AI › Tools, app and tenant scope): `maxSteps` (8), `maxResultKB` (32), `timeoutSeconds` (30), `clientTimeoutSeconds` (30) and `disabled`.
- **`tools/context`** (`toolscontext`): the `tools` chat.contextProvider. It gathers nothing; its `enabled` setting (on by default) is the conversation's Tools switch, with its defaults section `chat.context.defaults.tools`.
- **`tools/builtin`** (`toolsbuiltin`): `time.now`.
- **`kb/tools`** (`kbtools`) and **`chronicle/tools`** (`chronicletools`): the first tools, each taking a function that returns its services (the late binding of `serve.go`).
  - **Paths** are relative to the knowledge base root with `/` (`veritas/notes.md`), as citations name them, and must lie inside a Volume.
  - **`kb.edit`**: each `find` must occur exactly once, so an edit never lands in the wrong place; edits apply in order.
    - `collabservice.EditFile` is Go-only (no route). While the file is open, it sends the room's writer a new `edit` control, and the browser applies the edits to the shared `Y.Text` (`editors/markdown/collab/edits.ts`) and answers `edited`; otherwise it edits the file atomically.
    - An empty room waiting to be dropped is dropped first.
  - **`volumeservice.CreateFile`** takes `Content`.
  - **`chronicleservice.UpdateArgs`** takes `RoundID`: the round is linked to the entry with the summaries before, so *Restore earlier summaries* and 🚫 flagging work for tool edits too.
- **Chat** (`conversationservice.Send`): the reply is always the loop; with no tools, that is one streamed call.
  - The tools offered are the server's and the browser's declared client tools, less `disabled`, while the switch is on. The system prompt gains a short *Tools* section.
  - **Citations from tools**: a result's segments are numbered after the round's context (a segment already cited keeps its number), stored as `RoundSegment`s, and sent in a new `sources` event.
  - The round's tokens and cost sum every step, each priced on its own.
  - *Always allow here* is stored on the conversation (`Conversation.AllowedTools`).
  - REST: the SSE stream gains `tool` events (a `ToolCall` each time its status changes: `running`, `awaiting`, `client`, then `done`, `failed`, `denied` or `timeout`); `POST /conversation/answer {roundId, callId, approval | result | error}`; `send` takes `clientTools`; `rounds` returns each round's `toolCalls`.
- **The `Agent` node** (`tools/nodes`, `toolsnodes`, `llm.agent`, category LLM): config `level` and `tools`, inputs `prompt` and `system`, outputs `reply` and `calls`.
  - With no tools listed it offers every tool that does not ask. A write listed by name is offered and denied, so the trace says why.
  - Its calls carry the run's `RunID` and `NodeID`, and `Meta.Feature` `agent`.

**Frontend**
- **The client**: `Conversation.ts` has `ToolCall`, `onTool`, `Conversations.answer` and `clientTools` on `send`.
- **`chat.clientTool`** (`editors/chat/points.ts`): `{ title, description, input, effect: 'read' | 'ui', run?(args, ctx), Card? }`. A tool with a `Card` waits for the user there instead of running. `ctx` is `{ registry, store, tabId }`.
- **`src/tools/`**: the ⚙ **Tools** switch, `workbench.getState`, `workbench.open` (a tab, a Volume file with lines, or a Chronicle entry), and `chat.askChoice` with its card (`AskChoiceCard`). `EditorRegistry.focus(tabId)` is new.
- **`ToolCallCard`** (`components/chat/`): one row per call, with its effect, title, summary or status, the citations it added, and its arguments and result behind the chevron.
  - A write awaiting approval shows its arguments in full, an edit as removed and added blocks, with *Approve*, *Always allow here* and *Deny*.
  - `useChatStream` runs client tools without a card and answers for them, and marks waiting calls stopped when the user stops. The transcript follows tool calls as it follows the reply.
- **Edits by a tool** (`'tool'` origin) do not count as the user's edits in the workbench context.

**Verification**
- **Tests**:
  - `tools/Loop_test.go`: the loop, argument checks, approval, always-allow, client calls and their timeout, citations, max steps, cut results, broken tools;
  - `tools/nodes`: the Agent;
  - `conversationservice/impl/Tools_test.go`: `Send` end to end with approval, a client call, citations, another user's answer refused, and the switch;
  - `collabservice`: `ApplyEdits` and `EditFile` on disk and through a writer.
- **In a browser**: seen in headless Chromium, light and dark, against a local stand-in for the Gemini API that calls tools. Flows checked:
  - search with its citation;
  - edit with the approval card, then approved;
  - *Ask you to choose*, answered;
  - `workbench.open` opening the file;
  - an edit while the file was open, applied live by its writer and saved;
  - a note denied.

  No browser errors.

### Decisions to review after seeing it
1. **One event and one answer.** A `tool` event per status change, and one `POST /conversation/answer` for approvals and client results. The plan had a `clientToolCall` event and `POST /ai/chat/rounds/:roundId/tool-results`.
2. **Client tools are declared with each message**, not once per session. The server accepts only `read` and `ui` effects and at most 20.
3. **Citing tool results** (Tools 3): built on its proposal, numbered after the context.
4. **`kb.search` and `chronicle.search` use retrieval** with one source, not `indexservice.Find`, so they get grounding, merging and citations.
5. **`kb.edit` is find/replace with a unique match**, through the open document's writer when there is one. `kb.read` returns at most 400 lines.
6. **The Tools switch is on by default.** It is a context provider with no `Gather`, so it has a ⚙ control and a defaults section for free.
7. **Approval waits until the round is stopped**, with no timeout.
8. **Past rounds are sent as their reply text only**: their tool calls and results are not replayed to the model.
9. **The cards sit above the reply text**, not between each step's text.
10. **`workbench.open` opens in Chat's tab set**, hiding the chat, as a citation click does.
11. **The Agent node leaves out writes** unless they are listed, and then denies them.

## Changed in slice 43
For Forge's Builder mode ([ChatCompletion.md › Built in slice 43](ChatCompletion.md#built-in-slice-43), forge 06g), closing the Backlog's *too few tool steps for building* and *no retry when the provider is busy*:
- **A busy provider is tried again.** `tools.Loop` tries a model call again, up to the `tools` section's `retries` (3), waiting `RetryWait(n)` (2, 4, 8… seconds) between tries, when its response's error code is `providers.BusyCode` (`provider_busy`): Gemini's 503 (overloaded) or 429 (rate), marked `providers.Error.Busy` by the provider, which keeps their status. A missing or wrong key (also 503) is not busy, and not tried again. A call that already streamed text is not tried again, so no text repeats; failed tries' usage is counted. `RunArgs.OnRetry(try, wait, status)` hears each retry (chat sends it as the `retry` event).
- **Steps per round in a mode**: a round in a `conversation.Mode` takes its `MaxSteps` (Forge's Builder: the `builder` section's, 60); the `tools` section's 8 apply to other rounds.
- **`Tool.Timeout`** replaces the `tools` section's `timeoutSeconds` for one tool: `forge.build` runs a whole agent graph (20 minutes).
- **The Agent node's steps**: its config's `maxSteps` and an optional `maxSteps` input pin (a positive number wins) replace the `tools` section's; the Builder agent graph wires the `builder` section's.
- Tests: `TestLoopRetriesABusyProviderInALongRound` (a round of 30 tool calls finishes, a 503 on two calls in its middle tried again; past the retries the round ends with the 503), and the Gemini provider's `TestWrapMarksBusy`.

### Decisions to review after seeing it
- **Three retries, 2, 4 and 8 seconds**, the same for 429 and 503, without reading Gemini's suggested delay. On a free key a 429 may need longer.
- **A failed round's tool calls are still not carried into the next** (the Backlog's other half): "go on" after a failure starts without them.

## Built in slice 44
Forge 06i: tools are chosen in graphs. A **tool set** (`ToolSet`, `[]tools.Spec{name, title, description, input, effect, source, graph, asks, summary, timeoutSeconds}`) travels on pins: *Tools* (`tools.select`: include and exclude by name or prefix, `noAsking`, an *Enabled* pin; from a joined set, else the server's tools the section leaves on and, in a chat round, the browser's), *Describe tool* (`tools.describe`: a template for one tool's description) and *Graph tool* (`tools.graph`: a tool whose name, description and argument schema are templates, run by a function or agent graph from `On call` with the arguments as inputs; its outputs are the result and `summary` a template over them and `args`). `toolsnodes.Resolve` turns a set into the tools a loop offers; *Stream reply* and the Agent take one. Forge's `forge.build` is a graph tool of the Builder mode. The Send prompt's *Tools* section moved into the mode graphs' templates.

## Changed in forge 7p-4
- **An agent run numbers its passages as a chat round does.** The Agent node's loop (`toolsnodes`, `citeInOrder`) numbers the segments every tool returns `[1]`, `[2]`, … across the run, so each passage in a call's result carries `cite`, and the model cites by number. Chat's round numbering is unchanged.
- **A passage names its source** (`source`: `library`, `chronicle`) beside `title`, `text`, `path`, `lines` and `entryId`, in chat and agent runs alike.
- A host keeps an agent's citations from its run's calls: Forge's Mail turns the numbers a draft cites into `{number, source, title, snippet, location}`, a chat round's citation shape ([forge MailApp.md › Built in part 7p-4](../../forge/documentation/MailApp.md#built-in-part-7p-4)). Agents searching Chronicle memory and the dials are planned in forge's [015-AgentEnhancements.md](../../forge/documentation/plans/archive/015-AgentEnhancements.md).
- Tests: `tools/nodes` `TestAgentCitesInOrder`; end to end, Forge's `starter/mail` `TestDraftsAndSending`.

## Changed in forge 15a
- **The Agent node's `retrieval` input** (json, optional): `{sources, lexicalSemantic, chronicleLibrary, topK, volumeIds}`, parsed by `retrieval.ParseOptions` and put on the run's context, so `kb.search` searches as an agent's record says ([ContextRetrieval.md › Changed in forge 15a](ContextRetrieval.md#changed-in-forge-15a)). Whose memory the `chronicle` source reads is the run's principal's (*Call graph*'s `memoryOf`), never this input's.
- **A run's numbered passages on its context** (`tools.Passages`, `tools.WithPassages`/`PassagesFrom`): the Agent node keeps every passage it numbers, and the tools it calls see them. **_Run passages_** (`tools.runPassages`, a pure node) gives them to a graph: `[{number, sourceId, key, title, entryId, volumeId, path, startLine, endLine}]`, empty outside an agent's run. Forge's `mail.send` reads them to refuse a draft that cites a person's private memory. Forge 15b may keep them on the run as segments.
- **`kb.search`'s passages** carry a chat segment's fields: `sourceId`, `key`, `volumeId`, `startLine`/`endLine`, `entryId` and the scores.

## Changed in forge 15b
Model calls carry their own settings, a run numbers its passages once across all its calls, and a chat mode can run as one step of another graph. Forge's side is [AgentsApp.md › Built in part 15b](../../forge/documentation/AgentsApp.md#built-in-part-15b).

- **Model settings on the model nodes** (`toolsnodes.ModelSettings`, `ModelProps`, `ModelPins`, `ModelSettingsOf`): *Ask model*, the *Agent* node, *Stream reply* and *Run mode* take `model` (an `ai.models` id), `temperature` (0 to 2), `maxOutputTokens` and `thinkingBudget` (-1 lets the model decide, 0 turns thinking off), each a config field and an optional pin. The pin wins, then the config, then the level fills what is left (`chatservice.CompleteArgs.ModelRef` and `ThinkingBudget` are new; see [AIChatEmbed.md › Changed in forge 15b](AIChatEmbed.md#changed-in-forge-15b)).
- **Ask model's `jsonSchema`** (config, a JSON Schema as text, or a pin): the reply is asked for as JSON and given parsed on a new `value` output (a ```json fence is tolerated); a reply that is not JSON leaves by *Failed*. Ask model also gives `usage`.
- **The Agent node's Retrieval group** (`rag` in its config: `preset`, `lexicalSemantic`, `chronicleLibrary`, `topK`, `sources`): how `kb.search` searches in this call, worked out by `toolsnodes.RetrievalOf` with `retrieval.Resolve` ([ContextRetrieval.md › Changed in forge 15b](ContextRetrieval.md#changed-in-forge-15b)); the `retrieval` pin now **narrows** it (its Volumes, its sources intersected), never widens it. An empty group and no pin search as before.
- **`usage`** names the model and the temperature used and prices by the node's model when it names one (`toolsnodes.UsageOf`).
- **One numbering per run**: `tools.Passages` lives in the run's `cognition.Scope` ([Cognition.md › Changed in forge 15b](Cognition.md#changed-in-forge-15b)), shared by the graphs it calls, so every Agent node and *Run mode* of an agent's run number on the same list. `Passages.Cite` is **chat's citer** (`tools.Cite`, which `conversationservice`'s round citer now calls too): a passage found again keeps its first number. `citeInOrder` is gone.
- ***Run passages*** also gives `segments`: the passages in a chat round's `RoundSegment` DTO shape (`{number, sourceId, key, title, snippet (400 bytes), location: {volumeId, path, startLine, endLine, entryId}}`), a `chronicle` passage without its snippet. Forge's `agents-execute` stores them on the run.
- **`retrieval.vote`** (`features/retrieval/tools`, `retrievaltools.Contribute(reg, db)`): a tool and the *Vote on segments* node, `{segments: [{sourceId, key}], verdict: up|down, key}`, counting a verdict as 👍/👎 on a round does, tenant-wide, **once per key** (`retrieval.VoteOnce`, the `segment_votes` table). It needs `retrieval.vote` (class write; an app principal holds it in its tenant), and counts nothing in a sandboxed or dry run.

## Changed in forge 26j-3b

- **Planning runs.** `tools.RunArgs.Plan` makes a run a plan: a call that would ask (`Tool.AsksFor`) is not made but held, with status `planned` and approval `planned`, and the model is told it is a step of its plan, made once the person confirms. `Plan` wins over `Allowed`, an agent's own roles and the gate. `conversation.CallHost.Plan` passes it to the reply's loop. The browser's `ToolCallStatus` and `ToolApproval` name it.
- **Run mode** (`chat.runMode`) takes a `mode` input, in place of its config's (a bot binding's modes), and `plan` (holds every write), and gives `planned`: the held calls, in order, as `{name, args}`. A second run without `plan` makes them, given the plan (Nexus's bot runs, `Nexus.md` › *Changed in forge 26j-3b*).
- **Tests**: `TestLoopPlansWrites` (an agent's allowed write held, the reply kept), and Nexus's `TestBotMentions` through Run mode.

## Changed in forge 26j-3c

- The **Agent node** (`llm.agent`) takes `plan`, as Run mode does: no write is made, and each is held with status `planned` in its `calls`. Nexus agents hold an outsider's request this way until a member approves it (`Nexus.md` › *Changed in forge 26j-3c*).

## Changed in forge 49b-2

- The **Agent node**'s `plan` may spare some tools: `planExcept` (a list; an entry ending in `.` covers every tool it starts, `assignments.`) names the tools a planned run still calls, so an assignment's agent keeps its own bookkeeping tools while its writes are held (`tools.RunArgs.PlanExcept`, `tools.PlanExempt`; `Assignments.md` › *Built in forge 49b-2*).

## Built in forge 26j-2: `tools.list`

The live query `tools.list {search?}` (`toolsnodes`, action `ui.read`) gives the server tools the subscriber's agents may be given, `{tools: [{id, title, description, effect}]}` sorted by id: the built-in ones and the tenant's installed apps' (`tools.Available`), client tools left out, `search` keeping those whose id, title or description hold every word. It looks again every half minute and sends the list when it changed. Messaging's Channel agents page picks an agent's tools from it. `TestToolsListQuery` covers it.

## Changed in forge 49a-3: recording an agent's calls

`tools.RunArgs.OnModelCall` hears each model call once it answers (`tools.ModelCall{Step, Request, Response, Started, Took}`; the request's messages are the whole history so far). The Agent node takes a **Recorder** input, a function graph (On call outputs `call` and `context`) it hands, as the run's principal, each model call and tool call once it ends, whole: kind `model` (`seq`, `step`, `model`, `system` and `tools` on the first, `messages` new since the last call, `reply`, `toolCalls`, `status`, `error`, `tokensIn`, `tokensOut`, `costUsd`, `startedAt`, `ms`) and kind `tool` (`seq`, `step`, `id`, `tool`, `title`, `args`, `output`, `summary`, `status`, `approval`, `error`, `startedAt`, `ms`), plus while it runs a live view (kind `live`: `step`, the text so far, the tool calls running) at most every 0.4 s (`toolsnodes.LiveEvery`). Texts are cut to 32 KB (their start and end), the live text to its last 8 KB. *Record context* is passed with every call. With a recorder the node streams its model calls. A failing recorder is logged once and never fails the run. An assignment's turn records its transcript this way (`Assignments.md` › *Built in forge 49a-3*); give a new kind of lasting agent work a recorder rather than reading the tool-call table.

## Changed in forge 15k: tools a model finds
A call that offers many tools sends every description and schema with each message. Default offered all of them, which since commands and installed apps became tools was 306 to 472 tools, 250 to 370 KB, before a word of the conversation.
- **`Tool.Deferred`** (and `Spec.Deferred`): the loop may run the tool but does not send it to the model. While a run has any, the loop adds **`tools.find`** `{query, limit?}` (`features/tools/Find.go`, `tools.FinderID`), whose description counts what there is by name prefix. It ranks the deferred tools by the words of the query against their name, title and description (no model, no index), answers with the best 8 (at most 25) by name and first sentence, and those are sent whole from the next step on. Calling a deferred tool by its name loads it too, so a name the model already knows needs no search.
- **The *Tools* node's *Always sent*** (`always`: names, or prefixes ending in `.`): the tools it selects that match none are deferred. Empty, as before, sends all of them. *Include* still decides what a run may call.
- **A tool used earlier in the conversation** is sent from the start of a round (`conversationservice`'s `usedTools`, the latest 20), so a follow-up does not search again.
- Permissions, the approval gate and *Always allow here* are the same for a tool that was found.
- A deferred spec's JSON has no description or schema, so a run's trace stays small.
- **A new tool needs a description that says in everyday words what it is for**: that, its title and its name are all it is found by.
- **What was sent never changes or moves within a run** (forge 099-052): found tools come after the ones a run began with, in the order they were found and marked `ToolSpec.Found`, because the newest Claude models refuse their earlier thinking otherwise (`AIChatEmbed.md`). A tool called by its name without being found, with wrong arguments, is answered with its `inputSchema`.
- Tests: `features/tools/Find_test.go`.

## Changed in forge 73c-1: calls of a private mode, and what is approved

- **A chat round's tool calls are kept with their arguments and results even when its mode's graph is `private`**: they are part of the conversation, which only its owner reads, and the next message needs them. A call no round owns (a job's, a trigger's) still keeps only that it was made.
- **An app's tool called in a chat round sends its commands as the chat** (actor `chat`), as a command that is a tool itself does, so they are not taken for the person's own gestures in their recent activity (`Activity.md`).
- **The approval card draws lists and things as a person reads them**: each by its name or title, its other values under it, things that only have a name on one line. The ids are in the call's arguments below. So give a tool that changes several things their names beside their ids, and refuse a name that is not the thing's.

## Changed in forge 97g-1: one tool by its name

`tools.Named(reg, args, id)` is the server tool `tools.Available` would give with that id. A `tools.Source` may set `Find` to give one without making all of them, as the installed apps' source does; *Call tool* uses it. *Ask model* without a level takes the default chat level, so it works on a server with any provider's key.

## Changed in forge 97h-1: a tool's result is data

What *Call tool* gives a graph is JSON-like values, however the tool made it: objects, lists and scalars, so an expression reads `#.code` of a problem. A tool that gave Go structs in its content failed there before. `uint64` ids keep their digits.

## Changed in forge 099-130: a model node says why it is one

*Agent* and *Ask model* have the setting *Why a model* (`why`): what must be read, judged or written there that logic cannot work out. The run does not use it. Their descriptions, which every builder reads in the catalog, say what to use instead where rules can decide. A new node type with a model whose graphs an app writes takes `WhyProp` in its config, and the app check then asks for it ([Apps.md](Apps.md#built-in-forge-099-130-the-check-asks-why-a-model-is-asked)).
