# Planner

The AI planner's scheduler (forge iteration 46, `forge/documentation/plans/046-AIPlanner.md`). Foundation holds the deterministic algorithm, the *Plan schedule* node and the Calendar app's preview tool; the AI around it (estimates, explanations, "I'm out Friday") lives in graphs that call it.

## Built in forge 46b: the scheduler
Built 2026-12-08.

**`features/planner`** is `planner.Plan(Input) (Output, error)`, pure Go with no I/O and no clock: the same input gives the same output, whatever order its tasks come in.

- **Input**: `now`; the person's `profile` (`zone`, `workingHours` (a week `{mon: [{start, end}]}`, 9 to 5 on weekdays when empty), `focusWindows`, named `windows`, `maxMeetingMinutesPerDay` (0: no cap), `breakMinutes` (10), `planDays` (14, at most 60), `freezeMinutes` (30)); `busy` intervals (`{start, end, meeting}`); the `tasks` (`{id, title, estimateMinutes, spentMinutes, minChunkMinutes (nil: 30, 0: one block), due (YYYY-MM-DD), deadlineKind, priority, projectWeight (3 when 0), start, hours (work, any or a window's name), blockedBy, rank}`); `others` (blockers not among the tasks, `{title, done, end}`); `pinned` blocks; the `previous` plan's blocks.
- **Output**: `blocks` (`{task, chunk, start, end, pinned}`, by start) and per task a `TaskPlan` (`status`: `scheduled`, `atRisk`, `late`, `unplanned`; `reasons`, short English phrases such as `after 'Draft outline' (blocked)`, `before Tue Dec 15 00:00 (hard deadline)`, `in your focus hours`, `in 3 blocks`, `no free time in the next 14 days`, for the chat to explain; `plannedMinutes`; `end`).
- **The algorithm**:
  - A hard deadline is the midnight after the due date in the person's zone; a blocker inherits its dependents' deadlines less their remaining work, and their hardness.
  - Tasks are ordered hard first by slack, then priority (none 1 to urgent 5) times project weight, then deadline, then rank, then id, and placed in that order once their blockers are placed (a cycle leaves what is left `unplanned`).
  - Each task's remaining minutes go into the earliest free time of its hours after its start date and its blockers' ends, on a 5-minute grid, in chunks no shorter than its smallest block (the remainder never left shorter), a day's focus window first for 60 minutes or more (running on past it rather than splitting).
  - Free time is the window from now to `planDays` days ahead less busy time, a break before and after every meeting and block, and whole days whose meetings pass the cap.
  - **Stability is a tie-break**: pinned blocks stay until they end, the previous plan's blocks that start within the freeze stay, later ones are kept where still free, and a task placed afresh stays out of the time the previous plan gave tasks still to place unless that costs it minutes or its deadline. A deadline outranks stability: a task pushed to meet one may move others.
  - There is no swap search: deadline inheritance and the ordering pull urgent work forward, and a task the previous plan would make late is placed afresh.

**Plan schedule** (`planner.plan`, `features/planner/nodes`, wired from `features/wiring/planner.go`) is pure and allowed in every graph kind: the pins `profile`, `busy`, `tasks`, `others` (a map by id or a list with `id`), `pinned`, `previous` and `now` (the run's time when unconnected), giving `blocks`, `tasks` and `summary` (`{scheduled, atRisk, late, unplanned, plannedMinutes}`). Numbers with a fraction, as records keep them, are rounded down.

**`calendar.planPreview {from?, all?}`** (the Calendar app's tool, graph `fn-calendar-planPreview`, `Calendar.md` › *Changed in forge 46b*) gathers the input as the caller and returns the plan without writing it.

Test: `go test ./features/planner/...` (table tests, property tests over generated weeks, stability when a task or a meeting is added, determinism, `BenchmarkPlan`: 200 tasks over 14 days in about 2 ms); forge's `go test ./features/starter/calendar -run TestPlanPreview`.

## Changed in forge 46c: frozen blocks give way to meetings
Built 2026-12-08 (`Calendar.md` › *Changed in forge 46c*). A previous block that starts within the freeze is kept only while it overlaps no busy time, so a meeting booked over it moves it like any other; pinned blocks stay whatever they overlap. The Calendar app now calls *Plan schedule* from the `calendar-plan` job, passing the *Planner* calendar's future blocks as `previous` and its pinned ones as `pinned`. Test: `go test ./features/planner -run TestFreezeGivesWayToMeetings`.

## Changed in forge 46e: the Planner chat mode
Built 2026-12-08. `features/planner/mode` contributes the 🗓️ **Planner** chat mode (`plannerMode`, an editable built-in graph copied from the Docs writer's): focused on the Tasks and Agenda apps' tabs and offered everywhere, with the workbench context and the tools `calendar.myPlan`, `calendar.planPreview`, `calendar.moveBlock`, `calendar.plannerProfile`, `calendar.setPlannerProfile`, `calendar.findFreeTime`, `calendar.listEvents`, `calendar.createEvent`, `tasks.list`, `tasks.update`, `tasks.setPlanning`, `tasks.block` and `time.now`. Its instructions explain a plan only from the task plans' `reasons` (never inventing one), take time off as an *Out of office* event, and change the plan only through those tools. Wired from `features/wiring/planner.go`. Test: `go test ./features/planner/mode`.

## Changed in forge 47e: timelines, workload and timers in the Planner mode
Built 2026-12-09. The 🗓️ Planner mode also has `tasks.reschedule` (`Tasks.md` › *Changed in forge 47e*), `calendar.workload` (`Calendar.md` › *Changed in forge 47e*), `timetrack.startTimer`, `timetrack.stopTimer` and `timetrack.summary`, beside `calendar.suggestAssignees` and `tasks.proposeAssignee` from 46f. Its instructions move a task's dates with `tasks.reschedule` (saying what moved with it), answer "who is overloaded?" from `calendar.workload` and then offer `calendar.suggestAssignees`, and run timers on a task as `entity: taskItem`. Test: forge's golden test `timeline-workload-timer`.

## Changed in forge 26l-5: holidays
Built 2026-12-28. The profile's `daysOff` (dates, in the person's zone) are left out of working hours, focus windows and named windows, in *Plan schedule* and *Capacity*; a task whose `hours` is `any` may still be placed on one, as on a weekend. The planning job gets them from `people.hours`, which it can read as the Calendar app since the same part: before it, the job planned by the default hours whatever a person's People profile said.
