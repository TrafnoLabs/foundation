package figures

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The queries' names.
const (
	RangeQuery  = "monitoring.range"
	TableQuery  = "monitoring.table"
	HealthQuery = "monitoring.health"
)

// Deps are what the queries read.
type Deps struct {
	Store *Store
	// Names gives what people call machines and tenants, by the labels'
	// values.
	Names func(ctx context.Context) Names
	// Happened gives the infrastructure runs and urgent alerts (forge
	// 72d-1) that began in a window.
	Happened func(ctx context.Context, from, to time.Time) []Mark
	// Limits gives the built-in alert rules' limits by name, as they stand
	// (forge 72d-1).
	Limits func(ctx context.Context) map[string]float64
	// LogStats reads a LogsQL query ending in stats over a window, as
	// whoever asks may read logs (forge 72c-2); a query that cannot be read
	// is a *Problem.
	LogStats func(args features.ServiceArgs, query string, w Window) ([]Series, error)
}

// Names are what people call what a label holds.
type Names struct {
	Machines map[string]string
	Tenants  map[string]string
}

// Of is what a person calls a label's value.
func (n Names) Of(label, value string) string {
	switch label {
	case "machine":
		if s := n.Machines[value]; s != "" {
			return s
		}
	case "tenant", "tenant.id": // as metrics and as logs name it
		if s := n.Tenants[value]; s != "" {
			return s
		}
		if value == "0" {
			return "No one tenant"
		}
	case "app": // what is in no app (forge 72e-2)
		if s := shells[value]; s != "" {
			return s
		}
	case "type", "outcome", "operation", "state":
		if s := words[value]; s != "" {
			return s
		}
		if value != "" {
			return strings.ToUpper(value[:1]) + strings.ReplaceAll(value[1:], "_", " ")
		}
	}
	return value
}

// words are what kinds of figures are called where the label's own value
// says little to a person.
var words = map[string]string{
	"rss": "Programs", "cached": "File cache", "buffers": "Buffers", "free": "Free", "limit": "Allowed",
	"user": "Programs", "system": "System", "iowait": "Waiting for disks", "steal": "Taken by the host",
	"io": "Disks", "cpu": "Processors",
	"cpu_some": "For a processor", "io_some": "For the disks", "io_full": "All of them for the disks",
	"memory_some": "For memory", "memory_full": "All of them for memory", "ok": "Went well", "error": "Failed",
	"start": "Starting", "roundtrip": "To the server and back", "return": "Back after a break", "blocked": "Blocked pages", "break": "Lost connections",
}

var shells = map[string]string{"workbench": "The workbench", "guest": "The guest client"}

func (d Deps) names(ctx context.Context) Names {
	if d.Names == nil {
		return Names{}
	}
	return d.Names(ctx)
}

// Mark is something that happened, drawn on every chart.
type Mark struct {
	At    int64  `json:"at"`   // Unix seconds
	Kind  string `json:"kind"` // start: a server started; run: an infrastructure run; alert: an urgent alert opened
	Label string `json:"label"`
	Link  string `json:"link,omitempty"`
}

// Panel is one chart's question: of the figures (Expr) or of the logs
// (Logs, a LogsQL query ending in stats).
type Panel struct {
	Key    string `json:"key"`
	Expr   string `json:"expr"`
	Logs   string `json:"logs"`
	Legend string `json:"legend"`
	// Before also reads the same stretch a day or a week earlier.
	Before string `json:"before"`
}

// befores are how much earlier a panel may be compared with.
var befores = map[string]time.Duration{"1d": 24 * time.Hour, "1w": 7 * 24 * time.Hour}

// RangeParams are monitoring.range's.
type RangeParams struct {
	Panels []Panel           `json:"panels"`
	Range  string            `json:"range"`
	Vars   map[string]string `json:"vars"`
}

// Line is a series as a chart draws it.
type Line struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Points []Point `json:"points"`
	// Labels are the series' own, for who reads it in Go.
	Labels map[string]string `json:"-"`
}

// Drawn is a panel's answer.
type Drawn struct {
	Series []Line `json:"series"`
	// Before are the same lines (by key) a day or a week earlier, moved to
	// the times they are compared with.
	Before  []Line   `json:"before,omitempty"`
	Problem *Problem `json:"problem,omitempty"`
	// Expr and Legend are what was asked, with what the page is about in
	// place, for opening it in the Explorer.
	Expr   string `json:"expr,omitempty"`
	Legend string `json:"legend,omitempty"`
}

// RangeResult is monitoring.range's.
type RangeResult struct {
	From   int64            `json:"from"`
	To     int64            `json:"to"`
	Step   int64            `json:"step"`
	Live   bool             `json:"live"`
	Away   string           `json:"away"` // why there are no figures at all, empty when there are
	Panels map[string]Drawn `json:"panels"`
	Marks  []Mark           `json:"marks"`
	// Limits are the built-in alert rules', for a chart to draw its own.
	Limits map[string]float64 `json:"limits"`
}

const (
	maxPanels = 24
	noStore   = "Figures are not kept here: this server was started without a store for them."
	storeAway = "The store of figures does not answer."
)

// Contribute registers the queries.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	vars := `"vars":{"type":"object","description":"Values for the expressions' other $names, such as machine: {\"machine\":\"host_main\"}; one left out, empty or - matches everything","additionalProperties":{"type":"string"}}`
	rng := `"range":{"type":"string","description":"1h (the default), 1d, 1w or 30d up to now, or two times in Unix seconds, from-to"}`
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: RangeQuery, Source: "monitoring"},
		Title:      "Figures over time",
		Description: "What the deployment measured over a window, for charts: panels [{key, expr, legend, logs, before}], each a MetricsQL expression over the metrics that monitoring.metrics names, in which $every is the stretch to take a rate over, $range the whole window and any other $name a value of vars. " +
			"legend names a line from its labels, such as {machine} {type}. logs, in place of expr, is a LogsQL query ending in stats, read once per step as the caller may read logs. before (1d or 1w) gives the same stretch a day or a week earlier as well. Gives {from, to, step (Unix seconds), live, away, panels: {<key>: {series: [{key, label, points: [[time, value]]}], before: [the same lines earlier, moved to these times], problem: {message, position}, expr and legend: what was asked, vars in place}}, marks: [{at, kind (start, run, alert), label, link}], limits: {<a built-in alert rule>: where it alerts}}, again as figures come in. " +
			"At most 24 panels, 500 lines each and 1,000 points a line. Root tenant only.",
		Params:   json.RawMessage(`{"type":"object","properties":{"panels":{"type":"array","description":"The charts' questions","items":{"type":"object","properties":{"key":{"type":"string","description":"What the answer is found under"},"expr":{"type":"string","description":"A MetricsQL expression"},"logs":{"type":"string","description":"In place of expr: a LogsQL query ending in stats, such as level:error | stats by (app) count() errors"},"legend":{"type":"string","description":"A line's name, with its labels as {label}; every label's value when left out"},"before":{"type":"string","enum":["","1d","1w"],"description":"Also the same stretch this much earlier"}},"required":["key"]}},` + rng + `,` + vars + `},"required":["panels"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"panels":[{"key":"cpu","expr":"sum(rate(axiom_machine_cpu_seconds_total{type!=\"idle\",machine=~\"$machine\"}[$every])) by (machine)","legend":"{machine}"}],"range":"1d"}`)},
		Action:   "infra.read", // on the principal's tenant, which the infra type pins to the root tenant
		Model:    live.ModelMay,
		Run:      func(f live.Feed) error { return runRange(f, deps()) },
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: TableQuery, Source: "monitoring"},
		Title:      "Figures as a table",
		Description: "Figures side by side, a row per value of a label: columns [{key, expr, unit}], each a MetricsQL expression giving one figure per value of the label by (or one for several labels, by: \"route,outcome\"), with $every, $range and vars as in monitoring.range. unit says how it is written: count, rate, seconds, bytes, bytesRate, share (0 to 1) or usd. " +
			"Gives {away, rows: [{id, name, <labels>, <key>: as written, values: {<key>: number}}], count, problems: {<key>: {message, position}}}, the largest in the first column first unless sort names another. Root tenant only.",
		Params: json.RawMessage(`{"type":"object","properties":{"by":{"type":"string","description":"The label, or labels with commas, that make a row"},"columns":{"type":"array","description":"The figures","items":{"type":"object","properties":{"key":{"type":"string","description":"The column's name in a row"},"expr":{"type":"string","description":"A MetricsQL expression with one series per row"},"unit":{"type":"string","enum":["count","rate","seconds","bytes","bytesRate","share","usd"],"description":"count when left out"}},"required":["key","expr"]}},` +
			rng + `,` + vars + `,"sort":{"type":"string","description":"The column to order by, largest first; the first when left out; name for the names, A to Z"},"search":{"type":"string","description":"Words a row's name must hold"},"limit":{"type":"integer","description":"At most this many rows (50, at most 500)"}},"required":["by","columns"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"by":"command","columns":[{"key":"count","expr":"sum(increase(axiom_command_total[$range])) by (command)"},{"key":"slowest","expr":"histogram_quantile(0.95, sum(increase(axiom_command_seconds_bucket[$range])) by (command, vmrange))","unit":"seconds"}],"range":"1d"}`)},
		Action:   "infra.read",
		Model:    live.ModelMay,
		Run:      func(f live.Feed) error { return runTable(f, deps()) },
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: HealthQuery, Source: "monitoring"},
		Title:      "Is Axiom all right",
		Description: "How each part of the deployment is: {at, state, title, text, problems: [{id, title, state, word, why, since, lasted, page}], services: [{id, title, icon, group, state (fine, slow: needs attention, down, noNews: nothing heard for a minute), word, tone, why, since, lasted, detail, rate, hour: [a state every 30 seconds of the last hour, none before anything was heard], page}], gauges: [{key, label, value (0 to 1), limit, text, caption}], bus, nodes and links for the map}. " +
			"What is wrong comes first. No news is never fine. Read every 15 seconds. Root tenant only.",
		Params:   json.RawMessage(`{"type":"object","properties":{}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`)},
		Action:   "infra.read",
		Model:    live.ModelMay,
		Run:      func(f live.Feed) error { return runHealth(f, deps()) },
	})
	contributeCatalog(reg, deps)
}

// each sends what read gives, and again after every tick in which it
// changed.
func each(f live.Feed, again func(now time.Time) bool, read func(ctx context.Context, now time.Time) (any, error)) error {
	ctx := f.Context()
	last := ""
	for first := true; ; first = false {
		now := time.Now()
		if first || again(now) {
			v, err := read(ctx, now)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				return err
			}
			raw, err := json.Marshal(v)
			if err != nil {
				return log.Wrap(err)
			}
			switch {
			case first:
				f.Snapshot(json.RawMessage(raw), nil)
			case string(raw) != last:
				f.Change(live.Delta{Op: "replace", Value: raw}, nil)
			}
			last = string(raw)
		}
		// Just after a tick, so that every reader asks for the same time
		wait := time.Until(now.Truncate(Tick).Add(Tick + time.Second))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(max(wait, time.Second)):
		}
	}
}

// refuse answers a question that cannot be read with why, in place of
// figures, so the page that asked can say so.
func refuse(f live.Feed, result any) error {
	f.Snapshot(result, nil)
	<-f.Context().Done()
	return nil
}

var plainLabel = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func runRange(f live.Feed, d Deps) error {
	var p RangeParams
	if err := json.Unmarshal(f.Params(), &p); err != nil {
		return log.Wrap(err)
	}
	if len(p.Panels) > maxPanels {
		return refuse(f, RangeResult{Panels: map[string]Drawn{}, Marks: []Mark{}, Away: fmt.Sprintf("at most %d panels at once", maxPanels)})
	}
	if _, ok := WindowOf(p.Range, time.Now()); !ok {
		return refuse(f, RangeResult{Panels: map[string]Drawn{}, Marks: []Mark{}, Away: fmt.Sprintf("%q is not a range: use 1h, 1d, 1w, 30d or two times in Unix seconds, from-to", p.Range)})
	}
	at := time.Time{}
	away := false
	return each(f, func(now time.Time) bool {
		w, _ := WindowOf(p.Range, now)
		return away || w.Live && !w.To.Equal(at)
	}, func(ctx context.Context, now time.Time) (any, error) {
		w, _ := WindowOf(p.Range, now)
		args := f.Args()
		args.Ctx = ctx
		r := d.Over(ctx, args, p, w)
		at, away = w.To, r.Away != ""
		return r, nil
	})
}

// Over reads panels over a window, once: what monitoring.range sends, for
// whoever has checked that the reader may see figures.
func (d Deps) Over(ctx context.Context, args features.ServiceArgs, p RangeParams, w Window) RangeResult {
	r := RangeResult{From: w.From.Unix(), To: w.To.Unix(), Step: int64(w.Step.Seconds()), Live: w.Live, Panels: map[string]Drawn{}, Marks: []Mark{}, Limits: d.limits(ctx)}
	for _, one := range p.Panels { // every panel is there, drawn or not
		r.Panels[one.Key] = Drawn{Series: []Line{}, Expr: Plain(one.Expr, p.Vars), Legend: one.Legend}
	}
	if !d.Store.Configured() && (len(p.Panels) == 0 || slices.ContainsFunc(p.Panels, func(one Panel) bool { return one.Logs == "" })) {
		r.Away = noStore
		return r
	}
	names := d.names(ctx)
	read := func(one Panel, w Window) ([]Series, error) {
		if one.Logs == "" {
			return d.Store.Range(ctx, Fill(one.Expr, w, p.Vars), w.From, w.To, w.Step)
		}
		if d.LogStats == nil {
			return nil, &Problem{Message: "Logs are not kept here."}
		}
		return d.LogStats(args, one.Logs, w)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, one := range p.Panels {
		wg.Go(func() {
			got, err := read(one, w)
			drawn := Drawn{Series: linesOf(got, one.Legend, names), Expr: Plain(one.Expr, p.Vars), Legend: one.Legend}
			var wrong *Problem
			back := befores[one.Before]
			if one.Before != "" && back == 0 && err == nil {
				err = &Problem{Message: fmt.Sprintf("before is 1d or 1w, not %q", one.Before)}
			}
			if back > 0 && err == nil {
				var old []Series
				old, err = read(one, Window{From: w.From.Add(-back), To: w.To.Add(-back), Step: w.Step})
				for _, s := range old {
					later := Series{Labels: s.Labels, Points: make([]Point, len(s.Points))}
					for i, q := range s.Points { // what was read is shared: move a copy
						later.Points[i] = Point{q[0] + back.Seconds(), q[1]}
					}
					drawn.Before = append(drawn.Before, linesOf([]Series{later}, one.Legend, names)...)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.As(err, &wrong):
				drawn.Problem = wrong
			case err != nil:
				r.Away = storeAway
			}
			r.Panels[one.Key] = drawn
		})
	}
	wg.Go(func() {
		marks := d.marks(ctx, w)
		mu.Lock()
		defer mu.Unlock()
		r.Marks = marks
	})
	wg.Wait()
	return r
}

var place = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_.]*)\}`)

// linesOf names series from their labels and puts them in the order of
// their names, so a line keeps its colour as others come and go.
func linesOf(got []Series, legend string, names Names) []Line {
	out := make([]Line, 0, len(got))
	for _, s := range got {
		labels := make([]string, 0, len(s.Labels))
		for k := range s.Labels {
			if k != "__name__" {
				labels = append(labels, k)
			}
		}
		slices.Sort(labels)
		key, words := "", []string{}
		for _, k := range labels {
			key += k + "=" + s.Labels[k] + ";"
			words = append(words, names.Of(k, s.Labels[k]))
		}
		label := strings.Join(words, " ")
		if legend != "" {
			label = strings.TrimSpace(place.ReplaceAllStringFunc(legend, func(m string) string {
				k := m[1 : len(m)-1]
				return names.Of(k, s.Labels[k])
			}))
		}
		points := make([]Point, len(s.Points))
		for i, p := range s.Points {
			points[i] = Point{p[0], short(p[1])}
		}
		out = append(out, Line{Key: key, Label: label, Points: points, Labels: s.Labels})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// short keeps five digits of a figure, all a chart can show.
func short(v float64) float64 {
	if v == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', 5, 64), 64)
	return n
}

// marks are the servers' starts, infrastructure runs and urgent alerts of a window.
func (d Deps) marks(ctx context.Context, w Window) []Mark {
	out := []Mark{}
	var got, releases []Series
	if d.Store.Configured() {
		got, _ = d.Store.Range(ctx, `max(axiom_process_start_seconds) by (instance)`, w.From, w.To, w.Step)
		releases, _ = d.Store.Range(ctx, `max(axiom_process_info) by (instance, version)`, w.From, w.To, w.Step)
	}
	for _, s := range got {
		seen := int64(0)
		for _, p := range s.Points {
			at := int64(p[1])
			if at == seen {
				continue
			}
			seen = at
			if at < w.From.Unix() || at > w.To.Unix() {
				continue
			}
			label := s.Labels["instance"] + " started"
			if v := releaseAt(releases, s.Labels["instance"], p[0]); v != "" {
				label = v + " started on " + s.Labels["instance"]
			}
			out = append(out, Mark{At: at, Kind: "start", Label: label})
		}
	}
	if d.Happened != nil {
		out = append(out, d.Happened(ctx, w.From, w.To)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out[max(0, len(out)-100):]
}

// releaseAt is the version an instance ran from at on. For a few minutes
// after a release the store still answers with the one before, so the
// version heard first the latest is meant.
func releaseAt(releases []Series, instance string, at float64) string {
	version, first := "", -1.0
	for _, s := range releases {
		if s.Labels["instance"] != instance || len(s.Points) == 0 {
			continue
		}
		if has := s.Points[0][0]; has <= at && s.Points[len(s.Points)-1][0] >= at && has > first {
			version, first = s.Labels["version"], has
		}
	}
	if version == "" || version == "dev" {
		return ""
	}
	return "Release " + version
}

// Column is one figure of a table.
type Column struct {
	Key  string `json:"key"`
	Expr string `json:"expr"`
	Unit string `json:"unit"`
}

// TableParams are monitoring.table's.
type TableParams struct {
	By      string            `json:"by"`
	Columns []Column          `json:"columns"`
	Range   string            `json:"range"`
	Vars    map[string]string `json:"vars"`
	Sort    string            `json:"sort"`
	Search  string            `json:"search"`
	Limit   int               `json:"limit"`
}

// TableResult is monitoring.table's.
type TableResult struct {
	Away     string              `json:"away"`
	Rows     []map[string]any    `json:"rows"`
	Count    int                 `json:"count"`
	Problems map[string]*Problem `json:"problems"`
}

var reserved = []string{"id", "name", "values"}

func runTable(f live.Feed, d Deps) error {
	var p TableParams
	if err := json.Unmarshal(f.Params(), &p); err != nil {
		return log.Wrap(err)
	}
	if _, ok := WindowOf(p.Range, time.Now()); !ok {
		return refuse(f, TableResult{Rows: []map[string]any{}, Away: fmt.Sprintf("%q is not a range: use 1h, 1d, 1w, 30d or two times in Unix seconds, from-to", p.Range)})
	}
	if len(p.Columns) == 0 || len(p.Columns) > maxPanels {
		return refuse(f, TableResult{Rows: []map[string]any{}, Away: fmt.Sprintf("a table has 1 to %d columns", maxPanels)})
	}
	by := strings.Split(p.By, ",")
	for i := range by {
		by[i] = strings.TrimSpace(by[i])
		if !plainLabel.MatchString(by[i]) || slices.Contains(reserved, by[i]) {
			return refuse(f, TableResult{Rows: []map[string]any{}, Away: fmt.Sprintf("%q is not a label to make rows by", by[i])})
		}
	}
	for _, c := range p.Columns {
		if slices.Contains(reserved, c.Key) || slices.Contains(by, c.Key) {
			return refuse(f, TableResult{Rows: []map[string]any{}, Away: fmt.Sprintf("a column cannot be called %q", c.Key)})
		}
	}
	// A table over a day need not move every 15 seconds
	at := time.Time{}
	return each(f, func(now time.Time) bool {
		w, _ := WindowOf(p.Range, now)
		return w.Live && now.Truncate(max(Tick, min(w.Step, time.Minute))).After(at)
	}, func(ctx context.Context, now time.Time) (any, error) {
		w, _ := WindowOf(p.Range, now)
		at = now.Truncate(max(Tick, min(w.Step, time.Minute)))
		if w.Live { // up to now, not to the last point of a chart
			w.From, w.To = at.Add(w.From.Sub(w.To)), at
		}
		return d.table(ctx, p, by, w), nil
	})
}

func (d Deps) table(ctx context.Context, p TableParams, by []string, w Window) TableResult {
	r := TableResult{Rows: []map[string]any{}, Problems: map[string]*Problem{}}
	if !d.Store.Configured() {
		r.Away = noStore
		return r
	}
	names := d.names(ctx)
	answers := make([][]Series, len(p.Columns))
	fails := make([]error, len(p.Columns))
	var wg sync.WaitGroup
	for i, c := range p.Columns {
		wg.Go(func() { answers[i], fails[i] = d.Store.Now(ctx, Fill(c.Expr, w, p.Vars), w.To) })
	}
	wg.Wait()
	rows := map[string]map[string]any{}
	for i, c := range p.Columns {
		var wrong *Problem
		if errors.As(fails[i], &wrong) {
			r.Problems[c.Key] = wrong
		} else if fails[i] != nil {
			r.Away = storeAway
		}
		for _, s := range answers[i] {
			v, ok := s.Last()
			if !ok {
				continue
			}
			var id, name []string
			for _, l := range by {
				id = append(id, s.Labels[l])
				name = append(name, names.Of(l, s.Labels[l]))
			}
			k := strings.Join(id, "|")
			row := rows[k]
			if row == nil {
				row = map[string]any{"id": k, "name": strings.Join(name, " "), "values": map[string]any{}}
				for _, l := range by {
					row[l] = s.Labels[l]
				}
				rows[k] = row
			}
			row[c.Key] = Say(v, c.Unit)
			row["values"].(map[string]any)[c.Key] = v
		}
	}
	words := strings.Fields(strings.ToLower(p.Search))
	for _, row := range rows {
		in := strings.ToLower(row["name"].(string))
		if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(in, w) }) {
			continue
		}
		for _, c := range p.Columns { // a figure nobody sent is none, not 0
			if _, ok := row[c.Key]; !ok {
				row[c.Key] = "–"
			}
		}
		r.Rows = append(r.Rows, row)
	}
	by1 := p.Sort
	if by1 == "" {
		by1 = p.Columns[0].Key
	}
	num := func(row map[string]any) float64 {
		if v, ok := row["values"].(map[string]any)[by1].(float64); ok {
			return v
		}
		return math.Inf(-1)
	}
	sort.Slice(r.Rows, func(i, j int) bool {
		a, b := r.Rows[i], r.Rows[j]
		if by1 != "name" && num(a) != num(b) {
			return num(a) > num(b)
		}
		return a["name"].(string)+a["id"].(string) < b["name"].(string)+b["id"].(string)
	})
	r.Count = len(r.Rows)
	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	r.Rows = r.Rows[:min(len(r.Rows), limit, MaxSeries)]
	return r
}
