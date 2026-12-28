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
