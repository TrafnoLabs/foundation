// Package calendarnodes contributes the calendar's nodes: the pure time
// nodes of forge 28a (Convert time zone, List time zones, Expand
// recurrence, Describe recurrence, Split recurrence, Busy intervals, Free
// slots) over calendar/when, and the iCalendar nodes of forge 28b
// (ical.go).
package calendarnodes

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/calendar/when"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

const source = "calendar"

// Node type ids (forge 28a).
const (
	ConvertID   = "time.convert"
	ZonesID     = "time.zones"
	ZoneInfoID  = "time.zoneInfo"
	ExpandID    = "time.expand"
	DescribeID  = "time.describeRule"
	SplitID     = "time.splitRule"
	BusyID      = "time.busy"
	FreeSlotsID = "time.freeSlots"
	OpenSlotsID = "time.openSlots"
	HolidaysID  = "time.holidays"
	BookingID   = "time.bookingTime"
	ClockID     = "time.workingClock"
)

// decode turns a pin's plain value into v.
func decode(in any, v any) error {
	if in == nil {
		return nil
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// plain turns a Go value into the plain values graphs pass.
func plain(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(raw, &out)
	return out, err
}

func plainList(v any) ([]any, error) {
	p, err := plain(v)
	if err != nil {
		return nil, err
	}
	l, _ := p.([]any)
	if l == nil {
		l = []any{}
	}
	return l, nil
}

func str(in cognition.Values, pin string) string {
	s, _ := cognition.Get[string](in, pin)
	return s
}

func num(in cognition.Values, pin string) float64 {
	n, _ := cognition.Get[float64](in, pin)
	return n
}

// window reads a {from, to} window pin.
func window(in cognition.Values, pin string) (when.Window, error) {
	var w struct{ From, To string }
	if err := decode(in[pin], &w); err != nil {
		return when.Window{}, fmt.Errorf("window: %v", err)
	}
	if w.From == "" && w.To == "" {
		return when.Window{}, nil
	}
	from, err := when.ParseInstant(w.From)
	if err != nil {
		return when.Window{}, fmt.Errorf("window from: %v", err)
	}
	to, err := when.ParseInstant(w.To)
	if err != nil {
		return when.Window{}, fmt.Errorf("window to: %v", err)
	}
	return when.Window{From: from, To: to}, nil
}

// maxOccurrences is the calendar section's cap, else the default.
func maxOccurrences(x *cognition.Exec) int {
	if x != nil {
		if v, err := x.Setting("calendar", "maxOccurrences"); err == nil {
			if n, ok := v.(float64); ok && n > 0 {
				return int(n)
			}
		}
	}
	return when.DefaultMaxOccurrences
}

var zonedDesc = "a zoned time {local: \"2026-03-29T09:00:00\", zone: \"Europe/London\"}, or an all-day date {date: \"2026-03-29\"}"

// Contribute registers the time nodes (forge 28a).
func Contribute(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ConvertID, Source: source, Order: 480}, Title: "Convert time zone", Category: "Time",
		Description: "Converts between an instant and a local time in an IANA time zone (Windows zone names as Outlook writes them are accepted too). Given an instant (RFC 3339) and a zone, gives the local time there with its offset; given a local time (2026-03-29T09:00:00, no offset) and a zone, gives the instant. A local time that does not exist (the spring gap) moves forward by the gap, and one that happens twice (the autumn overlap) takes the earlier, as RFC 5545 says. The zone database is built into the server, so every process agrees.",
		Example:     "Convert time zone of a meeting's start instant to the attendee's zone, to write 09:00 New York time in a reply",
		Tags:        []string{"time zone", "convert", "local time", "dst", "iana", "calendar"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "instant", Name: "Instant", Type: "string", Optional: true, Description: "An instant, RFC 3339, e.g. 2026-03-29T08:00:00Z; read when given"},
				{ID: "local", Name: "Local", Type: "string", Optional: true, Description: "A local time without an offset, read when no instant is given"},
				{ID: "zone", Name: "Zone", Type: "string", Optional: true, Description: "The IANA zone, e.g. Europe/London; UTC when empty"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("instant", "Instant", "string", "The instant, RFC 3339 in UTC"),
				cognition.DataPin("local", "Local", "string", "The local time in the zone, 2026-03-29T09:00:00"),
				cognition.DataPin("offsetMinutes", "Offset", "number", "The zone's offset from UTC then, in minutes"),
				cognition.DataPin("abbreviation", "Abbreviation", "string", "The zone's abbreviation then, e.g. BST"),
				cognition.DataPin("zone", "Zone", "string", "The zone's IANA id"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			loc, err := when.Location(str(in, "zone"))
			if err != nil {
				return nil, "", err
			}
			var t time.Time
			switch {
			case str(in, "instant") != "":
				t, err = when.ParseInstant(str(in, "instant"))
			case str(in, "local") != "":
				var l time.Time
				if l, err = when.ParseLocal(str(in, "local")); err == nil {
					t = when.Instant(l, loc)
				}
			default:
				err = errors.New("give an instant or a local time")
			}
			if err != nil {
				return nil, "", err
			}
			l := when.LocalOf(t, loc)
			return cognition.Values{"instant": l.Instant, "local": l.Local, "offsetMinutes": l.OffsetMinutes, "abbreviation": l.Abbreviation, "zone": l.Zone}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ZoneInfoID, Source: source, Order: 4805}, Title: "Zone info", Category: "Time",
		Description: "Tells, for each of several IANA time zones, whether it is one (valid), and its local time at a moment (now when not given): the local time, date, weekday (mon to sun), hours and minutes (\"14:05\"), offset in minutes and abbreviation. An unknown zone gives valid false and UTC's values, so a graph never fails on a zone someone typed (a person's zone and working hours checked in their own zone).",
		Example:     "Zone info for every profile's zone, to tell who is inside their working hours now",
		Tags:        []string{"time zone", "local time", "working hours", "iana", "people"},
		Volatile:    true,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "zones", Name: "Zones", Type: "json", Description: "The zones' IANA ids, a list of text"},
				{ID: "at", Name: "At", Type: "string", Optional: true, Description: "The moment, RFC 3339; now when empty"},
			},
			Out: []cognition.Pin{cognition.DataPin("info", "Info", "json", "{<zone>: {valid, zone, local, date, weekday, time, offsetMinutes, abbreviation}}, zone being the zone used (UTC when not valid)")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			at := time.Now()
			if s := str(in, "at"); s != "" {
				t, err := when.ParseInstant(s)
				if err != nil {
					return nil, "", err
				}
				at = t
			}
			var zones []any
			if err := decode(in["zones"], &zones); err != nil {
				return nil, "", fmt.Errorf("zones: %v", err)
			}
			out := map[string]any{}
			for _, z := range zones {
				id := fmt.Sprint(z)
				if z == nil {
					id = ""
				}
				loc, err := when.Location(id)
				valid := err == nil && id != ""
				if err != nil {
					loc = time.UTC
				}
				l := at.In(loc)
				abbr, off := l.Zone()
				out[id] = map[string]any{"valid": valid || id == "UTC", "zone": loc.String(), "local": l.Format(when.LocalLayout), "date": l.Format("2006-01-02"),
					"weekday": strings.ToLower(l.Format("Mon")), "time": l.Format("15:04"), "offsetMinutes": off / 60, "abbreviation": abbr}
			}
			return cognition.Values{"info": out}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ZonesID, Source: source, Order: 481}, Title: "List time zones", Category: "Time",
		Description: "The common IANA time zones with their offsets and abbreviations at a moment (now when not given), sorted by offset, each with a label like \"(UTC+01:00) Europe/Paris\", for a zone picker; Search keeps those whose id contains it.",
		Example:     "List time zones searched by what the person typed, for the event editor's zone picker",
		Tags:        []string{"time zone", "list", "picker", "iana", "calendar"},
		Volatile:    true,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "at", Name: "At", Type: "string", Optional: true, Description: "The moment the offsets are for, RFC 3339; now when empty"},
				{ID: "search", Name: "Search", Type: "string", Optional: true, Description: "Keep zones whose id contains this, case ignored"},
			},
			Out: []cognition.Pin{cognition.DataPin("zones", "Zones", "json", "[{id, offsetMinutes, abbreviation, label}]")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			at := time.Now()
			if s := str(in, "at"); s != "" {
				t, err := when.ParseInstant(s)
				if err != nil {
					return nil, "", err
				}
				at = t
			}
			zs, err := plainList(when.Zones(at, str(in, "search")))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"zones": zs}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ExpandID, Source: source, Order: 482}, Title: "Expand recurrence", Category: "Time",
		Description: "The occurrences of a recurring event inside a window, in order, each {start, end, local, recurrenceId, allDay, date}: the rule (RFC 5545 RRULE with FREQ, INTERVAL, COUNT, UNTIL, BYDAY, BYMONTHDAY, BYMONTH, BYSETPOS, WKST), the series' start as " + zonedDesc + ", RDATE and EXDATE lists, and the duration. It expands in the series' own zone, so a 09:00 weekly meeting stays at 09:00 local across a daylight-saving change. An occurrence overlapping the window is included. Without a window the rule must end (COUNT or UNTIL); more occurrences than the calendar section's maxOccurrences (1000) fail the run. An event with no rule gives its one occurrence. The recurrence id is the start the occurrence would have had (the instant in UTC, or the date for all-day), the key of an exception.",
		Example:     "Expand recurrence of an event's rule over the calendar's mirror window, then write an occurrence record for each",
		Tags:        []string{"recurrence", "rrule", "expand", "occurrences", "repeat", "calendar"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "start", Name: "Start", Type: "json", Description: "The series' first start: " + zonedDesc},
				{ID: "rrule", Name: "Rule", Type: "string", Optional: true, Description: "The RRULE, e.g. FREQ=WEEKLY;BYDAY=TU;COUNT=10; none for a one-off"},
				{ID: "rdate", Name: "Extra dates", Type: "json", Optional: true, Description: "RDATE: extra starts, local times in the series' zone, instants or dates"},
				{ID: "exdate", Name: "Excluded dates", Type: "json", Optional: true, Description: "EXDATE: starts left out, local times in the series' zone, instants or dates"},
				{ID: "durationMinutes", Name: "Duration", Type: "number", Optional: true, Description: "Each occurrence's length in minutes; 0 for a moment, 1440 a day for all-day"},
				{ID: "window", Name: "Window", Type: "json", Optional: true, Description: "{from, to} instants (RFC 3339), to exclusive; none expands a rule that ends"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("occurrences", "Occurrences", "json", "[{start, end, local, recurrenceId, allDay, date}] in order"),
				cognition.DataPin("count", "Count", "number", "How many"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var a when.ExpandArgs
			if err := decode(in["start"], &a.Start); err != nil {
				return nil, "", fmt.Errorf("start: %v", err)
			}
			a.Recurrence.RRule = str(in, "rrule")
			if err := decode(in["rdate"], &a.Recurrence.RDate); err != nil {
				return nil, "", fmt.Errorf("rdate: %v", err)
			}
			if err := decode(in["exdate"], &a.Recurrence.ExDate); err != nil {
				return nil, "", fmt.Errorf("exdate: %v", err)
			}
			a.Duration = time.Duration(num(in, "durationMinutes") * float64(time.Minute))
			w, err := window(in, "window")
			if err != nil {
				return nil, "", err
			}
			a.Window, a.Max = w, maxOccurrences(x)
			os, err := when.Expand(a)
			if err != nil {
				return nil, "", err
			}
			out, err := plainList(os)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"occurrences": out, "count": len(out)}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: DescribeID, Source: source, Order: 483}, Title: "Describe recurrence", Category: "Time",
		Description: "A recurrence rule (RRULE) in plain English, such as \"every other Tuesday until 30 June 2026\" or \"every weekday\"; an empty rule is \"does not repeat\". For the event editor's summary and for a model.",
		Example:     "Describe recurrence of the event's rule for the editor's summary line",
		Tags:        []string{"recurrence", "rrule", "describe", "english", "calendar"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "rrule", Name: "Rule", Type: "string", Optional: true, Description: "The RRULE"},
				{ID: "zone", Name: "Zone", Type: "string", Optional: true, Description: "The zone an UNTIL date is shown in; UTC when empty"},
			},
			Out: []cognition.Pin{cognition.DataPin("text", "Text", "string", "The rule in plain English")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			s, err := when.DescribeRule(str(in, "rrule"), str(in, "zone"))
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"text": s}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SplitID, Source: source, Order: 484}, Title: "Split recurrence", Category: "Time",
		Description: "Cuts a recurring series at one occurrence, for editing \"this and following\": the first series' rule ends just before it (UNTIL one second before, or COUNT of those before) and the second series' rule starts from it (with the COUNT left), its start the cut occurrence in the series' zone. Before empty means the cut is the series' first occurrence, so the whole series changes.",
		Example:     "Split recurrence of a weekly meeting at the occurrence a person moved, then update the master with Before and create a new master with After",
		Tags:        []string{"recurrence", "rrule", "split", "this and following", "calendar"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "start", Name: "Start", Type: "json", Description: "The series' first start: " + zonedDesc},
				{ID: "rrule", Name: "Rule", Type: "string", Description: "The series' RRULE"},
				{ID: "recurrenceId", Name: "Recurrence id", Type: "string", Description: "The occurrence to cut at: its recurrence id (an instant, or a date for all-day)"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("before", "Before", "string", "The first series' rule; empty when nothing is left before"),
				cognition.DataPin("beforeEmpty", "Before empty", "bool", "Whether the cut is the first occurrence"),
				cognition.DataPin("after", "After", "string", "The second series' rule"),
				cognition.DataPin("afterStart", "After start", "json", "The second series' start as a zoned time or date"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var start when.Zoned
			if err := decode(in["start"], &start); err != nil {
				return nil, "", fmt.Errorf("start: %v", err)
			}
			s, err := when.SplitRule(start, str(in, "rrule"), str(in, "recurrenceId"))
			if err != nil {
				return nil, "", err
			}
			as, err := plain(s.AfterStart)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"before": s.Before, "beforeEmpty": s.BeforeEmpty, "after": s.After, "afterStart": as}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: BusyID, Source: source, Order: 485}, Title: "Busy intervals", Category: "Time",
		Description: "Merges events into busy time: a list of [{start, end, transparency, status, response}] (instants) gives the sorted busy intervals [{start, end}], with overlapping and touching ones joined and free (transparent), cancelled and declined events ignored.",
		Example:     "Busy intervals of a person's occurrences this week, for Free slots",
		Tags:        []string{"busy", "free busy", "intervals", "merge", "availability", "calendar"},
		Pins: cognition.Pins{
			In:  []cognition.Pin{{ID: "events", Name: "Events", Type: "json", Optional: true, Description: "[{start, end, transparency?, status?, response?}]"}},
			Out: []cognition.Pin{cognition.DataPin("busy", "Busy", "json", "[{start, end}] in order, merged")},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var evs []when.BusyEvent
			if err := decode(in["events"], &evs); err != nil {
				return nil, "", fmt.Errorf("events: %v", err)
			}
			b, err := when.Busy(evs)
			if err != nil {
				return nil, "", err
			}
			out, err := plainList(b)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"busy": out}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: FreeSlotsID, Source: source, Order: 486}, Title: "Free slots", Category: "Time",
		Description: "Candidate meeting times for several people: each person {id, busy: [{start, end}], hours: {zone, days: {mon: [{start: \"09:00\", end: \"17:00\"}], …}, off: [\"2026-12-25\"]}, optional}, a duration, a window and a step (30 minutes) give slots where every required person is free (with the buffers before and after) and inside their working hours, ranked by how early they are and how near the middle of everyone's working day, each {start, end, score, local: [{person, zone, local}]} with its time in every person's zone. Spread takes one slot per day first. People without hours work 09:00 to 17:00 UTC on weekdays; off are local dates nobody works, such as holidays.",
		Example:     "Free slots for the account owner and the customer next week, an hour long, three of them spread over different days",
		Tags:        []string{"free time", "slots", "scheduling", "availability", "meeting", "calendar"},
		Config:      json.RawMessage(`{"type":"object","properties":{"count":{"type":"integer","title":"Slots","min":1,"max":50,"description":"How many slots; 3 by default. The Count pin wins"},"spread":{"type":"boolean","title":"One a day first","description":"Spread slots over different days"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "people", Name: "People", Type: "json", Description: "[{id, busy, hours, optional?}]"},
				{ID: "durationMinutes", Name: "Duration", Type: "number", Description: "The meeting's length in minutes"},
				{ID: "window", Name: "Window", Type: "json", Description: "{from, to} instants to look in"},
				{ID: "stepMinutes", Name: "Step", Type: "number", Optional: true, Description: "The grid slots start on, minutes; 30 when 0"},
				{ID: "bufferBefore", Name: "Buffer before", Type: "number", Optional: true, Description: "Minutes that must be free before a slot"},
				{ID: "bufferAfter", Name: "Buffer after", Type: "number", Optional: true, Description: "Minutes that must be free after a slot"},
				{ID: "count", Name: "Count", Type: "number", Optional: true, Description: "How many slots, in place of the config's"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("slots", "Slots", "json", "[{start, end, score, local: [{person, zone, local}]}] in time order"),
				cognition.DataPin("count", "Count", "number", "How many were found"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct {
				Count  int
				Spread bool
			}
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			var people []when.Person
			if err := decode(in["people"], &people); err != nil {
				return nil, "", fmt.Errorf("people: %v", err)
			}
			w, err := window(in, "window")
			if err != nil {
				return nil, "", err
			}
			if n := num(in, "count"); n > 0 {
				c.Count = int(n)
			}
			min := func(pin string) time.Duration { return time.Duration(num(in, pin) * float64(time.Minute)) }
			slots, err := when.FreeSlots(when.SlotArgs{People: people, Duration: min("durationMinutes"), Window: w, Step: min("stepMinutes"),
				Before: min("bufferBefore"), After: min("bufferAfter"), Count: c.Count, Spread: c.Spread})
			if err != nil {
				return nil, "", err
			}
			out, err := plainList(slots)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"slots": out, "count": len(out)}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: OpenSlotsID, Source: source, Order: 487}, Title: "Open slots", Category: "Time",
		Description: "Times anyone of several people can be booked (booking pages): each person {id, busy: [{start, end}], hours: {zone, days, off}} as for Free slots, a duration, a window and a step (30 minutes) give every time on the grid when at least one of them is free (with the buffers) inside their working hours and under the daily limit, in time order, each {start, end, person, zone, local, free} given to the free person with the least load (ties to the earlier in People), with its time in that person's zone and everyone who is free then. Booked times count against the daily limit in each person's own day.",
		Example:     "The times a demo can be booked with any of three sales reps over the next three weeks, 30 minutes with 10 minutes after, at most four a day each",
		Tags:        []string{"booking", "round robin", "slots", "scheduling", "availability", "calendar"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "people", Name: "People", Type: "json", Description: "[{id, busy, hours}] in the order ties go"},
				{ID: "durationMinutes", Name: "Duration", Type: "number", Description: "The meeting's length in minutes"},
				{ID: "window", Name: "Window", Type: "json", Description: "{from, to} instants to look in"},
				{ID: "stepMinutes", Name: "Step", Type: "number", Optional: true, Description: "The grid slots start on, minutes; 30 when 0"},
				{ID: "bufferBefore", Name: "Buffer before", Type: "number", Optional: true, Description: "Minutes that must be free before a slot"},
				{ID: "bufferAfter", Name: "Buffer after", Type: "number", Optional: true, Description: "Minutes that must be free after a slot"},
				{ID: "load", Name: "Load", Type: "json", Optional: true, Description: "{person: bookings already} for the round-robin"},
				{ID: "booked", Name: "Booked", Type: "json", Optional: true, Description: "[{person, start}] bookings counted against the daily limit"},
				{ID: "dayLimit", Name: "Daily limit", Type: "number", Optional: true, Description: "At most this many bookings a person a day; 0 for none"},
				{ID: "count", Name: "Count", Type: "number", Optional: true, Description: "At most this many slots (200 by default, 500 at most)"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("slots", "Slots", "json", "[{start, end, person, zone, local, free}] in time order"),
				cognition.DataPin("count", "Count", "number", "How many were found"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var people []when.Person
			if err := decode(in["people"], &people); err != nil {
				return nil, "", fmt.Errorf("people: %v", err)
			}
			w, err := window(in, "window")
			if err != nil {
				return nil, "", err
			}
			load := map[string]int{}
			if in["load"] != nil {
				var raw map[string]float64
				if err := decode(in["load"], &raw); err != nil {
					return nil, "", fmt.Errorf("load: %v", err)
				}
				for k, v := range raw {
					load[k] = int(v)
				}
			}
			var booked []when.Booked
			if in["booked"] != nil {
				if err := decode(in["booked"], &booked); err != nil {
					return nil, "", fmt.Errorf("booked: %v", err)
				}
			}
			min := func(pin string) time.Duration { return time.Duration(num(in, pin) * float64(time.Minute)) }
			slots, err := when.OpenSlots(when.OpenArgs{People: people, Duration: min("durationMinutes"), Window: w, Step: min("stepMinutes"),
				Before: min("bufferBefore"), After: min("bufferAfter"), Load: load, Booked: booked, DayLimit: int(num(in, "dayLimit")), Count: int(num(in, "count"))})
			if err != nil {
				return nil, "", err
			}
			out, err := plainList(slots)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"slots": out, "count": len(out)}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: BookingID, Source: source, Order: 4872}, Title: "Check booking time", Category: "Time",
		Description: "Checks a time somebody asks to book with a person: an instant on the half hour, after the notice and within the days ahead. Gives booking {ok, problem, start, end, from, to, now, claims}: problem in words for whoever asks, from and to with the buffers, for looking at what else is then, and claims, one {id: <person>-<YYYYMMDDHHMM UTC>, start, end} for each half hour it lasts, which a command makes as Calendar's Booking slot records so that of two bookings of one time only one can be. It does not say whether the person is free: read the claims and their calendars for that. A start on a claimable grid gives its claims also when it is too soon or too far.",
		Example:     "The time a visitor picked on a booking page, before the command claims it",
		Tags:        []string{"booking", "slot", "claim", "appointment", "schedule", "calendar"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "person", Name: "Person", Type: "string", Description: "Whose time, a user id"},
				{ID: "start", Name: "Start", Type: "string", Description: "The time asked for, an instant"},
				{ID: "minutes", Name: "Minutes", Type: "number", Optional: true, Description: "How long it lasts; 30 when left out"},
				{ID: "before", Name: "Before", Type: "number", Optional: true, Description: "Minutes kept free before it"},
				{ID: "after", Name: "After", Type: "number", Optional: true, Description: "Minutes kept free after it"},
				{ID: "noticeHours", Name: "Notice", Type: "number", Optional: true, Description: "Hours from now it must be away at least"},
				{ID: "daysAhead", Name: "Days ahead", Type: "number", Optional: true, Description: "Days from now it may be away at most; no limit when 0"},
				{ID: "now", Name: "Now", Type: "string", Optional: true, Description: "The instant it is asked at; the clock's when left out"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("booking", "Booking", "json", "{ok, problem, start, end, from, to, now, claims: [{id, start, end}]}"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			of := func(pin string, unit time.Duration) time.Duration { return time.Duration(num(in, pin) * float64(unit)) }
			a := when.BookingArgs{Person: str(in, "person"), Start: str(in, "start"), Length: of("minutes", time.Minute), Before: of("before", time.Minute), After: of("after", time.Minute),
				Notice: of("noticeHours", time.Hour), Ahead: of("daysAhead", 24*time.Hour), Now: time.Now()}
			if a.Length == 0 {
				a.Length = when.BookingGrid
			}
			if s := str(in, "now"); s != "" {
				t, err := when.ParseInstant(s)
				if err != nil {
					return nil, "", fmt.Errorf("now: %v", err)
				}
				a.Now = t
			}
			b, err := when.BookingTime(a)
			if err != nil {
				return nil, "", err
			}
			out, err := plain(b)
			return cognition.Values{"booking": out}, "", err
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: HolidaysID, Source: source, Order: 4875}, Title: "Holidays", Category: "Time",
		Description: "The dates off between two dates, both included, from a list of holidays such as the People app keeps: each {_id, name, date (its first day), days (how many in a row, 1), repeats (once, yearly on the same date, weekday for the fourth Thursday of November, lastWeekday for the last Monday of May, easter for as many days from Easter Sunday), observed (which day is off when a one-day holiday falls on a weekend: same, nearest or monday)}. Gives [{date, name, holiday, moved}] in order, moved being the date the holiday itself falls on when another is off for it, and the dates alone, for a person's hours' off. A date is off in each person's own zone.",
		Example:     "Holidays from today to a year from now, for a page listing the next ones",
		Tags:        []string{"holiday", "day off", "public holiday", "easter", "calendar", "working hours"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "holidays", Name: "Holidays", Type: "json", Description: "[{_id, name, date, days, repeats, observed}]"},
				{ID: "from", Name: "From", Type: "string", Description: "The first date, 2026-12-25; an instant counts as its UTC date"},
				{ID: "to", Name: "To", Type: "string", Description: "The last date, at most ten years later"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("days", "Days", "json", "[{date, name, holiday, moved}] in order"),
				cognition.DataPin("dates", "Dates", "json", "The dates alone, each once"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var list []when.Holiday
			if err := decode(in["holidays"], &list); err != nil {
				return nil, "", fmt.Errorf("holidays: %v", err)
			}
			from, err := when.ParseDate(str(in, "from"))
			if err != nil {
				return nil, "", err
			}
			to, err := when.ParseDate(str(in, "to"))
			if err != nil {
				return nil, "", err
			}
			days, err := when.Holidays(list, from, to)
			if err != nil {
				return nil, "", err
			}
			dates := []any{}
			for i, d := range days {
				if i == 0 || days[i-1].Date != d.Date {
					dates = append(dates, d.Date)
				}
			}
			out, err := plainList(days)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"days": out, "dates": dates}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ClockID, Source: source, Order: 4878}, Title: "Working-time clock", Category: "Time",
		Description: "Counts the time between the moments a clock was started and stopped, only inside working hours, and says when it reaches given marks. Turns are [{at, on}] in any order: started when on, stopped when not. Hours are {zone, days: {mon: [{start: \"09:00\", end: \"17:00\"}], …}, off: [\"2026-12-25\"]}, off being local dates nobody works, such as Holidays' dates; without hours it runs around the clock. Marks are minutes by name, {due: 240, warn: 210}. At gives the instant of each: past when it was reached, ahead when it will be if the clock keeps running, and empty when the clock stands still before it. A mark more than two years after the clock last started is never reached.",
		Example:     "Working-time clock from when a ticket came in, stopped while its customer has the answer, for when four working hours are over",
		Tags:        []string{"business hours", "working hours", "deadline", "due", "elapsed", "timer", "sla", "service level"},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "turns", Name: "Turns", Type: "json", Description: "[{at: an instant, on: started or stopped}]"},
				{ID: "hours", Name: "Hours", Type: "json", Optional: true, Description: "{zone, days, off}; around the clock without them"},
				{ID: "marks", Name: "Marks", Type: "json", Optional: true, Description: "Minutes by name, such as {due: 240}"},
				{ID: "now", Name: "Now", Type: "string", Description: "The instant the spent time is counted to, such as Now's"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("at", "At", "json", "The instant each mark is reached, by its name; empty for one that is not"),
				cognition.DataPin("spent", "Spent", "number", "The minutes counted up to now"),
				cognition.DataPin("running", "Running", "bool", "Whether it was started last, inside its hours or not"),
			},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var turns []when.Turn
			if err := decode(in["turns"], &turns); err != nil {
				return nil, "", fmt.Errorf("turns: %v", err)
			}
			var hours *when.WorkingHours
			if err := decode(in["hours"], &hours); err != nil {
				return nil, "", fmt.Errorf("hours: %v", err)
			}
			var marks map[string]float64
			if err := decode(in["marks"], &marks); err != nil {
				return nil, "", fmt.Errorf("marks: %v", err)
			}
			now, err := when.ParseInstant(str(in, "now"))
			if err != nil {
				return nil, "", fmt.Errorf("now: %v", err)
			}
			c, err := when.Clock(turns, hours, marks, now)
			if err != nil {
				return nil, "", err
			}
			at, err := plain(c.At)
			return cognition.Values{"at": at, "spent": c.Spent, "running": c.Running}, "", err
		},
	})
}
