# Ideas

The `ideas` library app (`backend/features/ideas/app`, forge 73) is a place for every idea a person has: caught in a second, kept on shelves of their own making, joined to one another, and shared only when they say so. Forge's starter seeds it; Forge holds its pages. It is entity types, graphs and a manifest under `files/`; the one thing in Go is reading an imported list (forge 73b-3).

Its rules bind every part built on it: nothing is due, scored, counted as unfinished or called abandoned; catching never waits for a title or a shelf; and nobody but its owner reads an idea until they share a shelf it is on.

## Built in forge 73a-1

Built 2026-12-26.

| Type | What it holds | Who reads it |
|---|---|---|
| `idea` | `title` (made from the first words when left out), `body`, `kind`, `tags`, `links`, `images`, `state` (loose, growing, resting, became), `spark` (when it was caught or last woken), `loose` (on no shelf) | its owner; the readers of each shelf it is on |
| `ideaCatalog` | a shelf: `name`, `emoji`, `colour`, `question`, `rank`, and whom it is shared with (`readers`, `adders`, `everyone`) | its owner and those it is shared with |
| `ideaPlace` | an idea on a shelf, id `<catalog>_<idea>`, with its `rank` there | the shelf's readers |
| `ideaLink` | two ideas joined, with a word if they like | only who joined them |
| `ideaPerson` | a person's own list of kinds, id their user id, and the `salt` of their imports | only them |
| `ideaReach` | a shelf or idea whose readers changed, waiting to be worked out | only the app |
| `ideaImport` | a list being brought in: what was given, the ideas it would make, those left out, how far it is | only who gave it |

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

## Changed in forge 73b-3: bringing a list in

A person brings in the ideas they keep elsewhere: a pasted list, a CSV, a Markdown or text file, or a zip of them. Nothing is made until they have looked it over.

- **Reading** is `features/ideas/imports` behind the node *Read idea list* (`ideas.readList`, wired in `wiring/ideas.go`). In a list each line, bullet, checkbox or numbered item is an idea, and what is set in under it is its words; a heading over a list is a tag, one over text is an idea. A Markdown file is one idea, named by its front matter, its first heading or its file name, unless it is itself a list. A CSV gives a row each, its columns known by name (`name`, `notes`, `tags`, …) and any other kept in the words as `Cost: low`. A CSV and a zip are opened only by `parseservice`.
- **The steps**: `ideas.import.start {text | file}` keeps the list and enqueues `ideas-importRead`; `ideas.import.leave {ids | leave, take}` says what is not wanted; `ideas.import.make {shelf?}` enqueues `ideas-importMake`, which sends the ideas eight at a time through `ideas.import.add`; `ideas.import.discard` forgets the list, and stops one being made. The live query `ideas.import {}` is the caller's own list. `found`, `add` and `done` are the app's to send.
- **Given again, only what is new comes in.** An imported idea's id is made from its title, lower case, and its owner's `salt`, a random token. So two windows importing one list make each idea once. The salt is there because an id can be seen where the words cannot: without it, someone could try a title and see whether the id exists. An idea the person has under the same title, however it was made, is passed over too.
- **Limits**: 1000 new ideas an import, and the page says how many more there are; giving the list again takes the next ones. A pasted list is at most 1,000,000 characters.
- **As private as an idea**: `ideaImport` is read by its owner alone, the jobs are given its id only, and the graphs are `private`. A list is removed two days after it was given, or when another is; an uploaded file stays in the tenant's file store, readable by nobody else.

Measured: 400 lines looked over in about a second and made in four; 1000 made in seven.

## Changed in forge 73b-2: near, threads, and coming back

- **`ideas.near {id}`** is a live query: up to five ideas the caller may read that are nearest in meaning to one, by *Search records*' `like`, with no model asked. Ideas already joined to it, those on the trash and those set aside are left out. `ideas.link.apart {to, undo?}` sets one aside (*Not related*), which the caller's own `ideaApart` remembers; `ideas.link.set` joins them. There is no threshold: the nearest are shown however far they are.
- **Threads**: `ideas.threads.look` enqueues `ideas-findThreads`, as the person, which gives the titles and first words of the 200 ideas they last touched to the editable graph `fn-ideas-threads` (its instructions, its model). It names up to six threads. Each rests on at least three of those ideas; a thread that names an idea not in the list, or fewer than three, is dropped. The model gets refs (`i1`, `i2`), never ids, and only the person's own ideas, so nobody else's can turn up. `ideas.threads` reads the answer live (`ideaThreads`, its owner's alone), `ideas.threads.forget` drops it, and `ideas.catalog.gather {name, ideas}` makes a private shelf of up to 20 ideas in one commit. An AI reads ideas only when their owner presses the button.
- **Coming back**: `ideas.back.set {on}` turns it on, off until then. Once a week `ideas.back.bring` (the app's alone, from the hourly trigger `onBack`) picks up to three ideas that are loose, caught or resting and have not been touched for a week: the longest left first, of different kinds where it can, and none that came back the time before. The person is told in their bell, once a week however many processes run (the notification's key names the person and the week), and the notification names no idea. `ideas.back` reads them with when each was caught and its shelves; `ideas.back.answer {idea, answer}` takes `love` (alive now) or `rest`. Nothing is counted, and what is not answered simply goes away with the next ones.
- Every graph that handles an idea's words is `private`, and **what a private graph asks a model is never captured** either (`Usage.md` › *Changed in forge 73b-2*).
- `ideaPerson` and the new `ideaApart` and `ideaThreads` hold what a person set and was shown, each read by its owner alone.

## Changed in forge 73c-1: the Idea companion

- **🌱 Idea companion** is a chat mode over a person's own ideas (`features/ideas/mode`, graph `ideaCompanion`, an editable built-in): chosen on the Ideas app's tabs and offered everywhere. It talks an idea through, finds what they have on something, compares several side by side and ends in a question, never a winner, sorts a pile onto shelves, and offers one small next step once. Its instructions and its nine tools are the nodes `instructions` and `toolList`; `web.search` is there when web search is.
- **`ideas.organize.apply {shelves: [{shelf?, name, emoji?, question?, ideas: [{id, title}]}]}`** sorts up to 100 ideas onto up to 12 shelves in one commit, the target the sender's own id. Each idea is named by its id and its title, and a title that is not the idea's is refused, so what a person approves is what happens. Ideas also stay on the shelves they were on. A shelf somebody else reads is refused: sharing an idea stays a thing done by hand.
- **Taken back whole**: `ideaSorting` (id the person's, read by its owner alone) remembers the last sorting's shelves and places; the live query `ideas.sorted` says how much it was. `ideas.organize.undo` takes the ideas off again and removes the shelves it made, but for one that was shared since or holds something else by now. `ideas.organize.keep` lets it go. The next sorting replaces it.
- **Tools**: `ideas.list` (a person's own ideas a page at a time, and their shelves), `ideas.organize` (one approval), `ideas.takeBackSorting` and `ideas.link`, beside `ideas.search`, `ideas.get` and `ideas.capture`.
- **As private as before**: the mode's graph is `private`, so its trace holds no word of an idea and `usage.capture` keeps none of its calls. The conversation and what its tools read are kept like any chat, for its owner alone (`Tools.md` › *Changed in forge 73c-1*). The pre-mode, which picks a message's mode, reads the message but no idea, and is captured as any chat's is.
- Tests: `features/ideas/app/organize_test.go`, `features/ideas/mode`; forge's golden test `ideas-companion`.

## Changed in forge 73d-1: an idea becomes something

- **`ideas.makeInto {idea, what, place?}`** (a tool and the graph `fn-ideas-makeInto`) makes something of one of the caller's ideas in another app, through that app's own commands, as the caller. `what` is `project` (Tasks), `page` (Docs), `post` (a draft on the content calendar), `landing` (a draft landing page) or `try` (below). It carries the title, words, links and, for a landing page, the first picture. A project and a page end with a link back to the idea; a post and a landing page do not, because they are written for strangers. `place` is the Volume of a page or the plan of a post, needed only when there are several.
- **Once each.** What it makes has an id from the idea and the target (`idea-<idea>-<what>`; a page's is the idea's own number, since a page's id is digits), so pressing twice or retrying makes one. The record `ideaBecame` (`<idea>_<what>`, its owner's alone, kept by the command `ideas.idea.became`) remembers where it is and marks the idea *became something*. While the thing is there, asking again gives it. Once it is deleted, the idea stays and says so, and it can be made again.
- **`ideas.targets`** lists what the caller may make here: the apps are installed, their role lets them, and there is a Volume they may add to or a plan. The product target waits for the Store (forge 74a-1).
- **A new target is one entry** in the target list and one graph `fn-ideas-into<What>` taking `{id, idea, place}` and giving `{error?, note?}`.
- **Try it small** makes a public form with one question, *Would you want this?* (yes, maybe, no, and room for a few words), and a draft landing page that shows it. It asks for no name, address or money, and nobody sees it until the page is published in Go to market. Each answer is an `ideaAnswer`, written only by the form (`access.commands`) and read only by the idea's owner; `ideas.idea` gives the counts and the last words as `asked`. The Forms app keeps its own copy of what was sent, which those who read that form there can see.
- `ideaBecame` and `ideaAnswer` are removed with their idea. What the idea became stays in its own app.
- For every app: the node *Installed apps* (`apps.installed`, `Apps.md`), and `writes` on `kb.volumes` for a Volume the caller may add to.
- Tests: `features/ideas/app/becomes_test.go`; every target against the real apps in forge's `starter/crm` `TestIdeaBecomes`.

## Changed in forge 74d-1: a product

- **`product`** is among what an idea may become: `fn-ideas-intoProduct` sends `store.product.save` with the idea's title, words, links and pictures (copied into the product, each named after the idea until somebody says what it shows). It is a draft without a price, so nobody can buy it.
- It is offered where the Store and its pages (`storeapp`) are installed, there is a shop, and the caller may change what it sells (`store.me`). The app names `store` in `requires.optionalApps`.
- The Idea companion's prompt names it too.
