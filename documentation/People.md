# People

The People library app (`features/people`, forge 26l-2a; plan forge `026l-2-ProfilesStatus.md`): who the tenant's people are and whether they are around. It is seeded in every tenant by `wiring.Feature.Seed` (`people.SeedApp`, as Tasks is).

## Built in forge 26l-2a

- **`peopleProfile`**, one per person, its id their user id: `user`, `zone` (IANA), `workingHours` (`{mon: [{start: "09:00", end: "17:00"}], …}` in their zone; a day left out is off, none at all means the `calendar` section's default), `pronouns`, `title`, `phone`, `avatar` (a file) and `status` (`{kind: available|dnd|busy|custom, emoji, text, until, setAt}`; a status whose `until` has passed reads as cleared, so nothing clears it on time). A profile is made by its person's **first write**: identity has no joining event an app can follow, and a missing profile reads as the defaults.
- **`peopleAway`**, a person's away periods, any number, planned ahead: `user`, `start`, `end` (instants in UTC; whole days with `allDay`, from the first day's midnight to the midnight after the last in their zone), `message` (Markdown), `source` (`manual`, or `hr` for approved time off, which only the app writes), `cover` (a user id).
- **Access**: the *Member* role has `members: true` and `guests: true` (RBAC.md › *Changed in forge 26l-2a*), so every member and guest reads every profile and away period with no grant. The types' access rules keep each record to its person: a user creates and updates only a record whose `user` is theirs, and only `manual` away periods; the app and service principals may write any.
- **Commands** (graphs `cmd-people-*`): `people.profile.update {set}` (zone, workingHours, pronouns, title, phone, avatar; null clears), `people.status.set {kind, emoji?, text?, until?}`, `people.status.clear`, `people.zone.set {zone, replace?}` (the browser's first-sign-in call, refused when a different zone is set unless `replace`), each targeting the caller's own user id; `people.away.add {start, end, allDay?, message?, cover?}` (target the new id), `people.away.update` and `people.away.remove` (only their person, only `manual` ones).
- **Tools** (manifest `tools`, writes that ask in a chat): `people.setStatus {kind, emoji?, text?, until?}` (kind `clear` clears) and `people.addAway {start, end, allDay?, message?, cover?}`.

Working hours may end at `24:00` (the midnight after), so `00:00` to `24:00` is the whole day.

## Built in forge 26l-2b

- **`people.availability {users}`** (graph `qry-people-availability`, up to 50 user ids) answers, as the viewer may know it, `{people: [{user, state, label, until, localTime, zone, zoneSet, offsetMinutes, away, status, meeting, calendarKnown}]}`. The `state` is the first of:
  1. `away`: an away period holds now (`away` gives its message and cover, `until` its end);
  2. `dnd`: a do-not-disturb status not yet ended;
  3. `off`: outside their working hours in their zone (`until` is when the next working span starts, within a week);
  4. `busy`: an occurrence now on a calendar they own that the viewer may read (`calCalendar.owner`, not cancelled, not transparent); `meeting.title` only when the viewer may read the event, so a free/busy share shows *In a meeting*;
  5. `available`: `until` is the next meeting or the end of their working span.
  A custom status's emoji and text follow the label (`Available · 🍜 Lunch`). `label` is in the person's zone (`back Mon 9:00 AM (their time)`); `localTime` is their time now, `zone` their profile's, else the `calendar` section's default as the viewer resolves it (`zoneSet` false). `calendarKnown` says whether any calendar of theirs is visible to the viewer: without the Calendar app, or with no share, nothing is known, and they read as free, as `calendar.findFreeTime` treats them.
- The query **runs again when the clock changes its answer** with Live's *Rerun at* (Live.md › *Changed in forge 26l-2b*): at the earliest of a status ending, an away period starting or ending, a working span starting or ending, and a meeting starting or ending. Zones are checked and converted by Calendar's *Zone info* node (an unknown zone reads as UTC), and the Calendar types are read with *Query*'s `quiet`, so a tenant without Calendar, or a viewer who may not read it, gets no failure.
- Calendar is in `requires.optionalApps`; the document carries the three calendar types it reads as `appParts`, which an import no longer requires of a tenant when their app is optional (Apps.md › *Changed in forge 26l-2b*).
- **Tool** `people.availability {users}` (`fn-people-availability`, read): the same answer, for "is Mei around?" or "when is Ken back?".

## Built in forge 26l-2c

- **`people.hours {users, from?, to?}`** (graph `qry-people-hours`): for those of the users (up to 100) with a profile or away periods, `{people: [{user, zone, workingHours, away: [{start, end}]}]}`, the away periods overlapping the window (now for 60 days by default). Calendar's `calendar.findFreeTime` reads it quietly first (Calendar.md › *Changed in forge 26l-2c*).
- **Hours fall back** in one order everywhere: the profile's zone and hours, else the person's Calendar availability (`calAvailability`, read quietly), else the `calendar` section's defaults. Nothing is copied from `calAvailability` into profiles (the plan's copy would go stale while a tool still writes `calAvailability`); a person moves to their profile by setting hours there.
- **Agents read people**: the member roles are held by the tenant's agents too (RBAC.md › *Changed in forge 26l-2c*), so a channel agent's prompt says who of the members is around (Nexus.md › *Changed in forge 26l-2c*) and the Scheduler's free time skips someone away.

## Built in forge 26l-3a

In the browser (`frontend/common/src/people/`):
- `usePeople.ts`: `useMyProfile()` (`records.get` of the person's profile; `missing` without the People app), `useMyAways()`, `useAvailability(users)` (`people.availability`), `sendPeople(command, target, args)`, and `usePeopleSync()`, mounted by the account button, which shows times in the profile's zone (`setViewerZone`) and, on a first sign-in, sends `people.zone.set` with this computer's zone.
- `status.ts` (pure, `status.test.ts`): local dates and times to instants in a zone (the spring gap forward, the autumn overlap earlier), `until` for a choice (30 minutes to *This week*; *Until tomorrow* is the next working span's start), the `people.status.set` and `people.away.add` arguments (whole days from the first day's midnight to the midnight after the last, in the person's zone) and `behind` (*7 hours behind you*).
- `StatusDot`/`WithStatus`: the status dot (green filled, red with a bar, amber hollow with a centre, a red ring in a meeting, grey hollow off hours).
- The account button shows the person's picture and dot, and its menu starts with their state, *Available* (clears a status), *Do not disturb* for 30 minutes, an hour or until tomorrow, *Set a status…* (emoji, text, clear after, *Do not disturb: hold notifications*) and *Set an away message…* (days or times in their zone, message, who covers from the tenant's members when they may list them).
- The Account editor adds *Where and when you work* (zone with *Use this computer's*, working hours per day with any number of spans, `24:00` for midnight, pronouns, title, phone, picture uploaded with `Records.upload`) and *Time away* (their periods to come, removable unless from HR, *Plan time away*).

*Changed in forge 26l-4*: each day of the working hours has *Copy … to* the day above and the day below (`neighbour`, `withDay` in `status.ts`). The other day's hours are replaced, a day off copies as off, and nothing is kept until *Save*. Monday has no day above and Sunday none below.

## Built in forge 26l-3b

A person's card and names that open it:
- `people.name` (primitive and `PeopleName`): a name with a small status dot; a click, or Enter or Space, opens the card in a popover. Given `agent` (and `agentEntity`, `nexusAgent` when left out) it opens the agent's card; with neither `user` nor `agent` it is plain text (an outside author). The dots come from `people/availabilityStore.ts` (`useStatusOf`), which follows `people.availability` once for every name on screen, in chunks of 50.
- `people.card` (primitive and `PeopleCard`): picture with the dot, name, pronouns, title; the availability line and the custom status; *4:32 PM in Chicago (CST) · 7 hours behind you* (`status.ts` `localLine`, `behind`); an away period's dates (`awayRange`: whole days in the person's zone, times in the viewer's), message and who covers; *Active now*; the `people.cardAction` contributions (`people/points.ts`, `{id, title, icon, when(ctx), run(ctx)}` given `{user, name, me, apps, registry}`), shown on other people's cards. An agent's card shows its record's name, description, maker and an *Agent* badge.
- *Active now*: every signed-in window is present in `people.online` (held by `usePeopleSync`), which the card reads with `useOnline()`.
- `PresenceAvatars` opens a person's card on a click. `useMembers()` (the tenant's members, fetched once per tenant) moved to `usePeople.ts`. A component outside an editor reaches the workbench's editors through `workbench/currentRegistry.ts`.

Not built yet: *View calendar*, and AI chat's own messages opening the person's card.

## Built in forge 26l-3c

Quiet times:
- The notification centre (`notifications/NotificationBell.tsx`) holds new notifications while the person is on Do not disturb or away (`quiet` in `notificationText.ts`): no toast and no browser notification; the bell shows a paused icon and its panel *Notifications paused until …* with *Resume* (clears a Do not disturb status; while away it stops holding until that time away changes). When the quiet time ends, what it held and is still unread is given once (`deliver`, `released`): the one notification, or one toast saying how many. Held notifications stay in the list and the count throughout. Holding is per browser window: a notification already seen by the panel's list is not given again after a reload.
- `people.away` (primitive and `AwayBanner`): for each of some people who is away or on Do not disturb, a line with their availability and away message; Messaging puts it over a direct conversation's composer.

Not built yet: *Notify anyway* for urgent messages (the plan's decision).

## Built in forge 26l-3d

The card's leftovers (2026-12-08):
- **The banner on a mention**: `chat.composer` shows `AwayBanner` over the box for the people its draft mentions (users only, found with `mentionedPeople` in `composerText.ts`, `yarn test`) before anything is sent, but for those in its `awayExcept` prop (a direct conversation's peer, whose `people.away` shows already).
- **Finding a person by name**: the *Find people* node (`records.findPeople`, `records/nodes/people.go`) ranks (or, with `everyone`, lists all of) the tenant's members against a name as someone says it (a whole name or username, then a word's start, then any part), giving `[{id, name, username, guest}]`; it lists only the run's own tenant, for a person, an agent, an app or the service. It reads `data.Deps.Members` (both `serve.go`s fill it from `tenantservice.Members`, enabled members only). The People app's `findPeople` tool (`fn-people-find`) is it, so the chat finds Mei's id before calling `availability` ("Is Mei around?").
- **AI chat**: the person's own messages show their name (`PeopleName`) beside the time, which opens their card.
- **`people.cardSection`** (forge 65a-1, `people/points.ts`): an app adds a section to the card by contributing a `component`, given whose card it is, drawn above the buttons; not in a page of another tenant. It draws nothing when it has nothing to say. The first is Staff's (`Staff.md`).

## Built in forge 26l-5: the tenant's holidays

Plan forge `026l-5-Holidays.md` (2026-12-28).
- **`peopleHoliday`** is a day off for everybody in the tenant: `name`, `date` (its first day, a plain date), `days`, `repeats` (`once`, `yearly`, `weekday`: the same weekday of its month, `lastWeekday`, `easter`: as many days from Easter) and `observed` (`same`, or, for a yearly one on a weekend, the `nearest` weekday or the `monday` after). Changed by `people.holiday.add {name, date, until?, repeats?, observed?}` (`until` its last day), `people.holiday.update` and `people.holiday.remove`, by those who manage the tenant or hold the app's *manager* role; the tools are `holidays`, `addHoliday`, `changeHoliday` and `removeHoliday`.
- **`people.holidays {from?, to?}`** gives `{days: [{date, name, holiday, moved}], holidays: [{id, name, date, days, repeats, observed}]}`, live: every date off in the range (from today for a year), `moved` the date the holiday itself falls on when another is off for it. Every member may read it, and every installed app; no guest. Which dates those are is worked out only by *Holidays* (`time.holidays`, `Calendar.md`).
- **`people.hours` gives `daysOff`** beside `people`: the dates nobody works in the window. They are dates, off in each person's own zone, so they are no away period: pass them on as `hours.off` (*Free slots*, *Open slots*) or `profile.daysOff` (*Plan schedule*, *Capacity*).
- **`people.availability`**: on a holiday a person is `off`, with its name and when they are back.
- **Apps read People as themselves**: the role *Reader* has `apps: true` (`RBAC.md` › *Changed in forge 26l-5*). Before it, Calendar's planning job read no profile and planned by the default hours.
- **In the browser**: Administration › *Holidays* (`editors/holidays/`), *Holidays* under Account › Working time, `useHolidays` and `people/holidays.ts` (`usFederal`, `repeatText`). A tenant whose People app is older is told to update.

## Tests

`go test ./features/people`: `TestFindPeople` (26l-3d: a name to ids, best first, a guest marked, then availability by the id found), `TestProfiles` (everyone, a guest too, reads profiles and away periods without a grant; each person changes only their own, around the commands too; status set, refused and cleared; the zone set once; away periods planned, changed and removed; both tools), `TestAvailability` (each rule in order with relative times in Tokyo and Chicago, a person without a profile, a meeting seen by the Owner with its title, not seen by someone without a share, seen as *In a meeting* through a free/busy share, and the tool), `TestAvailabilityFollowsTheClock` (do not disturb ends on its own in an open subscription), `TestHours` (profiles and away periods in a window), `TestHolidays`, `TestHolidayAvailability` and `TestHolidayTools` (26l-5) and `TestDocument`; Forge's `features/starter/calendar` `TestFreeTimeReadsProfiles` (a profile's zone wins over Calendar availability, an away day is busy).
