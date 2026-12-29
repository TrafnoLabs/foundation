package copyto

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Tasks, ideas and events: a record each, read as records.get gives it and
// written through its app's commands.

var gone = refuse("not_there", "It is not there any more, or you may not read it")

// record reads one as the person, or refuses.
func (s side) record(entity, id string) (data.Record, error) {
	if !live.ValidToken(id) || !authz.Check(s.Context(), s.Principal, "record.read", records.Resource(s.Principal, entity)).Allowed {
		return nil, gone
	}
	r, _, err := data.Get(s.ServiceArgs, s.records(), entity, id)
	if err != nil {
		return nil, err
	}
	if r == nil || len(r["trashedAt"]) > 0 && string(r["trashedAt"]) != "null" {
		return nil, gone
	}
	return r, nil
}

func text(raw json.RawMessage) string { var s string; _ = json.Unmarshal(raw, &s); return s }

func isTrue(raw json.RawMessage) bool { return string(raw) == "true" }

func has(raw json.RawMessage) bool {
	return len(raw) > 0 && !slices.Contains([]string{"null", `""`, "[]", "{}"}, string(raw))
}

// pick are the fields of r that hold something.
func pick(r data.Record, fields ...string) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		if has(r[f]) {
			out[f] = r[f]
		}
	}
	return out
}

func (s side) find(q data.Query) ([]data.Record, error) {
	if !authz.Check(s.Context(), s.Principal, "record.read", records.Resource(s.Principal, q.Entity)).Allowed {
		return nil, nil
	}
	r, err := data.Find(s.ServiceArgs, s.records(), q)
	if err != nil {
		return nil, err
	}
	return r.Records, nil
}

func op(command, target string, args any) live.Op {
	raw, _ := json.Marshal(args)
	return live.Op{Command: command, Target: target, Args: raw}
}

// commit sends what makes the copy, all of it or nothing.
func (s side) commit(app string, ops ...live.Op) error {
	res := s.records().Bus.Transact(bus.Request{ServiceArgs: s.ServiceArgs, ID: source + "-" + num(features.NewTSID()), App: app}, ops, false)
	if res.Common.Code == http.StatusOK {
		return nil
	}
	if len(res.Problems) > 0 {
		return refuse("refused", res.Problems[0].Message)
	}
	if res.Common.Code < 500 {
		return refuse("refused", res.Common.Message)
	}
	return fmt.Errorf("the copy was not made: %s", res.Common.Message)
}

// held are the files a record's field holds, to copy.
type held struct {
	by    data.HeldBy
	files []records.FileRef
}

func (s side) held(entity, id, field string, r data.Record) (h held, err error) {
	h.by = data.HeldBy{Entity: entity, Record: id, Field: field}
	if !has(r[field]) {
		return h, nil
	}
	e, problems := data.Entity(s.ServiceArgs, s.records().Projections, entity)
	if problems != nil {
		return h, fmt.Errorf("%s: %s", entity, problems[0].Message)
	}
	if f, _, ok := e.FieldByID(field); ok {
		h.files = records.FilesOf(f, r[field])
	}
	return h, nil
}

// bring copies the files, giving what was copied even beside an error.
func (h held) bring(from, to side) (refs []records.FileRef, left []string, err error) {
	for _, f := range h.files { // one at a time, to name what is left out
		got, problems, err := data.CopyFilesTo(from.ServiceArgs, to.ServiceArgs, to.records(), h.by, []string{f.ID}, h.by.Entity)
		refs = append(refs, got...)
		if err != nil {
			return refs, left, err
		}
		if len(problems) > 0 {
			left = append(left, f.Name)
		}
	}
	return refs, left, nil
}

// drop takes back files of a copy that was not made.
func (s side) drop(refs []records.FileRef) {
	for _, r := range refs {
		if err := data.DropUpload(s.ServiceArgs, s.records(), r.ID); err != nil {
			log.Warn(s.Context(), "a file of a copy that was refused stays until it is swept: %v", err)
		}
	}
}

func fileLines(what, whats string, h held) []string {
	if len(h.files) == 0 {
		return nil
	}
	return []string{count(len(h.files), what, whats)}
}

// Tasks

type task struct {
	args   map[string]any // what tasks.task.create takes
	set    map[string]any // what goes in beside it
	doc    json.RawMessage
	checks []map[string]any
	files  held
}

func readTask(s side, id string) (*thing, error) {
	r, err := s.record("taskItem", id)
	if err != nil {
		return nil, err
	}
	t := &task{args: pick(r, "title", "due", "start", "priority", "kind", "recurrence"), set: pick(r, "milestone", "estimateMinutes", "minChunkMinutes", "deadlineKind")}
	th := &thing{title: text(r["title"]), is: t, goes: []string{"Its title"}}
	c := s.cleaner()
	if has(r["description"]) {
		doc, err := c.rich(r["description"])
		if err != nil {
			return nil, err
		}
		if t.doc, err = json.Marshal(doc); err != nil {
			return nil, err
		}
		th.goes = append(th.goes, "Its description")
	}
	if len(t.args)+len(t.set) > 1 {
		th.goes = append(th.goes, "Its dates, priority, kind and estimate, as far as it has them")
	}
	checks, err := s.find(data.Query{Entity: "taskCheck", Where: map[string]json.RawMessage{"task": quoted(id)}, Sort: []data.Sort{{Field: "rank"}}, Limit: 200})
	if err != nil {
		return nil, err
	}
	for _, k := range checks {
		t.checks = append(t.checks, map[string]any{"text": c.markdown(text(k["text"])), "done": isTrue(k["done"])})
	}
	if n := len(t.checks); n > 0 {
		th.goes = append(th.goes, count(n, "line of its checklist", "lines of its checklist"))
	}
	if t.files, err = s.held("taskItem", id, "attachments", r); err != nil {
		return nil, err
	}
	th.goes = append(th.goes, fileLines("attached file", "attached files", t.files)...)
	th.stays = append(c.stays(), "Who does it, its labels, its status and the tasks under it", "Its comments, its history and the time spent on it")
	return th, nil
}

func quoted(s string) json.RawMessage { raw, _ := json.Marshal(s); return raw }

func projects(s side) ([]Place, error) {
	rows, err := s.find(data.Query{Entity: "tasksProject", Limit: 500, Sort: []data.Sort{{Field: "name"}}})
	if err != nil {
		return nil, err
	}
	var out []Place
	for _, r := range rows {
		id := text(r["_id"])
		// One kept in step with a board outside takes no copies of what is private
		if !isTrue(r["archived"]) && s.mayCreate("taskItem", map[string]any{"_id": "new", "project": id}) {
			name := text(r["name"])
			if has(r["connection"]) {
				name += " (also shown on a board outside Axiom)"
			}
			out = append(out, Place{ID: id, Name: name})
		}
	}
	return out, nil
}

func writeTask(from, to side, place string, th *thing) (string, []string, error) {
	t, id := th.is.(*task), num(features.NewTSID())
	refs, left, err := t.files.bring(from, to)
	if err != nil {
		to.drop(refs)
		return "", nil, err
	}
	t.args["project"] = place
	ops := []live.Op{op("tasks.task.create", id, t.args)}
	if t.doc != nil {
		ops = append(ops, op("record.setRichText", id, map[string]any{"entity": "taskItem", "field": "description", "content": t.doc}))
	}
	if len(refs) > 0 {
		t.set["attachments"] = refs
	}
	if len(t.set) > 0 {
		ops = append(ops, op("record.update", id, map[string]any{"entity": "taskItem", "set": t.set}))
	}
	for _, c := range t.checks {
		c["task"], c["project"] = id, place
		ops = append(ops, op("record.create", num(features.NewTSID()), map[string]any{"entity": "taskCheck", "values": c}))
	}
	if err := to.commit("tasks", ops...); err != nil {
		to.drop(refs)
		return "", nil, err
	}
	return "workbench:taskItem/" + id, left, nil
}

// Ideas

type idea struct {
	args               map[string]any
	images, recordings held
}

func readIdea(s side, id string) (*thing, error) {
	r, err := s.record("idea", id)
	if err != nil {
		return nil, err
	}
	c := s.cleaner()
	i := &idea{args: pick(r, "title", "kind", "tags")}
	th := &thing{title: text(r["title"]), is: i, goes: []string{"Its title and what is written about it"}}
	if body := c.markdown(text(r["body"])); body != "" {
		i.args["body"] = body
	}
	if state := text(r["state"]); state == "loose" || state == "resting" {
		i.args["state"] = state
	} else {
		i.args["state"] = "growing" // what it became is here, not there
	}
	if len(pick(r, "kind", "tags")) > 0 {
		th.goes = append(th.goes, "Its kind and its tags")
	}
	var links, keep []map[string]any
	_ = json.Unmarshal(r["links"], &links)
	for _, l := range links {
		u, err := url.Parse(str(l, "url"))
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || c.inside(str(l, "url")) {
			c.links++
			continue
		}
		one := map[string]any{}
		for _, k := range []string{"url", "title", "image", "excerpt"} {
			if v := str(l, k); v != "" && !(k == "image" && c.inside(v)) {
				one[k] = v
			}
		}
		keep = append(keep, one)
	}
	if len(keep) > 0 {
		i.args["links"] = keep
		th.goes = append(th.goes, count(len(keep), "link to a page", "links to pages"))
	}
	if i.images, err = s.held("idea", id, "images", r); err != nil {
		return nil, err
	}
	if i.recordings, err = s.held("idea", id, "recordings", r); err != nil {
		return nil, err
	}
	th.goes = append(append(th.goes, fileLines("picture", "pictures", i.images)...), fileLines("recording", "recordings", i.recordings)...)
	th.stays = append(c.stays(), "The shelves it is on and the ideas it is connected with", "What it became, and when you had it")
	return th, nil
}

// ideas has nothing to choose: an idea is its owner's.
func ideas(s side) ([]Place, error) {
	if !s.mayCreate("idea", map[string]any{"_id": "new", "owner": num(s.Principal.UserID)}) {
		return nil, refuse("no_place", "You may not add ideas there")
	}
	return nil, nil
}

func writeIdea(from, to side, _ string, th *thing) (string, []string, error) {
	i, id := th.is.(*idea), num(features.NewTSID())
	var refs []records.FileRef
	var left []string
	for field, h := range map[string]held{"images": i.images, "recordings": i.recordings} {
		got, not, err := h.bring(from, to)
		refs, left = append(refs, got...), append(left, not...)
		if err != nil {
			to.drop(refs)
			return "", nil, err
		}
		if len(got) > 0 {
			i.args[field] = got
		}
	}
	if err := to.commit("ideas", op("ideas.idea.set", id, i.args)); err != nil {
		to.drop(refs)
		return "", nil, err
	}
	return "workbench:idea/" + id, left, nil
}

// Events

func readEvent(s side, id string) (*thing, error) {
	r, err := s.record("calEvent", id)
	if err != nil {
		return nil, err
	}
	c := s.cleaner()
	v := pick(r, "title", "start", "end", "zone", "allDay", "status", "transparency", "location")
	th := &thing{title: text(r["title"]), is: v, goes: []string{"Its title, its time and its place"}}
	if th.title == "" {
		th.title = "Event without a title"
	}
	if link := text(r["videoLink"]); link != "" && !c.inside(link) {
		v["videoLink"] = link
		th.goes = append(th.goes, "Its video link")
	}
	for f, name := range map[string]string{"description": "Its description", "notes": "Its notes"} {
		if t := c.markdown(text(r[f])); t != "" {
			v[f] = t
			th.goes = append(th.goes, name)
		}
	}
	slices.Sort(th.goes[1:])
	if has(r["rrule"]) || has(r["rdate"]) {
		for k, x := range pick(r, "rrule", "rdate") {
			v[k] = x
		}
		var out []string
		_ = json.Unmarshal(r["exdate"], &out)
		changed, err := s.find(data.Query{Entity: "calEvent", Where: map[string]json.RawMessage{"series": quoted(id)}, Limit: 1000})
		if err != nil {
			return nil, err
		}
		moved := false
		for _, x := range changed {
			// One called off is a date the copy leaves out too
			if day := text(x["recurrenceId"]); text(x["status"]) == "cancelled" && day != "" {
				if !slices.Contains(out, day) {
					out = append(out, day)
				}
			} else {
				moved = true
			}
		}
		if len(out) > 0 {
			slices.Sort(out)
			v["exdate"] = out
		}
		th.goes = append(th.goes, "How it repeats, without the dates called off")
		if moved {
			th.stays = append(th.stays, "Changes to single dates: the copy has those dates as the others are")
		}
	} else if has(r["series"]) {
		th.goes = append(th.goes, "This date alone, not the ones it repeats on")
	}
	th.stays = append(append(th.stays, c.stays()...), "Who is invited, who organizes it and what they answered")
	return th, nil
}

func calendars(s side) ([]Place, error) {
	rows, err := s.find(data.Query{Entity: "calCalendar", Limit: 500, Sort: []data.Sort{{Field: "name"}}})
	if err != nil {
		return nil, err
	}
	var out []Place
	for _, r := range rows {
		id, kind := text(r["_id"]), text(r["kind"])
		if isTrue(r["room"]) || isTrue(r["readOnly"]) || kind != "" && kind != "calendar" {
			continue
		}
		if s.mayCreate("calEvent", map[string]any{"_id": "new", "calendar": id}) {
			out = append(out, Place{ID: id, Name: text(r["name"])})
		}
	}
	return out, nil
}

func writeEvent(_, to side, place string, th *thing) (string, []string, error) {
	v, id := th.is.(map[string]any), num(features.NewTSID())
	v["calendar"] = place
	if err := to.commit("calendar", op("record.create", id, map[string]any{"entity": "calEvent", "values": v})); err != nil {
		return "", nil, err
	}
	return "workbench:calEvent/" + id, nil, nil
}
