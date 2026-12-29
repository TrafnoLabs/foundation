# Budget

The `budget` library app (`backend/features/budget/app`, forge 83) is a budget of one's own: what each paycheck will be from a rate and the days off, what goes out and when, and what is left in the account on every day ahead. Forge's starter seeds it; Forge holds its pages. The maths is Go (`features/budget`, pure); the rest is entity types, graphs and a manifest under `app/files/`.

Its rules bind every part built on it: a budget is read only by the people it is shared with, whatever role anyone holds; AI reads it only when its owner says so; only what somebody typed is kept, so everything else follows when a rate or a day changes; and a figure is worked out in one place, never in a page, an expression or a model.

## Built in forge 83a-1

Built 2026-12-28.

| Type | What it holds |
|---|---|
| `budgetPlan` | `name`, `currency`, `zone`, what is in the account (`opening`) at the end of which day (`openingDay`), its `owner`, `readers`, `editors`, and `ai` (off) |
| `budgetIncome` | a source of money: `kind` (`hourly`, `fixed`, `once`), rate, usual hours Monday first, how often, one period's first day, days from its end to payday, what is kept back (a percent, an amount) |
| `budgetDayOff` | a day not worked, id `<plan>_<date>`: hours (the whole day unless said), `paid` (no), a name, and the public `holiday` it came from |
| `budgetPaycheck` | a paycheck typed over, id `<income>_<period>`: its hours or what arrives, and a note |
| `budgetLine` | what goes out or is put aside: a bill on its day, spending spread over the days, or saving |
| `budgetMonth` | a line's month typed over, id `<line>_<YYYY-MM>` |
| `budgetCategory` | a name, a colour and a place; a new budget has ten to begin with |

### The maths

`budget.Make(plan, from, to)` gives each day's balance, each month's in, out, saved and left, every payday, the lowest day with what brings the account there, and what each day off costs.

- **Pay** is the usual hours less those off, times the rate, less what is kept back. Each payday carries its working in words (*80 h, less 8 h for a day off, 72 h × $50.00 = $3,600.00; 24% kept back = $2,736.00*). A payday on a weekend comes the Friday before unless the income says otherwise.
- **One typed over wins** and carries what it would have been (`usual`), so a page can show both.
- **What a day off costs** is the same budget worked out with and without it.
- Amounts are exact, held in the currency's smallest unit and rounded once for each paycheck, so days, months and totals always add up (`TestAddsUp` checks it over made-up budgets).
- Overtime is not worked out: type over the paycheck.

Two pure nodes reach it from graphs: *Forecast budget* (`budget.forecast`) and *Check budget item* (`budget.check`), which says in words what is wrong with a plan, an income, a line, a day off, a paycheck or a month. A command that takes one of these checks it there, so the same thing is refused everywhere.

### Private, from administrators and from AI

- The read rule of each type names people (`audience`), and its change rule too (`changers`); both are copied from the budget to all that is in it. To somebody who does not read a budget, every command answers that there is no such budget.
- **Sharing** (`budget.plan.share`, only its owner) changes the budget at once and gives it a new `reach`; the trigger `budget-onReach` queues `budget-reach`, which brings what is in it into step, 160 records of a type at a time, and a night's run heals any left behind. Triggers and jobs are given ids only, and every graph that handles a figure is `private`.
- **`closedToAi`** is on every record until the owner turns `ai` on (`Records.md`), so no search, record tool or chat reads one. The app's own tools leave closed budgets out of what they ask for, and name none that they left out.

### Commands, queries and tools

- `budget.plan.set|share|delete|restore`, `income.set|remove`, `line.set|move|remove`, `category.set|move|remove`, `dayOff.set|remove`, `month.set`, `paycheck.set`. `dayOff.set` takes many days, and `month.set` up to 500 months of several lines, in one commit: all or none.
- **Back to what is worked out**: `month.set` with an empty `amount`, `paycheck.set` with neither hours nor amount.
- **Two at once**: `month.set` and `paycheck.set` take `seen`, what the sender saw there. Different months are both kept; for the same one, the later is refused with what is there now.
- `budget.plans`, `budget.plan {id}`, `budget.forecast {plan, from?, to?}` (from this month for a year unless said, at most three), live, and worked out again at midnight in the budget's zone. A budget the caller may not read is `null`.
- The tools `budget.forecast` and `budget.addDayOff` answer only for budgets open to AI.

A deleted budget is hidden from everyone else at once, kept 30 days, and then removed with all that was in it by `budget-onNight`.

**Later parts**: public holidays are offered by the pages, from the tenant's own calendar of them, and kept as days off with the `holiday`'s id; a record that says something of a budget takes `plan`, `audience`, `changers`, `closedToAi` and `reach`, and joins `budget-reach`.

## Built in forge 83b-1: the bank beside the plan

Built 2026-12-28. What really came in and went out, read from a person's bank through `bank.accounts@1` ([Bank.md](Bank.md)); the plan against it is 83b-2.

| Type | What it holds |
|---|---|
| `budgetBank` | a connected bank: its `connection`, its `owner`, how far it was read (`cursor`), how that went (`state`: `reading`, `ok`, `signIn`, `late`) and when |
| `budgetAccount` | an account of it: name, kind, last digits, balance and when the bank said so, and `skipped` for one left out |
| `budgetTransaction` | a line: its day, amount (in above zero), description, merchant, `pending` |

- **Whose bank it is.** Only whoever connected a bank reads it anew, leaves an account out or takes it away, also in a budget shared with somebody: the connection is theirs, and never shared with the budget.
- **Who sees it.** Accounts and lines are read by the people of the budget who sign in with a second step (`principal.secondStep()`); the others see the plan, and `budget.bank` tells the page why the rest is missing. They are closed to AI with the budget.
- **Connecting**: `budget.bank.connect {plan}` on the connection, once it is signed in; it is read at once.
- **Reading** is the keyed job `budget-bankRead`, given the bank's id only: page after page, each kept with its cursor in one commit (`budget.bank.keep`, refused when the bank was read further meanwhile), so a run begun again, two at once, or everything read again from the beginning keeps nothing twice. `budget-onMorning` asks for every bank once a day, and `budget.bank.read` at a press. While the service is still fetching older lines it asks again each minute, thirty times at most.
- **What a page changes** is worked out only by *Fold bank page* (`budget.bankPage`, pure, `budget/bank.go`): a settled line takes the pending one's record over, a dropped one goes, one kept as it is changes nothing.
- **When the bank asks its person to sign in again**, the bank is `signIn`, its owner is told once in the bell, and what was read stays. A bank that does not answer is `late` and tried again.
- **Taking it away** (`budget.bank.remove`, `budget.account.leaveOut`) erases the lines for good, from the history too (*Erase deleted records*), in the job `budget-bankClear`; then the connection is deleted, which tells the service to forget the bank. A budget with a bank is not deleted until its bank is taken away: the budget can be brought back, and what the bank gave cannot.
- `budget.bank {plan}` gives the banks with their accounts; `budget.bankLines {plan, month}` the lines of one month with what came in and went out.

**Later parts**: read a line only through these queries, so that who may see it is decided once. A line's record id lasts while the bank has it, so what a person says about a line may name it; a line erased takes that with it, so add such a record to `budget.bank.clear`.

## Built in forge 83b-2: the plan against what really happened

Built 2026-12-28. The maths is `budget/actual.go` and `budget/compare.go`. **Only what a person said is kept**: two words on a line, a rule, and what an account is for. All else is worked out each time from the lines and the plan, so a line the bank changes or drops, or a plan that is typed over, never leaves something stale.

| Kept | What it says |
|---|---|
| `budgetTransaction.said` | the category a person gave the line; `-` for *not counted* |
| `budgetTransaction.planned` | what it was planned as (`pay:<payday>` or `line:<line>_<day>`); `-` for *nothing I planned* |
| `budgetRule` | *what says this goes there*: words, a category, and `since`, empty when it reaches back over older lines too |
| `budgetAccount.apart` | put aside: its money is not what one lives on. A savings account is so until it is said otherwise |

- **The balance goes on from the bank's.** With an everyday account read, *Forecast budget* (its optional pin `actual`) takes what those accounts hold, less what is pending, at the end of `asOf`, the day of the newest reading in the budget's zone; before it the days are the bank's, worked back from the lines, and after it the plan's. Something planned that has not come is still awaited for ten days. Without a bank, or for a reader without a second step, the plan stands alone on its own opening balance.
- **A line's category**: what a person said, else the planned payment's it was, else the last rule whose whole words it holds (numbers and marks aside), else the bank's own word for it where the budget has a category like it. A category that is gone is no category.
- **Matching.** A line is what was planned when a person says so. After that the same payee, for the same thing, is matched by itself. A line from seven days before to ten after something planned is **offered**, never taken: a payment within 2 % of its amount, a paycheck within 10 %, and either within half when it names it. Offers go back 35 days. What is offered counts once in the forecast, as if it were taken; *No* gives the planned item back to the days ahead.
- **Money moved** between the person's own accounts (the same amount out of one and into another within five days) is neither earned nor spent.
- **A month before the plan begins** (forge 83e-1), which is what a bank connected on the first day gives, is compared with the plan's first month, named in `beside`; none of that month's bills are looked for in it.
- *Compare budget* (`budget.compare`, pure) gives a month: each category planned, spent and left; each paycheck and bill `came`, `offered`, `late` (up to ten days), `missed` or `ahead`; the lines with how each came to its category; the offers; and what is still waiting for a line.
- **Queries**: `budget.compare {plan, month?, otherwise?}`, for those with a second step (the others get no comparison), and `budget.forecast`, which now joins the bank.
- **Commands**: `budget.actual.say {lines, rule?}` says things of many lines in one commit, and may make a rule in the same one; `budget.rule.set|remove`; `budget.account.use {apart}`. All need the right to change the budget and a second step.
- **Erasing**: what was said of a line goes with it when its bank is taken away or its account left out. Rules stay, since they are the person's own, and go with the budget; they hold words from the bank, so they too are read only with a second step.

**Later parts**: a line from a file (83b-4) is a `budgetTransaction` like any other and needs nothing here. Read what happened from `budget.compare`, never by adding up lines in a page or a sheet. A planned payment paid some other way (in cash, from another bank) cannot be marked as paid yet; type its month over.

## Built in forge 83b-4: a bank's file, brought in by hand

Built 2026-12-28. For a bank no service reaches, or months from before the service begins: a CSV file downloaded from the bank's website.

- **Reading it** is billing's *Read statement* (`billing.statement`, [Billing.md](Billing.md)), which finds the columns by their names and values. The function graph `fn-budget-bringFile` either shows how a file reads and keeps nothing, or keeps it (`keep`). The columns said for one file are used for the account's next.
- **Which account it is of**: a new one, one that came from files, or one of a connected bank. Accounts from files belong to a bank of their own, a `budgetBank` with no `connection`, which every reading of banks passes over; its balance is what the file or the person says was in it on the file's last day.
- **What is new** is worked out only by *Fold bank file* (`budget.bankFile`, pure, `budget/file.go`). A line's id is made from its account, day, amount, description and which of several alike it is, so a file brought in twice, or one that overlaps another, adds nothing twice, and two equal payments on one day are both kept. Beside a connected bank, a line is the bank's own when the amount is the same and the day is at most five days off, the nearest first, each once. A line the bank gives later takes the file's record over.
- **`budgetFile`** says what was brought in: its name, days, how many lines, and its columns. A line lists its `files`, and `fromFile` when no bank gave it. `budget.file.remove` takes a file away: the lines only it gave are erased for good, as a bank's are, and the rest stay.
- **The upload is not kept.** It is deleted once its lines are in, at once when put aside, and otherwise an hour after it was looked at (*Drop upload*, `records.dropUpload`: only for who uploaded it). Its first lines are in the page's state while it is open, which goes ten minutes after the page does.
- **A second step** in signing in is needed before anything is read, as for a connection; at most 10 000 lines a file.

**Later parts**: the button that keeps something takes what was typed from the page's state, never from its own payload, which holds what was typed when the page was last drawn.

## Built in forge 83b-3: what a bank's service says

Built 2026-12-28, with SimpleFIN ([Bank.md](Bank.md#built-in-forge-83b-3-simplefin)). `budgetBank.says` holds the `notes` of the last reading, such as which of several banks waits for its person; `budget.bank` gives it, and one notice goes out when it changes, not each day. A bank that wants a new sign-in, or could not be read, now says so in its service's own words. An earlier problem stays until a reading goes well.

## Built in forge 83c-1: the budget in a spreadsheet

Built 2026-12-28. The same budget, typed in a sheet by several people at once. Its cells are the budget's records, through the linked tables of [Sheets.md](Sheets.md#built-in-forge-80b-1-linked-tables); what the tables are and what typing in them does is Go (`budget/sheet`, pure), over the same forecast as the pages.

- **Two tables**, `budget.plan` and `budget.paydays` (`wiring/budget.go`), read by `budget.sheetPlan` and `budget.sheetPaydays {plan}` and written by `budget.sheet.plan` and `budget.sheet.paydays`:

| Typed in | Does |
|---|---|
| *Every month* of a line that goes out monthly | changes the line's amount |
| a month of a line | types over that month (`budgetMonth`); emptied, it is the line's again |
| a name | renames the line or the income |
| a new row, with a name and an amount | a bill of every month, from the first of the next one |
| a row taken out | removes the line and its months |
| a payday's hours, or what arrives | types over that paycheck (`budgetPaycheck`); emptied, it is worked out again |
| a total, an income's month, a paycheck that came | refused at the cell, saying where it is changed |

- The window is twelve months from the first of this one, in the budget's zone, and the tables are read again at midnight. A line that does not go monthly shows its monthly average, not for typing. The first month's totals begin on the opening day, and a note says so.
- **Two people in one cell**: a command reads what was typed over by id with *Get records* ([Records.md](Records.md)), so the later of two is told what the other made it, however close together they are. Everything one gesture did is kept or refused together.
- **The workbook** is the `budgetSheet` record whose id is the budget's, made once by `budget.sheet.make` with a sheet for each table. It holds what people put beside the tables, and no name or figure of theirs. Its readers and changers are the budget's (`budget-reach`), nobody writes them by hand, and it goes when the budget does. It is in no search index.
- **AI** is given a table only when the budget is open to it (`sheets.Table.ForModel`).
- `budget.sheetPlans` and `budget.sheetPaychecks` offer both tables in any other spreadsheet to those who may read the budget; anyone else who opens that spreadsheet sees *Not shared with you* there.

**Tested by** `go test ./features/budget/sheet ./features/budget/app` (each row of the table above, two people at once, who is let in) and Forge's `walks/83c-1.cjs`.

**Later parts**: a new column or row of the tables goes in `budget/sheet`, with its reason to refuse in words for whoever typed; what really happened stays on the Months page, read from `budget.compare`.

## Built in forge 83d-1: somebody from outside

Built 2026-12-28. A budget may be shared with somebody who is no member of the tenant. They come in as a **guest** (`MultiTenant.md` › *Changed in forge 26j-4a*, *68b-1*), and have the budgets shared with them and nothing else: no applications, no search, no chat, no list of people.

- **Shared by email**: *Add guest* with *To share with* makes them a guest, `budget.plan.share` names them as anybody, and *Mail a shared budget* (`budget.mailShared`, `features/budget/share`) tells them, once they read it, through the deployment's sender. It gives the link too, so that a page can show it when no mail went out. The link is `https://<guest host>/<tenant>/-/budget:<plan>`. Somebody who is a member already is shared with as before, and mailed nothing.
- **A role on each budget**: the app gives a guest *Guest of a budget* (`guest`, `byApp`) on the budgets shared with them, and takes it back, in `budget-reach`; the record types' own rules (`audience`, `changers`) hold as for everybody. `budget.plan` names the `guests` among its people, kept by `budget.reach.guests`, which only the app sends.
- **Taken off**, they lose it at the next thing they do, with it open or not, and *Leave when nothing is shared* (`budget.leaveTenant`) ends their being a guest once nothing of any app is shared with them. The spreadsheet's own list follows a moment later, by the same job.
- **Never what a bank gave**: the role's row rules give no bank, account, line, rule or file, and `principal.secondStep()` is false for every guest, whose sign-in is a code sent by mail. `budget.bank`, `budget.transactions` and `budget.compare` answer them as they answer a member without a second step.
- **Never** sharing, the settings that are the owner's, deleting, or connecting a bank: those commands ask for `delete` on the budget, which the role does not have.
- **The spreadsheet** is edited together with a guest in its room (`MarkdownEditor.md` › *Changed in forge 83d-1*), and `presence.ForGuests` lets them see who else is in the budget.

**Tested by** `TestGuestOfABudget`, in which a guest of one budget tries every command and query of the app, another budget, the room of its spreadsheet and another's; `collabservice` `TestGuestsInRooms`, `presence` `TestGuestObject` and `tenantservice` `TestSharedGuest` hold the pieces. The walk is Forge's `walks/83d-1.cjs`.

**Later parts**: a new query or command of the app that somebody from outside should have is marked `guests` in the manifest, and a new record type joins the role `guest` with its row rule (`false` for anything a bank gave).

## Built in forge 83e-1: a year worked out twice

Built 2026-12-28. `testdata/year/` is one invented year: pay by the hour every two weeks, unpaid days off, changed paychecks, bills, spending, a trip, and a bank's lines for two months. `year.py` works its figures out from the rules above and **not from the Go code** (`python3 year.py` writes `year.json`, what is typed, and `figures.json`, what must come of it). When a rule changes, change both, and run it again.

| Test | Holds to `figures.json`, to the cent |
|---|---|
| `budget` `TestGoldenYear`, `TestGoldenBank` | the forecast and the comparison |
| `budget/app` `TestGoldenYearInTheApp` | the same through the app's commands and queries |
| `budget/sheet` `TestGoldenTables`, `TestGoldenExcel` | the two linked tables (`tables.json`, written with `-update`) and an Excel file of them |
| common's `src/sheets/golden.test.ts` | the workbook, with a person's own formulas beside the tables (`book.json`, written with `GOLDEN=write`) |

`TestGoldenYearInTheApp` also looks for the year's names and amounts as an administrator would: every query and entity as the tenant's Owner and as another member, and the traces, logs and streams other than the records' own. A new thing the app keeps or logs is held to it by itself; a new query is added to its list.

## Changed in forge 099-125: *Bills due* in My day

`budget.myDay` is the application's section of *My day* ([Apps.md](Apps.md#changed-in-forge-099-125-which-applications-are-in-my-day)): bills that fall today or tomorrow in the budgets the person reads; the graph is private. The bills come from *Bills due* (`budget.due`, `budget.Due`), which gives the lines of kind bill that fall between two days as the forecast places them, a month typed over included, one that was set to nothing left out.
