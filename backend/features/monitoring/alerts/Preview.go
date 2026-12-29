package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/monitoring/figures"
)

// PreviewQuery shows what a rule would have done.
const PreviewQuery = "monitoring.preview"

// Would is a time a rule would have opened an alert.
type Would struct {
	Subject string     `json:"subject"`
	From    time.Time  `json:"from"`
	To      *time.Time `json:"to"` // null while it would still be open
	Worst   string     `json:"worst"`
	Lasted  string     `json:"lasted"`
}

// Preview is monitoring.preview's result.
type Preview struct {
	From    int64            `json:"from"`
	To      int64            `json:"to"`
	Step    int64            `json:"step"`
	Series  []figures.Line   `json:"series"`
	Limit   float64          `json:"limit"`
	Problem *figures.Problem `json:"problem"`
	Away    string           `json:"away"`
	Text    string           `json:"text"`
	Would   []Would          `json:"would"`
}

const maxWould = 50

// Contribute registers monitoring.preview.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: PreviewQuery, Source: "monitoring"},
		Title:      "What an alert rule would have done",
		Description: "A rule as it is being written, judged over the past as it would have been then: {from, to, step (Unix seconds), series: [{key, label, points}], limit, text (how often it would have opened), would: [{subject, from, to (times; to null while open), worst, lasted}], problem: {message, position} when the expression cannot be read, away}. " +
			"Give it before a rule is saved. A log rule gives only what it finds now. Read once. Root tenant only.",
		Params:   json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","enum":["metric","log","own"],"description":"metric when left out"},"expr":{"type":"string","description":"A MetricsQL expression, or for a log rule a LogsQL query ending in stats"},"when":{"type":"string","enum":["above","below"],"description":"Which side of the limit is wrong; above when left out"},"limit":{"description":"The limit, a number"},"holdSeconds":{"description":"Seconds before it opens"},"closeSeconds":{"description":"Seconds all must be well before it closes"},"unit":{"type":"string","description":"How the figure is written"},"range":{"type":"string","description":"1d (the default), 1h, 1w, 30d, or two times in Unix seconds, from-to"}},"required":["expr"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"expr":"max(axiom_nats_oldest_pending_seconds) by (tenant)","limit":60,"holdSeconds":120,"closeSeconds":300,"unit":"seconds"}`)},
		Action:   "infra.read",
		Model:    live.ModelMay,
		Run: func(f live.Feed) error {
			var p previewParams
			if err := json.Unmarshal(f.Params(), &p); err != nil {
				return log.Wrap(err)
			}
			f.Snapshot(deps().preview(f.Context(), p, time.Now()), nil)
			<-f.Context().Done()
			return nil
		},
	})
}

type previewParams struct {
	Kind  string `json:"kind"`
	Expr  string `json:"expr"`
	When  string `json:"when"`
	Limit number `json:"limit"`
	Hold  number `json:"holdSeconds"`
	Close number `json:"closeSeconds"`
	Unit  string `json:"unit"`
	Range string `json:"range"`
}

// number is a figure as a field may hold it: typed text too.
type number float64

func (n *number) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = []byte(s)
	}
	var v float64
	if json.Unmarshal(raw, &v) == nil {
		*n = number(v)
	}
	return nil // half typed is 0
}

func (d Deps) preview(ctx context.Context, p previewParams, now time.Time) Preview {
	if p.Range == "" {
		p.Range = "1d"
	}
	out := Preview{Series: []figures.Line{}, Would: []Would{}, Limit: float64(p.Limit)}
	w, ok := figures.WindowOf(p.Range, now)
	if !ok {
		out.Away = "That is not a range"
		return out
	}
	// Closer than a chart needs, or short breaches would be missed
	w.Step = max(Every, w.To.Sub(w.From)/960).Truncate(Every)
	if w.To.Sub(w.From)/w.Step >= figures.MaxPoints {
		w.Step += Every
	}
	w.To = w.To.Truncate(w.Step)
	w.From = w.To.Add(-w.To.Sub(w.From).Truncate(w.Step))
	out.From, out.To, out.Step = w.From.Unix(), w.To.Unix(), int64(w.Step.Seconds())
	if p.Expr == "" {
		out.Text = "Write an expression to see what it would have done"
		return out
	}
	r := Rule{Kind: p.Kind, Expr: p.Expr, When: p.When, Limit: float64(p.Limit), Hold: float64(p.Hold), Close: float64(p.Close), Unit: p.Unit}
	names := figures.Names{}
	if d.Names != nil {
		names = d.Names(ctx)
	}
	var got []figures.Series
	var err error
	if p.Kind == "log" {
		var logs *figures.Store
		if d.Logs != nil {
			logs = d.Logs()
		}
		if !logs.Configured() {
			out.Away = "Logs are not kept here"
			return out
		}
		got, err = logs.Logs(ctx, p.Expr, w.To)
	} else {
		if !d.Figures.Configured() {
			out.Away = "Figures are not kept here"
			return out
		}
		got, err = d.Figures.Range(ctx, figures.Fill(p.Expr, w, nil), w.From, w.To, w.Step)
	}
	var wrong *figures.Problem
	switch {
	case errors.As(err, &wrong):
		out.Problem = wrong
		return out
	case err != nil:
		out.Away = "The store does not answer"
		return out
	}
	n := 0
	for _, s := range got {
		subject := words(s.Labels, names)
		if p.Kind == "log" {
			if v, ok := s.Last(); ok && r.breaks(v, r.Limit) {
				n++
				if len(out.Would) < maxWould {
					out.Would = append(out.Would, Would{Subject: subject, From: w.To.UTC(), Worst: figures.Say(v, p.Unit)})
				}
			}
			continue
		}
		t := thing{labels: s.Labels, points: s.Points}
		if len(out.Series) < maxWould {
			label := subject
			if label == "" {
				label = "The figure"
			}
			out.Series = append(out.Series, figures.Line{Key: "s" + t.key(), Label: label, Points: s.Points})
		}
		for _, one := range r.play(s.Points, false, w.From, w.To, w.Step) {
			n++
			if len(out.Would) == maxWould {
				continue
			}
			o := Would{Subject: subject, From: one.opened.UTC(), Worst: figures.Say(one.worst, p.Unit)}
			end := w.To
			if !one.closed.IsZero() {
				end = one.closed
				at := end.UTC()
				o.To = &at
			}
			o.Lasted = figures.Lasted(end.Sub(one.opened))
			out.Would = append(out.Would, o)
		}
	}
	switch {
	case p.Kind == "log" && n == 0:
		out.Text = "It finds nothing now"
	case p.Kind == "log":
		out.Text = "It would open now, for " + times(n, "thing", "things")
	case len(got) == 0:
		out.Text = "Nothing is measured by this expression"
	case n == 0:
		out.Text = "It would not have opened"
	default:
		out.Text = "It would have opened " + times(n, "time", "times")
	}
	return out
}

func times(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return text(n) + " " + many
}
