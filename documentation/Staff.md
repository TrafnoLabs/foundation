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
| `staff.person.delete` | administrator | for somebody added by mistake: who reported to them reports to their manager |
| `staff.team.add`, `.update`, `.delete` | administrator | deleting a team leaves its people, in no team |

**Queries**: `staff.directory {left?}` (everybody, with the chart), `staff.person {id}`, and `staff.card {user}` for the profile card. **Tools**: `staff.findPeople` and `staff.changePerson`, which keeps the command's rules. No model is called in the app.

**Roles**: `staffAdmin`, which the installer has, and `staffMember`, which every member has and no guest.

**Who reports to whom** is worked out by *Staff tree* (`staff.tree`, pure: `staff.Tree`), never by a graph's own expressions. For each person it gives the boss, the level, the chain of managers, the reports, how many are below, whether they have left, and the **approver**: the nearest manager up the chain who still works here and has a sign-in. With none, the approver is empty and the administrators decide. Its `problem` says why a change is refused. Whatever needs somebody's approval asks this node, so a manager who leaves never leaves a request with nobody.

**On the profile card** (`People.md`): the client that has the app adds a section at `people.cardSection`: *Reports to* and *Direct reports*.

**Leaving Axiom** (`records/personal`): a person's own entry goes with them when their account is deleted.

Tests: `features/staff` (`Tree_test.go`), `features/staff/app`; Forge's `starter` `TestStaffDirectory`.
