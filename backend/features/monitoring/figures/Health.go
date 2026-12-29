package figures

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live"
)

// State is how a part of the deployment is.
type State string

const (
	Fine   State = "fine"
	Slow   State = "slow"   // works, and needs attention
	Down   State = "down"   // does not work
	NoNews State = "noNews" // nothing heard for a minute: never taken for fine
	None   State = "none"   // before anything was heard, in the last hour only
)

var worse = map[State]int{None: -1, Fine: 0, Slow: 1, NoNews: 2, Down: 3}

func (s State) word() string {
	switch s {
	case Fine:
		return "Fine"
	case Slow:
		return "Attention"
	case Down:
		return "Down"
	case NoNews:
		return "No news"
	}
	return ""
}

// tone is the state as diagrams and panels colour it.
func (s State) tone() string {
	switch s {
	case Fine:
		return "success"
	case Slow:
		return "warning"
	case Down:
		return "error"
	}
	return "default"
}

// limits are where a figure needs attention: the built-in alert rules'
// (forge 72d-1), by their names, as a release ships them. What a person set
// since is in Deps.Limits, so a page and an alert never disagree.
var limits = map[string]float64{
	"slow":        2,    // seconds the slowest 5% of requests take
	"failures":    0.02, // share of requests that fail
	"waiting":     60,   // seconds the oldest unhandled event has waited
	"memory":      0.9,  // share of a machine's memory in use
	"disk":        0.85, // share of a disk in use
	"connections": 0.8,  // share of PostgreSQL's connections in use
	"transaction": 600,  // seconds a transaction is open
	"backup":      12,   // hours since the last good backup
}

// busyCPU is the share of a machine's processors that needs attention, but
// nobody is told of: being busy is no fault.
const busyCPU = 0.9

// limits are the ones that hold now.
func (d Deps) limits(ctx context.Context) map[string]float64 {
	out := maps.Clone(limits)
	if d.Limits != nil {
		maps.Copy(out, d.Limits(ctx))
	}
	return out
}

// limit is a figure, or an alert rule's.
type limit struct {
	value float64
	rule  string
}

func at(v float64) limit      { return limit{value: v} }
func ruled(name string) limit { return limit{rule: name} }

func (l limit) in(all map[string]float64) float64 {
	if l.rule != "" {
		return all[l.rule]
	}
	return l.value
}

// rule makes a service need attention, or down, while its figure is over a
// limit. Each series of the expression is judged alone, and the worst named.
type rule struct {
	state State
	expr  string
	over  limit
	why   func(v float64) string
}

// service is a part of the deployment and how to tell how it is.
type service struct {
	id, title, icon string
	// group is where it is on the map: bus (NATS itself), top or bottom
	// (joined to the bus), front (before Axiom, off the bus), side (Vault),
	// under (behind another), none (a tile only).
	group string
	// page answers more about it.
	page string
	// beat has a point while the service is heard from, a series each for
	// its machines or processes.
	beat string
	// up is 0 for what is heard from and does not work.
	up string
	// rules, the first that holds of the worst state giving the reason.
	rules []rule
	// rate is what passes through it now, said with rateWord.
	rate, rateWord string
	// detail is a second figure, with its unit and words.
	detail, detailUnit, detailWord string
	// answer is how long it takes to answer on average, in seconds, for a
	// part others wait for.
	answer string
}

// heard is a figure that is there while it was sent within a minute.
func heard(m string) string { return "last_over_time(" + m + "[1m])" }

func fixed(text string) func(float64) string { return func(float64) string { return text } }

// natsUp is how long each NATS server has run. Figures from before forge
// 099-046 may name a server by its id, another at each start: those are of
// no server that could still be heard from.
const natsUp = `axiom_nats_server_uptime_seconds{server!~"N[A-Z2-7]{55}"}`

const requestTimes = `histogram_quantile(0.95, sum(increase(axiom_request_seconds_bucket[5m])) by (vmrange))`

// queryTimes is the average over every query Axiom's servers ran, both
// databases together, as long as they waited for it: PostgreSQL itself keeps
// no times of queries without an extension and a restart.
const queryTimes = `sum(increase(axiom_database_statement_seconds_sum[5m])) / (sum(increase(axiom_database_statement_seconds_count[5m])) > 0)`

// services are looked for, and those never heard from are left out: a
// developer's one process has no Vault.
var services = []service{
	{
		id: "web", title: "Front door", icon: "public", group: "front", page: "/server",
		beat: heard(`axiom_up{unit="nginx"}`), up: heard(`axiom_up{unit="nginx"}`),
		rules: []rule{
			{Slow, `sum(rate(axiom_site_requests_total{status="5xx"}[5m])) / (sum(rate(axiom_site_requests_total[5m])) > 0.05)`, at(0.05),
				func(v float64) string { return Say(v, Share) + " of requests to the web addresses fail" }},
			{Slow, `sum(` + heard(`axiom_certificate_left_seconds`) + ` < bool 604800)`, at(0.5), fixed("A web address's certificate ends within a week")},
		},
		rate: `sum(rate(axiom_site_requests_total[1m]))`, rateWord: "requests/s",
	},
	{
		id: "axiom", title: "Axiom", icon: "hexagon", group: "top", page: "/server",
		beat: `max(` + heard(`axiom_process_start_seconds`) + `) by (instance)`, up: `min(` + heard(`axiom_up{unit=~"axiom-serve.*"}`) + `) by (machine, unit)`,
		rules: []rule{
			{Slow, `sum(rate(axiom_request_total{outcome="5xx"}[5m])) / (sum(rate(axiom_request_total[5m])) > 0.05)`, ruled("failures"),
				func(v float64) string { return Say(v, Share) + " of requests fail" }},
			{Slow, requestTimes + ` and (sum(increase(axiom_request_total[5m])) > 20)`, ruled("slow"),
				func(v float64) string { return "The slowest 5% of requests take over " + Say(v, Seconds) }},
			{Slow, `increase(axiom_panics_total[5m])`, at(0.5), fixed("Something in it broke in the last five minutes: see its logs")},
		},
		rate: `sum(rate(axiom_command_total[1m])) + sum(rate(axiom_projection_folds_total[1m]))`, rateWord: "changes/s",
		detail: `sum(` + heard(`axiom_live_people`) + `)`, detailWord: "people here",
	},
	{
		id: "work", title: "Background work", icon: "bolt", group: "none", page: "/nats",
		beat: `max(` + heard(`axiom_nats_server_uptime_seconds`) + `)`,
		rules: []rule{
			{Slow, `max(` + heard(`axiom_nats_oldest_pending_seconds`) + `)`, ruled("waiting"),
				func(v float64) string {
					return "The oldest unhandled event has waited " + Lasted(time.Duration(v*float64(time.Second)))
				}},
			{Slow, `sum(increase(axiom_job_total{outcome="dead"}[15m]))`, at(0.5),
				func(v float64) string { return "Jobs given up in the last 15 minutes: " + Say(math.Ceil(v), Count) }},
		},
		rate: `sum(rate(axiom_job_total[5m]))`, rateWord: "jobs/s",
		detail: `max(` + heard(`axiom_nats_oldest_pending_seconds`) + `)`, detailUnit: Seconds, detailWord: "oldest waiting",
	},
	{
		id: "nats", title: "NATS", icon: "hub", group: "bus", page: "/nats",
		beat: `max(` + heard(natsUp) + `) by (server)`, up: `min(` + heard(`axiom_up{unit=~"nats-server|axiom-nats.*"}`) + `) by (machine, unit)`,
		rules: []rule{
			{Slow, `sum(` + heard(`axiom_nats_server_stored_bytes{type="disk"}`) + `) / sum(` + heard(`axiom_nats_server_stored_bytes{type="disk_limit"}`) + ` > 0)`, ruled("disk"),
				func(v float64) string { return Say(v, Share) + " of what it may store is used" }},
			{Slow, `sum(increase(axiom_nats_server_slow_consumers_total[5m]))`, at(0.5), fixed("It cut connections that did not keep up")},
		},
		rate: `sum(rate(axiom_nats_server_messages_total[1m]))`, rateWord: "messages/s",
		detail: `sum(` + heard(`axiom_nats_server_connections`) + `)`, detailWord: "connections",
	},
	{
		id: "vault", title: "Vault", icon: "key", group: "side", page: "/machines",
		beat: heard(`axiom_vault_answers`), up: `min(` + heard(`axiom_vault_answers`) + `)`,
		rules:  []rule{{Down, `max(` + heard(`axiom_vault_sealed`) + `)`, at(0.5), fixed("It is sealed, so nothing can read a secret")}},
		detail: `max(` + heard(`axiom_vault_answer_seconds`) + `)`, detailUnit: Seconds, detailWord: "to answer",
	},
	{
		id: "postgres", title: "PostgreSQL", icon: "storage", group: "under", page: "/server",
		beat: `max(` + heard(`axiom_up{unit=~"postgresql.*"}`) + ` or ` + heard(`axiom_postgres_connections_limit`) + `)`, up: `min(` + heard(`axiom_up{unit=~"postgresql.*"}`) + `)`,
		rules: []rule{
			{Slow, `sum(` + heard(`axiom_postgres_connections`) + `) / sum(` + heard(`axiom_postgres_connections_limit`) + `)`, ruled("connections"),
				func(v float64) string { return Say(v, Share) + " of its connections are in use" }},
			{Slow, `max(` + heard(`axiom_postgres_longest_transaction_seconds`) + `)`, ruled("transaction"),
				func(v float64) string {
					return "A transaction has been open for " + Lasted(time.Duration(v*float64(time.Second)))
				}},
		},
		rate: `sum(rate(axiom_postgres_transactions_total[1m]))`, rateWord: "transactions/s",
		detail: `sum(` + heard(`axiom_postgres_size_bytes`) + `)`, detailUnit: Bytes, detailWord: "stored",
		answer: queryTimes,
	},
	{
		id: "monitor", title: "Logs and metrics", icon: "query_stats", group: "bottom", page: "/machines",
		beat: `max(` + heard(`axiom_store_series`) + ` or ` + heard(`axiom_up{unit=~"victoria-.*|axiomd-gate"}`) + `)`, up: `min(` + heard(`axiom_up{unit=~"victoria-.*|axiomd-gate"}`) + `) by (unit)`,
		rules: []rule{{Slow, `sum(increase(axiom_store_dropped_total[15m]))`, at(100), fixed("The stores are throwing figures or logs away")}},
		rate:  `sum(rate(axiom_store_received_total[1m]))`, rateWord: "records/s",
		detail: `sum(` + heard(`axiom_store_size_bytes`) + `)`, detailUnit: Bytes, detailWord: "stored",
	},
	{
		id: "mail", title: "Mail server", icon: "mail", group: "bottom", page: "/machines",
		beat: heard(`axiom_up{unit="axiomd-mail"}`), up: `min(` + heard(`axiom_up{unit="axiomd-mail"}`) + `)`,
		detail: `max(` + heard(`axiom_unit_uptime_seconds{unit="axiomd-mail"}`) + `)`, detailUnit: Seconds, detailWord: "since it started",
	},
	{
		id: "machines", title: "Machines", icon: "dns", group: "bottom", page: "/machines",
		beat: `max(` + heard(`axiom_machine_uptime_seconds`) + `) by (machine)`,
		rules: []rule{
			{Down, `max(1 - ` + heard(`axiom_disk_free_bytes{mount="/"}`) + ` / ` + heard(`axiom_disk_size_bytes{mount="/"}`) + `) by (machine)`, at(0.98), fixed("A disk is full")},
			{Slow, `max(1 - ` + heard(`axiom_disk_free_bytes`) + ` / ` + heard(`axiom_disk_size_bytes`) + `) by (machine)`, ruled("disk"),
				func(v float64) string { return "A disk is " + Say(v, Share) + " full" }},
			{Slow, memoryUsed, ruled("memory"), func(v float64) string { return Say(v, Share) + " of the memory is in use" }},
			{Slow, cpuUsed("5m"), at(busyCPU), func(v float64) string { return "The processors have been " + Say(v, Share) + " busy for five minutes" }},
			{Slow, `sum(increase(axiom_machine_oom_kills_total[15m]))`, at(0.5), fixed("A program was killed because there was no memory left")},
		},
		detail: `max(` + heard(`axiom_machine_uptime_seconds`) + `)`, detailUnit: Seconds, detailWord: "since the last restart",
	},
	{
		id: "backups", title: "Backups", icon: "backup", group: "bottom", page: "/machines",
		beat: `max(` + heard(`axiom_backup_ok`) + `)`,
		rules: []rule{
			{Slow, `1 - min(` + heard(`axiom_backup_ok`) + `)`, at(0.5), fixed("The last backup failed")},
			{Slow, `max(` + heard(`axiom_backup_age_seconds`) + `) / 3600`, ruled("backup"),
				func(v float64) string {
					return "The last good backup is " + Lasted(time.Duration(v*float64(time.Hour))) + " old"
				}},
		},
		detail: `max(` + heard(`axiom_backup_age_seconds`) + `)`, detailUnit: Seconds, detailWord: "since the last",
	},
	{
		id: "outside", title: "Outside services", icon: "cable", group: "none", page: "/server",
		beat: `max(` + heard(`axiom_connection_failing`) + `)`,
		rules: []rule{{Slow, `sum(max(` + heard(`axiom_connection_failing`) + `) by (tenant))`, at(0.5),
			func(v float64) string { return "Connections that need attention: " + Say(v, Count) }}},
		rate: `sum(rate(axiom_connector_calls_total[5m]))`, rateWord: "calls/s",
	},
}

const memoryUsed = `max(1 - last_over_time(axiom_machine_memory_bytes{type="available"}[1m]) / ignoring(type) last_over_time(axiom_machine_memory_bytes{type="total"}[1m])) by (machine)`

func cpuUsed(over string) string {
	return `max(1 - sum(rate(axiom_machine_cpu_seconds_total{type="idle"}[` + over + `])) by (machine) / sum(rate(axiom_machine_cpu_seconds_total[` + over + `])) by (machine)) by (machine)`
}

// Service is one part's health.
type Service struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Icon     string  `json:"icon"`
	Group    string  `json:"group"`
	State    State   `json:"state"`
	Word     string  `json:"word"`
	Tone     string  `json:"tone"`
	Why      string  `json:"why"`
	Since    *int64  `json:"since"`  // Unix seconds; null when it began over an hour ago
	Lasted   string  `json:"lasted"` // for 3 minutes; for over an hour
	Rate     float64 `json:"rate"`   // a second
	RateText string  `json:"rateText"`
	Detail   string  `json:"detail"`
	Answer   string  `json:"answer"` // 2 ms average response; empty where nobody measures it
	Hour     []State `json:"hour"`
	Page     string  `json:"page"`
}

// Gauge is a share of something that can run out.
type Gauge struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Value   float64 `json:"value"`
	Limit   float64 `json:"limit"`
	Text    string  `json:"text"`
	Caption string  `json:"caption"`
}

// Node and Link are the map's: every part on NATS, and what does not go
// over it.
type Node struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Caption string  `json:"caption"`
	More    string  `json:"more"` // a second line
	Icon    string  `json:"icon"`
	Side    string  `json:"side"`
	Tone    string  `json:"tone"`
	Word    string  `json:"word"`
	Rate    float64 `json:"rate"`
}

// Link joins two parts directly.
type Link struct {
	From string  `json:"from"`
	To   string  `json:"to"`
	Rate float64 `json:"rate"`
}

// Health is monitoring.health's result.
type Health struct {
	At       int64     `json:"at"`
	State    State     `json:"state"`
	Tone     string    `json:"tone"`
	Title    string    `json:"title"`
	Text     string    `json:"text"`
	Problems []Service `json:"problems"`
	Services []Service `json:"services"`
	Gauges   []Gauge   `json:"gauges"`
	Bus      *Node     `json:"bus"`
	Nodes    []Node    `json:"nodes"`
	Links    []Link    `json:"links"`
}

func runHealth(f live.Feed, d Deps) error {
	return each(f, func(time.Time) bool { return true }, func(ctx context.Context, now time.Time) (any, error) {
		return d.health(ctx, now), nil
	})
}

const (
	healthStep = 30 * time.Second
	healthSpan = time.Hour
)

// health judges every service over the last hour by the same rules, so
// that how it is and since when cannot disagree.
func (d Deps) health(ctx context.Context, now time.Time) Health {
	h := Health{At: now.Unix(), Problems: []Service{}, Services: []Service{}, Gauges: []Gauge{}, Nodes: []Node{}, Links: []Link{}}
	unknown := func(title, text string) Health {
		h.State, h.Tone, h.Title, h.Text = NoNews, NoNews.tone(), title, text
		return h
	}
	if !d.Store.Configured() {
		return unknown("Nothing is measured here", noStore)
	}
	names := d.names(ctx)
	to := now.Truncate(Tick)
	found := make([]*Service, len(services))
	fails := make([]error, len(services))
	var wg sync.WaitGroup
	for i, s := range services {
		wg.Go(func() { found[i], fails[i] = d.judge(ctx, s, to, names) })
	}
	var gauges []Gauge
	wg.Go(func() { gauges = d.gauges(ctx, to) })
	wg.Wait()
	if slices.ContainsFunc(fails, func(err error) bool { return errors.Is(err, ErrAway) }) {
		return unknown("No news", storeAway+" How Axiom is cannot be told from here; the host mails when something is down.")
	}
	h.Gauges = append(h.Gauges, gauges...)
	for i, s := range found {
		if s == nil {
			continue
		}
		h.Services = append(h.Services, *s)
		if s.State != Fine {
			h.Problems = append(h.Problems, *s)
		}
		n := Node{ID: s.ID, Label: s.Title, Caption: cmpText(s.Why, s.RateText, s.Detail, s.Word), More: s.Answer, Icon: s.Icon, Side: s.Group, Tone: s.Tone, Word: s.Word, Rate: s.Rate}
		if s.State == Fine {
			n.Tone = "default" // the map's own colour
		}
		switch services[i].group {
		case "none":
		case "bus":
			h.Bus = &n
		default:
			h.Nodes = append(h.Nodes, n)
		}
	}
	if len(h.Services) == 0 {
		return unknown("No news", "Nothing has sent figures yet. The first come within a minute of a start.")
	}
	h.Links = linksOf(h.Nodes)
	sort.SliceStable(h.Problems, func(i, j int) bool { return worse[h.Problems[i].State] > worse[h.Problems[j].State] })
	h.State, h.Title = Fine, "Everything is fine"
	h.Text = fmt.Sprintf("%d parts looked at, all of them well", len(h.Services))
	if n := len(h.Problems); n > 0 {
		h.State = h.Problems[0].State
		h.Title = h.Problems[0].Title + ": " + strings.ToLower(h.Problems[0].Word)
		h.Text = fmt.Sprintf("The other %d parts are fine", len(h.Services)-1)
		if n > 1 {
			h.Title = fmt.Sprintf("%d parts need attention", n)
			h.Text = fmt.Sprintf("The other %d are fine", len(h.Services)-n)
		}
	}
	h.Tone = h.State.tone()
	return h
}

func cmpText(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}

// linksOf are what does not go over NATS: the browsers' way in, and the
// database behind Axiom.
func linksOf(nodes []Node) []Link {
	rate, there := map[string]float64{}, map[string]bool{}
	for _, n := range nodes {
		rate[n.ID], there[n.ID] = n.Rate, true
	}
	out := []Link{}
	for _, l := range [][2]string{{"web", "axiom"}, {"axiom", "postgres"}} {
		if there[l[0]] && there[l[1]] {
			r := rate[l[0]]
			if l[1] == "postgres" {
				r = rate["postgres"]
			}
			out = append(out, Link{From: l[0], To: l[1], Rate: r})
		}
	}
	return out
}

// judge is how a service is and was; nil when it was never heard from.
func (d Deps) judge(ctx context.Context, s service, to time.Time, names Names) (*Service, error) {
	from := to.Add(-healthSpan)
	n := int(healthSpan/healthStep) + 1
	get := func(expr string) ([]Series, error) {
		if expr == "" {
			return nil, nil
		}
		return d.Store.Range(ctx, expr, from, to, healthStep)
	}
	beats, err := get(s.beat)
	if err != nil {
		return nil, err
	}
	out := &Service{ID: s.id, Title: s.title, Icon: s.icon, Group: s.group, Page: s.page, Hour: make([]State, n)}
	last := time.Time{}
	if len(beats) == 0 {
		// Not in the last hour: was it ever here? A part that went silent
		// is never dropped from the page without a word
		seen, err := d.Store.Now(ctx, `max(max_over_time(timestamp(`+s.beat+`)[7d:1m]))`, to)
		if err != nil || len(seen) == 0 {
			return nil, err
		}
		v, _ := seen[0].Last()
		last = time.Unix(int64(v), 0)
	}
	ups, err := get(s.up)
	if err != nil {
		return nil, err
	}
	judged := make([][]Series, len(s.rules))
	for i, r := range s.rules {
		if judged[i], err = get(r.expr); err != nil {
			return nil, err
		}
	}
	index := func(at float64) int { return int(math.Round((at - float64(from.Unix())) / healthStep.Seconds())) }
	grid := func(all []Series) [][]float64 { // by series, NaN where there is no point
		g := make([][]float64, len(all))
		for i, one := range all {
			g[i] = make([]float64, n)
			for j := range g[i] {
				g[i][j] = math.NaN()
			}
			for _, p := range one.Points {
				if j := index(p[0]); j >= 0 && j < n {
					g[i][j] = p[1]
				}
			}
		}
		return g
	}
	beat, up := grid(beats), grid(ups)
	rules := make([][][]float64, len(judged))
	for i := range judged {
		rules[i] = grid(judged[i])
	}
	who := func(l map[string]string, many int) string {
		if many < 2 {
			return ""
		}
		for _, k := range []string{"machine", "instance", "server", "unit"} {
			if v := l[k]; v != "" {
				return names.Of(k, v)
			}
		}
		return ""
	}
	set, over := d.limits(ctx), make([]float64, len(s.rules))
	for i, r := range s.rules {
		over[i] = r.over.in(set)
	}
	// at is the state at one time, with why
	begun := len(beats) == 0
	at := func(j int) (State, string) {
		silent, quiet := 0, ""
		for i, b := range beat {
			if math.IsNaN(b[j]) {
				silent++
				if j > 0 && slices.ContainsFunc(b[:j], func(v float64) bool { return !math.IsNaN(v) }) {
					quiet = who(beats[i].Labels, len(beats))
				}
			}
		}
		if silent == len(beat) {
			if !begun {
				return None, ""
			}
			return NoNews, "Nothing has been heard from it"
		}
		begun = true
		state, why := Fine, ""
		take := func(s State, text, name string) {
			if worse[s] > worse[state] {
				if name != "" {
					text = name + ": " + strings.ToLower(text[:1]) + text[1:]
				}
				state, why = s, text
			}
		}
		down := 0
		for i, u := range up {
			if u[j] == 0 {
				down++
				take(Down, "It does not run", who(ups[i].Labels, len(ups)))
			}
		}
		for r := range rules {
			worst, name := math.Inf(-1), ""
			for i, g := range rules[r] {
				if g[j] > over[r] && g[j] > worst {
					worst, name = g[j], who(judged[r][i].Labels, len(judged[r]))
				}
			}
			if !math.IsInf(worst, -1) {
				take(s.rules[r].state, s.rules[r].why(worst), name)
			}
		}
		if quiet != "" {
			take(NoNews, "Nothing has been heard from it", quiet)
		}
		return state, why
	}
	for j := range n {
		out.Hour[j], out.Why = at(j)
	}
	out.State = out.Hour[n-1]
	out.Word, out.Tone = out.State.word(), out.State.tone()
	if out.State != Fine {
		j := n - 1
		for j > 0 && out.Hour[j-1] == out.State {
			j--
		}
		began := from.Add(time.Duration(j) * healthStep)
		switch {
		case !last.IsZero():
			began = last
			out.Lasted = "for " + Lasted(to.Sub(last))
		case j == 0:
			out.Lasted = "for over an hour"
		default:
			out.Lasted = "for " + Lasted(to.Sub(began))
		}
		if j > 0 || !last.IsZero() {
			sec := began.Unix()
			out.Since = &sec
		}
	}
	now := func(expr string) (float64, bool) {
		if expr == "" {
			return 0, false
		}
		got, err := d.Store.Now(ctx, expr, to)
		if err != nil || len(got) == 0 {
			return 0, false
		}
		return got[0].Last()
	}
	if out.State != NoNews {
		if v, ok := now(s.rate); ok {
			out.Rate, out.RateText = short(v), Say(v, Count)+" "+s.rateWord
		}
		if v, ok := now(s.detail); ok {
			unit := s.detailUnit
			if unit == "" {
				unit = Count
			}
			out.Detail = Say(v, unit) + " " + s.detailWord
		}
		if v, ok := now(s.answer); ok {
			out.Answer = Say(v, Seconds) + " average response"
			out.Detail = strings.TrimSuffix(out.Answer+" · "+out.Detail, " · ")
		}
	}
	return out, nil
}

// gauges are the shares of what can run out, of the busiest machine.
func (d Deps) gauges(ctx context.Context, to time.Time) []Gauge {
	one := func(expr string) (float64, bool) {
		got, err := d.Store.Now(ctx, expr, to)
		if err != nil || len(got) == 0 {
			return 0, false
		}
		return got[0].Last()
	}
	set := d.limits(ctx)
	var out []Gauge
	add := func(key, label string, limit float64, expr, caption string) {
		if v, ok := one("max(" + expr + ")"); ok {
			v = min(max(v, 0), 1)
			out = append(out, Gauge{Key: key, Label: label, Value: short(v), Limit: limit, Text: Say(v, Share), Caption: caption})
		}
	}
	sum := func(expr, unit, words string) string {
		if v, ok := one(expr); ok {
			return Say(v, unit) + " " + words
		}
		return ""
	}
	add("cpu", "Processor", busyCPU, cpuUsed("1m"), sum(`sum(`+heard(`axiom_machine_cpus`)+`)`, Count, "processors"))
	add("memory", "Memory", set["memory"], memoryUsed, sum(`sum(`+heard(`axiom_machine_memory_bytes{type="total"}`)+`)`, Bytes, "in all"))
	add("disk", "Disk", set["disk"], `1 - `+heard(`axiom_disk_free_bytes{mount="/"}`)+` / `+heard(`axiom_disk_size_bytes{mount="/"}`), d.diskEnds(ctx, to))
	return out
}

// diskEnds says when the disk will be full if it goes on as in the last
// days: only when there are two days to judge by, and it is within a year.
func (d Deps) diskEnds(ctx context.Context, to time.Time) string {
	got, err := d.Store.Now(ctx, `min(`+heard(`axiom_disk_free_bytes{mount="/"}`)+` / (-deriv(axiom_disk_free_bytes{mount="/"}[7d]) > 0) and (time() - tfirst_over_time(axiom_disk_free_bytes{mount="/"}[7d]) > 172800))`, to)
	if err != nil || len(got) == 0 {
		return ""
	}
	v, _ := got[0].Last()
	if left := time.Duration(min(v, 1e9)) * time.Second; left < 365*24*time.Hour {
		return "full in about " + Lasted(left)
	}
	return "not filling up"
}

// RuleLimits are the alert rules' limits this page starts from, for a test
// that they are the shipped ones.
func RuleLimits() map[string]float64 { return maps.Clone(limits) }
