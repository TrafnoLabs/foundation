package steps

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
	"github.com/SgtFlame/foundation/backend/features/monitoring/figures"
)

// The queries' names.
const (
	TraceQuery   = "monitoring.trace"
	SlowestQuery = "monitoring.slowest"
)

// Deps are what the queries read.
type Deps struct {
	// Logs searches the logs as whoever asks may read them.
	Logs func() logsservice.Service
	// Names are what people call tenants.
	Names func(ctx context.Context) figures.Names
}

// maxRows bounds what is read of one request.
const maxRows = 5000

// Slow is a request in a list of the slowest.
type Slow struct {
	ID      string  `json:"id"` // its trace
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	Outcome string  `json:"outcome"`
	Took    string  `json:"took"`   // as written
	TookMs  float64 `json:"tookMs"` // and to sort by
	Tenant  string  `json:"tenant"`
	Where   string  `json:"where"`
	At      string  `json:"at"`
	Link    string  `json:"link"`
}

// Slowest is monitoring.slowest's.
type Slowest struct {
	Away string `json:"away"`
	Rows []Slow `json:"rows"`
}

// Contribute registers the queries.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: TraceQuery, Source: "monitoring"},
		Title:      "A request, step by step",
		Description: "Where the time of one request went, by its trace (as log records have it): {at (Unix milliseconds), took (what was waited for), until (when that was over, after at) and all (until its last work was) in milliseconds, name, most (the id of the step that took the most itself), count, left, " +
			"rows: [{id, depth, kind (request, page, event, command, query, call, service, job, fold, follower; inside them wait, decide, commit, draw, database, blueprint, node, model, search, tool, connector, service.call; log for a log record written meanwhile), name, outcome or level, where, offset, took, span, own, count (short ones told together), main (what the request waited for, one after the other), later (nobody waited for it)}], a step followed by what it caused}. " +
			"away says why there is nothing: only slow and failed requests are kept, and a few others. Reads the logs the caller may read.",
		Params:   json.RawMessage(`{"type":"object","properties":{"trace":{"type":"string","description":"The trace"},"around":{"type":"integer","description":"About when it was, in Unix seconds, to find it sooner; anywhere in the last 31 days when left out"}},"required":["trace"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"trace":"9f86d081884c7d659a2feaa0c55ad015"}`)},
		Action:   "logs.read",
		Model:    live.ModelMay,
		Run:      func(f live.Feed) error { return runTrace(f, deps()) },
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: SlowestQuery, Source: "monitoring"},
		Title:      "The slowest requests",
		Description: "The slowest requests that were kept step by step in a window, the slowest first: {away, rows: [{id (its trace, for monitoring.trace), kind, name, outcome, took (as written), tookMs, tenant, where, at, link}]}. kind leaves out the others. " +
			"Read again every half minute. Reads the logs the caller may read.",
		Params:   json.RawMessage(`{"type":"object","properties":{"range":{"type":"string","description":"1h (the default), 1d, 1w or 30d up to now, or two times in Unix seconds, from-to"},"kind":{"type":"string","enum":["","request","page","event","command","query","call","service","job","fold","follower"],"description":"Only these"},"limit":{"type":"integer","description":"At most this many (20, at most 100)"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{"range":"1d","kind":"page"}`)},
		Action:   "logs.read",
		Model:    live.ModelMay,
		Run:      func(f live.Feed) error { return runSlowest(f, deps()) },
	})
}

const noLogs = "Logs are not kept here, and requests are kept with them."

// again sends what read gives, and again after each wait in which it
// changed, until next says to stop by a wait of 0.
func again(f live.Feed, read func(ctx context.Context) (any, error), next func(n int) time.Duration) error {
	ctx, last := f.Context(), ""
	for n := 0; ; n++ {
		v, err := read(ctx)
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
		if n == 0 {
			f.Snapshot(json.RawMessage(raw), nil)
		} else if string(raw) != last {
			f.Change(live.Delta{Op: "replace", Value: raw}, nil)
		}
		last = string(raw)
		wait := next(n)
		if wait <= 0 {
			<-ctx.Done()
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
	}
}

func query(args features.ServiceArgs, d Deps, text string, r logsservice.Range, limit int) ([]logsservice.Row, string) {
	if d.Logs == nil || d.Logs() == nil {
		return nil, noLogs
	}
	got := d.Logs().Query(logsservice.QueryArgs{ServiceArgs: args, Range: r, Query: text, Limit: limit})
	if got.Common.Code != http.StatusOK {
		return nil, cmp.Or(got.Common.Message, noLogs)
	}
	return got.Rows, ""
}

// ReadTrace is a request step by step, as the caller may read the logs.
// around is about when it was, in Unix seconds; 0 looks everywhere.
func ReadTrace(args features.ServiceArgs, d Deps, trace string, around int64) Trace {
	if !validTrace(trace) {
		return Trace{Trace: trace, Rows: []Row{}, Away: "This is not a trace."}
	}
	now := time.Now()
	r := logsservice.Range{Start: now.Add(-logsservice.MaxRange + time.Hour), End: now.Add(time.Minute)}
	if around > 0 {
		at := time.Unix(around, 0)
		r = logsservice.Range{Start: at.Add(-6 * time.Hour), End: at.Add(6 * time.Hour)}
	}
	rows, away := query(args, d, fmt.Sprintf("trace:=%q", trace), r, maxRows)
	if away != "" {
		return Trace{Trace: trace, Rows: []Row{}, Away: away}
	}
	return TreeOf(trace, rows)
}

func runTrace(f live.Feed, d Deps) error {
	var p struct {
		Trace  string `json:"trace"`
		Around int64  `json:"around"`
	}
	if err := json.Unmarshal(f.Params(), &p); err != nil {
		return log.Wrap(err)
	}
	if !validTrace(p.Trace) {
		f.Snapshot(ReadTrace(f.Args(), d, p.Trace, 0), nil)
		<-f.Context().Done()
		return nil
	}
	return again(f, func(ctx context.Context) (any, error) {
		args := f.Args()
		args.Ctx = ctx
		return ReadTrace(args, d, p.Trace, p.Around), nil
	}, func(n int) time.Duration {
		// Its jobs may still be running, and logs are written a moment late
		if n < 10 {
			return time.Duration(n+2) * time.Second
		}
		return 0
	})
}

// SlowestParams choose requests.
type SlowestParams struct {
	Range string `json:"range"`
	Kind  string `json:"kind"`
	Limit int    `json:"limit"`
}

func runSlowest(f live.Feed, d Deps) error {
	var p SlowestParams
	if err := json.Unmarshal(f.Params(), &p); err != nil {
		return log.Wrap(err)
	}
	return again(f, func(ctx context.Context) (any, error) {
		args := f.Args()
		args.Ctx = ctx
		return ReadSlowest(args, d, p), nil
	}, func(int) time.Duration { return 30 * time.Second })
}

// ReadSlowest are the slowest requests kept, as the caller may read the
// logs.
func ReadSlowest(args features.ServiceArgs, d Deps, p SlowestParams) Slowest {
	if p.Limit <= 0 {
		p.Limit = 20
	}
	p.Limit = min(p.Limit, 100)
	out := Slowest{Rows: []Slow{}}
	w, ok := figures.WindowOf(p.Range, time.Now())
	if !ok {
		out.Away = fmt.Sprintf("%q is not a range: use 1h, 1d, 1w, 30d or two times in Unix seconds, from-to", p.Range)
		return out
	}
	if w.Live { // up to now, not to the last point of a chart
		span := w.To.Sub(w.From)
		w.To = time.Now()
		w.From = w.To.Add(-min(span, logsservice.MaxRange))
	}
	text := `domain:=step step.whole:=true`
	if p.Kind != "" {
		text += fmt.Sprintf(" step.kind:=%q", p.Kind)
	}
	// A request in several parts is told once, by its slowest
	n := p.Limit * 4
	rows, away := query(args, d, fmt.Sprintf("%s | sort by (durationMs desc) limit %d", text, n), logsservice.Range{Start: w.From, End: w.To}, n)
	if out.Away = away; away != "" {
		return out
	}
	names := figures.Names{}
	if d.Names != nil {
		names = d.Names(args.Context())
	}
	slices.SortStableFunc(rows, func(a, b logsservice.Row) int { return cmp.Compare(number(b["durationMs"]), number(a["durationMs"])) })
	seen := map[string]bool{}
	for _, r := range rows {
		if t := r["trace"]; !seen[t] && validTrace(t) && len(out.Rows) < p.Limit {
			seen[t] = true
			ms := number(r["durationMs"])
			at, _ := time.Parse(time.RFC3339Nano, r["_time"])
			out.Rows = append(out.Rows, Slow{ID: t, Kind: r["step.kind"], Name: r["step.name"], Outcome: r["step.outcome"],
				Took: figures.Say(ms/1000, "seconds"), TookMs: ms, Tenant: names.Of("tenant", r["tenant.id"]), Where: r["instance"],
				At: r["_time"], Link: fmt.Sprintf("workbench:trace/%s?at=%d", t, at.Unix())})
		}
	}
	return out
}
