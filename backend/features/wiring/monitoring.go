package wiring

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/config/services/configservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
	"github.com/SgtFlame/foundation/backend/features/maintenance"
	"github.com/SgtFlame/foundation/backend/features/monitoring/alerts"
	"github.com/SgtFlame/foundation/backend/features/monitoring/figures"
	"github.com/SgtFlame/foundation/backend/features/monitoring/natsmon"
	"github.com/SgtFlame/foundation/backend/features/monitoring/operator"
	"github.com/SgtFlame/foundation/backend/features/monitoring/steps"
	"github.com/SgtFlame/foundation/backend/features/monitoring/vitals"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/ui"
)

// Monitoring (forge 72b-1, 72c-1): the monitoring.* queries. serve starts
// the reading of NATS itself, with the control plane's connections.
func init() {
	Register(Feature{
		Name: "monitoring",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			natsmon.Contribute(reg, func() natsmon.QueryDeps {
				if env == nil {
					return natsmon.QueryDeps{}
				}
				return natsmon.QueryDeps{Control: env.Control, Tenants: env.tenantNames}
			})
			var known namesRead
			figures.Contribute(reg, func() figures.Deps { return env.figureDeps(&known) })
			steps.ContributeSettings(reg)
			steps.Contribute(reg, func() steps.Deps {
				if env == nil {
					return steps.Deps{}
				}
				return steps.Deps{Logs: env.LogReader, Names: func(ctx context.Context) figures.Names { return known.read(ctx, env) }}
			})
			vitals.Contribute(reg, vitals.Deps{App: ui.Opened})
			alerts.Contribute(reg, func() alerts.Deps {
				if env == nil {
					return alerts.Deps{}
				}
				return alerts.Deps{Figures: env.Figures, Logs: env.logStore, Names: func(ctx context.Context) figures.Names { return known.read(ctx, env) }}
			})
			operator.Contribute(reg, func() operator.Deps { return env.operatorDeps(&known) })
			return nil
		},
	})
}

// operatorDeps are what the operator's tools read (forge 72f-1).
func (e *Env) operatorDeps(known *namesRead) operator.Deps {
	if e == nil {
		return operator.Deps{}
	}
	names := func(ctx context.Context) figures.Names { return known.read(ctx, e) }
	d := operator.Deps{
		Figures: e.figureDeps(known), NATS: natsmon.QueryDeps{Control: e.Control, Tenants: e.tenantNames},
		Steps: steps.Deps{Logs: e.LogReader, Names: names}, Logs: e.LogReader, Records: e.infraRecords,
		Zone: e.zoneOf, Person: e.nameOf,
	}
	if s, ok := e.Config.(configservice.Service); ok {
		d.History = s.History
	}
	return d
}

// zoneOf is the time zone in a person's profile in the root tenant.
func (e *Env) zoneOf(ctx context.Context, user uint64) string {
	id, _ := json.Marshal(strconv.FormatUint(user, 10))
	for _, raw := range e.infraRecords(ctx, recordsdata.Query{Entity: "peopleProfile", Fields: []string{"zone"}, Limit: 1, Filter: &recordsdata.Filter{Field: "_id", Op: "eq", Value: id}}) {
		var p struct {
			Zone string `json:"zone"`
		}
		if into(raw, &p) {
			return p.Zone
		}
	}
	return ""
}

func (e *Env) nameOf(ctx context.Context, user uint64) string {
	var u identity.User
	if e.Identity == nil || e.Identity.DB.WithContext(ctx).First(&u, user).Error != nil {
		return ""
	}
	return cmp.Or(u.DisplayName, u.Username)
}

// explainer has urgent alerts explained by themselves where the setting is
// on: by the deployment itself, with no person's rights.
func (e *Env) explainer() *alerts.Explainer {
	args := func(ctx context.Context) foundation.ServiceArgs {
		return foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(foundation.RootTenantID)}
	}
	return &alerts.Explainer{
		On: func(ctx context.Context) bool {
			if e.Config == nil {
				return false
			}
			s, err := config.Read[operator.Settings](e.Config, args(ctx), operator.SettingsID)
			return err == nil && s.Urgent
		},
		Ask: func(ctx context.Context, alert string) error {
			a, id := args(ctx), "mon-explain-"+alert
			raw, _ := json.Marshal(jobs.Request{ID: id, Graph: operator.ExplainGraph, As: a.Principal.Ref(), WallSeconds: 900,
				Inputs: json.RawMessage(`{"alert":` + strconv.Quote(alert) + `}`)})
			if res := e.RecordDeps().Bus.Execute(bus.Request{ServiceArgs: a, ID: "enqueue-" + id, Type: "job.enqueue", Target: id, Args: raw}); res.Common.Code >= 300 {
				return errors.New(res.Common.Message)
			}
			return nil
		},
	}
}

// figureDeps are what reads the deployment's figures, for the monitoring
// queries and the dashboards' metric widgets alike.
func (e *Env) figureDeps(known *namesRead) figures.Deps {
	if e == nil {
		return figures.Deps{}
	}
	return figures.Deps{Store: e.Figures, Names: func(ctx context.Context) figures.Names { return known.read(ctx, e) }, Happened: e.happened,
		Limits: func(ctx context.Context) map[string]float64 {
			if e.RecordDeps().Projections == nil {
				return nil
			}
			return alerts.Limits(ctx, e.RecordDeps())
		}, LogStats: e.logStats}
}

// logStats asks the logs as whoever asks may read them. Of several figures
// in one query, each line is told apart by which it is.
func (e *Env) logStats(args foundation.ServiceArgs, query string, w figures.Window) ([]figures.Series, error) {
	if e.LogReader == nil {
		return nil, &figures.Problem{Message: "Logs are not kept here."}
	}
	got := e.LogReader().StatsRange(logsservice.StatsRangeArgs{ServiceArgs: args, Range: logsservice.Range{Start: w.From, End: w.To}, Query: query, Step: w.Step})
	if got.Common.Code != http.StatusOK {
		p := &figures.Problem{Message: got.Common.Message}
		if q := got.QueryError; q != nil {
			p.Message = q.Message
			if q.Offset >= 0 {
				p.Position = &q.Offset
			}
		}
		return nil, p
	}
	several := slices.ContainsFunc(got.Series, func(s logsservice.StatsSeries) bool { return s.Name != got.Series[0].Name })
	out := make([]figures.Series, 0, len(got.Series))
	for _, s := range got.Series {
		one := figures.Series{Labels: s.Fields, Points: make([]figures.Point, len(s.Points))}
		if several || len(s.Fields) == 0 {
			one.Labels = maps.Clone(s.Fields)
			if one.Labels == nil {
				one.Labels = map[string]string{}
			}
			one.Labels["figure"] = s.Name
		}
		for i, q := range s.Points {
			one.Points[i] = q
		}
		out = append(out, one)
	}
	return out, nil
}

func (e *Env) logStore() *figures.Store {
	if e.Logs == nil {
		return nil
	}
	return figures.NewStore(e.Logs())
}

// StartAlerts looks at the alert rules in the background (forge 72d-1), in
// one process at a time. serve calls it once the control plane's app is
// seeded.
func StartAlerts(ctx context.Context, env *Env, process string) {
	if env.Control == nil || !env.Figures.Configured() {
		return
	}
	var known namesRead
	alerts.Start(ctx, alerts.Deps{
		Records: env.RecordDeps(), Figures: env.Figures, Logs: env.logStore, Control: env.Control, Process: process,
		Names:      func(ctx context.Context) figures.Names { return known.read(ctx, env) },
		Held:       func() bool { return env.Work.Held() },
		Pause:      env.alertsPause,
		Recipients: operators,
		Explain:    env.explainer(),
		Address:    formsBase(ctx, env, foundation.RootTenantID),
		Mail: func(ctx context.Context, m alerts.Message) error {
			err := sendDeploymentMail(ctx, env, guest.Message{ID: m.ID, To: m.To, Subject: m.Subject, Body: m.Body})
			if errors.Is(err, guest.ErrNoSender) {
				return alerts.ErrNoMail
			}
			return err
		},
	})
}

// longestRun is how long an infrastructure run keeps the alerts quiet: one
// that hangs must not for ever.
const longestRun = time.Hour

// alertsPause says why nobody is told of alerts now: a planned pause, or
// an infrastructure run, which restarts things.
func (e *Env) alertsPause(ctx context.Context, now time.Time) string {
	if js := pushJetStream(e)(); js != nil {
		if n, err := maintenance.Now(ctx, js, now); err == nil && n != nil {
			return "A planned pause: " + n.Reason
		}
	}
	for _, raw := range e.infraRecords(ctx, recordsdata.Query{Entity: "infraRun", Where: map[string]json.RawMessage{"status": json.RawMessage(`"running"`)}, Limit: 50}) {
		var r struct {
			Title     string    `json:"title"`
			StartedAt time.Time `json:"startedAt"`
			DryRun    bool      `json:"dryRun"`
		}
		if into(raw, &r) && !r.DryRun && now.Sub(r.StartedAt) < longestRun {
			return "A run: " + r.Title
		}
	}
	return ""
}

// operators are the root tenant's people who may operate infrastructure.
func operators(ctx context.Context) []string {
	pol := authz.Installed()
	if pol == nil {
		return nil
	}
	grants, err := pol.HoldersOn(nil, foundation.RootTenantID)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[uint64]bool{}
	for _, g := range grants {
		if g.UserID == 0 || seen[g.UserID] {
			continue
		}
		seen[g.UserID] = true
		p := foundation.Principal{Kind: foundation.PrincipalUser, UserID: g.UserID, TenantID: foundation.RootTenantID}
		if pol.Explain(ctx, p, "infra.operate", authz.Tenant(p)).Allowed {
			out = append(out, strconv.FormatUint(g.UserID, 10))
		}
	}
	return out
}

func (e *Env) tenantNames(ctx context.Context) (map[uint64]string, error) {
	if e.Identity == nil {
		return nil, nil
	}
	var ts []identity.Tenant
	if err := e.Identity.DB.WithContext(ctx).Find(&ts).Error; err != nil {
		return nil, err
	}
	if err := identity.HidePersonal(ctx, e.Identity.DB, ts, 0); err != nil {
		return nil, err
	}
	out := map[uint64]string{}
	for _, t := range ts {
		out[t.ID] = t.Name
	}
	return out, nil
}

// infraRecords are records of the root tenant's infrastructure app, none
// where it is not installed. What the pages show of them is their names
// and when they ran, to whoever holds infra.read.
func (e *Env) infraRecords(ctx context.Context, q recordsdata.Query) []recordsdata.Record {
	d := e.RecordDeps()
	if d.Projections == nil {
		return nil
	}
	args := foundation.ServiceArgs{Ctx: ctx, Principal: foundation.ServicePrincipal(foundation.RootTenantID)}
	r, err := recordsdata.Find(args, d, q)
	if err != nil {
		return nil
	}
	return r.Records
}

func into(r recordsdata.Record, v any) bool {
	raw, err := json.Marshal(r)
	return err == nil && json.Unmarshal(raw, v) == nil
}

// namesRead keeps the names for a minute: every chart asks for them.
type namesRead struct {
	mu    sync.Mutex
	at    time.Time
	names figures.Names
}

func (n *namesRead) read(ctx context.Context, e *Env) figures.Names {
	n.mu.Lock()
	defer n.mu.Unlock()
	if time.Since(n.at) < time.Minute {
		return n.names
	}
	out := figures.Names{Machines: map[string]string{}, Tenants: map[string]string{}}
	for _, entity := range []string{"infraHost", "infraInstance"} {
		for _, raw := range e.infraRecords(ctx, recordsdata.Query{Entity: entity, Fields: []string{"name"}, Limit: 1000}) {
			var r struct {
				ID   string `json:"_id"`
				Name string `json:"name"`
			}
			if into(raw, &r) && r.Name != "" {
				out.Machines[r.ID] = r.Name
			}
		}
	}
	tenants, _ := e.tenantNames(ctx)
	for id, name := range tenants {
		out.Tenants[strconv.FormatUint(id, 10)] = name
	}
	n.at, n.names = time.Now(), out
	return out
}

// happened are the infrastructure runs that began in a window, dry ones left
// out since they change nothing, and the urgent alerts that began in it.
func (e *Env) happened(ctx context.Context, from, to time.Time) []figures.Mark {
	text := func(t time.Time) json.RawMessage {
		raw, _ := json.Marshal(t.UTC().Format(time.RFC3339))
		return raw
	}
	within := func(entity, field, more string, also ...recordsdata.Filter) []recordsdata.Record {
		return e.infraRecords(ctx, recordsdata.Query{Entity: entity, Fields: []string{"title", field, more}, Limit: 50,
			Sort: []recordsdata.Sort{{Field: field, Desc: true}},
			Filter: &recordsdata.Filter{And: append(also, recordsdata.Filter{Field: field, Op: "gte", Value: text(from)},
				recordsdata.Filter{Field: field, Op: "lte", Value: text(to)})}})
	}
	var out []figures.Mark
	for _, raw := range within("infraRun", "startedAt", "dryRun") {
		var r struct {
			ID        string    `json:"_id"`
			Title     string    `json:"title"`
			StartedAt time.Time `json:"startedAt"`
			DryRun    bool      `json:"dryRun"`
		}
		if into(raw, &r) && !r.DryRun {
			out = append(out, figures.Mark{At: r.StartedAt.Unix(), Kind: "run", Label: r.Title, Link: "workbench:infraRun/" + r.ID})
		}
	}
	for _, raw := range within(alerts.EntityAlert, "since", "subject", recordsdata.Filter{Field: "severity", Op: "eq", Value: json.RawMessage(`"urgent"`)}) {
		var a struct {
			ID      string    `json:"_id"`
			Title   string    `json:"title"`
			Subject string    `json:"subject"`
			Since   time.Time `json:"since"`
		}
		if !into(raw, &a) {
			continue
		}
		if a.Subject != "" {
			a.Title += ": " + a.Subject
		}
		out = append(out, figures.Mark{At: a.Since.Unix(), Kind: "alert", Label: a.Title, Link: "workbench:monAlert/" + a.ID})
	}
	return out
}
