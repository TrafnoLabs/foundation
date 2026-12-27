package ui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Windowed collections (forge 07l, documentation/ServerUI.md › Built in
// slice 53): mui.virtualList and mui.virtualGrid show an entity type's
// records, as many as there are, through a window the server holds. The
// browser virtualizes the scrolling and reports the rows it shows (the
// window event); the server holds records.find pages covering about three
// times that, a viewport above and below, and renders only those rows. So
// scrolling within the window costs no round trip, and the browser asks
// for a new one only when its rows near the window's edge.
//
// The two differ in what a row is on the wire. A virtualList's rows are
// its one child, a row template evaluated per record on the server (as a
// repeat's, the record under its as name), so the browser gets finished
// nodes. A virtualGrid's rows are the records themselves, as JSON, and
// the browser draws its columns' cells.
//
// Pages are records.find subscriptions of pageSize records, each after the
// cursor its previous page's next gave, so each stays current: a record
// another session changes updates in place. Cursors learned are kept in
// the window's state, so pages scrolled away are dropped and held again
// on return. A jump past the cursors known (the scrollbar dragged far)
// walks to it with a skip query of record ids, maxSkip rows at a time.
// The total, for the scrollbar, is a records.aggregate count.
const (
	VirtualListType = "mui.virtualList"
	VirtualGridType = "mui.virtualGrid"
	TimelineType    = "mui.timeline"
	windowHandler   = "window:"
	windowState     = "_window_"
	defaultPage     = 50
	maxPage         = 500
	maxSkip         = 5000
)

// Windowed reports whether a component type is a windowed collection.
func Windowed(typ string) bool { return typ == VirtualListType || typ == VirtualGridType }

// WindowedNode reports whether a node is drawn through a window: a
// windowed collection, or a mui.timeline given an entity in place of rows
// (forge 47a-2).
func WindowedNode(n *Node) bool {
	if Windowed(n.Type) {
		return true
	}
	if n.Type != TimelineType {
		return false
	}
	_, bound := n.Bind["entity"]
	return n.Props["entity"] != nil || bound
}

// windowParams are the props that make a window's query.
var windowParams = []string{"entity", "where", "filter", "sort", "fields", "expand"}

// window evaluates a windowed collection as a region of its own, so a new
// window or a page's change renders only it.
func (e *evaluator) window(r *Render, sc *scope, n *Node, path []string, key string) *Node {
	return r.Region(key, func(r *Render) *Node { return e.windowed(r, sc, n, path, key) })
}

func (e *evaluator) windowed(r *Render, sc *scope, n *Node, path []string, key string) *Node {
	s := e.s
	shell := *n
	shell.Children = nil
	out := e.primitive(r, sc, &shell, path, key)
	if out.Type != n.Type {
		return out // its problems
	}
	if sc.inst == nil {
		return ErrorNode(key, []Problem{{Message: n.Type + " is drawn only inside a prefab"}})
	}
	here := kpOf(append(slices.Clone(path), key))
	statePath := sc.inst.scoped(windowState + key)
	// The query: its props, bound ones read as bindings are
	params := map[string]any{}
	for _, p := range windowParams {
		if v := e.boundValue(r, out, p); v != nil {
			params[p] = v
		}
	}
	entity, _ := params["entity"].(string)
	if entity == "" {
		return ErrorNode(key, []Problem{{Message: n.Type + " needs an entity"}})
	}
	timeline := n.Type == TimelineType
	groupField, startField, endField := "", "", ""
	if timeline {
		// A timeline's lanes are its group field's values in sort order, so
		// the window is sorted by the group first (forge 47a-2)
		groupField, _ = e.boundValue(r, out, "groupField").(string)
		startField, _ = e.boundValue(r, out, "startField").(string)
		endField, _ = e.boundValue(r, out, "endField").(string)
		if startField == "" {
			startField = "start"
		}
		if params["sort"] == nil {
			sort := []any{}
			if groupField != "" {
				sort = append(sort, map[string]any{"field": groupField})
			}
			params["sort"] = append(sort, map[string]any{"field": startField}, map[string]any{"field": "_id"})
		}
	}
	size := intProp(out.Props["pageSize"], defaultPage)
	size = min(max(size, 1), maxPage)
	// A new query starts over from the top
	base := jsonText(map[string]any{"q": params, "size": size})
	st, _ := getPath(s.state, statePath).(map[string]any)
	if st == nil || st["base"] != base {
		st = map[string]any{"base": base, "first": 0, "last": size - 1, "cursors": map[string]any{}}
		setPath(s.state, statePath, st)
	}
	// scrollTo (forge 26j-1): a record id the window moves to, once per id;
	// its index is found by walking ids from the top, maxSkip at a time
	target := ""
	if v := e.boundValue(r, out, "scrollTo"); v != nil {
		target = fmt.Sprint(v)
	}
	locate := e.locate(r, s, sc, here, statePath, st, params, target, size)
	if target == "" {
		// scrollToIndex: an index in place of a record, once per value
		if at := intProp(normalize(e.boundValue(r, out, "scrollToIndex")), -1); at >= 0 && intProp(st["scrolledIndex"], -1) != at {
			view := intProp(st["last"], size-1) - intProp(st["first"], 0) + 1
			first := max(0, at-max(view, 1)/2)
			st["first"], st["last"] = first, first+max(view, 1)-1
			st["scrolled"], st["scrolledAt"], st["scrolledIndex"] = "#"+strconv.Itoa(at), at, at
		}
	}
	r.State(statePath + ".first")
	r.State(statePath + ".last")
	first, last := intProp(st["first"], 0), intProp(st["last"], size-1)
	if last < first {
		last = first
	}
	cursors, _ := st["cursors"].(map[string]any)
	if cursors == nil {
		cursors = map[string]any{}
		st["cursors"] = cursors
	}
	cursor := func(k int) (string, bool) {
		if k == 0 {
			return "", true
		}
		c, ok := cursors[strconv.Itoa(k)].(string)
		return c, ok
	}
	// The window: a viewport above and below what is shown
	view := last - first + 1
	lo, hi := max(0, first-view), last+view
	kLo, kHi := lo/size, hi/size
	used := map[string]bool{}
	hold := func(name string, query string, p map[string]any) any {
		full := here + "#" + name
		used[full] = true
		ref := QueryRef{Query: s.page.Query(query), Params: p}
		if q := s.queries[full]; q == nil || q.ref.Query != ref.Query || string(s.boundParams(ref)) != string(q.params) {
			if prob, _ := s.holdAs(sc.inst, full, ref, ""); prob != nil {
				return prob
			}
			q := s.queries[full]
			q.quiet, q.data = true, nil // not the last window's rows
		}
		return r.Query(full)
	}
	page := func(cur string, limit int, fields []string) map[string]any {
		p := maps.Clone(params)
		p["limit"] = limit
		if cur != "" {
			p["cursor"] = cur
		}
		if fields != nil {
			p["fields"] = fields
			delete(p, "expand")
		}
		return p
	}
	var problems []Problem
	var rows []any
	offset, more, loading := kLo*size, false, false
	seen := map[string]bool{}
	for k := kLo; k <= kHi; k++ {
		cur, ok := cursor(k)
		if !ok {
			// Walk to page k from the last page whose cursor is known
			known := 0
			for c := range cursors {
				if i, err := strconv.Atoi(c); err == nil && i < k && i > known {
					known = i
				}
			}
			from, _ := cursor(known)
			step := min((k-known)*size, maxSkip/size*size)
			got := hold("skip", "records.find", page(from, step, []string{"_id"}))
			if prob, ok := got.(*Problem); ok {
				problems = append(problems, *prob)
				break
			}
			m, _ := got.(map[string]any)
			if m == nil {
				loading = true
				break
			}
			next, _ := m["next"].(string)
			if next == "" {
				break // there are fewer records than that
			}
			cursors[strconv.Itoa(known+step/size)] = next
			k-- // and try page k again
			continue
		}
		got := hold("page:"+strconv.Itoa(k), "records.find", page(cur, size, nil))
		if prob, ok := got.(*Problem); ok {
			problems = append(problems, *prob)
			break
		}
		m, _ := got.(map[string]any)
		if m == nil {
			loading = true
			break
		}
		if len(rows) == 0 {
			offset = k * size
		}
		list, _ := m["records"].([]any)
		for _, rec := range list {
			id := fmt.Sprint(getPath(rec, "_id"))
			if seen[id] {
				continue // a record that moved between pages
			}
			seen[id] = true
			rows = append(rows, rec)
		}
		next, _ := m["next"].(string)
		more = next != ""
		if !more {
			break
		}
		cursors[strconv.Itoa(k+1)] = next
	}
	// The total, for the scrollbar
	countParams := map[string]any{"entity": entity, "aggregates": []any{map[string]any{"op": "count"}}}
	if timeline {
		// and per lane: its count, and the span the scale must cover
		aggs := []any{map[string]any{"op": "count"}, map[string]any{"op": "min", "field": startField, "as": "from"}, map[string]any{"op": "max", "field": startField, "as": "lastStart"}}
		if endField != "" {
			aggs = append(aggs, map[string]any{"op": "max", "field": endField, "as": "to"})
		}
		countParams["aggregates"] = aggs
		if groupField != "" {
			countParams["groupBy"] = groupField
		}
	}
	for _, p := range []string{"where", "filter"} {
		if v, ok := params[p]; ok {
			countParams[p] = v
		}
	}
	count := offset + len(rows)
	if more {
		count += size
	}
	// Counting reads every record, slow over many: opening does not wait
	got := hold("count", "records.aggregate", countParams)
	if q := s.queries[here+"#count"]; q != nil {
		q.lazy = true
	}
	var lanes []any
	var spanFrom, spanTo any
	if got != nil && timeline {
		total := 0
		groups, _ := getPath(got, "groups").([]any)
		for _, g := range groups {
			n, _ := getPath(g, "values.count").(float64)
			total += int(n)
			lanes = append(lanes, map[string]any{"key": getPath(g, "key"), "count": int(n)})
			for _, v := range []any{getPath(g, "values.from")} {
				if v != nil && (spanFrom == nil || fmt.Sprint(v) < fmt.Sprint(spanFrom)) {
					spanFrom = v
				}
			}
			for _, v := range []any{getPath(g, "values.to"), getPath(g, "values.lastStart")} {
				if v != nil && (spanTo == nil || fmt.Sprint(v) > fmt.Sprint(spanTo)) {
					spanTo = v
				}
			}
		}
		if total >= offset+len(rows) {
			count = total
		}
	} else if got != nil {
		if n, ok := getPath(got, "groups.0.values.count").(float64); ok && int(n) >= offset+len(rows) {
			count = int(n)
		}
	}
	if locate != "" {
		used[here+"#"+locate] = true
	}
	shown(st, params, rows, offset, first, last)
	// Queries the window no longer needs end
	for name, q := range s.queries {
		if strings.HasPrefix(name, here+"#") && !used[name] && q.owner == sc.inst {
			q.cancel()
			delete(s.queries, name)
		}
	}
	if len(problems) > 0 {
		return ErrorNode(key, problems)
	}
	if out.Props == nil {
		out.Props = map[string]any{}
	}
	for _, p := range []string{"where", "filter", "fields", "expand"} {
		delete(out.Props, p) // the server's; sort stays for a grid's headers
		delete(out.Bind, p)
	}
	ids := make([]any, len(rows))
	for i, rec := range rows {
		ids[i] = getPath(rec, "_id")
	}
	out.P("count", count, "offset", offset, "ids", ids, "loading", loading, "pageSize", size)
	// dayDivider (forge 26l-1): each row's value of the field, so the browser
	// splits days at the viewer's own midnight
	if dd, ok := out.Props["dayDivider"].(map[string]any); ok {
		if field, _ := dd["field"].(string); field != "" {
			days := make([]any, len(rows))
			for i, rec := range rows {
				days[i] = getPath(rec, field)
			}
			out.P("days", days)
		}
		delete(out.Props, "dayDivider")
	}
	// dragAs (forge 7s-5): each row's word, by which an item of another list
	// says what it takes
	if as, _ := out.Props["dragAs"].(string); as != "" {
		by, _ := out.Props["dragBy"].(string)
		words := make([]any, len(rows))
		for i, rec := range rows {
			words[i] = as
			if by != "" {
				words[i] = fmt.Sprintf("%s:%v", as, getPath(rec, by))
			}
		}
		out.P("dragWords", words)
	}
	for _, p := range []string{"scrollTo", "scrollToIndex", "indexAs", "dragAs", "dragBy"} {
		delete(out.Props, p)
		delete(out.Bind, p)
	}
	if at := intProp(st["scrolledAt"], -1); at >= 0 {
		out.P("scrollIndex", at, "scrollKey", st["scrolled"])
	}
	if out.On == nil {
		out.On = map[string]On{}
	}
	out.On["window"] = On{Handler: windowHandler + statePath, Payload: map[string]any{"first": "event.first", "last": "event.last"}}
	if n.Type == VirtualGridType {
		out.Props["rows"] = rows
		return out
	}
	if timeline {
		delete(out.Props, "entity")
		delete(out.Bind, "entity")
		delete(out.Bind, "rows")
		out.Props["rows"] = rows
		if groupField != "" {
			if lanes == nil {
				lanes = []any{}
			}
			out.Props["lanes"] = lanes
		}
		out.P("spanFrom", spanFrom, "spanTo", spanTo)
		return out
	}
	// A virtualList's rows: its template once per record
	if len(n.Children) == 0 {
		return out
	}
	as, _ := n.Props["as"].(string)
	if as == "" {
		as = "row"
	}
	here2 := append(slices.Clone(path), key)
	for i, rec := range rows {
		rs := &scope{inst: sc.inst, rows: maps.Clone(sc.rows), slots: sc.slots, outer: sc.outer}
		if rs.rows == nil {
			rs.rows = map[string]any{}
		}
		rs.rows[as] = rec
		if indexAs, _ := n.Props["indexAs"].(string); indexAs != "" {
			rs.rows[indexAs] = offset + i // its index in the query's order (forge 26d-4)
		}
		k := key + "_" + unsafeKey.ReplaceAllString(fmt.Sprint(ids[i]), "_")
		out.Children = append(out.Children, e.nodes(r, rs, n.Children[0], here2, k)...)
	}
	return out
}

// boundValue is a prop of an evaluated primitive: its value, or what its
// state.* or query: binding reads, as a dependency of the render.
func (e *evaluator) boundValue(r *Render, out *Node, prop string) any {
	if src, ok := out.Bind[prop]; ok {
		switch {
		case strings.HasPrefix(src, "state."):
			return normalize(r.State(src[6:]))
		case strings.HasPrefix(src, "query:"):
			name, path, _ := strings.Cut(src[6:], ".")
			if path == "" {
				return normalize(r.Query(name))
			}
			return normalize(r.Query(name, path))
		}
		return nil
	}
	return out.Props[prop]
}

func intProp(v any, def int) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return def
}

// windowEvent keeps the rows a windowed collection shows, {first, last},
// at its state path; the region holding it renders a new window when that
// moves it.
func (s *Session) windowEvent(statePath string, payload map[string]any) {
	if !strings.HasPrefix(statePath, "instances.") || !strings.Contains(statePath, "."+windowState) {
		return
	}
	st, _ := getPath(s.state, statePath).(map[string]any)
	if st == nil {
		return
	}
	first, last := intProp(payload["first"], -1), intProp(payload["last"], -1)
	if first < 0 || last < first || last-first > 10*maxPage {
		return
	}
	if intProp(st["first"], -1) == first && intProp(st["last"], -1) == last {
		return
	}
	st["first"], st["last"] = first, last
	s.changed = append(s.changed, "state."+statePath+".first", "state."+statePath+".last")
	s.flush(nil)
}

// locate finds the index of the record scrollTo names (forge 26j-1) with a
// records.find of ids only, maxSkip at a time from the top, and once found
// moves the window there, keeping its height. It answers the name of the
// query it holds while walking, "" once done. A record not found (another
// filter's, deleted) is given up on, so the window stays where it is.
func (e *evaluator) locate(r *Render, s *Session, sc *scope, here, statePath string, st map[string]any, params map[string]any, target string, size int) string {
	if target == "" || st["scrolled"] == target {
		return ""
	}
	from, _ := st["locateFrom"].(string)
	base := intProp(st["locateBase"], 0)
	if st["locating"] != target {
		from, base = "", 0
		st["locating"], st["locateFrom"], st["locateBase"] = target, "", 0
	}
	for {
		p := maps.Clone(params)
		p["limit"] = maxSkip
		p["fields"] = []string{"_id"}
		delete(p, "expand")
		if from != "" {
			p["cursor"] = from
		}
		full := here + "#locate"
		ref := QueryRef{Query: s.page.Query("records.find"), Params: p}
		if q := s.queries[full]; q == nil || q.ref.Query != ref.Query || string(s.boundParams(ref)) != string(q.params) {
			if prob, _ := s.holdAs(sc.inst, full, ref, ""); prob != nil {
				st["scrolled"] = target
				delete(st, "scrolledAt")
				return ""
			}
			q := s.queries[full]
			q.quiet, q.data = true, nil
		}
		m, _ := r.Query(full).(map[string]any)
		if m == nil {
			return "locate" // loading
		}
		list, _ := m["records"].([]any)
		for i, rec := range list {
			if fmt.Sprint(getPath(rec, "_id")) == target {
				at := base + i
				view := intProp(st["last"], size-1) - intProp(st["first"], 0) + 1
				if view < 1 {
					view = size
				}
				first := max(0, at-view/2)
				st["first"], st["last"] = first, first+view-1
				st["scrolled"], st["scrolledAt"] = target, at
				delete(st, "locating")
				return ""
			}
		}
		next, _ := m["next"].(string)
		if next == "" || len(list) == 0 {
			st["scrolled"] = target // not there
			delete(st, "scrolledAt")
			delete(st, "locating")
			return ""
		}
		from, base = next, base+len(list)
		st["locateFrom"], st["locateBase"] = from, base
	}
}

// shown keeps the rows shown (forge 26j-1) at the window's state's shown:
// {first, last, firstRow, lastRow}, each row its _id and its sort fields,
// so a page's subject details can say what is on screen (a channel's
// visible messages by time). Read by the heading after the render.
func shown(st map[string]any, params map[string]any, rows []any, offset, first, last int) {
	last = min(last, offset+len(rows)-1) // before the browser says, the first page
	if first < offset || last < first {
		return
	}
	keep := []string{"_id"}
	if sorts, ok := params["sort"].([]any); ok {
		for _, x := range sorts {
			if f, _ := getPath(x, "field").(string); f != "" {
				keep = append(keep, f)
			}
		}
	}
	pick := func(rec any) map[string]any {
		m := map[string]any{}
		for _, f := range keep {
			if v := getPath(rec, f); v != nil {
				m[f] = v
			}
		}
		return m
	}
	st["shown"] = map[string]any{"first": first, "last": last, "firstRow": pick(rows[first-offset]), "lastRow": pick(rows[last-offset])}
}
