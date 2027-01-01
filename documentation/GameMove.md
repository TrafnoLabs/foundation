# Moving games to another tenant

`backend/features/game/move` takes games of the Game Builder, with all their history and the connection to the repository each is kept in, to another tenant of the person who asks. The browser's side is in Forge's game editors. It follows [MailMove.md](MailMove.md) in who may and how it runs, and differs in what it copies: a mail account is records, a game is events.

## Who, and what is refused
- **A person's own press only.** `gameMove.look {games}`, `gameMove.start {games, to}` and `gameMove.stop {id}` are live calls and `gameMove.moves` a live query, all `ModelNever`. The person needs `game.read`, `game.write` and `game.link` in both tenants. With a connection to carry, `identity.MayKeepSecrets` is asked too.
- **The games are refused**, with what to do first: while one is being moved, or a model or a picture is being made for it; out of a business whose Owner turned off copying out; and when the connection does not work, is not theirs to manage, or is a sign-in that something else here uses as well (two copies of a sign-in end each other, two of a pasted token do not, so that one is copied and stays).
- **A tenant is refused** without the Game Builder, where the person may not make games or connections, when it asks for a second step they have not set up, when it signs in to the host with another registration, and when it has a game, an area or a world of the same id, a deleted game too.

## How it runs
A move of one or several games is one entry of the KV bucket `game_moves`, `<user>-<move>`. The process holding the lease *game-moves* works on them, and every phase may run again in another.

| Phase | Does |
|---|---|
| `prepare` | Makes the connections there under the same ids, paused; writes down the games' areas and worlds; counts |
| `copy` | Copies the events of parts, areas, worlds, story places, terrain, ships, looks and pictures, each with the files it names. The games go on here, and are not to be seen there |
| `finish` | Waits for the jobs under way, tries the connections from there, and copies until a look finds nothing new |
| `switch` | Deletes the games here, copies what was changed until then, compares both sides, and copies the games, branches, commits and merges, and last the links to the repositories. **From here it only goes forward** |
| `remove` | Takes the links and the connections away here |
| `erase` | Once every follower has read the deletion, erases the events, projected values, files no other game names, jobs and traces |
| `undo` | Before `switch`: erases what was made there |

Before `switch` a failing step is tried five times and then put back; after it, until it works.

## What holds
- **The events themselves are copied**, in order, with their time, their author and the same ids. So branches, commits and history are as they were, and a commit has the same id, by which the repository's side knows it: the two stay in step.
- **A sequence an event names is changed to the one it has there**: a commit's parts and where a branch began. Those are written before what names them.
- **Each copied event says where it came from** in the header `Foundation-Moved-From: <move>:<sequence>`, from which a move that goes on knows what is there.
- **A copied event is marked** (`Event.Carried`, and so `Event.Moved`): triggers do not run on it. Its operation, jobs and batch are left out, so what was done before cannot be undone there one by one; commits and branches can be gone back to.
- **Nothing is taken away before both sides are compared** (`same`): every projected value of the games' parts, areas, worlds and places, and every file.
- Of the places players got to, those of people in the other tenant go. The link to a story does not, since the story stays; the game's own lore does.
- No log line names a tenant.

## A new kind of thing in a game
An event type that belongs to a game, an area or a world is added to the lists at the top of `Copy.go` and to `scope.holds`, or it stays behind when its game is moved. One that names another event by its sequence is added to `names` and `carried`, and one that names a file to `hashes`.

## What still holds them
Backups, until they expire, and a person's own recent activity.

## Tests
`go test ./features/game/move` moves the sample between two tenants against the Git test server, whose connection finds the same repositories in every tenant, as a real host's does: a branch, a commit, a file, a world, places and a change made while it is copied arrive, a commit made there reaches the repository, and nothing is left. A move that is stopped, or cannot go on, leaves nothing there; one cut short goes on in another process; and each refusal is checked.
