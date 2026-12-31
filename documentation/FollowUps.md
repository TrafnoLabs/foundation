# Follow-ups by template

The follow-ups library app (forge iteration 61): templates of steps for keeping in touch with somebody, and plans of one's own for each person. Foundation holds the `followups` library app: its entity types, roles, commands, queries and triggers as graphs, over what `features/followups` works out. Forge seeds it into every tenant after the `crm`.

## Built in forge 61a: templates and plans

`features/followups/app` (`followupsapp`, app id `followups`) is laid out as `crm`'s: `files/app.json`, `files/entities/*.json`, `files/graphs/*.json`, embedded as `followupsapp.Files`, and given as an export document by `followupsapp.Document()`. Forge's `starter.LoadApps` loads it right after `crmapp.Files`, since it requires `crm` (`crmContact`, `crmCompany`, `crmDeal`, `crmActivity`); `people` is optional, for hours, days off and holidays. It has no page of its own.

A **template** is a list of steps for keeping in touch with somebody. Put on a contact, a company or a deal it becomes a **plan** of theirs, whose steps may then differ. **A plan's step is a CRM follow-up** (`crmActivity`) while it is being done, so reminders, the *Follow-ups* page, *My day* and the timeline work as they do for any follow-up; nothing is ever sent by itself.

### Entity types (owner `app:followups`)
- ***Follow-up template*** (`fuTemplate`): `name`, `description` (when to use it), `for` (what a plan of it is about), `owner`, `shared` (else its owner's alone), `archived`, `steps`.
- ***Follow-up plan*** (`fuPlan`): `name`, `template` and `templateName` (which stays when the template is deleted), `contact`, `company`, `deal`, `aboutEntity`, `aboutId`, `aboutTitle` and `aboutLink` (what it is about, in any app), `channel` (how this person is reached), `owner`, `zone`, `status` (`active`, `paused`, `finished`, `stopped`), `why`, `outcome` (`happy`, `notYet`, `noAnswer`), `current`, `step`, `due`, `startedAt`, `endedAt`, `steps`, and for the app's bookkeeping `round`, `dropped` and `ticked`.
- Both are written only by the app's commands (`access.commands`). **Their steps are one JSON list in the record**, so every change to a plan goes through one expected sequence. At most 50 steps; a title of 200 characters, a text of 20 000.

A step is `{id, kind, title, message, text, channel, who, after, unit}`. `after` and `unit` (`hours`, `days`, `workdays`, `weeks`) say when it is due after the one before it is over; `who` does it when that is not the plan's owner.

| `kind` | What it is | Its follow-up | It is over when |
|---|---|---|---|
| `do` | Something to do, then a message or none | `todo` the title and the message as `subject`, or the type `todo` with the title when there is no message | the follow-up is done |
| `tell` | A message to them | `subject` the title, `body` the text, `type` the channel | the follow-up is done |
| `wait` | Wait | none | the time has passed |
| `ask` | Ask how it went | as `tell` | the follow-up is done, or an outcome is chosen |

In a plan a step also has `state` (`ahead`, `now`, `done`, `skipped`), `why`, `followUp`, `began`, `due`, `at`, `by` and `outcome`, and `from` (the template's step) and `own` (changed for this plan), by which a page marks what is different for this person. `followups.plan` and `followups.on` give each step `says` and `thenSays` too, its title and message with their fields filled in, and the plan's own `step` is kept filled in. `step.add` takes `from`, and `own: false`, to put a removed step back as it was.

### Commands (installed as `followups.<type>`)
- `template.create {name, description?, for?, shared?, steps?, template?, plan?}` takes the steps given, or copies another template's or a plan's without what happened to that person; `template.update|archive|restore|delete`; `templateStep.add|update|move|remove`. A change to a template changes no plan already begun.
- `plan.start {contact?, company?, deal?, template?, steps?, name?, about?, channel?, owner?, zone?}` copies the steps and begins the first. It refuses an archived template and a second active plan of one template on the same person and thing.
- `plan.update {name?, channel?, owner?, about?}`, `plan.pause {why?}`, `plan.resume` (a paused or a stopped one), `plan.stop {why?}`, `plan.delete`, `plan.outcome {outcome, goBackTo?}`: *happy* finishes the plan and skips the rest, *not yet* goes back to a step or on with those left, *no answer* goes on.
- `step.add|update|move|remove|skip|reset|goBack` change one person's plan. A step that is over cannot be changed or removed, and nothing moves before it; `reset` puts a step back to what its template says now. A step's place is `behind`, the step it follows (empty for the first).
- `plan.keep` and `plan.forget` are the app's own (anyone else is refused with `app_only`).

### How a plan moves
**`followups.plan.keep {plan}` is the one way a plan moves**, and is worked out by the pure `followups.Keep(plan, around)` from the plan, its follow-ups, the owner's hours and days off, the holidays and the clock. It is level-triggered: it looks at how things are, never at which event came, so sending it twice, late or from two processes changes nothing more. In one commit it settles the step whose follow-up is done, begins the next, writes and deletes follow-ups with the sequence it read them at (`expect`), and enqueues the next look at the time a wait ends (`followups-wake`, id `followups-<plan>-<unix time>`).

- It is sent after each change (`onPlan`), when a follow-up of a plan changes or goes (`onFollowUp`), and by that job. Nothing polls.
- A follow-up's id is `fu-<plan>-<round>`, so a retry makes one. It names the plan in `source`.
- Its texts are filled when the step begins: `{{firstName}}`, `{{name}}`, `{{company}}`, `{{about}}`, `{{me}}`, each a stranger's text.
- **What a person types in the CRM is kept**: a follow-up's text, channel or date changed there stays, unless that part of the step is changed in the plan; a date moved there becomes the step's.
- *Done* taken back in the CRM opens the step again, unless the next one was already acted on. A follow-up deleted there skips its step, and the plan says why.
- A step is due at the start of its owner's working day; `workdays` leave out the days without hours, days off and the tenant's holidays (9:00, Monday to Friday, for whoever has no hours).
- A pause takes the open follow-up away and keeps when it was due. A plan with nothing left to do is finished, and goes on when a step is added or gone back to.

### What deleting does
| Deleted | What happens |
|---|---|
| A template | Plans begun from it go on, with its name as text |
| A plan | Its open follow-up goes too; what was done or sent stays on the timeline |
| A step | Its open follow-up goes; one that is over cannot be removed, since it says what happened: skip or go back instead |
| A contact, or the company or deal of a plan with nobody else | Their plans go with it |

### Queries
`followups.templates`, `followups.template` (with `seq`, which a page's form needs to take up a change), `followups.plans`, `followups.plan` and `followups.on {entity, id}` (the plans of a contact, company or deal, or about or following any other record).

### Roles
*Follow-up lead* (`fuLead`, the installer's) changes every template and plan. *Follow-up user* (`fuUser`, every member's) reads the shared templates, makes templates and plans and changes their own. A plan is read by its owner, leads, the tenant's owner, whoever has a step in it, and CRM sales reps. *Follow-up keeper* (`fuKeeper`, `byApp`) is the app's own.

When somebody deletes their account, their plans and shared templates stay with the tenant, by *Deleted person*, as the contacts and follow-ups they are about do. A template they kept to themselves goes with them ([MultiTenant.md](MultiTenant.md) › *Deleting an account*).

### Nodes (`features/followups/nodes`, wired in `wiring/followups.go`; both pure)
- *Change follow-up steps* (`followups.steps`): one change to a template's or a plan's steps, giving the fields to `set` or the `problem`.
- *Keep follow-up plan* (`followups.keep`): what `Keep` says, as `set`, `writes` for *Write records*, `wake` and `changed`.

Tests: `go test ./features/followups/...` (what a plan does next, each change, the nodes, the document), and Forge's `go test ./features/starter/crm -run 'TestFollowUpPlans$'`: templates, plans of two people from one template, one of them changed, follow-ups ticked off and taken back in the CRM, a wait, a pause, the outcomes, the rights, and what each deletion takes with it.

## Built in forge 61c: plans that follow work

A plan may follow a **task** (`taskItem`) or a **support ticket** (`supTicket`): `watchEntity` and `watchId`, given as `watch {entity, id}` to `plan.start` and `plan.update` (an empty id follows nothing). What a plan is about and what it follows are apart: Forge's pages give both when one is begun beside a ticket or a task. `tasks` and `support` are optional apps, so without them a plan is moved on by hand. Forge seeds `followups` after both.

### The step kind `until`
*Wait until* the work got somewhere. `stage` is `taken`, `doing`, `done` or `out`; `after` and `unit` say when to remind the person that it has not (0 never); `message` is the reminder's words, or empty for the usual ones (*Nobody has taken … yet*).

| `stage` | A task | A ticket |
|---|---|---|
| `taken` | somebody is assigned | somebody is assigned, or it was answered |
| `doing` | its status is of the category *doing* | assigned, and open, pending or on hold |
| `done` | its status is of the category *done* | solved or closed |
| `out` | it is done and marked as out in Tasks (`outAt`, forge 61d) | said by hand, with `step.pass` |

- **How far the work got is read from the work each time** (`Watched.Work()`, `work.go`), never kept in the plan, and a stage further on counts for those before it. A task that is proposed has got nowhere.
- **A reminder is a CRM follow-up of the type `todo`**, one for each time the step is begun. Ticking it off says it was seen (`asked`), and the step waits on. It goes away when the work gets there.
- **`followups.step.pass {step}`**, *It did*, goes on when nothing says so by itself: a ticket that is out, or a plan that follows nothing.
- **Overtaken**: a `tell` is skipped, with *Overtaken* as why, when the `until` after it is met already, also when its follow-up is open and not acted on. `always` on the step sends it anyway.
- **Work that will not be done** (deleted, or archived before it was done) makes a reminder at once: tell them, follow other work or stop the plan.
- **After going back** (*Not yet*), only work done since then counts (`since`), and for `out` only a mark made since, so the plan waits for the task to be finished again.

### What moves such a plan
Triggers `onTask` and `onTicket` send `plan.keep` to each plan whose `byWatch` index names the changed record, 500 at most for one change. Both need their app. 200 plans on one task went on in about 9 seconds on a build machine. Renaming a status's category changes no task, so the plans notice at their next look.

### Who sees what
`fuKeeper` reads tasks, their statuses and tickets, so a plan moves whoever its owner is. **What a query says of the work is read as the person asking**: `followups.plan` gives `watch {entity, id, seen, done, title, link, status, who, out, outIn}`, and `seen: false` with no title, status or names for work they may not open. A plan can only be made to follow work the person may read. `followups.plans` gives `waits`, true when the step it is at is an `until`, whose `due` is when it reminds.

Tests: `work_test.go`, `app/app_test.go`, and Forge's `go test ./features/starter/crm -run 'TestFollowUpWork'` (`FOLLOWUPS_MEASURE=200` measures).

## Built in forge 61e: from the chat, and by itself

### Tools
A command of an installed app is no tool of the chat by its name, so these are what a model works with. All act as the caller, and in an agent's run only on the records it was started for.
| Tool | What it does |
|---|---|
| `followups.find {contact?, company?, deal?, task?, ticket?, everyone?, over?}` | The plans that fit, 100 at most, and the templates that may be used |
| `followups.read {plan \| template}` | One with its steps and their ids, which `followups.change` takes |
| `followups.start {contact \| company \| deal, template \| steps, about?, follow?, channel?, owner?, name?, leaveSequences?}` | Begins a plan. `about` may be a few words; `follow` is the task or ticket |
| `followups.change {plan \| template, change, step?, values?}` (forge 61f) | Changes one person's plan, or a template's steps. `change` is `addStep`, `changeStep`, `moveStep` or `removeStep`, and for a plan also `skipStep`, `passStep`, `resetStep`, `goBack`, `changePlan`, `pause`, `resume`, `stop` or `outcome`; each sends the command that does it, with `values` as its arguments. Deleting is left to a person: `stop` keeps the plan. An agent's run may change the plans of the records it was started for |
| `followups.makeTemplate {name, steps \| plan \| template, description?, for?, private?}` | Makes a template |

### A template that begins by itself
`fuTemplate` has `begins` (`ticket`, or empty), `beginsTags`, `beginsOwner` and `beginsSince`. `followups.template.update` sets the first three, for a *Follow-up lead* (or the tenant's owner) who may read support tickets, since a plan tells its owner of the ticket and who wrote it; a copy of a template does not begin by itself.
- Trigger `onNewTicket` (with `support`) looks at a ticket that is made, or whose `tags`, `contact` or `company` changed, once it has a contact or a company (Support finds or makes the contact in a job of its own). It begins a plan from each template whose tags it has now and did not have before, unless the ticket is solved or closed or is older than `beginsSince`.
- The plan's id is `begun-<template>-<ticket>`, so an event delivered twice begins one. It is about the ticket and follows it. Its owner is `beginsOwner`, else whoever has the ticket, else the template's owner.
- A plan deleted by hand stays deleted, whatever else happens to the ticket, unless its tag is taken off and put on again. Archiving the template, or emptying `begins`, stops it; plans begun go on.
- Posts in a space begin nothing: what a space knows of an author is not given away, and they become a contact by a person's press.

### Leaving a sequence
Query `followups.sequences {contact}` gives the sequences of Go to market (an optional app) the contact is in, as the caller may see them, and `mayLeave`, whether the caller may take them out with `gtm.enrollment.exit`. Beginning a plan takes nobody out by itself.

Tests: Forge's `go test ./features/starter/crm -run 'TestFollowUpTools|TestFollowUpsBegin|TestFollowUpLeavesSequence'`, and from start to finish `TestFollowUpsWhole` and the golden test `followups-bug-report`.

## Changed in forge 40l: merged contacts
`followups.merge.follow` is what the CRM's merge calls for ([CRM.md](CRM.md) › *Built in forge 40l*): plans, and what a plan is about, name the one that was kept.
