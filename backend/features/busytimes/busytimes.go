// Package busytimes shows a business when one of its people is busy (forge
// 79c-2, documentation/MultiTenant.md › Built in forge 79c-2). A person
// chooses calendars in their personal tenant and a business they belong to;
// the times of what is on them, and nothing else, are kept there as a
// calendar of theirs, which finding a time, planning and booking count as
// they count any other. It is off until the person switches it on, only they
// know where the times come from, and they are taken back when they stop,
// when they leave, or when their personal tenant closes.
//
// Every process has a part (Keeper). What may change the times is counted on
// the share's row, and one process at a time brings a share in step.
package busytimes

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/samber/oops"
	"gorm.io/gorm"
)

var log = logging.In("identity").Tags("busytimes")

const (
	source      = "busytimes"
	calendarApp = "calendar"
	calendars   = "calCalendar"
	occurrences = "calOccurrence"

	// Kind is the kind of calendar the times are kept on, which everybody
	// who uses Calendar there may read; Prefix begins its id, by which the
	// rules know the times on it.
	Kind   = "busy"
	Prefix = "busy_"

	// LookCall and ShareCall are the person's own page. No model has them as
	// a tool: whether a business sees when somebody is busy is their choice.
	LookCall  = "busyTimes.look"
	ShareCall = "busyTimes.share"

	mostCalendars = 50
)

// Deps are what the calls and the Keeper need.
type Deps struct {
	DB      *gorm.DB // the application database
	Records data.Deps
	// Follow makes sure this process hears of changes in a personal tenant.
	Follow func(ctx context.Context, from uint64) error
}

// Calendar is one of the person's calendars in their personal tenant.
type Calendar struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Business is a tenant that may be shown when the person is busy.
type Business struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Problem is why it cannot be shown now, "" when it can.
	Problem string `json:"problem"`
	// Calendars are the ones it is shown the times of; none is off.
	Calendars []string `json:"calendars"`
}

// Side is one personal tenant the person belongs to.
type Side struct {
	ID         string     `json:"id"`
	Calendars  []Calendar `json:"calendars"`
	Businesses []Business `json:"businesses"`
}

func person(ctx context.Context, user, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: tenant}}
}

func service(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	if s = strings.TrimSpace(string(raw)); s == "null" {
		return ""
	}
	return s
}

func yes(raw json.RawMessage) bool { return strings.TrimSpace(string(raw)) == "true" }

func chosen(row identity.BusyShare) []string {
	out := []string{}
	_ = json.Unmarshal([]byte(row.Calendars), &out) // none is off
	return out
}

// calendarsOf are the calendars in a personal tenant whose times may be
// shown: the person's own and those that are everybody's there. Not one
// somebody else shared with them, a room, or the planner's.
func (d Deps) calendarsOf(ctx context.Context, user, from uint64) ([]Calendar, error) {
	if _, ok := installs.Running(ctx, d.Records.Projections, from, calendarApp); !ok {
		return []Calendar{}, nil
	}
	r, err := data.Find(person(ctx, user, from), d.Records, data.Query{Entity: calendars, Limit: 200, Sort: []data.Sort{{Field: "name"}}})
	if err != nil {
		return nil, err
	}
	out := []Calendar{}
	for _, c := range r.Records {
		kind, owner := text(c["kind"]), text(c["owner"])
		if yes(c["room"]) || (kind != "" && kind != "calendar") || (owner != "" && owner != id(user)) {
			continue
		}
		out = append(out, Calendar{ID: text(c[data.MetaID]), Name: text(c["name"])})
	}
	return out, nil
}

// problem is why a business cannot be shown the times, "" when it can.
func (d Deps) problem(ctx context.Context, tenant uint64) (string, error) {
	if _, ok := installs.Running(ctx, d.Records.Projections, tenant, calendarApp); !ok {
		return "It does not have Calendar.", nil
	}
	e, problems := data.Entity(service(ctx, tenant), d.Records.Projections, calendars)
	if len(problems) > 0 {
		return "Its Calendar cannot be read now.", nil
	}
	i := slices.IndexFunc(e.Fields, func(f records.Field) bool { return f.ID == "kind" })
	if i < 0 || !slices.ContainsFunc(e.Fields[i].Options, func(o records.Option) bool { return o.ID == Kind }) {
		return "Its Calendar is too old for this: an administrator there can press Update on it.", nil
	}
	return "", nil
}

// Look is what the caller may show, and what they show now.
func (d Deps) Look(args features.ServiceArgs) ([]Side, error) {
	ctx, user := args.Context(), args.Principal.UserID
	tenants, err := identity.DayTenants(ctx, d.DB, user)
	if err != nil {
		return nil, log.Wrap(err)
	}
	var rows []identity.BusyShare
	if err := d.DB.WithContext(ctx).Where("user_id = ?", user).Find(&rows).Error; err != nil {
		return nil, log.Wrap(err)
	}
	out := []Side{}
	for _, t := range tenants {
		if !t.Personal() || t.Asks {
			continue
		}
		side := Side{ID: id(t.ID), Businesses: []Business{}}
		if side.Calendars, err = d.calendarsOf(ctx, user, t.ID); err != nil {
			return nil, log.Wrap(err)
		}
		for _, b := range tenants {
			if b.Personal() {
				continue
			}
			shown := Business{ID: id(b.ID), Name: b.Name, Calendars: []string{}}
			if shown.Problem, err = d.problem(ctx, b.ID); err != nil {
				return nil, log.Wrap(err)
			}
			for _, r := range rows {
				if r.FromID == t.ID && r.TenantID == b.ID {
					shown.Calendars = chosen(r)
				}
			}
			side.Businesses = append(side.Businesses, shown)
		}
		out = append(out, side)
	}
	return out, nil
}

// Share shows the business the times of the calendars chosen in the caller's
// personal tenant, or takes them back when none is.
func (d Deps) Share(args features.ServiceArgs, from, to uint64, ids []string) error {
	ctx, user := args.Context(), args.Principal.UserID
	off := len(ids) == 0
	if !off {
		tenants, err := identity.DayTenants(ctx, d.DB, user)
		if err != nil {
			return log.Wrap(err)
		}
		in := func(tenant uint64, personal bool) bool {
			return slices.ContainsFunc(tenants, func(t identity.DayTenant) bool {
				return t.ID == tenant && t.Personal() == personal && !(personal && t.Asks)
			})
		}
		if !in(from, true) || !in(to, false) {
			return log.Code("not_yours").Errorf("choose a personal tenant and a business you belong to")
		}
		if problem, err := d.problem(ctx, to); err != nil || problem != "" {
			if err != nil {
				return log.Wrap(err)
			}
			return log.Code("not_ready").Errorf("%s", problem)
		}
		have, err := d.calendarsOf(ctx, user, from)
		if err != nil {
			return log.Wrap(err)
		}
		for _, c := range ids {
			if !slices.ContainsFunc(have, func(h Calendar) bool { return h.ID == c }) {
				return log.Code("no_calendar").Errorf("one of those calendars is not there any more")
			}
		}
		if d.Follow != nil {
			if err := d.Follow(ctx, from); err != nil {
				return log.Wrap(err)
			}
		}
	}
	slices.Sort(ids)
	raw, _ := json.Marshal(append([]string{}, slices.Compact(ids)...))
	return log.Wrap(d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		done := tx.Model(&identity.BusyShare{}).Where("user_id = ? AND from_id = ? AND tenant_id = ?", user, from, to).
			Updates(map[string]any{"calendars": string(raw), "changed": gorm.Expr("changed + 1")})
		if done.Error != nil || done.RowsAffected > 0 || off {
			return done.Error
		}
		return tx.Create(&identity.BusyShare{UserID: user, FromID: from, TenantID: to, Calendars: string(raw), Changed: 1}).Error
	}))
}

// Contribute registers the person's two calls.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	call := func(name, title, description, schema string, run func(c live.CallRun, d Deps) (any, error)) {
		input := json.RawMessage(schema)
		live.Calls.Register(reg, live.Call{Descriptor: extensions.Descriptor{ID: name, Source: source}, Title: title, Description: description,
			Run: func(c live.CallRun) *features.ServiceResponse {
				p := c.Principal
				if p.Kind != features.PrincipalUser || p.UserID == 0 || p.Guest {
					return c.Fail(http.StatusForbidden, log.Code("people_only").Errorf("only a person signed in may do this"))
				}
				if err := tools.CheckArgs(input, c.Args); err != nil {
					return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
				}
				d := deps()
				if d.DB == nil {
					return c.Fail(http.StatusServiceUnavailable, log.Errorf("this server is not ready"))
				}
				out, err := run(c, d)
				if err != nil {
					if o, ok := oops.AsOops(err); ok && o.Code() != nil && o.Code() != "" {
						return c.Fail(http.StatusBadRequest, err)
					}
					return c.Fail(http.StatusInternalServerError, err)
				}
				c.Emit("result", out)
				return nil
			}})
	}
	call(LookCall, "When I am busy", "Ends with one result event {tenants: [{id, calendars: [{id, name}], businesses: [{id, name, problem, calendars}]}]}: the caller's personal tenants, and which of their calendars show which business when the caller is busy.",
		`{"type": "object", "properties": {}, "additionalProperties": false}`,
		func(c live.CallRun, d Deps) (any, error) {
			sides, err := d.Look(c.ServiceArgs)
			return map[string]any{"tenants": sides}, err
		})
	call(ShareCall, "Show when I am busy", "Shows a business ({to}) when the caller is busy, by the times of the calendars chosen ({calendars}) in a personal tenant of theirs ({from}) and nothing else about them; no calendars takes the times back.",
		`{"type": "object", "required": ["from", "to", "calendars"], "additionalProperties": false, "properties": {
			"from": {"type": "string", "description": "The personal tenant's id"}, "to": {"type": "string", "description": "The business's id"},
			"calendars": {"type": "array", "maxItems": 50, "items": {"type": "string"}, "description": "The calendars whose times are shown; none stops it"}}}`,
		func(c live.CallRun, d Deps) (any, error) {
			var a struct {
				From      uint64   `json:"from,string"`
				To        uint64   `json:"to,string"`
				Calendars []string `json:"calendars"`
			}
			if err := json.Unmarshal(c.Args, &a); err != nil || len(a.Calendars) > mostCalendars {
				return nil, log.Code("invalid_args").Errorf("those are not ids")
			}
			return map[string]any{"ok": true}, d.Share(c.ServiceArgs, a.From, a.To, a.Calendars)
		})
}
