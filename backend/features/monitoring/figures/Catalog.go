package figures

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	// The machines' own figures are declared where they are taken, which
	// the server has no other need of
	_ "github.com/SgtFlame/foundation/backend/features/controlplane/collect"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/metrics"
)

// What there is to ask about (forge 72c-2): the metrics by what they say,
// and one metric's labels with the values they have.
const (
	MetricsQuery = "monitoring.metrics"
	LabelsQuery  = "monitoring.labels"
)

// Metric is one that can be charted.
type Metric struct {
	metrics.Desc
	// Group is the part of the deployment it is about: the word after axiom_.
	Group string `json:"group"`
	// Heard is whether the store had a figure of it in the last day.
	Heard bool `json:"heard"`
}

// MetricsResult is monitoring.metrics'.
type MetricsResult struct {
	Away    string   `json:"away"`
	Metrics []Metric `json:"metrics"`
}

// LabelValue is a value a label has, and what people call it.
type LabelValue struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// LabelsResult is monitoring.labels'.
type LabelsResult struct {
	Away   string                  `json:"away"`
	Labels map[string][]LabelValue `json:"labels"`
}

func contributeCatalog(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: MetricsQuery, Source: "monitoring"},
		Title:      "Metrics there are",
		Description: "Every metric that can be charted or put in an expression: {away, metrics: [{name, help (what it says), kind (counter, gauge, histogram), unit (seconds, bytes or none), labels, group, heard (there was a figure in the last day)}]}. " +
			"A counter only rises: take its rate or increase. A histogram is read from its series <name>_bucket (labelled vmrange), <name>_count and <name>_sum. Every metric has the labels machine and instance too. Root tenant only.",
		Params:   json.RawMessage(`{"type":"object","properties":{}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`)},
		Action:   "infra.read",
		Model:    live.ModelMay,
		Run: func(f live.Feed) error {
			d := deps()
			last := time.Time{}
			return each(f, func(now time.Time) bool { return now.Sub(last) >= 5*time.Minute }, func(ctx context.Context, now time.Time) (any, error) {
				last = now
				return d.catalog(ctx, now), nil
			})
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: LabelsQuery, Source: "monitoring"},
		Title:       "A metric's labels",
		Description: "The values each label of a metric had in the last day, for filtering or splitting by it: {away, labels: {<label>: [{value, name (what people call it)}]}}. An unknown metric has none. Root tenant only.",
		Params:      json.RawMessage(`{"type":"object","properties":{"metric":{"type":"string","description":"The metric's name, as monitoring.metrics gives it"}},"required":["metric"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"metric":"axiom_command_total"}`)},
		Action:      "infra.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct {
				Metric string `json:"metric"`
			}
			if err := json.Unmarshal(f.Params(), &p); err != nil {
				return log.Wrap(err)
			}
			d := deps()
			last := time.Time{}
			return each(f, func(now time.Time) bool { return now.Sub(last) >= 5*time.Minute }, func(ctx context.Context, now time.Time) (any, error) {
				last = now
				return d.labels(ctx, p.Metric, now), nil
			})
		},
	})
}

// parts are the series a histogram is kept as.
var parts = regexp.MustCompile(`_(bucket|count|sum)$`)

func (d Deps) catalog(ctx context.Context, now time.Time) MetricsResult {
	r := MetricsResult{Metrics: []Metric{}}
	heard := map[string]bool{}
	switch {
	case !d.Store.Configured():
		r.Away = noStore
	default:
		got, err := d.Store.Now(ctx, `count(last_over_time({__name__=~"axiom_.+"}[1d])) by (__name__)`, now.Truncate(5*time.Minute))
		if errors.Is(err, ErrAway) {
			r.Away = storeAway
		}
		for _, s := range got {
			heard[s.Labels["__name__"]] = true
		}
	}
	for _, m := range metrics.Catalog() {
		group, _, _ := strings.Cut(strings.TrimPrefix(m.Name, "axiom_"), "_")
		r.Metrics = append(r.Metrics, Metric{Desc: m, Group: group, Heard: heard[m.Name] || heard[m.Name+"_count"]})
	}
	return r
}

func (d Deps) labels(ctx context.Context, metric string, now time.Time) LabelsResult {
	r := LabelsResult{Labels: map[string][]LabelValue{}}
	if !d.Store.Configured() {
		r.Away = noStore
		return r
	}
	all := metrics.Catalog()
	i := slices.IndexFunc(all, func(m metrics.Desc) bool { return m.Name == metric || m.Name == parts.ReplaceAllString(metric, "") })
	if i < 0 {
		return r
	}
	series := all[i].Name
	if all[i].Kind == metrics.KindHistogram {
		series += "_count"
	}
	names := d.names(ctx)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, label := range append(slices.Clone(all[i].Labels), "machine", "instance") {
		wg.Go(func() {
			got, err := d.Store.Now(ctx, "count(last_over_time("+series+"[1d])) by ("+label+")", now.Truncate(5*time.Minute))
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, ErrAway) {
				r.Away = storeAway
			}
			values := []LabelValue{}
			for _, s := range got {
				if v := s.Labels[label]; v != "" {
					values = append(values, LabelValue{Value: v, Name: names.Of(label, v)})
				}
			}
			slices.SortFunc(values, func(a, b LabelValue) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
			r.Labels[label] = values
		})
	}
	wg.Wait()
	return r
}
