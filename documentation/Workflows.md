# Workflows

The `workflows` library app (forge iteration 50): a trigger followed by steps that run Axiom's own tools, kept as records and interpreted by the app's graphs, so nothing is generated or deployed. Forge's *Workflows* app draws it (the simple view, 50b; the canvas, 50c). The plan is Forge's `documentation/plans/050-Workflows.md`.

## Built in forge 50a-1

**The app** (`features/workflows/app`, `workflowsapp.Files`, seeded by Forge's starter after `dashboards`): three entity types.

- `wfWorkflow` (name, description, `status` draft or published, `active`, `version`, `published`, `publishedAt`, `publishedBy`, `triggerKind`/`triggerKey` (index `by_trigger`), `roles`, `granted`, `vars`, `retries` (2), `maxRunsPerHour` (500), `principal`). **Each workflow is an agent**: its id must be a number (a new record id), and its steps run as it (50a-2), held to the app roles it was given.
- `wfNode` (workflow, `name` unique in the workflow, `kind` trigger or step, `action`, `params`, `retries`, `notes`, `x`, `y`, `sample`). The trigger is `<workflow>-t`. An action is a built-in step (`wf.set`, `wf.filter`, `wf.if`, `wf.delay`, `wf.stop`, `wf.noop`), a trigger kind (`trigger.manual`; more in 50a-3) or a server tool by name (`crm.findContact`).
- `wfConnection` (workflow, `from`, `output` (0 the main output, IF's true; 1 IF's false), `to`, `label`).

Steps and connections are their own records, so two people editing two steps never collide. Change a step's parameters, name or place with `record.update`; change the structure only with the commands:

| Command | What it does |
|---|---|
| `workflows.workflow.create {name, description?, trigger?}` | the workflow (target: a new numeric id) as a draft with its trigger step, in one commit |
| `workflows.step.insert {after, output?, action, name?, params?}` | a step after a step: what followed that output now follows the new step; a name already used gets a number, since later steps read outputs by name |
| `workflows.node.remove` | a step and its connections, joining what led into it to what followed its main output; never the trigger |
| `workflows.connect {from, output?, to}` | a connection between two steps of one workflow; never into the trigger, to itself or twice |
| `workflows.workflow.publish {active?}` | checks the workflow (one trigger, every step runs something, names differ, no connection to a gone step; every problem named) and snapshots trigger, steps and connections into `published` as the next `version`, which runs read, so editing the draft never changes a run in flight |

Roles: *Workflow builder* (installer; every action on the three types) and *Workflow viewer* (reads them). Tools: `workflows.list`, `workflows.describe` (by id or a part of the name), `workflows.steps` (the step catalog, narrowed by `search`), and `workflows.publish {workflow, active?}`, which publishes and then gives the workflow's agent the roles its `roles` list names (`<app>:<role>`, such as `crm:rep`) and takes back those taken off the list, **as the caller**, through *Grant role*/*Revoke role*: granting needs `grant.write` and every permission of the role, so no workflow does more than its publisher could give it, and every role that could not be given is named in `problems`. `granted` keeps what its agent holds.

**Nodes** (`features/workflows/nodes`, wired from `wiring/workflows.go`):

- *Expand parameters* (`workflows.expand`): fills a step's parameters for one item. Every `{{ expression }}` in a string is evaluated (expr-lang) over `$json` (the item), `$trigger`, `$node["Name"].json`, `$now`, `$today` and `$vars`, with the language's functions and `addDays`, `addHours`, `formatDate` (`YYYY`, `MM`, `DD`, `HH`, `mm`, `ss`, `MMMM`, `dddd`), `slug`, `firstName`, `pluck` and `default` (`workflows.Functions`). A string that is one expression keeps the value's type; an expression that fails keeps its text and is listed in `problems` with its path. The logic is `workflows.Expand`.
- *Step catalog* (`workflows.steps`): the built-in steps (`workflows.Builtins`), then the installed apps' tools and the record writes the run's principal may run, by app, leaving out building, definition and access tools (`workflows.Catalog`); the triggers (`workflows.Triggers`); the functions.

*Grant role* also takes another app's role as `<app>:<role>` (`authz/nodes`).

## Built in forge 50a-2

**Runs.** Two more entity types:

- `wfExecution` (a run: `workflow`, `version`, `snapshot` (a copy of the published version, so a later publish never changes a run), `status` running, succeeded, failed, cancelled or skipped, `mode` manual, trigger, replay or test, `trigger` (the data that started it, `$trigger`), `startNode`, `startItems`, `open` (steps enqueued and not settled), `steps` (settled), `startedAt`, `finishedAt`, `startedBy`, `error`, `failedStep`, `replayOf`).
- `wfStep` (a step as it ran: `execution`, `node`, `name`, `action`, `attempt`, `status`, `input` (its items), `output` (a list of items per output), `error`, `startedAt`, `finishedAt`). Its id is `<run>-<hash of the step that led to it>` (`workflows.StepID`), the id of its job too.

How a run goes:

1. `workflows.execution.start {workflow, trigger?, mode?, from?: {node, items}, replayOf?}` makes the run from the workflow's published version (refused for a draft). The run's id must be a record id.
2. The app's trigger `onExecution` enqueues the first step, as the app: the job `workflows-runStep` with the id `<run>-start`.
3. `workflows-runStep` (as the app) reads the run and does nothing when the run has ended or the step is settled. *Prepare step* (`workflows.prepare`) fills the parameters once per item (over `$node`, the earlier steps' last outputs by name, `workflows.Outputs`) and runs a built-in step or the trigger at once (`workflows.RunBuiltin`: Set fields, Filter, IF's two outputs, Delay 1 to 43 200 minutes, Stop and fail, Do nothing). A tool's step calls `fn-workflows-callTool` through *Call graph* **as the workflow's agent**, once per item, with *Call tool*'s new `key` `<step>-<item>`.
4. A failing tool (or one whose result holds an `error`, as manifest tools answer) fails the job retryably while its attempt is within the step's `retries` (else the workflow's, else 2; at most 5). Then the step fails the run.
5. `workflows.execution.stepDone {step, next, delayMinutes?}` settles the step in one commit: it makes the `wfStep`, enqueues each following step (*Next steps*, `workflows.next`, ids from the step leading there; after the delay a Delay step asked for) and keeps `open`. The run fails at a failed step and succeeds when `open` reaches 0. It is refused for a step already settled or an ended run, so a job run again settles once.

`workflows.execution.cancel` ends a running run; its enqueued steps then do nothing. Tools: `workflows.run {workflow, data?}` (gives the run's id), `workflows.runs {workflow, limit?}` or `{run}` (a run with its steps), and `workflows.replay {step}` (a new run of the current version from that step with the items it got).

**Idempotent tool calls.** `tools.Call.Key` (and *Call tool*'s `key` input) makes a command tool send its command as `tool-<key>`, so a call made again within JetStream's duplicate window commits once. A manifest tool's own graph is responsible for its own idempotency.

## Built in forge 50a-3

**Triggers** (`workflows.Triggers`; each workflow's trigger is its `<workflow>-t` node, whose `action` is the kind and `params` what it listens to):

| Kind | Parameters | Source | `$trigger` |
|---|---|---|---|
| `trigger.manual` | `sample` | `workflows.run` | the data given |
| `trigger.schedule` | `every` (minutes, hours, daily, weekly), `n`, `at`, `weekday`, `zone` | `workflows-onMinute`, every minute | `{scheduledAt}` |
| `trigger.form` | `form` | `workflows-onFormSubmitted` (`formsSubmission` created) | `{id, form, answers, at}` |
| `trigger.crm` | `entity` (crmContact, crmCompany, crmDeal), `on` (created, updated, any) | `workflows-onContact`, `onCompany`, `onDeal` | `{event, id, record, old}` |
| `trigger.task` | `on` (created, completed: `completedAt` newly set), `project` | `workflows-onTask` | `{event, id, record}` |
| `trigger.nexus` | `channel` | `workflows-onMessage` (only channels that are not private; never private, proposed or deleted messages) | `{id, record, channel}` |
| `trigger.webhook` | none | `POST /hooks/wf/<tenant>.<workflow>.<secret>` | `{body, query, contentType}` |

Publishing checks a trigger's parameters (a schedule that makes no sense, no form, no CRM record kind), keeps `triggerKey` (the form, or the CRM type), and keeps two new fields: `nextRunAt` (from *Next run time*, `workflows.nextRun`, over `workflows.NextRun`: every n minutes aligned to the hour, n hours, or daily or weekly at a time in a zone) and, the first time, `hookSecret` (*Random token*). `workflows.describe` gives `nextRunAt` and `hook`, the webhook's address.

Every record source calls `fn-workflows-fire {kind, key, event, data, source}` as the app. It finds the workflows by `by_trigger`, keeps the active and published ones whose parameters match, and starts each one's run with the id `<workflow>-<record>-<seq>`, so an event delivered twice starts one run. The minute tick starts a due schedule's run as `<workflow>-s-<time>` and moves `nextRunAt` on. `workflows.execution.start` with `mode: trigger` refuses a workflow that is turned off or has started `maxRunsPerHour` runs in the last hour.

The sources' types are read through the app's own role *Workflow trigger reader* (granted to no one), and Forms, CRM, Tasks and Messaging are `requires.optionalApps`, so each source trigger runs only while its app is installed.

**The webhook** (`features/workflows/hooks`, a public route from `wiring/workflows.go`): `POST /hooks/wf/<tenant>.<workflow>.<secret>`. It acts as the workflows app, checks the secret in constant time against `hookSecret`, and refuses a workflow that is not a webhook (404) or is off (409). It allows 5 calls a second per workflow, bursting to 50, in KV `wf_hook_rate_<tenant>` (`gtmbook.Take`), and takes at most 256 KB of JSON, a form or text. It answers 202 `{run}`. An `Idempotency-Key` header (letters, digits, `-`, `_`, up to 64) makes the run's id `<workflow>-h-<key>`, so a repeated call answers 202 `{run, repeated: true}` and starts nothing new.

## Built in forge 50a-4

**Keeping runs.** `workflows.execution.stepDone` keeps a step's `input` and `output` whole up to 64 KB each (as JSON). Past that, it keeps the first item (of each output), or nothing when even that is too big, and sets `truncated`. The run itself always had every item: the next steps get them through their jobs' inputs, and only `$node` reads of a cut step see what was kept.

The app's settings `keepDays` (30) and `keepRuns` (1 000) bound the finished runs kept. `fn-workflows-prune {keepDays?, keepRuns?}` (the tool `workflows.prune`, and the daily trigger `workflows-onDay` as the app) deletes the finished runs that started before `keepDays` among the oldest 500, then each workflow's finished runs past its newest `keepRuns`, at most 500 a workflow, through `fn-workflows-deleteRun` (the tool `workflows.deleteRun {run}`: the run and its steps; a running run is left alone). A backlog drains over days.

**Measured** (Forge's `TestWorkflowsKeeping`, the crm fixture, one process): 30 `wf.set` steps over 500 items in about 4.4 s, so about 150 ms a step, mostly the job hop and the commit. The interpreter stays a blueprint (open question 4 in the plan).

## Built in forge 50b-1

**For the simple view.** Forge's Workflows app (`workflowapp`) draws a workflow as a chain, and Foundation gives it two live queries:

- `workflows.chain {workflow}` (`qry-workflows-chain`) orders the steps through *Step chain* (`workflows.chain`, Go in `chain.go`, `workflows.Chain`). The trigger comes first, then each step in the order runs reach it. A step follows its outputs in order, so IF's true branch comes before its false one, and a branch's steps sit one level deeper. Steps nothing leads to come last, marked `unreached`. Each row is `{id, name, kind, action, params, depth, after, output, branch, outputs, unreached, number, variables, sample}`.
  - `after` and `output` say where *Add a step* inserts (`workflows.step.insert` goes between a step and what follows that output).
  - `variables` is what a field of that step may insert. On the path from the trigger, that is the previous step's item as `$json`, each earlier step's as `$node["Name"].json`, and the trigger's data as `$trigger`, each with its fields two levels deep. Then come `$now` and `$today`.
  - A variable's `sample` is read from the `sample` its step keeps: the first item of its last output, or the trigger's data. Field names that are not plain identifiers are written `["the name"]`. A step on another branch is never offered.
- `workflows.catalog` (`qry-workflows-catalog`): *Step catalog* as the viewer may use it, `{steps, triggers, functions}`, for the step picker and the step settings.

The primitive `mui.variableInput` (`ServerUI.md` › *Changed in forge 50b-1*) is the field those settings use.

## Built in forge 50b-2

**Test step.** The tool `workflows.testStep {node, items?}` (`fn-workflows-testStep`) runs one step of the draft at once, the way a run would. The person asks first, since its tool calls are real.

- *Test input* (`workflows.testInput`, `workflows.TestInput`) works out what the step runs on, from the draft's records:
  - The trigger runs on its sample data: what it last gave, else its `sample` setting (Run by hand), else an empty item.
  - Any other step runs on the items its step before it last gave, on the output that leads here. If that step was never tested, the test refuses with "test <it> first". If nothing leads to the step, it refuses too.
  - `$node` reads the earlier steps' samples, and `$trigger` the trigger's data.
- *Prepare step* fills the parameters.
- A built-in step or the trigger then runs at once. A tool's step calls its tool through `fn-workflows-callTool` as the workflow's agent, once per item, with the key `test-<id>-<item>`. So it acts with the roles the last publish gave it.
- On success, the step's output (a list per output) becomes its `sample` (`record.update` as the caller). That is what the steps after it test on, and what `workflows.chain` shows as their variables' samples. A failure keeps nothing and gives `problem`.

**Parameter value** (`workflows.paramValue`, `workflows.ParamValue`) decides what step settings keep from a typed field, by its JSON Schema type:

- a boolean as a boolean;
- for a number, list or object, the JSON value when the text is one (its strings may hold `{{ }}`), else the text as it is when it holds an expression, else the text wrapped as one `{{ expression }}`, so it keeps its type when the step runs;
- empty text as nothing, which takes the field out.

## Built in forge 50b-3

- **Templates** (`features/workflows/templates.go`): `workflows.Templates`, each `{id, title, description, apps, trigger, steps, fill}`. The trigger and each step are `{name, action, output, params, sample}`: steps run in order, each after the one before it by that one's output index; the trigger has a `sample` (items per output) so the steps' settings offer its fields before anything has run; `fill` names the settings left empty for a person (`"<step>: <field>"`). Built in: `new-lead` (a form submitted → `crm.importContacts` → `tasks.create`), `won-deal` (a deal changed → *Filter* on `$json.won` → `nexus.post`) and `weekly-summary` (Mondays 09:00 → `tasks.create`). `TestTemplates` checks every step's action and output, the `fill` names, and that each step's expressions evaluate on the trigger's sample.
- *Workflow templates* (`workflows.templates`): the list, and one by `id`.
- The query `workflows.templates` (`qry-workflows-templates`): each template with `steps` (how many) and `missing`, the tool steps the viewer cannot run.
- The tool `workflows.fromTemplate {template, name?}` (`fn-workflows-fromTemplate`), as the caller: `workflows.workflow.create` with the template's trigger, `record.update` of the trigger's name, params and sample, then `workflows.step.insert` for each step (ids `<workflow>-1`, `-2`, …). Gives `{workflow, error}`.
- The deal trigger (`workflows-onDeal`) now reads the deal's stage (`crmStage`, through *Workflow trigger reader*) and adds `stage {id, name, category}`, `moved` (this change moved it to another stage; `old` holds only the fields a change replaced) and `won` (it sits in a won stage, just made or moved there) to `$trigger`.
- The deal trigger passes over a deal moved because its stage or pipeline was deleted, and a chance that only followed its stage (forge 099-129, [CRM.md](CRM.md#changed-in-forge-099-129-changing-pipelines-and-stages)).
- A workflow posting with `nexus.post` must be a member of the channel: publishing adds it (below, *Changed in forge 099-021*).
- The icon map (`ui/renderers/mui/iconMap.ts`) gains `auto_awesome`, `check_circle`, `pending`, `publish`, `remove_circle_outline` and `tune`.


## Built in forge 62e-1

- **`trigger.sequence`** (`workflows.TriggerSequence`): "A contact is enrolled in a sequence", params `{sequence}` (required; the workflow's own id, set by the gtm app's `gtm.newSequence`). Publishing refuses a sequence trigger that does not name its own workflow and keeps `triggerKey` = the sequence.
- **`workflows-onEnrollment`** (trigger `onEnrollment`, on `gtmEnrollment` created or updated): an enrollment made active, or active with a new `round`, fires `trigger.sequence` with the source `<enrollment>-<round>` and `$trigger` `{enrollment, sequence, round, owner, email, contact}` (the contact read as the app); an enrollment leaving active or paused sends `workflows.execution.cancel` to its `run` (refused quietly when the run has ended).
- **`trigger.revenue`** (`workflows.TriggerRevenue`, forge 62i-2, `GTM.md` › *Built in forge 62i-2*): "Subscription revenue moves", params `{on}` (a movement kind, `pastDue`, or `any`); `workflows-onRevenue` fires it on each gtm `gtmMrrMovement`, `workflows-onPastDue` on a `billingSubscription` turning `pastDue`; the templates `failed-payment` and `win-back` start from it.
- **`workflows-onSequenceRunEnded`** (trigger `onSequenceRunEnded`, on `wfExecution` updated, with `ownChanges`): when a run whose trigger data names an enrollment leaves `running`, and that enrollment is still active with this `run`, marks it finished (`why` finished, or the run's status and error) with `expect`, so an exit decided first is kept.
- **Role** *Sequence keeper* (`sequenceKeeper`, the app's own): `gtmEnrollment` read and update. The app lists `gtmEnrollment` in its entities and `gtm` in `optionalApps`.

## Changed in forge 099-021

- `workflows.publish` (`fn-workflows-publish`), after the roles, adds the workflow's agent to each channel its *Post a message* (`nexus.post`) steps name, by `nexus.channel.addAgent` as the publisher, who must be a member of the channel (or own it). A channel it cannot join, and a step whose channel is an expression (chosen when it runs, so joined nowhere), are named in `problems`. Taking a step out or changing its channel leaves the old membership; a person removes it in the channel.

## Changed in forge 88k-8: workflows that start on a free trial

`trigger.revenue` may start on `trialStarted`, `trialCanceled` (it will not go on), `trialEnding` (three days before its end, once, and not of one canceled) and `trialLost` (ended unpaid), fired by `workflows-onTrial` on `gtmMrr`. `any` still means money: a movement or a failed payment, so a trial must be named.

## Built in forge 099-132: a workflow made at once, and deleted

What an automation decides by rules needs no model, so a chat can make it as a workflow in one call, and a workflow can be deleted.

- **`workflows.make`** (`fn-workflows-make`, a write, so the person approves it): `{name, description?, trigger: {action, name?, params?}, steps: [{name, action, params?, after?, output?}], roles?}` makes a draft workflow with its trigger, steps, branches and roles in one commit, or nothing at all. `after` is the name of the step it follows (the one before it when left out), `output` 1 the false side of an IF. It gives `{workflow, link, fill, problems}`: `fill` names the required settings left empty, for a person to fill in, and `problems` everything that was wrong.
- **What it checks** (`workflows.PlanDraft`, `draft.go`, the node *Plan workflow draft*, `workflows.draft`): the trigger and each step against what the caller may run (`workflows.steps`), setting names and choices against the step's input, that every `{{ expression }}` can be read and reads by name only steps before it, one step per output, at most 50 steps, and that the roles exist. All of it before anything is written. A sales sequence's workflow is refused: its sequence makes it.
- **`workflows-makeDraft`** (`server.action`) sends what the plan gives, by *Send commands together*: `workflows.workflow.create`, a `record.update` of the trigger, a `workflows.step.insert` per step (ids `<workflow>-1`, `-2`, …) and the roles.
- **`workflows.steps`** also gives `roles`: the installed apps' roles a workflow may be given, each `{id: <app>:<role>, title, description, warning}`, without those an app grants by itself.
- **Deleting**: `workflows.workflow.delete` (`{}`; the tool `workflows.delete {workflow}`) deletes the workflow, its trigger, steps and connections and cancels its runs still going, in one commit. Finished runs stay until the daily pruning. A sales sequence's workflow is refused, since the sequence is what is deleted. Its agent's roles stay on an agent nothing runs any more.
- **Verified** by `go test ./features/workflows` (`TestPlanDraft`) and Forge's `TestWorkflowsMakeAndDelete` (`features/starter/crm`).

## Changed in forge 30p: workflows on a task's status, assignee or due date

- **`trigger.task`** takes `on` (`created`, `completed`, `moved`, `assigned`, `due`), `project` (any when empty), `status` (for `moved`: a status by its name, so one workflow works in every project; any when empty), and for `due` `days`, `when` (`before` or `after`), `at` and `zone`. `$trigger` is `{event, id, record, status, project, assigned}`.
- **`workflows-onTask`** starts the first four on a change of a `taskItem`. **`workflows-onDue`** looks for the tasks whose day it is, once a day at each workflow's own time, and **`workflows-fireDue`** starts them. Both go through `fn-workflows-fire` with a key made of the task, the event and the date, so a workflow starts once for each date a task is given, whichever process looks, and a moved date needs nothing undone. Archived tasks and templates start nothing.
- **Ready-made**: *Say when a task is ready to review*, *Remind people the day before a task is due*, *Make a late task urgent* and *Say when a task is done*. `workflows.templates` gives each template's `trigger`, so a page may offer only those about tasks, and `workflows.fromTemplate` takes a project.

Verified by Forge's `TestWorkflowsOnTasks` and `TestWorkflowsTemplates` (`features/starter/crm`).

## Changed in forge 40j: imported deals
*A deal is made* and *a deal moves* do not start for a deal an import has just made (`crmDeal.imported`). Moving it later does.

## Built in forge 50c: branches that meet, loops, the canvas and workflows that call others

### Steps and how a run moves
- **Steps** (`workflows/lists.go`):
  - *Switch* (`wf.switch`): `value` and `cases`, each `{out, is}`. An item goes to the first case whose `is` equals the value (text without regard to case) or is a condition that is true; else to output 0, *Otherwise*. Cases written as plain texts are outputs 1, 2 and so on.
  - *Merge* (`wf.merge`): `mode` `append` (all items, branch after branch), `position` (the first of each become one) or `match` (items whose field `match` is the same become one; `onlyMatched`). Its inputs are in the order runs reach the steps they come from.
  - *Loop over items* (`wf.loop`): `size` (1 to 1,000). Output 0 is *each*, 1 *done*, which gives what the last steps of the rounds gave.
  - *Sort* (`by`, `descending`), *Limit* (`count`, `keep` first or last), *Remove duplicates* (`by`), *Split out a list* (`list`, `as`, `keep`), *Combine into one* (`collect`, `as`, `add`: list, count, total, average, lowest, highest).
- **The run's flow** (`workflows/flow.go`, `SettleStep`; the field `flow` of `wfExecution`): `live` (the steps enqueued, by id, each with its node and the loop it is in), `waits` (merges some branch has reached), `loops` (each with its items' count, size and round), `last` (each step's last id by name). *Settle step* (`workflows.settle`) moves it on **inside** `workflows.execution.stepDone`, whose expected-sequence commit settles two branches ending at once. A run started before this keeps no flow and goes on as it did.
- **Held items**: `wfHold` (`execution`, `key`, `order`, `items`), made in the same commit. The next step's job gets `refs` (`{key, from, count, parts, input}`) in place of items; *What a step reads* (`workflows.reads`) names the records to read, and a step whose items are not there yet is tried again. Deleted with the run.
- **`$node` reads by id**: a step reads only the earlier steps its parameters name, each as it last ran, so a loop of hundreds of rounds does not read them all.
- **A Delay** before a merge delays the merge; one at the end of a round delays the next round.
- **Checks** (*Check workflow*, `workflows.check`; *May connect steps*, `workflows.mayConnect`): a ring, an output that is gone, a Switch without cases, a loop that repeats nothing, or whose steps lead out of it or are led into from outside.
- **`workflows.make`** takes `also: [{after, output?}]` on a step, the other branches a Merge brings together.
- **The list** (`workflows.chain`): a step that several branches lead to comes after them, as deep as the step they part at, with `joins` naming them; `outs` are a step's ways out, each `{output, name, label}`.

### Changing the draft, and the canvas
- **One gesture is one command.** `workflows.draft.change` takes `{change}`: `{kind: move|arrange|connect|insert|remove|case|back, …}`. `PlanEdit` (`workflows/canvas.go`) makes the change on a copy of the draft, checks it, and writes the difference; the difference the other way is what takes it back, so an undo is exact, also of a deleted step with its settings and lines. A page may send only one command for a gesture, which is why these are not several.
- **`workflows.canvas`** (query): `{nodes, edges, problems}`, with a place for every step: the one it was dragged to, or one `layout.go` gives it, which makes way for the steps that were dragged.
- **Undo** is the caller's to keep: `{kind: back, undo}` takes back only what that change made, and is refused in words when another person's change stands in its way.

### A run on the canvas
- **The run counts as it goes**: `flow.tally` on `wfExecution` holds, for each step of the version it runs, how often it ran, how often it failed, how many items each way out gave and its last step's id (`tallied`, `gave` and `FailStep` in `workflows/flow.go`), written in the commit that settles a step. So a run of a thousand rounds draws as cheaply as one of three, and nothing reads the steps' items to draw it. A run from before this has no count, and its page shows the list alone (`known: false`).
- **`workflows.runCanvas`** (query, `RunCanvasOf` in `runcanvas.go`): the version the run runs, each step where it stands on the workflow's canvas now or laid out when it is gone from it, with `status` (running, waiting, succeeded, failed, stopped, or empty: not reached), `says` (*Round 2 of 5*, *Waiting for the other branches*, *Done, ran 3 times*) and how many `items` took each line. A query's graph is named `qry-<app>-<query>` in the query's own case.
- **A run's items as a sample**: `{kind: sample}` of `workflows.draft.change` keeps what a step gave in a run as its sample, which *Test step* on the steps after it and their variables use.

### Workflows that call others
- **The step** *Run another workflow* (`wf.call`, `workflows/calls.go`): starts a run of the chosen published workflow for each item, on or off, at most 200 (more says to put a Loop before it). Its trigger data is *Start it with*, or the item itself. That run has its own steps, count, roles and hourly limit; its id is a hash of the step's id and the item's place, so a job run twice starts it once.
- **Waiting costs nothing**: `workflows-runStep` starts the runs and ends without settling, so the step stays under way in its run's flow; no job is held and no process remembers it. Each run ends in its own time, and the trigger `workflows-onRunEnded` leaves the job `<run>-ended` (`workflows-runEnded`). The last of them settles the waiting step (`Answer`) with what they gave, in the order of the items. *Go on without waiting for it* settles the step at once, each item with its run's id in `run`.
- **What a run gives** is what its last steps gave, those with no step after them, a loop's rounds too. It is held whole as `wfHold` records of the key `result` (`Flow.Result`), since a step's own record is cut at 64 KB. An item that leaves an If by a way with no line, where the other way has one, goes no further and is not given.
- **Failing and cancelling**: the step fails with the first run that failed or was cancelled, naming the workflow and its error, once all have ended. A run that fails or is cancelled cancels the runs it waited for; those it did not wait for go on.
- **When it fails, run** (`wfWorkflow.onFail`, in Settings): a failed run starts that workflow at `<run>-fail` with `{workflow: {id, name}, run, step, error, startedAt, data}`. A run started so starts none itself, so a broken one cannot go round. It applies at once, without publishing.
- **Round in a ring**: Ping may run Pong and Pong Ping, so runs carry `depth` and the eleventh in a row is refused; one workflow may not run itself. The hourly limit counts runs started by a trigger, a step and a failure.
- **Checks**: publishing refuses a step with no workflow, one worked out by an expression (nothing could then check it), one gone or not published, and the workflow itself. **Deleting** a workflow empties *When it fails* where it was named; a step that runs it fails, saying the workflow is gone, until another is chosen.
- **Test step** does not run the other workflow, since that is a real run with real effects: it says to run this one once and press *Use as sample*.

Measured 2026-12-31 on a small machine: a loop of 500 rounds, one item each, took 34 seconds, one after the other.

Tests: `go test ./features/workflows/...`, and Forge's crm fixture, `TestWorkflowsBranches`, `TestWorkflowsCanvas`, `TestWorkflowsRunCanvas` and `TestWorkflowsCalls`.

## Changed in forge 60f-2: a support ticket starts a workflow
Built 2026-12-31.

- **`trigger.ticket`** takes `on` (`opened`, the default, `dueSoon`, `solved`), `team` (a support team by its id or its name; any when empty) and `priority` (that one or a higher one; any when empty). `$trigger` is `{event, id, record, team, assignee, due}`, `team` the name and `due` `{for, at, what, left}` for `dueSoon`: `what` is *its first answer* or *its solution*, `left` such as *25 minutes*.
- **`workflows-onTicket`** listens to `supTicket`. A ticket in Spam starts none; one taken out of Spam counts as opened. `dueSoon` is the ticket's `warned` being written ([Support.md](Support.md) › *Changed in forge 60f-2*), and its run's id is made of the target and its time, so one warning starts a workflow once.
- **Ready-made**: `ticket-due` and `ticket-urgent`, both a message in a channel.

Tests: `go test ./features/workflows/...`, and Forge's crm fixture, `TestWorkflowsOnTickets`.
