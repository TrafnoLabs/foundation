# Time tracking

The `timetrack` library app (`backend/features/timetrack`, forge 47c) keeps the time people spend on tasks and other work. It is seeded and installed in every tenant at start by its wiring hook (`wiring/timetrack.go`, `timetrack.SeedApp`), as People is.

## Built in forge 47c-1

Built 2026-12-08.

### Records

| Type | What it holds | Access |
|---|---|---|
| `timeEntry` | `user`, `title`, the subject worked on (`subjectEntity`, `subjectId`; empty for other work), `project`, `start`, `end` (empty while the timer runs), `minutes`, `billable`, `note`, `source` (`timer`, `manual` or `block`, with `block` the planned block's event id), `week` (the Monday, UTC, of its start) and `state` (`open`, `submitted`, `approved`). Indexes `byUser` (user, start), `bySubject`, `byWeek` | A person reads their own; changes their own while `state` is `open`; a Time manager (or the tenant's Owner) reads and changes everyone's |
| `timeTimer` | A person's timer, its id their user id: `entry` (the running entry's id, empty when stopped), `title`, `startedAt` | Their own; a Time manager reads all |
| `timeWeek` | A person's timesheet, id `<user>_<Monday>`: `state`, `minutes`, `submittedAt`, `approvedBy`, `approvedAt`, `note` | See *Built in forge 47c-2* |

### Commands

- **`timetrack.start {title, entity?, id?, project?, note?, billable?}`**, its target the caller's user id (`timeTimer`): ends the entry running (its `end` and `minutes` set), makes a new `timer` entry, and points the timer at it, in one commit. Starting the subject already running commits nothing. Since the commit expects the timer as read, **two devices starting at once leave one running entry**: the second is decided again against the first's timer and ends its entry.
- **`timetrack.stop {note?}`**: ends the running entry and clears the timer; `no_timer` when none runs.
- **`timetrack.log {title, start, end? | minutes?, entity?, id?, project?, note?, billable?, source?, block?}`**, its target the new entry's id: start and end are RFC 3339 instants, stored in UTC; an entry is 1 minute to 24 hours; `source: block` needs `block`.

Entries may also be edited with `record.update` within the row rules. The commands' manifest action is `entity:timeEntry.create`.

### Roles and settings

*Time manager* (`manager`, the installer role) reads and changes everything; *Member* (`member`, `members: true`) is held by every member without a grant and tracks their own time. The settings section `app.timetrack` holds `approval` (whether submitted timesheets wait for a manager, off) and `maxHours` (the longest a timer may run, 10), both read from 47c-2.

### Tools

`timetrack.startTimer`, `timetrack.stopTimer`, `timetrack.logTime` (a new id per call) and `timetrack.summary {from?, to?, group?}`: the caller's minutes and hours per subject, day or project over UTC days (this week by default), the total and the entry running now.

### Tests

`go test ./features/timetrack`: `TestTimer` (one running entry, same subject twice, stop, refusals, others' time hidden, the manager reading it), `TestTwoDevicesStartOneTimer` (four starts at once leave one running entry and four entries), `TestLog` (minutes, end, week, refusals, submitted entries refused with `row_rule`) and `TestTools`.

## Built in forge 47c-2

Built 2026-12-08: timesheets and forgotten timers.

- **`timetrack.submit {week}`**, its target `<user id>_<Monday>` (`timeWeek`): makes or reopens the caller's week as `submitted` with its total `minutes`; refused when `week` is not a Monday, the target is not the caller's, the week is not `open`, or an entry of the week still runs.
- **`timetrack.approve`** and **`timetrack.reject {note}`** on the same target: a Time manager only (*Has role* `manager` on the tenant), never on their own week for approve. Approve needs a `submitted` week; reject reopens a submitted or approved one with its note.
- **The `onWeekChanged` trigger** (as the app) gives every entry of the week the week's state, so the entries' row rule (their person changes only `open` ones) makes a submitted or approved week read-only. With the `approval` setting off it approves a submitted week at once.
- `timetrack.start` and `timetrack.log` refuse an entry in a week that is not `open`.
- `timeWeek` rules: a person makes their own week `open` or `submitted` and changes it while it is not `approved` (so they may withdraw a submitted week by setting it `open`); a Time manager changes any.
- **Forgotten timers**: the `onLongTimers` trigger runs every hour and sends `timetrack.expire` (target the person's user id) for each timer running longer than `maxHours`. That command ends the entry `maxHours` after it started, sets `flagged` and adds a note, and clears the timer. It is refused (`timer_not_long`) while the timer is younger, and by the row rules for anyone but the person and the app.
- Tool `timetrack.submitWeek {week?}` (this week by default).
- Tests: `TestTimesheets` (submit, refusals, approval by a manager only, entries following, send back and submit again, a running timer refusing), `TestSubmitWithoutApproval`, `TestExpire`.

## Built in forge 47c-3

Built 2026-12-08: a task's time spent.

- **`taskItem.spentMinutes` follows its entries.** The `onEntryChanged` trigger (as the app, its own changes included) recomputes the sum of the entries' minutes for the task an entry is on, and for the task it was on before a move. `old` holds only the values a change replaced, so the earlier task is `old.subjectId`. It writes the sum with `record.update` when it differs. The planner already plans `estimateMinutes − spentMinutes` (forge 46a), and changing the field plans the person again.
- **Tasks is an optional app of Time tracking** (`requires.optionalApps: ["tasks"]`), not the other way round. Time tracking's manifest lists `taskItem` among its entities, and its *Task time* role (`taskTime`, held by the app itself) reads and updates tasks. Its document carries Tasks' entity types in `appParts`. The trigger runs only while Tasks is installed.
- **Seed order matters:** Tasks must be published in a tenant before Time tracking is imported. The wiring seeds features in name order, so `tasks` comes before `timetrack`.
- Test: `TestSpentMinutes` (logged, changed, moved to another task, deleted). The fixture seeds Tasks first.

## Built in forge 47c-4

Built 2026-12-08: the pages, in Forge's Tasks app, and what they needed here.

- `timeWeek` has a **`person`** relation to `user` (set by `timetrack.submit`), so an approvals list can expand the person's name; the text `user` field is now titled *User id*.
- `timetrack.Files()` gives the app's files, so Forge's starter seeds Time tracking with the other library apps (after Tasks).
- **`workbench.sideBarItem`** (`frontend/common/src/workbench/points.ts`, `sideBarItems`): small items at the foot of the side bar, above the notification bell, each `{ component }` given `{ registry }` and drawing nothing when it has nothing to show. Forge's running timer is the first.
- The server-driven UI's icons gain `timer` and `chevron_left`.
- The pages themselves (My time, Approvals, the task tab's timer, *Log this block*, the side bar timer) are described in Forge's `TaskboardApp.md` › *Built in part 47c-4*.

## Changed in forge 099-095: the person's own week
- `timetrack.start`, `timetrack.log`, `timetrack.summary` and *Submit week* work out days and weeks in the zone of the person's profile (`peopleProfile`, UTC without one). Entries made before keep the week they have.
- **`timetrack.today`** gives `{zone, today, week}` for whoever asks (`week` its Monday), and runs again at their midnight. A page takes the day from it and never works it out from `now()`.

## Changed in forge 099-125: *Timesheets* in My day

`timetrack.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): weeks of others that wait for a Time manager, and the person's own weeks that were sent back, with the note.

## Changed in forge 55m-1: hours that are billed

Billing puts billable entries on an invoice ([Billing.md](Billing.md#built-in-forge-55m-1-billable-hours-on-an-invoice)). For that the Billing owner and Bookkeeper read entries with `billable` on, whoever's they are; what is not billable stays between its person and the Time manager. The index `byBillable` (`billable`, `start`) serves it. Billing keeps what it billed in its own records and changes nothing on an entry.
