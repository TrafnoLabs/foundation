# Staff

The `staff` library app (`backend/features/staff`): who works in the business, in which team, and who reports to whom. Its pages are Forge's `staffapp` (*Staff*).

## Built in forge 65a-1: the directory
**`staffPerson`** is a person who works here: `name`, `user` (their sign-in, when they have one), `jobTitle`, `team`, `manager` (the one who approves), `alsoManagers` (shown, and approving nothing), `location`, `kind` (`employee`, `contractor`, `other`), `email`, `phone`, `starts` and `left` (their last day). It is a record of its own beside the sign-in, so a contractor without one is in the chart too. A member's id is `u-<user id>`, so adding everybody twice adds each once. **`staffTeam`** is `name` and `description`.

The directory holds only what every colleague may know. Home address, pay, date of birth and the like never go in `staffPerson`: they need a record that only some may read.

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
