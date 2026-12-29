package themes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/ui/themes"
)

type m = map[string]any

func harbour(change m) m {
	t := m{"mode": "light", "background": "#f4fbfb", "surface": "#ffffff", "text": "#16343a", "quiet": "#41595d", "accent": "#1f6f75", "accentText": "#ffffff",
		"line": "#c9e6e7", "success": "#2f7d4f", "warning": "#a8620a", "danger": "#c0392b", "radius": 10, "density": "comfortable", "bodyFont": "inter", "headingFont": "inter"}
	maps.Copy(t, change)
	return t
}

// The browser and the server give the same answers about what can be read
// (theme/contrast.test.ts reads the same file).
func TestContrast(t *testing.T) {
	raw, err := os.ReadFile("testdata/contrast.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Tokens themes.Tokens
		Fails  []string
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if p := themes.Shape(c.Tokens); p != nil {
			t.Errorf("%s: %v", c.Name, p)
		}
		got := []string{}
		for _, f := range themes.Check(c.Tokens) {
			got = append(got, f.Pair)
		}
		if !slices.Equal(got, c.Fails) {
			t.Errorf("%s: fails %v, want %v", c.Name, got, c.Fails)
		}
	}
}

// Handwriting is for headings: a page of text in it cannot be read.
func TestHandwritingIsForHeadings(t *testing.T) {
	light := themes.Tokens{Mode: "light", Background: "#ffffff", Surface: "#ffffff", Text: "#000000", Quiet: "#333333", Accent: "#1f6f75", AccentText: "#ffffff",
		Line: "#cccccc", Success: "#2f6f3e", Warning: "#8a5300", Danger: "#a3312b", Density: "comfortable", BodyFont: "georgia", HeadingFont: "great-vibes"}
	if got := themes.Shape(light); len(got) != 0 {
		t.Errorf("as headings: %v", got)
	}
	light.BodyFont = "great-vibes"
	if got := themes.Shape(light); len(got) != 1 {
		t.Errorf("as text: %v", got)
	}
}

// The fonts a theme may name are the ones the browser knows.
func TestFontsMatchTheBrowsers(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "frontend", "common", "src", "theme", "fonts.ts"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range regexp.MustCompile(`(?m)^\s*\{ id: '([a-z0-9-]+)'`).FindAllStringSubmatch(string(raw), -1) {
		ids = append(ids, x[1])
	}
	if !slices.Equal(ids, themes.Fonts) {
		t.Errorf("fonts.ts has %v, the server %v", ids, themes.Fonts)
	}
	var headings []string
	for _, x := range regexp.MustCompile(`(?m)^\s*\{ id: '([a-z0-9-]+)'.*headingsOnly: true`).FindAllStringSubmatch(string(raw), -1) {
		headings = append(headings, x[1])
	}
	if !slices.Equal(headings, themes.HeadingFonts) {
		t.Errorf("fonts.ts keeps %v for headings, the server %v", headings, themes.HeadingFonts)
	}
}

type stack struct {
	t    *testing.T
	bus  *bus.Bus
	subs *subscribe.Subscriptions
	p    *project.Projections
	n    int
}

func newStack(t *testing.T) *stack {
	reg := extensions.NewRegistry()
	authz.Contribute(reg)
	authz.ResourceTypes.Register(reg, authz.ResourceType{Descriptor: extensions.Descriptor{ID: "tenant"}, Parent: "app", Actions: []authz.Action{{Name: "read", Class: authz.ClassRead}}})
	config.ContributeAccess(reg)
	apps.ContributeAccess(reg)
	themes.ContributeAccess(reg)
	var p *project.Projections
	themes.Contribute(reg, func() live.Store { return p }, func() *engine.Engine { return nil })
	ops.Contribute(reg)
	srv := natsd.StartTest(t)
	p = project.New(srv.JS(), reg)
	t.Cleanup(p.Close)
	return &stack{t: t, bus: bus.New(p), subs: subscribe.New(p, reg), p: p}
}

// roles puts a policy in place in which each user holds a role.
func (s *stack) roles(roles map[uint64]uint64) {
	s.t.Helper()
	gdb, err := db.Open(db.WithPath(filepath.Join(s.t.TempDir(), "app.db")))
	if err != nil {
		s.t.Fatal(err)
	}
	if err := db.Migrate(gdb, authz.Models()...); err != nil {
		s.t.Fatal(err)
	}
	pol := authz.NewPolicy(gdb, s.p.Registry())
	for user, role := range roles {
		if _, err := pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: user, RoleID: role, Resource: "tenant:1"}); err != nil {
			s.t.Fatal(err)
		}
	}
	pol.Changed()
	authz.Install(pol)
	s.t.Cleanup(func() { authz.Install(nil) })
}

func as(user uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}}
}

func (s *stack) send(user uint64, typ, target string, args any) bus.Result {
	s.t.Helper()
	s.n++
	raw, _ := json.Marshal(args)
	return s.bus.Execute(bus.Request{ServiceArgs: as(user), ID: fmt.Sprintf("t%d", s.n), Type: typ, Target: target, Args: raw})
}

func (s *stack) ok(user uint64, typ, target string, args any) bus.Result {
	s.t.Helper()
	res := s.send(user, typ, target, args)
	if res.Common.Code >= 300 {
		s.t.Fatalf("%s: %s %+v", typ, res.Common.Message, res.Problems)
	}
	if _, err := s.p.WaitFor(context.Background(), 1, themes.Projector, "theme."+res.Target, res.Seq, 3*time.Second); err != nil {
		s.t.Fatal(err)
	}
	return res
}

func (s *stack) refused(code string, user uint64, typ, target string, args any) {
	s.t.Helper()
	res := s.send(user, typ, target, args)
	if res.Common.Code < 300 {
		s.t.Fatalf("%s was not refused", typ)
	}
	if code != "" && res.Common.ErrorCode != code {
		s.t.Errorf("%s was refused with %q (%s %+v), want %q", typ, res.Common.ErrorCode, res.Common.Message, res.Problems, code)
	}
}

// first is a query's snapshot for a user.
func (s *stack) first(user uint64, query string, params m) string {
	s.t.Helper()
	raw, _ := json.Marshal(params)
	args := as(user)
	ctx, cancel := context.WithTimeout(args.Ctx, 5*time.Second)
	defer cancel()
	args.Ctx = ctx
	v, _, resp := s.subs.Once(args, query, raw)
	if resp != nil {
		s.t.Fatal(resp.Message)
	}
	out, _ := json.Marshal(v)
	return string(out)
}

func TestThemesAreTheirMakersUntilShared(t *testing.T) {
	s := newStack(t)
	s.roles(map[uint64]uint64{1: authz.RoleAdmin, 2: authz.RoleEditor})
	bo := s.ok(2, "theme.create", "", m{"title": "Bo's harbour", "tokens": harbour(nil)}).Target

	if got := s.first(2, "themes.list", m{}); !strings.Contains(got, "Bo's harbour") {
		t.Errorf("its maker does not see it: %s", got)
	}
	if got := s.first(1, "themes.list", m{}); strings.Contains(got, "harbour") {
		t.Errorf("someone else's own theme is listed: %s", got)
	}
	// Not by its changes either
	if err := s.p.Settle(context.Background(), 1, ops.Projector); err != nil {
		t.Fatal(err)
	}
	if got := s.first(1, "ops.list", m{}); strings.Contains(got, bo) || strings.Contains(got, "harbour") {
		t.Errorf("someone else's own theme shows in Activity: %s", got)
	}
	if got := s.first(2, "ops.list", m{}); !strings.Contains(got, bo) {
		t.Errorf("one's own theme is missing from Activity: %s", got)
	}
	// It is as if it were not there, administrator or not
	for _, c := range []struct {
		typ  string
		args m
	}{{"theme.set", m{"tokens": m{"radius": 2}}}, {"theme.rename", m{"title": "Mine"}}, {"theme.share", m{"shared": true}}, {"theme.delete", m{}}, {"theme.restore", m{}}} {
		s.refused("theme_not_found", 1, c.typ, bo, c.args)
	}
	s.refused("theme_not_found", 1, "theme.duplicate", "", m{"of": bo})

	// Bo may not change what the team is offered
	s.refused("access_denied", 2, "theme.share", bo, m{"shared": true})

	ada := s.ok(1, "theme.create", "", m{"title": "Team", "tokens": harbour(nil)}).Target
	s.ok(1, "theme.share", ada, m{"shared": true})
	if got := s.first(2, "themes.list", m{}); !strings.Contains(got, `"Team"`) {
		t.Errorf("the team's theme is not offered: %s", got)
	}
	s.refused("access_denied", 2, "theme.set", ada, m{"tokens": m{"radius": 2}})
	copied := s.ok(2, "theme.duplicate", "", m{"of": ada}).Target
	s.ok(2, "theme.set", copied, m{"tokens": m{"radius": 2}})
	th, _ := themes.Read(context.Background(), s.p, 1, copied)
	if th.Title != "Team copy" || th.Shared || th.Owner != 2 || th.Tokens.Radius != 2 {
		t.Errorf("the copy: %+v", th)
	}
	s.ok(1, "theme.share", ada, m{"shared": false})
	if got := s.first(2, "themes.list", m{}); strings.Contains(got, `"Team"`) {
		t.Errorf("a theme no longer shared is still offered: %s", got)
	}
}

func TestUnreadableThemes(t *testing.T) {
	s := newStack(t)
	pale := m{"quiet": "#aaaaaa"}
	res := s.ok(1, "theme.create", "", m{"title": "Pale", "tokens": harbour(pale)}) // one's own may be
	s.refused("theme_unreadable", 1, "theme.share", res.Target, m{"shared": true})
	s.ok(1, "theme.set", res.Target, m{"tokens": m{"quiet": "#41595d"}})
	s.ok(1, "theme.share", res.Target, m{"shared": true})
	s.refused("theme_unreadable", 1, "theme.set", res.Target, m{"tokens": pale})
	s.ok(1, "theme.set", res.Target, m{"tokens": m{"button": "#ff8a7a"}})
	s.ok(1, "theme.set", res.Target, m{"tokens": m{"button": nil}})
	if th, _ := themes.Read(context.Background(), s.p, 1, res.Target); th.Tokens.Button != "" {
		t.Errorf("the button is still %s", th.Tokens.Button)
	}
}

// A theme is data: nothing in one is CSS, HTML, an address or a name
// nobody reads.
func TestWhatAThemeMayNotHold(t *testing.T) {
	s := newStack(t)
	for name, args := range map[string]m{
		"a script in the name":    {"title": "<script>alert(1)</script>", "tokens": harbour(nil)},
		"no name":                 {"title": "  ", "tokens": harbour(nil)},
		"a token nobody knows":    {"title": "X", "tokens": harbour(m{"css": "body{display:none}"})},
		"CSS in a colour":         {"title": "X", "tokens": harbour(m{"accent": "#fff;background:url(//x)"})},
		"a colour by its name":    {"title": "X", "tokens": harbour(m{"accent": "teal"})},
		"a font not on the list":  {"title": "X", "tokens": harbour(m{"bodyFont": "https://fonts.example/x.woff2"})},
		"corners past the limit":  {"title": "X", "tokens": harbour(m{"radius": 400})},
		"too many chart colours":  {"title": "X", "tokens": harbour(m{"chart": []string{"#000000", "#000000", "#000000", "#000000", "#000000", "#000000", "#000000"}})},
		"a missing colour":        {"title": "X", "tokens": harbour(m{"text": ""})},
		"a mode that is not one":  {"title": "X", "tokens": harbour(m{"mode": "sepia"})},
		"no tokens":               {"title": "X"},
		"tokens that are a style": {"title": "X", "tokens": "body{}"},
	} {
		if res := s.send(1, "theme.create", "", args); res.Common.Code < 300 {
			t.Errorf("%s was taken", name)
		}
	}
}

// Every example passes its command's schema, the clearing one too.
func TestExamples(t *testing.T) {
	reg := extensions.NewRegistry()
	themes.Contribute(reg, func() live.Store { return nil }, func() *engine.Engine { return nil })
	for _, c := range live.Commands.All(reg) {
		for _, ex := range c.Examples {
			if err := tools.CheckArgs(c.Args, ex); err != nil {
				t.Errorf("%s %s: %v", c.ID, ex, err)
			}
		}
	}
}
