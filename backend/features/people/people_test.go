package people_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	calendarnodes "github.com/SgtFlame/foundation/backend/features/calendar/nodes"
	calendarsettings "github.com/SgtFlame/foundation/backend/features/calendar/settings"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/people"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
)

const (
	owner uint64 = 1
	ana   uint64 = 2
	bo    uint64 = 3
	gus   uint64 = 4 // a guest
)

type fixture struct {
	t      *testing.T
	reg    *extensions.Registry
	p      *project.Projections
	bus    *bus.Bus
	eng    *engine.Engine
	subs   *subscribe.Subscriptions
	data   *data.Deps
	pol    *authz.Policy
	runner *jobs.Runner
	svc    appservice.Service
	n      atomic.Int64
}

type jobSettings struct{}

// settings answers the calendar section with its defaults (the default
// working hours availability reads), and nothing else.
type settings struct{}

func (settings) Resolved(_ features.ServiceArgs, section string) (json.RawMessage, error) {
	if section == calendarsettings.SectionID {
		return json.Marshal(calendarsettings.Defaults)
	}
	return nil, fmt.Errorf("no section %s", section)
}

func (jobSettings) Resolved(features.ServiceArgs, string) (json.RawMessage, error) {
	return json.Marshal(jobs.Settings{MaxConcurrent: 4, MaxAttempts: 5, BackoffSeconds: 1, MaxBackoffSeconds: 1, DoneHours: 24})
}

// setup is the stack the Tasks app runs on in a server process: the live
// core, records with access (app roles, row rules, record grants, agent
// principals) and large tables, apps with their tools, the job runner and
// triggers; and the Tasks app seeded into tenant 1, twice.
func setup(t *testing.T) *fixture {
	reg := extensions.NewRegistry()
	reg.Declare(livenodes.TriggerEvents, tools.Tools, tools.Sources)
	cognitionnodes.Contribute(reg)
	uinodes.Contribute(reg)
	calendarnodes.Contribute(reg)
	if err := uicomponents.Contribute(reg); err != nil {
		t.Fatal(err)
	}
	var (
		nodeDeps   livenodes.Deps
		draftDeps  drafts.Deps
		entityDeps entities.Deps
		dataDeps   data.Deps
		prefabDeps prefabs.Deps
		appDeps    manifests.Deps
		installDep installs.Deps
		jobDeps    jobs.Deps
		jobNodes   jobsnodes.Deps
	)
	livenodes.Contribute(reg, func() livenodes.Deps { return nodeDeps })
	drafts.Contribute(reg, func() drafts.Deps { return draftDeps })
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return dataDeps })
	recordsnodes.Contribute(reg, func() data.Deps { return dataDeps })
	notifications.Contribute(reg, func() notifications.Deps { return dataDeps })
	prefabs.Contribute(reg, func() prefabs.Deps { return prefabDeps })
	manifests.Contribute(reg, func() manifests.Deps { return appDeps })
	installs.Contribute(reg, func() installs.Deps { return installDep })
	installs.ContributeTools(reg, func() installs.Deps { return installDep })
	jobs.Contribute(reg, func() jobs.Deps { return jobDeps })
	jobsnodes.Contribute(reg, func() jobsnodes.Deps { return jobNodes })
	authznodes.Contribute(reg)
	authz.ContributeAgents(reg)

	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(cognition.Models(), records.Models(), ui.Models(), apps.Models(), tools.Models(), config.Models())...); err != nil {
		t.Fatal(err)
	}
	srv := natsd.StartTest(t)
	p := project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	eng := engine.New(traces.In(gdb), reg, settings{})
	eng.SetSource(drafts.Source{Store: p})
	f := &fixture{t: t, reg: reg, p: p, bus: bus.New(p), eng: eng, data: &dataDeps}
	f.subs = subscribe.New(p, reg)
	nodeDeps = livenodes.Deps{Engine: eng, Bus: f.bus, Subscriptions: f.subs, Store: p}
	draftDeps = drafts.Deps{Engine: eng, Projections: p}
	tenantDB, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "tenant.db")))
	if err != nil {
		t.Fatal(err)
	}
	tables, err := data.NewTables(tenantDB, p)
	if err != nil {
		t.Fatal(err)
	}
	dataDeps = data.Deps{Projections: p, Bus: f.bus, Tables: tables, Members: func(tenant uint64) []data.Member {
		if tenant != features.LocalTenantID {
			return nil
		}
		return []data.Member{
			{ID: owner, User: data.User{Username: "owner", DisplayName: "Olu Owner"}},
			{ID: ana, User: data.User{Username: "ana.lima", DisplayName: "Ana Lima"}},
			{ID: bo, User: data.User{Username: "bo", DisplayName: "Bo Chen"}},
			{ID: gus, User: data.User{Username: "gus", DisplayName: "Gus Anand"}, Guest: true},
		}
	}}
	entityDeps = entities.Deps{Projections: p, DB: gdb, OnPublish: func(args features.ServiceArgs) error { return data.Follow(args, dataDeps) }}
	prefabDeps = prefabs.Deps{Projections: p, DB: gdb}
	appDeps = manifests.Deps{Projections: p, DB: gdb}
	installDep = installs.Deps{Projections: p, DB: gdb, Nodes: nodeDeps}
	f.bus.Resolve = installs.CommandFor(func() installs.Deps { return installDep }, livenodes.CommandFor(func() livenodes.Deps { return nodeDeps }))
	f.subs.Resolve = installs.QueryFor(func() installs.Deps { return installDep }, livenodes.QueryFor(func() livenodes.Deps { return nodeDeps }))
	jobDeps = jobs.Deps{Projections: p, Bus: f.bus, Engine: eng, Config: jobSettings{}}
	// Access, before the app installs, so its roles are made
	appDB, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(appDB, authz.Models()...); err != nil {
		t.Fatal(err)
	}
	authz.Contribute(reg)
	records.ContributeAccess(reg)
	apps.ContributeAccess(reg)
	cognition.ContributeAccess(reg)
	ui.ContributeAccess(reg)
	ui.ContributePrefabAccess(reg)
	jobs.ContributeAccess(reg)
	notifications.ContributeAccess(reg)
	pol := authz.NewPolicy(appDB, reg)
	authz.Install(pol)
	t.Cleanup(func() { authz.Install(nil) })
	if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: owner, RoleID: authz.RoleOwner, Resource: "tenant:1", By: owner}); err != nil {
		t.Fatal(err)
	}
	f.pol = pol
	installDep.Roles = pol
	records.SetPlacement(installs.Placement(func() installs.Deps { return installDep }))
	t.Cleanup(func() { records.SetPlacement(nil) })
	authz.SetAgents(data.Agents{Deps: func() data.Deps { return dataDeps }})
	t.Cleanup(func() { authz.SetAgents(nil) })

	f.runner = jobs.New(jobDeps, jobs.Options{Name: "runner", AckWait: 5 * time.Second, Discover: 200 * time.Millisecond})
	t.Cleanup(f.runner.Close)
	jobNodes = jobsnodes.Deps{Runner: f.runner, Store: p}
	if err := f.runner.Serve(features.LocalTenantID); err != nil {
		t.Fatal(err)
	}

	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: p, DB: gdb, Bus: f.bus, Subscriptions: f.subs, Registry: reg}
	}))
	f.svc = svc
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	for i := range 2 {
		if err := people.SeedApp(features.ServiceArgs{Ctx: ctx}, features.LocalTenantID, p, svc, f.bus); err != nil {
			t.Fatalf("seed %d: %v", i+1, err)
		}
	}
	return f
}

func user(id uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: features.LocalTenantID}}
}

func (f *fixture) doAs(as features.ServiceArgs, typ, target string, a any) bus.Result {
	raw, _ := json.Marshal(a)
	return f.bus.Execute(bus.Request{ServiceArgs: as, ID: fmt.Sprintf("c%d-%d", time.Now().UnixNano(), f.n.Add(1)), Type: typ, Target: target, Args: raw})
}

// okOn sends a command as a person and waits until its target is projected.
func (f *fixture) okOn(as uint64, typ, entity, target string, a any) bus.Result {
	f.t.Helper()
	res := f.doAs(user(as), typ, target, a)
	if res.Common.Code >= 300 {
		f.t.Fatalf("%s as %d: %s %+v", typ, as, res.Common.Message, res.Problems)
	}
	f.settle()
	return res
}

// settle waits until the records projection has folded every event, so
// every record a command's batch wrote reads as written.
func (f *fixture) settle() {
	f.t.Helper()
	if err := f.p.Settle(context.Background(), features.LocalTenantID, data.Projector); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) wait(key string, seq uint64) {
	f.t.Helper()
	v, err := f.p.WaitFor(context.Background(), features.LocalTenantID, data.Projector, key, seq, 5*time.Second)
	if err != nil || v.Seq < seq {
		f.t.Fatalf("%s did not reach %d: %v", key, seq, err)
	}
}

// find reads an entity type's records with where, as someone, checked as
// the records.find query checks a reader (record.read on the type).
func (f *fixture) find(as features.ServiceArgs, entity string, where map[string]any) []map[string]any {
	f.t.Helper()
	if !authz.Check(as.Context(), as.Principal, "record.read", records.Resource(as.Principal, entity)).Allowed {
		return nil
	}
	w := map[string]json.RawMessage{}
	for k, v := range where {
		w[k], _ = json.Marshal(v)
	}
	res, err := data.Find(as, *f.data, data.Query{Entity: entity, Where: w, Limit: 20000})
	if err != nil {
		f.t.Fatal(err)
	}
	raw, _ := json.Marshal(res.Records)
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (f *fixture) get(entity, id string) map[string]any {
	f.t.Helper()
	rows := f.find(user(owner), entity, map[string]any{"_id": id})
	for _, r := range rows {
		if fmt.Sprint(r["_id"]) == id {
			return r
		}
	}
	v, _, _ := f.p.Get(context.Background(), features.LocalTenantID, data.Projector, data.Key(entity, id))
	var r map[string]any
	_ = json.Unmarshal(v.Value, &r)
	return r
}

func (f *fixture) appRole(role string) uint64 {
	f.t.Helper()
	var id uint64
	eventually(f.t, "the app role "+role, 5*time.Second, func() bool {
		all, _ := f.pol.Roles()
		for _, r := range all {
			if r.App == people.AppID && r.AppRole == role {
				id = r.ID
				return true
			}
		}
		return false
	})
	return id
}

// grantApp gives a person an app role in the tenant (Tasks user).
func (f *fixture) grantApp(who uint64, role string) {
	f.t.Helper()
	if _, err := f.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: who, RoleID: f.appRole(role), Resource: "tenant:1", By: owner}); err != nil {
		f.t.Fatal(err)
	}
	f.pol.Changed()
}

func has(who uint64, role, record string) bool {
	return authz.HasRole(context.Background(), user(who).Principal, role, record)
}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen in %s", what, within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// tool calls one of the installed app's tools as someone and gives its
// content.
func (f *fixture) tool(as features.ServiceArgs, name string, args map[string]any) map[string]any {
	f.t.Helper()
	for _, tl := range tools.Available(f.reg, as) {
		if tl.ID != name {
			continue
		}
		raw, _ := json.Marshal(args)
		res, err := tl.Run(tools.Call{ServiceArgs: as, ID: fmt.Sprintf("call-%d", f.n.Add(1)), Name: name, Args: raw})
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return res.Content
	}
	f.t.Fatalf("no tool %s", name)
	return nil
}

func guest(id uint64) features.ServiceArgs {
	a := user(id)
	a.Principal.Guest = true
	return a
}

func (f *fixture) refused(as features.ServiceArgs, typ, target string, a any, want string) {
	f.t.Helper()
	res := f.doAs(as, typ, target, a)
	if res.Common.Code < 300 {
		f.t.Fatalf("%s on %s was accepted, want refused (%s)", typ, target, want)
	}
	raw, _ := json.Marshal(res)
	if !strings.Contains(string(raw), want) {
		f.t.Fatalf("%s on %s: %s, want %q", typ, target, raw, want)
	}
}

// The document holds the app's parts; seeding (in setup) imports it,
// which checks it whole.
func TestDocument(t *testing.T) {
	d, err := people.Document()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Parts.Entities) != 3 || len(d.Parts.Graphs) != 21 {
		t.Fatalf("%d entity types and %d graphs", len(d.Parts.Entities), len(d.Parts.Graphs))
	}
}

// Forge 26l-2a: every member, a guest too, reads everyone's profile and
// away periods through the Member role nobody granted; each changes only
// their own: the profile made by its first change, the status set and
// cleared, the zone set once, away periods planned, changed and removed.
func TestProfiles(t *testing.T) {
	f := setup(t)
	profile := func(id string) map[string]any { return f.get(people.EntityProfile, id) }
	sid := func(u uint64) string { return fmt.Sprint(u) }

	// Ana's first change makes her profile
	f.okOn(ana, "people.profile.update", people.EntityProfile, sid(ana), map[string]any{"set": map[string]any{
		"zone": "America/Chicago", "pronouns": " she/her ", "title": "Designer",
		"workingHours": map[string]any{"mon": []any{map[string]any{"start": "09:00", "end": "17:00"}}}}})
	p := profile(sid(ana))
	if fmt.Sprint(p["user"]) != sid(ana) || p["zone"] != "America/Chicago" || p["pronouns"] != "she/her" {
		t.Fatalf("Ana's profile: %v", p)
	}
	f.refused(user(ana), "people.profile.update", sid(ana), map[string]any{"set": map[string]any{"zone": "Chicago time"}}, "IANA")
	f.refused(user(ana), "people.profile.update", sid(ana), map[string]any{"set": map[string]any{"workingHours": map[string]any{"mon": []any{map[string]any{"start": "17:00", "end": "09:00"}}}}}, "working hours")
	f.refused(user(ana), "people.profile.update", sid(ana), map[string]any{"set": map[string]any{"salary": 1}}, "no field salary")
	f.refused(user(bo), "people.profile.update", sid(ana), map[string]any{"set": map[string]any{"title": "Intern"}}, "only their own")
	// nor around the command, with a raw record update
	if res := f.doAs(user(bo), "record.update", sid(ana), map[string]any{"entity": people.EntityProfile, "set": map[string]any{"title": "Intern"}}); res.Common.Code < 300 {
		t.Fatal("Bo changed Ana's profile with record.update")
	}

	// Everyone reads it, Bo and a guest too, nobody having been granted anything
	for _, as := range []features.ServiceArgs{user(bo), guest(gus)} {
		if rows := f.find(as, people.EntityProfile, map[string]any{"_id": sid(ana)}); len(rows) != 1 {
			t.Fatalf("%d does not read Ana's profile: %v", as.Principal.UserID, rows)
		}
	}

	// Status: set, until in the past refused, cleared
	until := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	f.okOn(ana, "people.status.set", people.EntityProfile, sid(ana), map[string]any{"kind": "dnd", "text": "Heads down", "emoji": "🎧", "until": until})
	st, _ := profile(sid(ana))["status"].(map[string]any)
	if st["kind"] != "dnd" || st["until"] != until || st["setAt"] == "" {
		t.Fatalf("Ana's status: %v", st)
	}
	f.refused(user(ana), "people.status.set", sid(ana), map[string]any{"kind": "away"}, "available, dnd, busy or custom")
	f.refused(user(ana), "people.status.set", sid(ana), map[string]any{"kind": "busy", "until": "2020-01-01T00:00:00Z"}, "already past")
	f.refused(user(ana), "people.status.set", sid(ana), map[string]any{"kind": "custom"}, "needs a text")
	f.okOn(ana, "people.status.clear", people.EntityProfile, sid(ana), map[string]any{})
	if profile(sid(ana))["status"] != nil {
		t.Fatalf("the status was not cleared: %v", profile(sid(ana)))
	}

	// Zone: Bo's browser sets his once; a second computer does not move it
	f.okOn(bo, "people.zone.set", people.EntityProfile, sid(bo), map[string]any{"zone": "Europe/Berlin"})
	f.refused(user(bo), "people.zone.set", sid(bo), map[string]any{"zone": "Asia/Tokyo"}, "already has the zone Europe/Berlin")
	f.okOn(bo, "people.zone.set", people.EntityProfile, sid(bo), map[string]any{"zone": "Asia/Tokyo", "replace": true})
	if profile(sid(bo))["zone"] != "Asia/Tokyo" {
		t.Fatalf("Bo's zone: %v", profile(sid(bo)))
	}

	// Away periods: planned, read by others, changed and removed only by their person
	f.okOn(ana, "people.away.add", people.EntityAway, "away1", map[string]any{"start": "2026-12-22T00:00:00-06:00", "end": "2027-01-03T00:00:00-06:00", "allDay": true, "message": "Back on the 3rd; ask Bo", "cover": sid(bo)})
	a := f.get(people.EntityAway, "away1")
	if a["start"] != "2026-12-22T06:00:00Z" || a["source"] != "manual" || fmt.Sprint(a["user"]) != sid(ana) {
		t.Fatalf("Ana's away period: %v", a)
	}
	if rows := f.find(user(bo), people.EntityAway, map[string]any{"user": sid(ana)}); len(rows) != 1 {
		t.Fatalf("Bo reads %d of Ana's away periods", len(rows))
	}
	f.refused(user(ana), "people.away.add", "away2", map[string]any{"start": "2027-01-03T00:00:00Z", "end": "2027-01-02T00:00:00Z"}, "end is after the start")
	f.refused(user(ana), "people.away.add", "away2", map[string]any{"start": "next monday", "end": "2027-01-02T00:00:00Z"}, "instants")
	f.refused(user(bo), "people.away.update", "away1", map[string]any{"message": "Gone"}, "only its person")
	f.refused(user(bo), "people.away.remove", "away1", map[string]any{}, "only its person")
	f.okOn(ana, "people.away.update", people.EntityAway, "away1", map[string]any{"end": "2027-01-05T00:00:00-06:00"})
	if a := f.get(people.EntityAway, "away1"); a["end"] != "2027-01-05T06:00:00Z" || a["message"] != "Back on the 3rd; ask Bo" {
		t.Fatalf("the changed period: %v", a)
	}
	f.okOn(ana, "people.away.remove", people.EntityAway, "away1", map[string]any{})
	if rows := f.find(user(ana), people.EntityAway, map[string]any{"user": sid(ana)}); len(rows) != 0 {
		t.Fatalf("the removed period is still there: %v", rows)
	}

	// The tools, as a chat would call them
	if out := f.tool(user(bo), "people.setStatus", map[string]any{"kind": "custom", "emoji": "🚌", "text": "Commuting"}); out["done"] != true {
		t.Fatalf("setStatus: %v", out)
	}
	if st, _ := profile(sid(bo))["status"].(map[string]any); st["text"] != "Commuting" {
		t.Fatalf("Bo's status after the tool: %v", profile(sid(bo)))
	}
	if out := f.tool(user(bo), "people.setStatus", map[string]any{"kind": "clear"}); out["done"] != true {
		t.Fatalf("setStatus clear: %v", out)
	}
	out := f.tool(user(bo), "people.addAway", map[string]any{"start": "2027-02-01T00:00:00+01:00", "end": "2027-02-08T00:00:00+01:00", "message": "Skiing"})
	if out["id"] == nil || out["id"] == "" {
		t.Fatalf("addAway: %v", out)
	}
	f.settle()
	if rows := f.find(user(ana), people.EntityAway, map[string]any{"user": sid(bo)}); len(rows) != 1 || rows[0]["message"] != "Skiing" {
		t.Fatalf("Bo's away period from the tool: %v", rows)
	}
}

// Forge 26l-3d: the chat finds a person by the name someone said, then
// reads whether they are around: a whole name first, a word's start next,
// any part last; a guest is marked; nothing for an empty name.
func TestFindPeople(t *testing.T) {
	f := setup(t)
	names := func(name string) []string {
		out := f.tool(user(bo), "people.findPeople", map[string]any{"name": name})
		rows, _ := out["people"].([]any)
		var got []string
		for _, r := range rows {
			m := r.(map[string]any)
			got = append(got, fmt.Sprintf("%s:%s:%v", m["id"], m["name"], m["guest"]))
		}
		return got
	}
	if got := names("Ana"); len(got) != 2 || got[0] != "2:Ana Lima:false" || got[1] != "4:Gus Anand:true" {
		t.Fatalf("Ana: %v", got)
	}
	if got := names("ana.lima"); len(got) != 1 || got[0] != "2:Ana Lima:false" {
		t.Fatalf("ana.lima: %v", got)
	}
	if got := names("chen"); len(got) != 1 || got[0] != "3:Bo Chen:false" {
		t.Fatalf("chen: %v", got)
	}
	if got := names("  "); len(got) != 0 {
		t.Fatalf("an empty name found %v", got)
	}
	// then whether she is around, by the id found
	out := f.tool(user(bo), "people.availability", map[string]any{"users": []any{"2"}})
	if rows, _ := out["people"].(map[string]any)["people"].([]any); len(rows) != 1 {
		t.Fatalf("availability of the person found: %v", out)
	}
}
