# Ideas

The `ideas` library app (`backend/features/ideas/app`, forge 73) is a place for every idea a person has: caught in a second, kept on shelves of their own making, joined to one another, and shared only when they say so. Forge's starter seeds it; Forge holds its pages. It is data only: entity types, graphs and a manifest under `files/`, with no Go of its own.

Its rules bind every part built on it: nothing is due, scored, counted as unfinished or called abandoned; catching never waits for a title or a shelf; and nobody but its owner reads an idea until they share a shelf it is on.

## Built in forge 73a-1

Built 2026-12-26.

| Type | What it holds | Who reads it |
|---|---|---|
| `idea` | `title` (made from the first words when left out), `body`, `kind`, `tags`, `links`, `images`, `state` (loose, growing, resting, became), `spark` (when it was caught or last woken), `loose` (on no shelf) | its owner; the readers of each shelf it is on |
| `ideaCatalog` | a shelf: `name`, `emoji`, `colour`, `question`, `rank`, and whom it is shared with (`readers`, `adders`, `everyone`) | its owner and those it is shared with |
| `ideaPlace` | an idea on a shelf, id `<catalog>_<idea>`, with its `rank` there | the shelf's readers |
| `ideaLink` | two ideas joined, with a word if they like | only who joined them |
| `ideaPerson` | a person's own list of kinds, id their user id | only them |
| `ideaReach` | a shelf or idea whose readers changed, waiting to be worked out | only the app |

### Private, from administrators too

The read rule of each type names people, never roles: `audience` is a list of user ids, with `everyone` for every member of the tenant. A role that a tenant's Owner or Administrator holds, or gives themselves, opens nothing. The app keeps `audience` on ideas and places from the shelves they are on.

- **Putting an idea on a shelf** adds the shelf's readers in the same commit.
- **Any change that takes a reader away** (off a shelf, sharing stopped, a shelf deleted) writes an `ideaReach` in the same commit. The `ideas-onReach` trigger then runs `ideas-reach`, one at a time by its job key: it works every audience out again from the shelves and writes those that lose a reader first. Running it again changes nothing. A reader who was taken away may still open the idea for the moment that takes.
- **An administrator can read what a job handled**, so no trigger may start on `idea` or `ideaCatalog`, a job is given only an idea's id, and `ideas-reach` reads only ids and audiences (`fields`). `TestPrivate` reads the jobs and their traces for any word of an idea. Keep to this in every later part.
- **Agents** read no ideas: their principal is in no audience.
- **People put only their own ideas on a shelf**, so a shared shelf never passes on someone else's.
- Someone who reads an idea through a shared shelf is never told of its other shelves, nor who else the shelf is shared with.

### Commands, queries and tools

- `ideas.idea.set|delete|restore`, `ideas.catalog.set|move|share|delete|restore|put|takeOff`, `ideas.link.set|remove`, `ideas.person.set`. Each type lists them in `access.commands`, so nobody writes an idea with `record.*`. `idea.set` needs only one of a title, words, a link or a picture. `catalog.share` changes only the people it names.
- `ideas.catalogs`, `ideas.catalog {id, limit?, state?}`, `ideas.list {loose?, state?, kind?, tag?, cursor?}`, `ideas.idea {id}`, `ideas.deleted`, `ideas.search {text, state?}`. None gives an `audience` or a count of what is unfinished.
- The tools `ideas.search` and `ideas.get` answer as the caller, with passages a reply cites.

What is deleted is kept 30 days, hidden from everyone else at once, and removed with its places and links by `ideas-onNight`.

### Measured

With 2,000 ideas: a page of 50 in 25 ms, by tag in 140 ms, a shelf of 200 in 200 ms, a search in 250 ms (550 ms while the index is still taking them in). A new idea is searchable within a second or so; 2,000 at once take a few minutes, since the records search takes them in one by one.

## Changed in forge 73a-2

`ideas.board` gives the caller's shelves and those they may add to side by side, live: `{shelves, cards, more}`, a card's id `<catalog>_<idea>` (`loose_<idea>` for one on no shelf), so that one idea on two shelves is two cards. The pages are the forge app `ideasapp`, which shows shelves of others by `ideas.catalogs` and `ideas.catalog`.

## Changed in forge 73b-1: catching an idea in seconds

- **An address becomes a page.** An address in the words of a new idea becomes one of its `links`. For links nobody named, `idea.set` enqueues the job `ideas-readPages {idea}` in the same commit, which reads each page as the person through `web.pages@1` and gives its title, first words and picture's address to `ideas.idea.addPages`, which fills in only what is blank. An idea named by nothing but the address takes the page's title. The idea is kept first, so a page that cannot be read, or that the web reader refuses (a private address), loses nothing; one that may answer later is asked again twice.
- **`recordings`** holds voice notes and other sounds, as `images` holds pictures. An idea with nothing else is called *A voice note*.
- **`ideas.capture {text, title?}`** is the chat's tool for *save that as an idea*. It is a write, so the chat asks first.
- **Every graph that handles an idea's words is `private`** (`Cognition.md` › *Changed in forge 73b-1*): its run says which nodes ran, and nothing of what they handled. Only `ideas-reach` and the two triggers' graphs, which read ids and audiences, are not. A new graph here is private unless it can name no word of an idea.
- The address of a page's picture is kept but never drawn: showing it would tell that site who is looking.
