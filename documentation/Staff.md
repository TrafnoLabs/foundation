# Staff

The `staff` library app (`backend/features/staff`): who works in the business, in which team, and who reports to whom. Its pages are Forge's `staffapp` (*Staff*).

## Built in forge 65a-1: the directory
**`staffPerson`** is a person who works here: `name`, `user` (their sign-in, when they have one), `jobTitle`, `team`, `manager` (the one who approves), `alsoManagers` (shown, and approving nothing), `location`, `kind` (`employee`, `contractor`, `other`), `email`, `phone`, `starts` and `left` (their last day). It is a record of its own beside the sign-in, so a contractor without one is in the chart too. A member's id is `u-<user id>`, so adding everybody twice adds each once. **`staffTeam`** is `name` and `description`.

The directory holds only what every colleague may know. Home address, pay, date of birth and the like never go in `staffPerson`: they are in `staffPrivate`, `staffPay` and `staffFile` (*Built in forge 65d-1*, below).

| Command | Who | What |
|---|---|---|
| `staff.person.add`, `staff.person.addMembers` | administrator | one person, or every member of the tenant not there yet (no guest) |
| `staff.person.update` | administrator; a person for their own `location`, `email` and `phone` | a manager who would close a circle is refused |
| `staff.person.leave`, `staff.person.return` | administrator | their last day, and taking it back. Leaving does not take their sign-in away: that is done on *Users* |
| `staff.person.delete` | administrator | for somebody added by mistake: who reported to them reports to their manager. Refused once they have time off: they leave instead |
| `staff.team.add`, `.update`, `.delete` | administrator | deleting a team leaves its people, in no team |

**Queries**: `staff.directory {left?}` (everybody, with the chart), `staff.person {id}`, and `staff.card {user}` for the profile card. **Tools**: `staff.findPeople` and `staff.changePerson`, which keeps the command's rules. No model is called in the app.

**Roles**: `staffAdmin`, which the installer has, and `staffMember`, which every member has and no guest.

**Who reports to whom** is worked out by *Staff tree* (`staff.tree`, pure: `staff.Tree`), never by a graph's own expressions. For each person it gives the boss, the level, the chain of managers, the reports, how many are below, whether they have left, and the **approver**: the nearest manager up the chain who still works here and has a sign-in. With none, the approver is empty and the administrators decide. Its `problem` says why a change is refused. Whatever needs somebody's approval asks this node, so a manager who leaves never leaves a request with nobody.

**On the profile card** (`People.md`): the client that has the app adds a section at `people.cardSection`: *Reports to* and *Direct reports*.

**Leaving Axiom** (`records/personal`): a person's own entry goes with them when their account is deleted.

Tests: `features/staff` (`Tree_test.go`), `features/staff/app`; Forge's `starter` `TestStaffDirectory`.

## Built in forge 65b-1: time off
**`staffPolicy`** is a kind of time off, and only data: `name`, `paid`, `days` a year (empty for no limit), `accrual` (`year`, all at once, or `month`, a twelfth each month), `carry` (how many days go over to the next year), `approval`, `from` (the first year counted) and `archived`. Axiom knows no country's rules. *Start with the usual kinds* (`staff.policy.addUsual`) adds Vacation (15 days, 5 carry over), Sick leave (5 days, not approved, the manager is told) and Unpaid leave (no limit).

**`staffTimeOff`** is a request: `person`, `user`, `approver`, `policy`, `start`, `end`, `part` (`full`, `morning`, `afternoon`), `dates`, `days`, `note`, `state` (`asked`, `approved`, `declined`, `cancelled`), `decidedBy`, `decidedAt`, `reason`. **`staffAdjust`** is days an administrator gives or takes: `policy`, `year`, `days`, `reason`.

**Who may read them**: the person, their approver and the staff administrators (row rules on `user` and `approver`). Colleagues learn only that somebody is away, from `staff.away`, and never which kind.

| Command | Who | What |
|---|---|---|
| `staff.policy.add`, `.update`, `.archive`, `.restore`, `.addUsual` | administrator | the kinds |
| `staff.policy.delete` | administrator | only a kind nobody has used; one that was used is archived |
| `staff.timeOff.ask` | a person for themselves; an administrator for anybody | counts the days. What an administrator puts in for somebody else is approved at once, and so is a kind that needs no approval |
| `staff.timeOff.update` | the person, an administrator | new days or another kind are asked for again; a new note alone keeps the approval |
| `staff.timeOff.cancel` | the person, an administrator | takes it back, before or after approval. **A request is never deleted**, since balances are worked out from it |
| `staff.timeOff.approve`, `.decline` | the approver, an administrator | nobody approves their own, but for an administrator with nobody above them |
| `staff.timeOff.settle` | the app itself | gives waiting requests the approver the directory names now |
| `staff.adjust.add`, `.delete` | administrator | days by hand |

**Counting** is two pure nodes, never a graph's own expressions. *Staff days* (`staff.days`: `staff.Count`) leaves out days the person does not work (their working hours in People) and the business's holidays; a request keeps the dates it was counted for. *Staff balances* (`staff.balances`: `staff.Balances`) gives what each person has of each kind in a year: for the year, carried over, given, taken, planned, waiting and left. The first year is in proportion to the first day, days are carried over only from the kind's first year on, and what somebody owes goes over to the next year. A request over New Year is taken from both years. Somebody may ask for more than they have: both are told, and the approver decides.

**What follows by itself**: a request notifies the approver (with none, the staff administrators, or the tenant's owners when nobody has that role), a decision notifies the person, and approved time off becomes a `peopleAway` period with `source: hr`, taken out when it is taken back, so the profile card, free time in Calendar and the notices in chat know it ([People.md](People.md)). The approver is looked at again when the directory changes, and every night.

**Queries**: `staff.policies`, `staff.timeOff {person?, year?}` (requests with balances), `staff.request {id}`, `staff.toDecide`, `staff.away {from, to}`, `staff.countDays` (for the dialog, before asking), `staff.myDay` (*Time off to approve* on *My day*). **Tools**: `staff.myTimeOff`, `staff.askTimeOff`, `staff.decideTimeOff`, under the commands' rules.

**Leaving Axiom** (`records/personal`): time off and days given stay with the business.

Tests: `features/staff` (`TimeOff_test.go`); Forge's `starter` `TestStaffTimeOff`.

## Built in forge 65c-1: expense claims
**`staffClaim`** is what somebody asks back: `title`, `person`, `user`, `approver`, `state` (`draft`, `sent`, `back`, `approved`, `paid`), `total`, `count`, `gaps` (how many of its expenses are not finished), `sentAt`, `decidedBy`, `decidedAt`, `reason`, `paidAt`, `paidHow`. **`staffExpense`** is one expense in it: `claim`, `date`, `vendor`, `amount`, `category`, `note`, `receipt`, with `reading` and `notes` for what was read. Every expense is in a claim. **`staffCategory`** is a kind of expense, with the account it counts as in Billing, and **`staffSettings`** (one record, `staff`) holds the currency claims are in: one for the business, so what was paid abroad is typed as what it cost at home.

The person, their approver and the staff administrators read a claim (row rules, as for time off).

| Command | Who | What |
|---|---|---|
| `staff.claim.add`, `.update`, `.delete` | the person, an administrator | starts one, renames it, deletes it with its expenses and receipts. Only a draft or one that was sent back is changed or deleted, since an approved claim says what the business owes |
| `staff.expense.add`, `.update`, `.delete`, `.read` | the same | its expenses; `read` has a receipt read again |
| `staff.claim.send`, `.recall` | the same | refused while an expense lacks its day, its amount, or both whom was paid and what for. What an administrator sends for somebody else is approved at once |
| `staff.claim.approve`, `.sendBack` | the approver, an administrator | nobody approves their own, but for an administrator with nobody above them. Sent back always has a reason, and an approved claim can still be sent back |
| `staff.claim.pay`, `.unpay` | administrator | says that it was paid back, on which day and how, or that it was not. **No money is moved** |
| `staff.category.add`, `.update`, `.archive`, `.restore`, `.delete`, `.addUsual` | administrator | the kinds; one an expense has is archived, not deleted |
| `staff.settings.set` | administrator | the currency |

**With Billing installed** (`requires.optionalApps`; without it receipts are typed by hand and nothing goes to the books):
- A receipt with no amount typed is read by Billing's own reader, `billing-readReceipt` ([Billing.md](Billing.md)), in the job `staff-receiptRead`. It fills in only what its person left empty, and the person checks it before sending. One in another currency, or that cannot be read, says so.
- A claim paid back becomes one **draft** expense in Billing for each of its own, in the job `staff-claimBooks`, with a copy of the receipt and the account of its kind. Its id is `staff-<expense id>`, so it is there once however often the job runs. *Not paid back* deletes those still drafts and leaves what was posted. Where Billing has no accounts yet, the job sets up the usual ones first.

**Queries**: `staff.claims {all?}`, `staff.claim {id}`, `staff.claimsToDecide`, `staff.categories`; `staff.myDay` also lists claims to approve and to pay back. **Tools**: `staff.myClaims`, `staff.claimExpense`, `staff.changeClaim`.

**A trigger on a record's change is given only the fields that changed**, so the app's triggers read the record as it is now for the rest.

**Leaving**: somebody with a claim is not deleted from the directory, they leave; and claims stay with the business when their account is deleted.

Tests: `features/staff/app`; Forge's `starter` `TestStaffClaims` and `starter/crm` `TestStaffClaimsInBilling`, `TestStaffClaimsBeforeTheBooks`.

## Built in forge 65d-1: private records
What only the person and the staff administrators may know is kept in types of its own, never in `staffPerson`, which every member reads.

- **`staffPrivate`** (its id is the person's): `homeAddress`, `personalEmail`, `personalPhone`, `birthDate`, `contacts` (at most 3, whom to call in an emergency), which the person writes; `idNumbers` (at most 5) and `note`, which an administrator writes; `filledAt`, when an address and somebody to call were both there.
- **`staffPay`**: `from`, `amount`, `currency`, `per` (`year`, `month`, `hour`), `note`. What was agreed, from a day on; nothing is paid from it. At most 200 lines a person.
- **`staffFile`**: `title`, `kind` (`contract`, `id`, `review`, `other`), `file` (at most 25 MB), `date`, `shared` (whether the person reads it). At most 200 a person.

**Who may read them** is a rule on the types, so it holds whatever role somebody has: the person the record's `user` names (of a file only while it is `shared`) and whoever holds `staffAdmin`, both only with a second step at sign-in (`principal.secondStep()`), and the app itself. An owner, an administrator of the tenant, a Super Administrator, a manager, an agent and a guest are not in it. All three are `closedToAi` and no tool reads them.

| Command | Who | What |
|---|---|---|
| `staff.private.set` | the person for their own fields; an administrator for all | changes what is given, and makes the record the first time. The administrators are told that a person changed their details, never what |
| `staff.pay.add`, `.update`, `.delete` | administrator | a line of pay |
| `staff.file.add`, `.update`, `.delete` | administrator | a file. Its content is not replaced: another version is another file |
| `staff.private.delete` | administrator | the details, the pay and the files of one person, for good |
| `staff.private.follow` | the app itself | gives the records the sign-in the directory names now |

Every one of these graphs is `private`, so no run keeps a value.

**Another sign-in**: only a staff administrator gives an existing person another one, since it opens their private records. The trigger `staff-onSignIn` then sends `staff.private.follow` a moment later.

**Deleting is for good.** A delete makes a `staffPrivateWork`, which holds ids only, and the trigger `staff-onPrivateWork` runs *Erase deleted records* with *Files* ([Records.md](Records.md)) as the app, then takes it out; `staff-onPrivateNight` does so again each night for anything left. A copy of the server made before still holds them, and the page says so. `staff.person.delete` is refused for a sender who may see that there are any. When somebody leaves, their records stay until an administrator deletes them.

**Queries**: `staff.private {person}` gives `{may, needsSecondStep, own, mayChange, details, pay, files}`, and to anybody who may not see them `{may: false}` alone, whether there are any or not. `staff.privateLeft` lists, for an administrator, who left or is out of the directory and still has some.

**Leaving Axiom** (`records/personal`): these stay with the business, as proof of what was agreed.

Tests: Forge's `starter` `TestStaffPrivate`.

## Built in forge 65e-1: policies to confirm
People read *policy*; in the code it is a `paper`, since `staffPolicy` is a kind of time off.

- **`staffPaper`**: `title`, `about`, `page` (the id of a Docs page; empty for a PDF), `teams` (empty for everybody), `within` (days to confirm, 14), `statement`, and what its publishing sets: `edition`, `number`, `publishedAt`, `hash`, `everybody`, `readers`; `archived`.
- **`staffEdition`** (`<paper>-<number>`): what was published, which never changes: `title`, `document` (a copy of the page, *Copy page to a file*) with its `text` and `hash`, or `file` (a PDF, at most 25 MB); `changes`, `askAgain`, `askedAt`, `askedBy`; and `everybody`, `readers`.
- **`staffConfirm`** (`<edition>-<person>`, so each confirms once): `paper`, `edition`, `number`, `person`, `name`, `user`, `statement`, `at`, and `by` when an administrator entered it. Closed to AI. Read by the person and the staff administrators.

**Who has confirmed** is worked out by *Policies confirmed* (`staff.papers` in `nodes/papers.go`, `Papers.go`) and nowhere else, from the directory as it is today: somebody confirmed the edition that holds, or an earlier one with no edition after it that asks again. It is due `within` days after the edition that asked, or after their first day when that is later. Before their first day it is `soon`.

| Command | Who | What |
|---|---|---|
| `staff.paper.add`, `.update` | administrator | a policy, which nobody sees yet |
| `staff.paper.publish {document, text, hash \| file, changes?, askAgain?}` | administrator | the next edition. The first one always asks. `fn-staff-publishPaper` sends it with a copy of the page, made as the caller |
| `staff.paper.archive`, `.restore` | administrator | asks nobody any more; what was confirmed stays |
| `staff.paper.delete` | administrator | with its editions, while nobody has confirmed it; after that it is archived instead, since it says what somebody agreed to |
| `staff.paper.confirm {paper}` | the person | the edition that holds now. A second time writes nothing; an older one is refused |
| `staff.paper.confirmFor {paper, person, on?}`, `.unconfirm` | administrator | confirmed on paper, and taking such an entry back; what people confirmed themselves stays |
| `staff.paper.settle` | the app itself | gives the policies of a team to the people who are in it now |

**Who reads them**: a row rule on `everybody` and `readers`, both empty until it is published. `staff-onReader` settles them when the directory changes, `staff-onPaperDay` each morning.

**Notifications**, each once by its key for a version: when it asks somebody, the day before the last day, when it is late; and on Mondays one line to the staff administrators while anybody is.

**Queries**: `staff.papers` (the caller's, and for an administrator all with counts), `staff.paper {id, edition?}`, `staff.paperPeople {id}` and `staff.paperPages` (administrator). `staff.myDay` starts with what is still to be confirmed.

**Leaving Axiom**: these stay with the business, as proof.

Tests: `features/staff` `TestPapers`; Forge's `starter` `TestStaffPapers`.

## Built in forge 65f-1: checklists for who joins, leaves or changes jobs
- **`staffTemplate`**: `name`, `for` (`joining`, `leaving`, `change`), `steps` (at most 50: `{id, title, note, who, named, days, kind}`), `archived`. Read by the staff administrators.
- **`staffChecklist`**: `person`, `user`, `approver` (the line manager), `name`, `template`, `for`, `day` (what its dates count from), `state` (`active`, `done`, `stopped`), `total`, `done`. Read by the person, the line manager and the staff administrators.
- **`staffStep`** (`<checklist>-<template step>`): `checklist`, `person`, `who` (`person`, `manager`, `admins`, `named`), `named`, `doer` (the sign-in who does it now; empty for the staff administrators), `approver`, `title`, `note`, `kind` (`do`, `details`, `policies`), `days`, `due`, `moved` (the date was set by hand), `state` (`open`, `done`, `skipped`), `doneAt`, `doneBy`, `rank`, and its checklist's `list`, `for`, `day` and `stopped`, for a doer who may not read that. Read by its doer, the line manager (but not a `details` step) and the staff administrators.

**Who does a step, and by when**, is worked out by *Staff steps* (`staff.steps` in `nodes/steps.go`, `Steps.go`) and nowhere else. Dates count from the day in calendar days; one on a weekend or a holiday of People is the working day before, but what comes on or after the day is never before it. A step of somebody without a sign-in, or who left, is the administrators'. A step that was done stays with who did it.

| Command | Who | What |
|---|---|---|
| `staff.template.add`, `.update`, `.setStep`, `.dropStep`, `.copy`, `.archive`, `.restore`, `.delete`, `.addUsual` | administrator | the templates; no checklist already begun changes |
| `staff.checklist.start {person, template, day?}` | administrator | the checklist and its steps in one commit. A second running one of the same template for the same person is refused |
| `staff.checklist.update {name?, day?}` | administrator | another day moves the steps still to do, but for those moved by hand |
| `staff.checklist.stop`, `.resume`, `.delete` | administrator | stopped, it asks nobody; deleted, its steps go with it |
| `staff.step.add`, `.update`, `.delete` | administrator | this checklist alone. An empty `due` counts from the day again |
| `staff.step.done`, `.skip`, `.reopen` | its doer, an administrator | |
| `staff.checklist.count` | the app itself | how much is done, and whether it is finished |

`staff.private.set` ticks the person's open `details` steps once there is an address and somebody to call, and `staff.paper.confirm` their `policies` steps once no other policy is left, each in its own commit. `staff.timeOff.settle` gives checklists and open steps to whoever has them now when a manager, a sign-in or a last day changes. `staff.person.delete` deletes the person's checklists.

**Notifications**, each once: whoever has steps, when a checklist begins (one message each), and the staff administrators when it is finished.

**Queries**: `staff.templates`, `staff.checklists {person?, state?}`, `staff.checklist {id}`, `staff.mySteps` (to do, and the caller's own checklists). `staff.myDay` starts with the steps due by tomorrow. **Tools**: `staff.myChecklists`, `staff.tickStep`.

**Leaving Axiom**: checklists and steps stay with the business.

Tests: `features/staff` `TestSteps`, `TestDueOn`; Forge's `starter` `TestStaffChecklists`.

## Changed in forge 099-182: newest first
Time off and claims are listed newest first.
