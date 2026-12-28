// Package planner places a person's tasks in their free time (forge 46b):
// a deterministic scheduler, pure Go with no I/O and no clock, behind the
// Plan schedule node. The AI around it (estimates, explanations, "I'm out
// Friday") lives in graphs that call it.
package planner

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
)

// Statuses of a task in a plan.
const (
	Scheduled = "scheduled" // placed, meeting its due date if it has one
	AtRisk    = "atRisk"    // past a soft due, on a hard due's last day, or only partly placed
	Late      = "late"      // cannot meet its hard due
	Unplanned = "unplanned" // no estimate, blocked, or no time in the days planned
)

// Defaults of a planner profile.
const (
	DefaultChunk  = 30
	DefaultBreak  = 10
	DefaultDays   = 14
	DefaultFreeze = 30
	MaxDays       = 60
	grid          = 5 * time.Minute
)

// Week is a weekly pattern of local spans by weekday (mon … sun).
type Week map[string][]when.Span

// Profile is what the planner knows of the person.
type Profile struct {
	Zone         string          `json:"zone"`
	WorkingHours Week            `json:"workingHours"`
	FocusWindows Week            `json:"focusWindows,omitempty"`
	Windows      map[string]Week `json:"windows,omitempty"`
	// DaysOff are local dates the person does not work, such as the
	// tenant's holidays: no weekly pattern holds then, and only a task in
	// "any" hours may be placed.
	DaysOff []string `json:"daysOff,omitempty"`
	// MaxMeetingMinutesPerDay: a day with more meetings takes no new
	// blocks; 0 is no cap.
	MaxMeetingMinutesPerDay int `json:"maxMeetingMinutesPerDay,omitempty"`
	// BreakMinutes, PlanDays and FreezeMinutes take their defaults when
	// negative or (PlanDays) zero; a break of 0 is none.
	BreakMinutes  *int `json:"breakMinutes,omitempty"`
	PlanDays      int  `json:"planDays,omitempty"`
	FreezeMinutes *int `json:"freezeMinutes,omitempty"`
}

// Busy is time the person is not free: a meeting (counted against the
// meeting cap) or other busy time (time off, an all-day event).
type Busy struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Meeting bool      `json:"meeting,omitempty"`
}

// Task is a task to place.
type Task struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	EstimateMinutes int      `json:"estimateMinutes"` // 0: not estimated, unplanned
	SpentMinutes    int      `json:"spentMinutes,omitempty"`
	MinChunkMinutes *int     `json:"minChunkMinutes,omitempty"` // nil: 30; 0: one block
	Due             string   `json:"due,omitempty"`             // YYYY-MM-DD in the person's zone
	DeadlineKind    string   `json:"deadlineKind,omitempty"`    // hard or soft (the default)
	Priority        string   `json:"priority,omitempty"`        // none, low, medium, high, urgent
	ProjectWeight   int      `json:"projectWeight,omitempty"`   // 1 to 5; 3 when 0
	Start           string   `json:"start,omitempty"`           // YYYY-MM-DD: not before
	Hours           string   `json:"hours,omitempty"`           // work (default), any, or a window's name
	BlockedBy       []string `json:"blockedBy,omitempty"`
	Rank            string   `json:"rank,omitempty"`
}

// Other is a blocker that is not among the tasks to place.
type Other struct {
	Title string     `json:"title"`
	Done  bool       `json:"done,omitempty"`
	End   *time.Time `json:"end,omitempty"` // when it is planned to end, if known
}

// Block is a task's block of time.
type Block struct {
	Task   string    `json:"task"`
	Chunk  int       `json:"chunk"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Pinned bool      `json:"pinned,omitempty"`
}

// Minutes is a block's length.
func (b Block) Minutes() int { return int(b.End.Sub(b.Start) / time.Minute) }

// Input is everything Plan reads.
type Input struct {
	Now      time.Time        `json:"now"`
	Profile  Profile          `json:"profile"`
	Busy     []Busy           `json:"busy,omitempty"`
	Tasks    []Task           `json:"tasks"`
	Others   map[string]Other `json:"others,omitempty"`
	Pinned   []Block          `json:"pinned,omitempty"`   // fixed until they end
	Previous []Block          `json:"previous,omitempty"` // the last plan, kept where moving gains nothing
}

// TaskPlan is one task's outcome.
type TaskPlan struct {
	Task           string     `json:"task"`
	Title          string     `json:"title"`
	Status         string     `json:"status"`
	Reasons        []string   `json:"reasons"`
	PlannedMinutes int        `json:"plannedMinutes"`
	End            *time.Time `json:"end,omitempty"`
}

// Output is a plan.
type Output struct {
	Blocks []Block    `json:"blocks"`
	Tasks  []TaskPlan `json:"tasks"`
}

var priorities = map[string]int{"urgent": 5, "high": 4, "medium": 3, "low": 2, "none": 1, "": 1}

// Plan places the tasks. The same input gives the same output.
func Plan(in Input) (Output, error) {
	p := in.Profile
	loc, err := when.Location(orDefault(p.Zone, "UTC"))
	if err != nil {
		return Output{}, err
	}
	now := in.Now.UTC()
	days := p.PlanDays
	if days <= 0 {
		days = DefaultDays
	}
	days = min(days, MaxDays)
	brk := intOr(p.BreakMinutes, DefaultBreak)
	freeze := intOr(p.FreezeMinutes, DefaultFreeze)
	frozenUntil := now.Add(time.Duration(freeze) * time.Minute)
	horizon := startOfDay(now.In(loc)).AddDate(0, 0, days).UTC()
	earliest := ceilTo(now, grid)

	tasks := append([]Task(nil), in.Tasks...)
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	byID := map[string]*Task{}
	for i := range tasks {
		byID[tasks[i].ID] = &tasks[i]
	}

	// Fixed blocks: pinned ones, and the previous plan's that start before
	// the freeze ends (still to end).
	var fixed []Block
	for _, b := range sortedBlocks(in.Pinned) {
		if b.End.After(now) && byID[b.Task] != nil {
			b.Pinned = true
			fixed = append(fixed, b)
		}
	}
	var busyBlocks []Block // busy time: a frozen block over a new meeting still moves
	for _, x := range in.Busy {
		busyBlocks = append(busyBlocks, Block{Start: x.Start.UTC(), End: x.End.UTC()})
	}
	for _, b := range sortedBlocks(in.Previous) {
		if b.End.After(now) && b.Start.Before(frozenUntil) && byID[b.Task] != nil && !overlapsAny(b, fixed) && !overlapsAny(b, busyBlocks) {
			fixed = append(fixed, b)
		}
	}
	previous := map[string][]Block{}
	for _, b := range sortedBlocks(in.Previous) {
		if !b.Start.Before(frozenUntil) {
			previous[b.Task] = append(previous[b.Task], b)
		}
	}

	// Free time is the window less busy time and fixed blocks with breaks.
	var busy []when.Interval
	meetings := map[string]int{} // local date → meeting minutes
	for _, b := range in.Busy {
		if !b.End.After(b.Start) {
			continue
		}
		iv := when.Interval{Start: b.Start.UTC(), End: b.End.UTC()}
		if b.Meeting { // a break after and before meetings too
			iv = padded(Block{Start: iv.Start, End: iv.End}, brk)
		}
		busy = append(busy, iv)
		if b.Meeting {
			for _, d := range splitByDay(b.Start.UTC(), b.End.UTC(), loc) {
				meetings[d.day] += d.minutes
			}
		}
	}
	for _, b := range fixed {
		busy = append(busy, padded(b, brk))
	}
	free := subtract([]when.Interval{{Start: earliest, End: horizon}}, when.Merge(busy))
	if p.MaxMeetingMinutesPerDay > 0 {
		var capped []when.Interval
		for d, m := range meetings {
			if m > p.MaxMeetingMinutesPerDay {
				day, _ := time.ParseInLocation("2006-01-02", d, loc)
				capped = append(capped, when.Interval{Start: day.UTC(), End: day.AddDate(0, 0, 1).UTC()})
			}
		}
		free = subtract(free, when.Merge(capped))
	}
	windows := map[string][]when.Interval{}
	window := func(name string) ([]when.Interval, bool) {
		if w, ok := windows[name]; ok {
			return w, true
		}
		var week Week
		switch strings.ToLower(name) {
		case "", "work":
			week = p.WorkingHours
			if len(week) == 0 {
				week = Week(when.DefaultWorkingHours("").Days)
			}
		case "any":
			windows[name] = []when.Interval{{Start: earliest, End: horizon}}
			return windows[name], true
		default:
			w, ok := p.Windows[name]
			if !ok {
				for k, v := range p.Windows {
					if strings.EqualFold(k, name) {
						w, ok = v, true
					}
				}
			}
			if !ok {
				return nil, false
			}
			week = w
		}
		iv, err := when.WorkingHours{Zone: orDefault(p.Zone, "UTC"), Days: week, Off: p.DaysOff}.Within(when.Window{From: earliest, To: horizon})
		if err != nil {
			return nil, false
		}
		windows[name] = iv
		return iv, true
	}
	var focus []when.Interval
	if len(p.FocusWindows) > 0 {
		focus, _ = when.WorkingHours{Zone: orDefault(p.Zone, "UTC"), Days: p.FocusWindows, Off: p.DaysOff}.Within(when.Window{From: earliest, To: horizon})
	}

	// Urgency: a blocker inherits its dependents' deadlines, less their work.
	deadline := map[string]time.Time{}
	hard := map[string]bool{}
	for i := range tasks {
		t := &tasks[i]
		if d, ok := dueEnd(t.Due, loc); ok {
			deadline[t.ID] = d
			hard[t.ID] = t.DeadlineKind == "hard"
		}
	}
	for range tasks { // relax until nothing changes (bounded by the count)
		changed := false
		for i := range tasks {
			t := &tasks[i]
			d, ok := deadline[t.ID]
			if !ok {
				continue
			}
			need := time.Duration(remaining(*t)) * time.Minute
			for _, b := range t.BlockedBy {
				if byID[b] == nil {
					continue
				}
				inherited := d.Add(-need)
				if cur, ok := deadline[b]; !ok || inherited.Before(cur) {
					deadline[b] = inherited
					changed = true
				}
				if hard[t.ID] && !hard[b] {
					hard[b] = true
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}

	order := make([]string, 0, len(tasks))
	for _, t := range tasks {
		order = append(order, t.ID)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := byID[order[i]], byID[order[j]]
		ha, hb := hard[a.ID], hard[b.ID]
		if ha != hb {
			return ha
		}
		if ha {
			sa := deadline[a.ID].Sub(now) - time.Duration(remaining(*a))*time.Minute
			sb := deadline[b.ID].Sub(now) - time.Duration(remaining(*b))*time.Minute
			if sa != sb {
				return sa < sb
			}
		}
		wa, wb := weight(*a), weight(*b)
		if wa != wb {
			return wa > wb
		}
		da, oka := deadline[a.ID]
		db, okb := deadline[b.ID]
		if oka != okb {
			return oka
		}
		if oka && !da.Equal(db) {
			return da.Before(db)
		}
		if a.Rank != b.Rank {
			return a.Rank < b.Rank
		}
		return a.ID < b.ID
	})

	out := Output{Blocks: []Block{}, Tasks: []TaskPlan{}}
	plans := map[string]*TaskPlan{}
	ends := map[string]time.Time{}
	placedBlocks := map[string][]Block{}
	for _, b := range fixed {
		placedBlocks[b.Task] = append(placedBlocks[b.Task], b)
	}
	done := map[string]bool{}
	pending := append([]string(nil), order...)
	for len(pending) > 0 {
		// The first task in order whose blockers here are all decided.
		pick := -1
		for i, id := range pending {
			ready := true
			for _, b := range byID[id].BlockedBy {
				if byID[b] != nil && !done[b] {
					ready = false
					break
				}
			}
			if ready {
				pick = i
				break
			}
		}
		if pick < 0 { // a cycle: what is left cannot be planned
			for _, id := range pending {
				t := byID[id]
				tp := &TaskPlan{Task: id, Title: t.Title, Status: Unplanned, Reasons: []string{"its blockers wait for each other"}}
				plans[id] = tp
				done[id] = true
			}
			break
		}
		id := pending[pick]
		pending = append(pending[:pick], pending[pick+1:]...)
		t := byID[id]
		tp := &TaskPlan{Task: id, Title: t.Title, Reasons: []string{}}
		plans[id] = tp
		done[id] = true

		// When it may start: now, its start date, its blockers' ends.
		after := earliest
		if s, ok := dayStart(t.Start, loc); ok && s.After(after) {
			after = s
			tp.Reasons = append(tp.Reasons, "not before "+s.In(loc).Format("Mon Jan 2")+" (its start date)")
		}
		blocked := ""
		for _, b := range sortedStrings(t.BlockedBy) {
			if bt := byID[b]; bt != nil {
				bp := plans[b]
				if bp.Status == Unplanned {
					blocked = fmt.Sprintf("blocked by '%s', which is not planned", bt.Title)
					break
				}
				if e, ok := ends[b]; ok && e.After(after) {
					after = e
				}
				tp.Reasons = append(tp.Reasons, fmt.Sprintf("after '%s' (blocked)", bt.Title))
				continue
			}
			o, ok := in.Others[b]
			switch {
			case ok && o.Done:
			case ok && o.End != nil:
				if o.End.After(after) {
					after = o.End.UTC()
				}
				tp.Reasons = append(tp.Reasons, fmt.Sprintf("after '%s' (blocked)", o.Title))
			default:
				title := "a task you cannot see"
				if ok && o.Title != "" {
					title = "'" + o.Title + "'"
				}
				blocked = fmt.Sprintf("blocked by %s, which is not done or planned", title)
			}
			if blocked != "" {
				break
			}
		}
		need := remaining(*t)
		for _, b := range placedBlocks[id] {
			need -= b.Minutes()
		}
		switch {
		case t.EstimateMinutes <= 0:
			tp.Status, tp.Reasons = Unplanned, append(tp.Reasons, "it has no estimate")
		case blocked != "":
			tp.Status, tp.Reasons = Unplanned, append(tp.Reasons, blocked)
		}
		if tp.Status == Unplanned {
			continue
		}
		win, ok := window(t.Hours)
		if !ok {
			tp.Status, tp.Reasons = Unplanned, append(tp.Reasons, fmt.Sprintf("there is no window named %q in the planner profile", t.Hours))
			continue
		}
		if h := strings.ToLower(t.Hours); h != "" && h != "work" {
			tp.Reasons = append(tp.Reasons, "only in "+map[bool]string{true: "any hours", false: t.Hours}[h == "any"])
		}
		chunk := DefaultChunk
		if t.MinChunkMinutes != nil {
			chunk = *t.MinChunkMinutes
		}
		allowed := intersect(free, subtract(win, []when.Interval{{Start: earliest.Add(-time.Hour * 24 * 365), End: after}}))

		var blocks []Block
		if need > 0 {
			// Stay out of the time the previous plan gave tasks still to
			// place, unless that costs this task minutes or its deadline.
			var claimed []when.Interval
			for _, other := range pending {
				for _, b := range previous[other] {
					claimed = append(claimed, padded(b, brk))
				}
			}
			blocks = place(id, need, chunk, brk, allowed, nil, focus, previous[id])
			if len(claimed) > 0 {
				kept := place(id, need, chunk, brk, allowed, when.Merge(claimed), focus, previous[id])
				d, ok := deadline[id]
				if sum(kept) >= sum(blocks) && (!ok || !lastEnd(kept).After(d) || lastEnd(blocks).After(d)) {
					blocks = kept
				}
			}
			if d, ok := deadline[id]; ok && len(previous[id]) > 0 && lastEnd(blocks).After(d) {
				if fresh := place(id, need, chunk, brk, allowed, nil, focus, nil); !lastEnd(fresh).After(d) && sum(fresh) >= sum(blocks) {
					blocks = fresh
				}
			}
		}
		for _, b := range blocks {
			free = subtract(free, []when.Interval{padded(b, brk)})
		}
		all := append(append([]Block(nil), placedBlocks[id]...), blocks...)
		sort.Slice(all, func(i, j int) bool { return all[i].Start.Before(all[j].Start) })
		for i := range all {
			all[i].Chunk = i + 1
		}
		placedBlocks[id] = all
		tp.PlannedMinutes = sum(all)
		if len(all) > 0 {
			e := lastEnd(all)
			ends[id] = e
			tp.End = &e
		}
		short := remaining(*t) - tp.PlannedMinutes
		d, hasDue := deadline[id]
		ownDue, _ := dueEnd(t.Due, loc)
		label := ""
		if hasDue {
			kind := "soft"
			if hard[id] {
				kind = "hard"
			}
			label = fmt.Sprintf("before %s (%s deadline)", d.In(loc).Format("Mon Jan 2 15:04"), kind)
			if t.Due == "" || !d.Equal(ownDue) {
				label = fmt.Sprintf("before %s (a task waiting for it is due)", d.In(loc).Format("Mon Jan 2 15:04"))
			}
		}
		switch {
		case len(all) == 0:
			tp.Status = Unplanned
			if hasDue && hard[id] {
				tp.Status = Late
			}
			tp.Reasons = append(tp.Reasons, fmt.Sprintf("no free time in the next %d days", days))
		case hasDue && hard[id] && (short > 0 || ends[id].After(d)):
			tp.Status = Late
			tp.Reasons = append(tp.Reasons, label+": not enough free time to meet it")
		case short > 0:
			tp.Status = AtRisk
			tp.Reasons = append(tp.Reasons, fmt.Sprintf("only %d of %d minutes fit in the next %d days", tp.PlannedMinutes, remaining(*t), days))
		case hasDue && ends[id].After(d):
			tp.Status = AtRisk
			tp.Reasons = append(tp.Reasons, label+": it ends after it")
		case hasDue && hard[id] && sameDay(ends[id], d.Add(-time.Minute), loc):
			tp.Status = AtRisk
			tp.Reasons = append(tp.Reasons, label+": it ends on its last day")
		default:
			tp.Status = Scheduled
			if label != "" {
				tp.Reasons = append(tp.Reasons, label)
			}
		}
		if len(all) > 1 {
			tp.Reasons = append(tp.Reasons, fmt.Sprintf("in %d blocks", len(all)))
		}
		for _, b := range blocks {
			if covered(b, focus) {
				tp.Reasons = append(tp.Reasons, "in your focus hours")
				break
			}
		}
		for _, b := range all {
			if b.Pinned {
				tp.Reasons = append(tp.Reasons, "a block you placed stays put")
				break
			}
		}
	}

	for _, id := range order {
		out.Blocks = append(out.Blocks, placedBlocks[id]...)
		if tp := plans[id]; tp != nil {
			out.Tasks = append(out.Tasks, *tp)
		}
	}
	sort.SliceStable(out.Blocks, func(i, j int) bool {
		if !out.Blocks[i].Start.Equal(out.Blocks[j].Start) {
			return out.Blocks[i].Start.Before(out.Blocks[j].Start)
		}
		return out.Blocks[i].Task < out.Blocks[j].Task
	})
	return out, nil
}

// place puts need minutes of a task into allowed time: first where the
// previous plan had it, if that time is still allowed, then day by day in
// the earliest time, in focus windows first within a day for chunks of an
// hour or more (running on past the focus window rather than splitting).
// chunk is the shortest block (0: one block of need); brk the break kept
// between its own blocks. Time in avoid is left alone after the previous
// blocks are kept.
func place(task string, need, chunk, brk int, allowed, avoid, focus []when.Interval, previous []Block) []Block {
	var out []Block
	min := func(n int) int {
		if chunk <= 0 || chunk > n {
			return n
		}
		return chunk
	}
	take := func(iv when.Interval) bool {
		m := int(iv.End.Sub(iv.Start) / time.Minute)
		if need <= 0 || m < min(need) {
			return false
		}
		n := need
		if chunk > 0 && m < n {
			n = m - m%int(grid/time.Minute)
			if need-n > 0 && need-n < chunk { // leave a remainder no shorter than a chunk
				n = need - chunk
			}
			if n < min(need) {
				return false
			}
		}
		b := Block{Task: task, Start: iv.Start, End: iv.Start.Add(time.Duration(n) * time.Minute)}
		out = append(out, b)
		need -= n
		allowed = subtract(allowed, []when.Interval{padded(b, brk)})
		return true
	}
	for _, b := range previous {
		if need <= 0 {
			break
		}
		iv := when.Interval{Start: b.Start, End: b.End}
		if b.Minutes() <= need && contains(allowed, iv) && (chunk <= 0 && b.Minutes() == need || chunk > 0 && b.Minutes() >= min(need)) {
			take(iv)
		}
	}
	if len(avoid) > 0 {
		allowed = subtract(allowed, avoid)
	}
	for guard := 0; need > 0 && guard < 10000; guard++ {
		if len(allowed) == 0 {
			break
		}
		first := allowed[0]
		dayEnd := first.Start.Add(24 * time.Hour)
		placed := false
		if need >= 60 && len(focus) > 0 {
			for _, iv := range intersect(allowed, focus) {
				if iv.Start.After(dayEnd) {
					break
				}
				for _, a := range allowed { // run on past the focus window
					if contains([]when.Interval{a}, iv) {
						iv.End = a.End
						break
					}
				}
				if take(iv) {
					placed = true
					break
				}
			}
		}
		if !placed {
			for _, iv := range allowed {
				if take(iv) {
					placed = true
					break
				}
			}
		}
		if !placed {
			break
		}
	}
	return out
}

func remaining(t Task) int { return max(t.EstimateMinutes-t.SpentMinutes, 0) }

func weight(t Task) int {
	w := t.ProjectWeight
	if w <= 0 {
		w = 3
	}
	return priorities[t.Priority] * w
}

func intOr(p *int, d int) int {
	if p == nil || *p < 0 {
		return d
	}
	return *p
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func dayStart(date string, loc *time.Location) (time.Time, bool) {
	if date == "" {
		return time.Time{}, false
	}
	d, err := time.ParseInLocation("2006-01-02", date[:min(len(date), 10)], loc)
	if err != nil {
		return time.Time{}, false
	}
	return when.Instant(d, loc).UTC(), true
}

// dueEnd is the end of a due date: midnight after it in the zone.
func dueEnd(date string, loc *time.Location) (time.Time, bool) {
	s, ok := dayStart(date, loc)
	if !ok {
		return s, false
	}
	l := s.In(loc)
	return when.Instant(time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, loc), loc).UTC(), true
}

func sameDay(a, b time.Time, loc *time.Location) bool {
	return a.In(loc).Format("2006-01-02") == b.In(loc).Format("2006-01-02")
}

func ceilTo(t time.Time, d time.Duration) time.Time {
	r := t.Truncate(d)
	if r.Before(t) {
		r = r.Add(d)
	}
	return r
}

type dayMinutes struct {
	day     string
	minutes int
}

func splitByDay(s, e time.Time, loc *time.Location) []dayMinutes {
	var out []dayMinutes
	for cur := s; cur.Before(e); {
		l := cur.In(loc)
		next := when.Instant(time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, loc), loc).UTC()
		end := e
		if next.Before(end) {
			end = next
		}
		out = append(out, dayMinutes{day: l.Format("2006-01-02"), minutes: int(end.Sub(cur) / time.Minute)})
		cur = end
	}
	return out
}

func padded(b Block, brk int) when.Interval {
	d := time.Duration(brk) * time.Minute
	return when.Interval{Start: b.Start.Add(-d), End: b.End.Add(d)}
}

func sortedBlocks(in []Block) []Block {
	out := append([]Block(nil), in...)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].Task < out[j].Task
	})
	for i := range out {
		out[i].Start, out[i].End = out[i].Start.UTC(), out[i].End.UTC()
	}
	return out
}

func sortedStrings(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func overlapsAny(b Block, in []Block) bool {
	for _, x := range in {
		if b.Start.Before(x.End) && x.Start.Before(b.End) {
			return true
		}
	}
	return false
}

func lastEnd(bs []Block) time.Time {
	var e time.Time
	for _, b := range bs {
		if b.End.After(e) {
			e = b.End
		}
	}
	return e
}

func sum(bs []Block) int {
	n := 0
	for _, b := range bs {
		n += b.Minutes()
	}
	return n
}

func covered(b Block, in []when.Interval) bool {
	return contains(in, when.Interval{Start: b.Start, End: b.End})
}

// contains tells whether one interval of a sorted, merged set holds iv.
func contains(set []when.Interval, iv when.Interval) bool {
	for _, s := range set {
		if !iv.Start.Before(s.Start) && !iv.End.After(s.End) {
			return true
		}
	}
	return false
}

// subtract takes the merged intervals b out of the sorted intervals a.
func subtract(a, b []when.Interval) []when.Interval {
	out := []when.Interval{}
	for _, iv := range a {
		cur := []when.Interval{iv}
		for _, x := range b {
			var next []when.Interval
			for _, c := range cur {
				if !x.Start.Before(c.End) || !c.Start.Before(x.End) {
					next = append(next, c)
					continue
				}
				if c.Start.Before(x.Start) {
					next = append(next, when.Interval{Start: c.Start, End: x.Start})
				}
				if x.End.Before(c.End) {
					next = append(next, when.Interval{Start: x.End, End: c.End})
				}
			}
			cur = next
		}
		for _, c := range cur {
			// keep only grid-aligned starts, so blocks start on the 5-minute grid
			s := ceilTo(c.Start, grid)
			if c.End.After(s) {
				out = append(out, when.Interval{Start: s, End: c.End})
			}
		}
	}
	return out
}

// intersect is the time in both sorted, merged sets.
func intersect(a, b []when.Interval) []when.Interval {
	out := []when.Interval{}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		s, e := a[i].Start, a[i].End
		if b[j].Start.After(s) {
			s = b[j].Start
		}
		if b[j].End.Before(e) {
			e = b[j].End
		}
		if e.After(s) {
			out = append(out, when.Interval{Start: s, End: e})
		}
		if a[i].End.Before(b[j].End) {
			i++
		} else {
			j++
		}
	}
	return out
}
