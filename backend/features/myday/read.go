package myday

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What each tenant's answers say, as one day.

// result joins every tenant's last answers.
func (h *day) result() Result {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := Result{Today: h.days.today, Tomorrow: h.days.tomorrow, Tenants: []Day{}}
	for _, info := range h.order {
		out := Day{ID: strconv.FormatUint(info.ID, 10), Name: info.Name, Personal: info.Personal, Current: info.ID == h.here, Asks: info.Asks,
			Events: []Event{}, Due: []Task{}, Notifications: []Notice{}, Sections: []Part{}, Calendar: None, Tasks: None, Notices: None}
		if t := h.tenants[info.ID]; t != nil {
			late := time.Since(t.since) >= h.d.Patience
			if out.Calendar = t.calendars.state(late); out.Calendar == Ready {
				if out.Calendar = t.events.state(late); out.Calendar == Ready {
					out.Events = h.eventsOf(t)
				}
			}
			if out.Tasks = t.tasks.state(late); out.Tasks == Ready {
				out.Due = h.tasksOf(t.tasks.value)
			}
			if out.Notices = t.notices.state(late); out.Notices == Ready {
				out.Notifications = noticesOf(t.notices.value)
			}
			for _, s := range t.sections {
				p := Part{App: s.App, Query: s.Query, Title: s.Title, State: s.part.state(time.Since(s.since) >= h.d.Patience), Items: []Item{}}
				if p.State == None {
					continue
				}
				if p.State == Ready {
					p.Items, p.More = h.days.items(s.part.value)
				}
				out.Sections = append(out.Sections, p)
			}
		}
		r.Tenants = append(r.Tenants, out)
	}
	return r
}

func (p part) state(late bool) string {
	switch {
	case p.failed:
		return None
	case p.answered:
		return Ready
	case late:
		return Silent
	}
	return Waiting
}

// calendarsOf are the calendars that are part of this person's day, by id
// with their names: their own, those shared with them and the team's. A
// tenant's Owner may read everybody's, which are not theirs. Rooms are left
// out, the planner's blocks, whose tasks are listed themselves, and the times
// a tenant is shown they are busy (forge 79c-2), which are of what is listed.
func (h *day) calendarsOf(v any) map[string]string {
	var r struct {
		Records []struct {
			ID     string `json:"_id"`
			Name   string `json:"name"`
			Owner  any    `json:"owner"`
			Room   bool   `json:"room"`
			Kind   string `json:"kind"`
			Shared []struct {
				User any `json:"user"`
			} `json:"sharedWith"`
		} `json:"records"`
	}
	decode(v, &r)
	me := strconv.FormatUint(h.user, 10)
	out := map[string]string{}
	for _, c := range r.Records {
		shared := false
		for _, s := range c.Shared {
			shared = shared || text(s.User) == me
		}
		if owner := text(c.Owner); c.ID != "" && !c.Room && c.Kind != "planner" && c.Kind != "busy" && (owner == "" || owner == me || shared) {
			out[c.ID] = c.Name
		}
	}
	return out
}

func (h *day) eventsOf(t *tenant) []Event {
	var r struct {
		Records []struct {
			ID       string    `json:"_id"`
			Event    string    `json:"event"`
			Calendar string    `json:"calendar"`
			Start    time.Time `json:"start"`
			End      time.Time `json:"end"`
			AllDay   bool      `json:"allDay"`
			Status   string    `json:"status"`
			Expanded struct {
				Event *struct {
					Title    string `json:"title"`
					Location string `json:"location"`
				} `json:"event"`
			} `json:"_expanded"`
		} `json:"records"`
	}
	decode(t.events.value, &r)
	out := []Event{}
	for _, o := range r.Records {
		on := h.days.on(o.Start, o.End, o.AllDay)
		if o.Status == "cancelled" || len(on) == 0 {
			continue
		}
		e := Event{ID: o.ID, Start: o.Start.UTC().Format(time.RFC3339), End: o.End.UTC().Format(time.RFC3339), AllDay: o.AllDay, Calendar: t.shown[o.Calendar], On: on}
		if o.Expanded.Event != nil {
			e.Title, e.Location, e.Link = o.Expanded.Event.Title, o.Expanded.Event.Location, "workbench:calEvent/"+url.PathEscape(o.Event)
			if e.Title == "" {
				e.Title = "(no title)"
			}
		}
		out = append(out, e)
	}
	return out
}

// tasksOf are the tasks due tomorrow or earlier, the oldest first.
func (h *day) tasksOf(v any) []Task {
	type row struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Due      string `json:"due"`
		Priority string `json:"priority"`
	}
	var r struct{ Due, Later []row }
	decode(v, &r)
	out := []Task{}
	for _, t := range append(r.Due, r.Later...) {
		if t.Due == "" || t.Due > h.days.tomorrow {
			continue
		}
		if t.Priority == "none" {
			t.Priority = ""
		}
		out = append(out, Task{ID: t.ID, Title: t.Title, Due: t.Due, Priority: t.Priority, Link: "workbench:taskItem/" + url.PathEscape(t.ID)})
	}
	slices.SortStableFunc(out, func(a, b Task) int { return strings.Compare(a.Due, b.Due) })
	return out
}

// items are the things of an application's section that are of the two days
// or late, the earliest first and those without a time last, and how many
// more there are than are shown.
func (d days) items(v any) ([]Item, int) {
	var r struct {
		Items []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Detail string `json:"detail"`
			Due    string `json:"due"`
			Link   string `json:"link"`
		} `json:"items"`
	}
	decode(v, &r)
	type placed struct {
		Item
		at time.Time
	}
	list := []placed{}
	for _, x := range r.Items {
		if x.ID == "" || x.Title == "" {
			continue
		}
		it := placed{Item: Item{ID: x.ID, Title: x.Title, Detail: x.Detail, Due: x.Due, On: d.today}, at: d.end}
		if strings.HasPrefix(x.Link, "workbench:") {
			it.Link = x.Link
		}
		if x.Due != "" {
			at, err := time.ParseInLocation(time.DateOnly, x.Due, d.start.Location())
			if err != nil {
				at, err = time.Parse(time.RFC3339, x.Due)
			}
			if err != nil || !at.Before(d.end) {
				continue // no time of these days
			}
			it.at, it.Late = at, at.Before(d.start)
			if !at.Before(d.mid) {
				it.On = d.tomorrow
			}
		}
		list = append(list, it)
	}
	slices.SortStableFunc(list, func(a, b placed) int { return a.at.Compare(b.at) })
	out := []Item{}
	for _, it := range list[:min(len(list), maxItems)] {
		out = append(out, it.Item)
	}
	return out, len(list) - len(out)
}

func noticesOf(v any) []Notice {
	var r struct {
		Records []struct {
			ID      string `json:"_id"`
			Title   string `json:"title"`
			Body    string `json:"body"`
			Link    string `json:"link"`
			Created string `json:"created"`
		} `json:"records"`
	}
	decode(v, &r)
	out := []Notice{}
	for _, n := range r.Records {
		out = append(out, Notice{ID: n.ID, Title: n.Title, Body: n.Body, Link: n.Link, Created: n.Created})
	}
	return out
}

func decode(v any, into any) {
	if raw, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(raw, into)
	}
}

func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}
