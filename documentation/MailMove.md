# Moving or removing a mail account

`backend/features/mailmove` takes a mail account of the Mail app, with everything in it, to another tenant of the person who asks, or out of Axiom. The browser's side is two primitives, `mail.caution` and `mail.moves` (`frontend/common/src/ui/renderers/mail/`).

## Built in forge 7t

### Who, and what is refused
- **A person's own press only.** `mailMove.look`, `mailMove.start`, `mailMove.remove` and `mailMove.stop` are live calls and `mailMove.moves` a live query, all `ModelNever`: no tool, agent, app, guest or connected program has them. A personal account is its owner's to move; a shared one the tenant's Owner's.
- The address is sent along, typed by the person, and compared again on the server. A move asks `identity.MayKeepSecrets` as saving a password does.
- **Since 0.7** a move is refused too out of a business whose Owner turned off copying out (`Tenant.KeepsIn`, forge 79c-3; a removal is not), and into a tenant that asks for two-factor sign-in the person has not set up. The server's own log lines of a move name neither tenant.
- **A move is refused**, with what to do first, for a support address, a mailbox on Axiom's own servers (`mail.axiom`), a connection that does not work, is somebody else's to manage or is used by something else too, and while a message, a letter or a folder's change waits. A tenant is refused when Mail is not installed there or misses a field of Mail here, when the person may not make accounts there, when it has the address already, and when it signs in to Google or Microsoft with another registration (`oauth.SameApp`).
- **A removal** is refused only for a support address and while something waits, so an account that stopped working can be removed. A connection that something else uses, or that the person may not manage, stays.

### How it runs
A move is one entry of the KV bucket `mail_moves`, `<user>-<account>`, changed only by updates that expect the revision they read. The process holding the lease *mail-moves* works on the moves; every phase may run again, so another goes on where it stopped.

| Phase | Does |
|---|---|
| `prepare` | Pauses fetching here; makes the connections there under the same ids, paused, their secrets opened and sealed again on the server (`connections.Carry`) |
| `copy` | Copies every record of Mail's own types that belong to the account, with their files, under the same ids, and the mailbox Axiom keeps itself (`mailstore.CopyTo`). The account goes on working here |
| `finish` | Waits for the jobs under way, switches the connections off here, tries them from there, and copies until a look finds nothing new |
| `switch` | Makes the account there as the person's own and lets it fetch. **From here it only goes forward** |
| `remove` | Deletes the account here first, carries over what changed since the last look, then deletes the rest and the connections, without revoking a sign-in that moved |
| `erase` | Waits until every follower has read the deletions, then removes the events, files, jobs and traces they leave (`project.EraseDeletedIf`, `project.EraseTarget`, `traces.Forget`) |
| `undo`, `forget` | Before `switch`: lets it go on here, and removes what was made there, by the same deleting and erasing |
| `stop` | A removal's first phase, in place of the first four: fetching ends, then `remove` and `erase` follow |

Before `switch` a failing step is tried five times and then put back; after it, tried until it works. The person sees only `copy`, `finish` and `remove`, a count, and what came of it for a week.

- **Same ids on both sides**, so links between the records stay right, mail read again from the server is known for what it is, and copying twice makes nothing twice.
- **A carried record's event is marked** (`live.ActorMove`, `Event.Moved`), and triggers do not run on one (`features/jobs`): old mail is not triaged or announced again. The account itself arrives by an ordinary event.
- **What does not go**: what agents did with the mail (`mailAgentRun`), the members of a shared account, its support and receipts settings, and a relation to a record the other tenant does not have. Labels are the tenant's: one with the same name there is used, else made. Tasks, notes and receipts made from the mail stay where they are.
- Neither tenant's events or logs hold the other's name.

### What still holds it
Backups, until they expire; the notifications sent for a mail and a person's own recent activity, each for as long as it is kept anyway; and what somebody copied elsewhere, such as into a chat.

### Reused by
A feature that has to take records of its own out of a tenant for good uses `EraseDeletedIf` with a condition of its own, never a purge of a stream: it waits for the followers with `Lagging` first, or a table or search index keeps what was deleted.

### Tests
Forge's `features/starter/mail` (`TestMoveAccount`, `TestMoveAccountPutBack`, `TestMoveAccountRefused`, `TestRemoveAccount`) move an account between two tenants against a real IMAP server: mail that arrives meanwhile is there once, files, labels, read state and a draft go along, nothing is left in records, events, jobs, traces, files or connections, a stopped move and a refused sign-in leave nothing in the other tenant, and a server that stops every fifth of a second still ends with one account. `renderers/mail/moves.test.ts` checks the words.
