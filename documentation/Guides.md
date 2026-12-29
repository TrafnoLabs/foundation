# Guides

Guided lessons play in the learner's own Axiom, pointing at what to click, type or drag (forge 170k). This document holds what is built. The rest is planned in forge's `plans/170k-GuidedLessons.md`.

## Built in forge 170k-1: anchors

An **anchor** names a place on the page in a way that survives restyling. Its grammar is `frontend/common/src/guides/anchors.ts` (`parseAnchor`, `formatAnchor`, `zoneRect`, tested by `yarn test`).

**Layout anchors** are read from the flexlayout model, never from how the page looks. They are in the workbench's layout `main`, or in `layout:<id>/…` for a nested layout registered with `registerLayout(id, () => model)`:

- `tab:<kind>[#<object id>]` is an open tab's button. `kind` is the editor kind, such as `chat` or `app:messaging:main`.
- `tabset:<ref>` is a tabset. `ref` is `active`, the tabset's id, or the kind of its selected tab, else of any tab in it.
- `dock:<ref>:<left|right|top|bottom|center>` is a drop zone of a tabset. It is the outer quarter on that side, or the middle half for `center`.
- `splitter:<ref>:<side>` is the splitter on that side of a tabset.
- `maximize:<ref>` is a tabset's maximize button. flexlayout draws one only when there are two tabsets or more.
- `border:<left|right|top|bottom>` is a border, and `border:<tab id>` is a border tab's button (`border:devtools`).

**Graph anchors** are found inside the canvas marked `data-guide="graph:<graph id>"`, through React Flow's node and handle ids:

- `graph:<graph>/node:<id>` is a node.
- `graph:<graph>/node:<id>/pin:<in|out>:<pin>` is one of its pins (`data-guide-pin`, else the handle).
- `graph:<graph>/edge:<from>-><to>` is an edge (`data-guide-edge`, else an edge whose id is `<from>.<pin>><to>.<pin>`).

Every other anchor is an element marked `data-guide="<anchor>"`:

| Anchor | Where |
|---|---|
| `editors:<command id>` | A main menu entry for a command (`editors:open-chat`) |
| `sideview:<view id>` | A main menu entry for a side view |
| `section:<id>` | A main menu section's header |
| `sidebar:<item id>` | One of the `workbench.sideBarItem`s at the foot of the menu |
| `account-menu`, `workspace-menu`, `notifications` | The buttons at the foot of the menu |
| `composer`, `composer-send` | The chat's message box and its Send button |
| `ui:<name>` | A server-driven node with a guide name (below) |
| `palette:<type>`, `inspector:<field>`, `forge:<editor>/<action>` | Forge's editors |

**Guide names on server-driven nodes**: `ui.Node.Guide` (`guide` in JSON; `Node.G(name)` in Go) names a node for guides. It must be letters, digits, `.`, `-` and `_`, start with a letter, and be at most 64 characters (`ui.GuideName`; `ui.CheckPrefab` refuses others at `<path>.guide`). The evaluator keeps it on what the node draws: a repeat's rows, a `when`'s branch, an instance's root. `prefab.updateNode {guide}` sets it, and `null` clears it (an op with its inverse). The browser draws such a node inside `<div data-guide="ui:<name>" style="display: contents">`, as design pages do with `data-src`. This stands in for app-node key paths until forge 91a gives app sessions `Node.Src`.

**Resolving** (`src/guides/resolve.ts`):

- `resolve(anchor)` gives `{found, element, rect, visible, reason}`. When several elements match, it takes the first visible one. A `display: contents` wrapper's rectangle is the union of its children's. A missing anchor says why, for example "no chat tab is open".
- An entry of the main menu in a closed section: the player sends `guides:showEntry` (`SHOW_ENTRY`) once, and the menu opens the sections it is in (forge 89k).
- `reveal(anchor)` scrolls the element into view, or sends `guides:reveal` (`REVEAL`, detail `{anchor, node}`) to the canvas holding a graph anchor, which pans to it.
- `list()` names every anchor on the page now.

`window.axiomGuides` gives walks and Forge's tools the same three functions. A node's path names its content (`…/t<n>`) and its button is `…/tb<n>`. Paths repeat in nested layouts, so an element is taken only from its own layout's root.

Not built yet: anchors inside an editor's nested layout (each editor registers its own) and app-node key paths (91a).

## Changed in forge 170k-2: guides as definitions

A **guide** is a definition on the `def` stream (`features/guides`, target type `guide`, projector `guides.guide`, keyed `guide.<id>`), so the Lesson editor (170k-6) gets undo by request, Activity and presence like every Forge editor. Its content is `{title, description, voice, steps}`; the projection adds `rev` (raised by every change but publishing), `published` (`{version, rev, content, publishedAt}`, the last published version), `deleted` and the times.

**A step** is `{id, title, do, anchor, to, text, until, say, narration, cues}`:

- `do` is `open`, `click`, `drag`, `connect`, `dock`, `maximize`, `type`, `choose`, `wait` or `read`.
- `anchor` says where, `to` is a drag's or dock's target or a connect's second pin, and `text` is what a `type` step types or a `choose` step picks.
- `say` is the callout's text (short Markdown), and `narration` the narrator's (`ssml.Narration`, forge 170k-4; never SSML).
- `cues` are the step's timeline, kept sorted by id: `{id, at: {ms} | {segment}, show, anchor?, until?}`, where `show` is `callout`, `pointer`, `spotlight`, `arrow`, `highlight` or `caption`.
- `until` is what must hold for the step to end:

| `kind` | Holds when |
|---|---|
| `next` | the learner presses *Next* (a `read` step needs none) |
| `tabOpen {tab}` | a tab of that kind is open |
| `tabDocked {tab, tabset, side?}` | the tab sits in the tabset, or beside it on `side` |
| `maximized {tabset}` | the tabset is maximized |
| `command {command, args?}` | a command of that type was sent since the step began, its args holding `args`: by the browser, or by a server-driven page's handler, which the session tells the browser in a `ui.sent` frame (`ui.SentFrame`: command, target, args when under 2 KB) |
| `field {anchor, value?}` | the field at the anchor holds `value`, or anything |
| `shown {anchor}` | the anchor is on the page and visible (a dialog opened) |

**Commands**, each an op with its inverse (`apps/ops`' `TestEveryOpUndoes`), action `guide.write` on the tenant:

- `guide.create {title, description?}` (the id is made from the title, `create-a-lesson`, `-2` when taken) and `guide.import {content}` (a whole draft, or a new guide: how a guide kept as a file is loaded; steps without ids get `s<n>`).
- `guide.setInfo {title?, description?, voice?}`.
- `guide.addStep {step, after?}` (`after: ""` first, left out last), `guide.updateStep {id, …}` (a merge of `title`, `do`, `anchor`, `to`, `text`, `until`, `say`; `null` clears), `guide.moveStep {id, after}`, `guide.removeStep {id}` (undone back into its place).
- `guide.setCue {step, cue}` (by the cue's id), `guide.removeCue {step, id}`.
- `guide.setNarration {step, narration | text}` (`text` makes a segment per sentence; `null` removes it).
- `guide.delete`, `guide.restore`.
- `guide.publish {rev}` (action `guide.publish`, irreversible) refuses a draft that moved since `rev` (`stale_rev`) and every problem `guides.Check` finds (`guide_problems`).

A command refuses a **malformed** step at once (an unknown `do`, an anchor that does not parse, a mark no page draws, a bad narration or cue). A draft may hold **unfinished** steps, which only `guides.Check` reports, by path (`steps.3.until`): no `say`; an action without an anchor; a drag, dock or connect without `to` (a dock moves a `tab:` onto a `dock:` zone, a connect joins two pins); a type or choose without `text`; a step other than `read` without `until`; an `until` missing what it names, or naming a command that is neither registered nor an installed app's (`<appId>.<name>`, read from the install by `wiring/guides.go`); a cue at a segment the narration lacks. `guides.ParseAnchor` is the Go twin of `anchors.ts`, and `guides.KnownMark` names the marks pages draw.

**Queries** (`guide.read`): `guide.list {global?, deleted?}` (summaries by key: id, title, steps counted, rev, version), `guide.describe {id, global?, published?}` (the draft, or with `published` the last version's content) and `guide.check {id, global?}` (`{rev, problems}`, kept current). **Axiom's own guides** live in the global tenant (2): `global: true` reads them there for a member of any tenant, and they are written by commands sent in that tenant.

**In the browser**, `src/guides/until.ts` checks an until on what the page already shows: `mark()` notes the live connection's last frame when a step begins, and `holds(until, since)` reads the layout model (tabs, tabsets by their rectangles, the maximized tabset), the command frames sent since, and fields and anchors by `resolve`. `window.axiomGuides` gives walks `holds` and `mark` too.

## Changed in forge 170k-3: the player

The **guide player** (`src/guides/player/`) plays a guide over the real workbench, and the learner must do each step. `<GuidePlayer />` is mounted once by the workbench and draws, in a portal above everything:

- a **spotlight** (a dimmed page with a hole around the step's anchor, an SVG path so it paints in every theme), a **highlight** ring, a pulsing **pointer**, an **arrow** to a drag's or dock's target (the dock zone outlined, a connect's dotted);
- the **callout** (`role=status`, `aria-live=polite`): *Step n of N*, the step's title and `say`, why the anchor is missing when it is, and *Next* on steps that wait on it. It sits beside the anchor (right, left, below, above), never over it;
- a **caption** of the narration's text, and the **bar**: Back, Play/Pause, Replay step, Skip, speed (0.75, 1, 1.25), Mute, captions, *Do this for me* (only for steps that change the layout alone: open, dock, maximize; never a step that makes data), Exit.

The player **watches**: every 200 ms it resolves the anchor (revealing it once), and when `holds(until, stepSince)` is true the step is *held*, shown for a moment, then the next one begins; a wrong click does nothing. An anchor missing for 3 s pauses the step with the reason, and finding it again resumes. A learner idle past twice the narration (at least 10 s) is nudged: the narration plays again. Esc exits. Its rules are a pure reducer (`player/machine.ts`: `reduce`, `showing` for the cues in a step's time window, `nudgeDue`), tested by `machine.test.ts`.

**Starting one**: `playGuide(content, {id, workspace?, clip?, onEnd?})`, `loadGuide({id, global?, draft?})` (the published content by default), or a `workbench:guide/<id>?global=1&draft=1&workspace=1` link (the `guide` subject opener). With `workspace`, the lesson runs in a new workspace *Lesson: <title>* and the learner's own is reopened at the end. `window.axiomGuides` adds `play`, `player()` (title, step, phase, reason, workspace), `control(event)` and `end(keep)` for walks.

**Clean-up**: what a run made is read from the live connection's frames (`frames.ts`: `madeSince`, a command with its ack's target, or a page handler's `ui.sent`; `sentIn` is what `holds` reads). The ending dialog lists it and *Remove what this lesson made* removes it newest first by each command's **remover** (`registerRemover(command, made => ({command, args}))`; built in: `record.create`, `nexus.lessonSection.add`, `nexus.lesson.add`); what has no remover is kept and says so. *Keep the workspace* or *Close the workspace* ends the lesson workspace.

**Narration**: until clips exist (170k-5) a step's time runs at 15 characters a second of its narration; `options.clip(step, index)` gives a clip's URL, played at the speed, muted, paused and replayed with the step.

Not built yet: cues timed by narration segment (they need clip timings, 170k-5), `until` kinds on queries and routes, and anchors in editors' nested layouts.

## Changed in forge 170k-5: narration clips

Each narrated segment of a step gets a **clip**: an audio file in the tenant's file store (`FILES_<tenant>`), kept on the step as `clips: {<segment id>: {key, file, durationMs, voice, provider, recorded, madeAt}}`. Since clips live on the step, a published version pins the ones it was published with.

- **The key** (`guides.ClipKey`) is a hash of the segment's style and spans and the guide's voice, not its id. A clip is **current** (`guides.Current`) while its key is the segment's, or when it is recorded. A sentence that did not change keeps its clip, even under a new segment id when text is split again (`carryClips`).
- **Spoken by a job, never by the browser**: `guide.setNarration`, `guide.setInfo {voice}`, `guide.import` and `guide.addStep` enqueue a keyed `guides-narrate` job (queue `guides`, key `narrate-<guide>`, run as the sender) for each segment without a current clip, once the guide has a voice. The job's graph is the built-in `guides-narrate` with the *Narrate segment* node (`guides.narrate`). It speaks through `speech.Synthesize` on the tenant's first text to speech connection, with the ledger key `narrate-<guide>-<clip key>`, so the same words are paid for once. It then keeps the clip with the internal `guide.setClip`. A segment that changed since the job was asked for is left alone (`stale`). A guide in the global tenant speaks on the global tenant's connection.
- `guide.narrate {step?, again?}` asks again (*Regenerate*): with `again`, every segment but recorded ones is spoken anew under new ledger keys. It cannot be undone. A job that died (no connection, a provider refusal) is followed by a later ask under a new job id.
- **Recorded**: the `guide.record` call `{id, step, segment, contentType, durationMs, data}` (base64 audio, at most 10 MB) keeps the author's own recording and sets it as `recorded`. The job never speaks over it, and `guide.removeClip` takes it away.
- A clip names only a file its sender uploaded (or the job running as them made): clips brought by `guide.import` or `guide.addStep` that do not are dropped and spoken again.
- **Playing**: the `guide.clip` call `{id, global?, published?, step, segment}` gives a current clip's audio (`found: false` otherwise). In the browser, `guideClips(ref)` reads a step's clips once, and the player plays them in order. Their lengths time the step: the clock starts again when they begin, a cue `at: {segment}` shows from when that segment starts (`segmentStarts`), and nudges wait twice the narration. A segment without a clip is estimated at 15 characters a second, and its captions show. `playGuide(content, {source: ref})` (as a `workbench:guide` link does) plays a guide's clips; `recordClip(ref, step, segment, blob, ms)` keeps a recording for the Lesson editor (170k-6).
- A Go command that enqueues jobs calls `wiring.Env.Outbox` (the job runner's `Outbox`) first, so its area's outbox is followed.

Not built yet: the tenant-wide pronunciation lexicon as a setting (change the lexicon, then *Regenerate*), and the model policy's data-class check on narration.

## Changed in forge 170k-6: what the Lesson editor needs

Forge's Lesson editor (`forge/documentation/LessonEditor.md`) is built on these:

- **`guide.voices`** (a live call, `guide.write`): the voices the caller's text to speech connection offers, `{voices, provider}` (`speech.ListVoices` through `Deps.Voices`), or `{voices: [], off: true, message}` when there is no connection or the model policy refuses; any other failure is 502 `voices_failed`. The browser cannot call connectors, so this is how the voice picker lists voices.
- **`clipStatus`** on `guide.describe`'s draft: `{<step>: {<segment>: spoken|recorded|stale|none}}`, each narrated segment's clip against what it now says (`guides.ClipStatus`); the browser cannot compute a `ClipKey`, so the timeline reads this.
- **Undo for guides**: `guide:<id>` is an undo scope (`ops.ParseScope`), guide ops have items (`ops.Items`: the info by field, the rest by step), and `ops.list` reads a guide's ops with `guide.read`. Spoken clips are kept by the job as the tenant's service principal, not as the author it speaks for, so they never sit on the author's undo stack; a clip the author records (`guide.record`) stays theirs and undoes.
- **Narration in the browser** (`src/guides/narration.ts`, pure, `narration.*`): `check` (the same rules as `ssml.Check`, both tested by `features/text/ssml/testdata/checks.json`), `plainText`, `fromText` (a sentence per segment), `setText` (keeps marks over the unchanged start and end), `applyMark`, `clearMarks`, `insertPause`, `removeSpan`, `estimateMs`.
- **Recording steps** (`src/guides/recording.ts`, pure; `recorder.ts`): `startRecording(onChange)` watches clicks and typing on anchored elements, accepted commands (`madeSince`) and the layout (tabs opened, docked, maximized; `dockOf`) and `stepsFrom` turns them into steps, each with its anchor, its `until` (what the click caused within 3 s, a field's value, a command) and a first callout from the element's label (`Click **Chat**`). Elements under `[data-guide-recorder="ignore"]` are not recorded.
- **Picking an anchor** (`src/guides/pick.ts`): `pickAnchor()` outlines the anchor under the pointer and resolves with the one clicked (`anchorAt(el)`: `data-guide`, or `tab:<kind>` for a main-layout tab button), Escape cancels.
- **Callouts read short Markdown**: the player's callout shows the step's `say` (strong, emphasis and code, `inlineMarks`) and falls back to its narration; captions show the narration with the marks dropped (`plainMarks`).
- `ops.list` and `ops.stack` group a log in one pass (`ops.group`): adding entries one at a time re-encoded every request for each op, which took minutes in a tenant whose seeding made one request of thousands of ops.

## Changed in forge 170k-7: guided lessons

A guided lesson (a lessons channel's post with `lessonKind: guided`, Nexus › *Changed in forge 170j-2*) names a guide of its tenant in `lessonGuide` (`nexus.lesson.add|update {guide}`, required for `guided`, letters, digits, `-` and `_`; `nexus.lessons` gives each lesson's `guide`). Whoever may read the lesson reads that guide, guests too, who hold no `guide.read`:

- **`guide.lesson {lesson}`** (a query marked `Guests`): the guide's last published version, as `guide.describe {published}` gives it, kept current as it is published again; null while it is not published; `lesson_not_found` for a lesson that is not a published guided lesson the caller may read (`guides.Deps.LessonGuide`, wired in `wiring/guides.go` over `records.get` as the caller).
- **`guide.clip {lesson, step, segment}`** (now marked `Guests`): a published clip of the lesson's guide. Without `lesson`, a guest is refused (`not_for_guests`) and anyone else needs `guide.read` as before.
- **In the browser**: `GuideRef` takes `lesson` and `tenant` (a guest's frames name the lesson's tenant), so `loadGuide` subscribes `guide.lesson` and `guideClips` calls `guide.clip` with the lesson; a `workbench:guide/<id>?lesson=<id>` link plays through a lesson.
- **The `guide.lesson` primitive** (`src/ui/renderers/guides/GuideLesson.tsx`): props `lesson`, `title`, `workspace`; draws the guide's steps with their narration, **Listen** (every step's clips in turn; a step without one shows for a moment) and a play button per step, and **Start in Axiom** only where a guide player is mounted (`usePlayerHost`: `GuidePlayer` holds `playerHost` while mounted, so the workbench offers it and a guest client does not). Events `started`, `done` (the run it started reached its end: a page marks the lesson done) and `listened`.

## Changed in forge 170k-8: Axiom's first guides

Forge ships Axiom's own guides (its `starter/guides`, seeded into the global tenant at every start and published there, so every member plays them with `global: true`). What they needed here:

- **A learner's own graph.** `graph:*` is any open graph canvas and `node:~<node type>` the newest node of that type in it (the canvas marks each node `data-guide-type`), since the graph and nodes a learner makes get new ids: `graph:*/node:~ui.onEvent/pin:out:then`. `reveal` pans to that node's own id.
- **A list's value.** `mui.list` marks its selected item `aria-current="true"` with its id as `data-value`, and a `field` until reads that id, so `{kind: field, anchor: "ui:messaging.channel.styles", value: "lessons"}` holds once the Lessons style is picked.
- **An emptied field.** `Until.value` is a pointer in Go: given as `""` it holds when the field is empty (a message box after sending), left out it holds on any value.
- **`composer-mode`**: the chat's mode select (its value the mode's id, `plannerMode`).
- **App commands in global guides.** A global guide's `until {kind: command}` naming an app's command (`tasks.task.create`) is checked against the default tenant's installs when the global tenant has not installed the app (`wiring/guides.go`), since the guide is played in the learner's tenant.
- **`best` prefers a laid-out element** over one in a hidden tab when none is in view, so `reveal` scrolls the shown palette's entry rather than a closed tab's.

Fixed on the way: Docs' `VolumeDir` stopped walking at the first file in a tenant's root (the `.tenants` marker 68s-1 leaves there sorts before every Volume), so *New page* found no Volume (`TestVolumeDirPastAFile`).

## Changed in forge 77b-3: importing a guide keeps its audio

`guide.import` replaced every step, and with them the clips already spoken or recorded. A step in the new content now keeps the clips of the draft's step with the same id for each segment that says the same (`Clip.saysStill`: the same words in the same voice, or a recording of the same words), wherever the step has moved to. So a guide kept as a file can be changed by one sentence and imported whole, and only that sentence is spoken, and paid for, again. Test: in `TestNarrationClips`.

## Changed in forge 97c-1

The Lesson editor's *Pick* and *Change this app* point with the same `startPointing` (`src/guides/pointer.ts`): use it for any new way of picking a place on a page. The ⋮ menu of an app's header is the anchor `app-menu`.
