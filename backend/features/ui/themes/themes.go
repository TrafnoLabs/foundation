// Package themes holds the themes people make (forge 82g-1,
// documentation/Themes.md): a name and a handful of tokens, from which the
// browser works out how pages, tabs and canvases look. A theme is an
// aggregate on the def stream (target type theme, projection ui.themes),
// changed only by theme.* commands, each an op with its inverse, and read
// by the live themes.list. It is its maker's alone until it is shared with
// the tenant, which needs the right to change the tenant's settings and a
// theme everybody can read (Check). A person chooses one, as any theme, in
// the ui.theme setting, as custom:<id>.
package themes

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

const source = "ui"

const (
	// TargetType is a made theme's target type on the def stream.
	TargetType = "theme"
	// Projector folds each theme, keyed theme.<id>.
	Projector = "ui.themes"
)

// Events of a made theme.
const (
	EventCreated  = "created"  // {title, tokens}
	EventSet      = "set"      // {tokens}: all of them
	EventRenamed  = "renamed"  // {title}
	EventShared   = "shared"   // {shared}
	EventDeleted  = "deleted"  // {}
	EventRestored = "restored" // {}
)

// Theme is a made theme as the projection keeps it.
type Theme struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Tokens    Tokens    `json:"tokens"`
	Owner     uint64    `json:"owner,string"` // who made it
	Shared    bool      `json:"shared,omitempty"`
	Rev       int       `json:"rev"`
	Deleted   bool      `json:"deleted,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (t Theme) madeBy(p features.Principal) bool {
	return p.Kind == features.PrincipalUser && t.Owner == p.UserID
}

// VisibleTo reports whether p sees the theme: its maker, and the tenant's
// members once it is shared.
func (t Theme) VisibleTo(p features.Principal) bool { return t.Shared || t.madeBy(p) }

// Read is a theme by id, deleted or not; false when there is none.
func Read(ctx context.Context, store live.Store, tenant uint64, id string) (Theme, bool) {
	var t Theme
	v, ok, err := store.Get(ctx, tenant, Projector, TargetType+"."+id)
	if err != nil || !ok || json.Unmarshal(v.Value, &t) != nil {
		return Theme{}, false
	}
	return t, true
}

// ContributeAccess declares the theme resource type. Its actions need no
// grant: a person's themes are their own, and what is shared is decided by
// the right to change the tenant's settings (mayShare).
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "theme", Source: source, Order: 63}, Title: "Themes", Parent: "tenant",
		Actions: []authz.Action{
			{Name: "read", Title: "See your themes and your team's", Class: authz.ClassSelf},
			{Name: "write", Title: "Make and change your own themes", Class: authz.ClassSelf},
		},
	})
}

type change struct {
	Title  *string `json:"title,omitempty"`
	Tokens *Tokens `json:"tokens,omitempty"`
	Owner  uint64  `json:"owner,string,omitempty"`
	Shared bool    `json:"shared,omitempty"`
}

func fold(f live.Fold) (json.RawMessage, error) {
	var t Theme
	if f.State != nil {
		if err := json.Unmarshal(f.State, &t); err != nil {
			return nil, err
		}
	}
	var c change
	if err := json.Unmarshal(f.Event.Data, &c); err != nil {
		return nil, err
	}
	switch f.Event.Type {
	case EventCreated:
		t = Theme{ID: f.Event.Target.ID, Owner: c.Owner}
	case EventSet, EventRenamed:
	case EventShared:
		t.Shared = c.Shared
	case EventDeleted:
		t.Deleted = true
	case EventRestored:
		t.Deleted = false
	default:
		return f.State, nil
	}
	if c.Title != nil {
		t.Title = *c.Title
	}
	if c.Tokens != nil {
		t.Tokens = *c.Tokens
	}
	t.Rev++
	t.UpdatedAt = f.Event.Time
	return json.Marshal(t)
}

func problem(code, path, message, fix string) []live.Problem {
	return []live.Problem{{Code: code, Path: path, Message: message, Fix: fix}}
}

// mayShare is whether p may change what the whole tenant is offered: who
// may change the tenant's theme setting (82g-1 question 1).
func mayShare(ctx context.Context, p features.Principal) bool {
	return authz.Check(ctx, p, "config.write", authz.Tenant(p)+"/config:ui.theme").Allowed
}

func shape(t Tokens) []live.Problem {
	var out []live.Problem
	for _, p := range Shape(t) {
		out = append(out, live.Problem{Path: "args.tokens." + p.Path, Message: p.Path + " " + p.Message})
	}
	return out
}

// unreadable refuses a theme for everybody that somebody could not read.
func unreadable(t Tokens) []live.Problem {
	var out []live.Problem
	for _, f := range Check(t) {
		path := "args.tokens"
		if f.Token != "" {
			path += "." + f.Token
		}
		out = append(out, live.Problem{Code: "theme_unreadable", Path: path, Message: fmt.Sprintf("%s is %.2f:1 and needs %.1f:1", f.Pair, f.Ratio, f.Needs),
			Fix: "a theme the team shares must be readable by everyone: make one of the two colours darker or lighter"})
	}
	return out
}

const colorSchema = `{"type":"string","description":"%s, as #rrggbb"}`

func tokensSchema(required bool) string {
	var props []string
	for _, c := range [][2]string{
		{"background", "The page"}, {"surface", "Cards, dialogs and the open tab"}, {"bar", "The menu and the strips of tabs; near the background when left out"},
		{"text", "Text"}, {"quiet", "Text that matters less"}, {"accent", "Links, focus and what is selected"}, {"accentText", "Text on a filled accent"},
		{"second", "A second accent; the accent, quieter, when left out"}, {"button", "A filled button, when it is not the accent"}, {"buttonText", "Text on that button"},
		{"line", "Borders and dividers"}, {"success", "Something went well"}, {"warning", "Something needs care"}, {"danger", "Something is wrong, or cannot be taken back"},
	} {
		props = append(props, `"`+c[0]+`":`+fmt.Sprintf(colorSchema, c[1]))
	}
	fonts, _ := json.Marshal(Fonts)
	textFonts, _ := json.Marshal(TextFonts())
	props = append(props,
		`"mode":{"type":"string","enum":["light","dark"],"description":"Whether it is a light theme or a dark one"}`,
		`"chart":{"type":"array","description":"Up to six colours for charts, each 3:1 on the surface; a checked set when left out","items":{"type":"string"}}`,
		`"radius":{"type":"integer","description":"How round corners are, from 0 to 24 pixels"}`,
		`"density":{"type":"string","enum":["comfortable","compact"],"description":"How close things sit"}`,
		`"bodyFont":{"type":"string","enum":`+string(textFonts)+`,"description":"The font of text"}`,
		`"headingFont":{"type":"string","enum":`+string(fonts)+`,"description":"The font of headings"}`)
	s := `{"type":"object","properties":{` + strings.Join(props, ",") + `}`
	if required {
		return `{"type":"object","description":"Everything a theme is. Text colours need 4.5:1 on what they are drawn on.","properties":{` + strings.Join(props, ",") + `},"required":["mode","background","surface","text","quiet","accent","accentText","line","success","warning","danger","radius","density","bodyFont","headingFont"]}`
	}
	return strings.Replace(s, `{"type":"object",`, `{"type":"object","description":"The tokens to change; null clears one that may be left out (bar, second, button, buttonText, chart)",`, 1) + `}`
}

const example = `{"title":"Harbour","tokens":{"mode":"light","background":"#f4fbfb","surface":"#ffffff","text":"#16343a","quiet":"#41595d","accent":"#1f6f75","accentText":"#ffffff","line":"#c9e6e7","success":"#2f7d4f","warning":"#a8620a","danger":"#c0392b","radius":10,"density":"comfortable","bodyFont":"inter","headingFont":"inter"}}`

// Contribute registers the projector, the theme.* commands, themes.list and
// theme.propose with its graph; both functions are called once the server
// has what they return, and may give nil.
func Contribute(reg *extensions.Registry, store func() live.Store, run func() *engine.Engine) {
	contributePropose(reg, run)
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: Projector, Source: source}, Title: "Made themes",
		Description: "Each theme a person made, keyed theme.<id>: {id, title, tokens, owner, shared, rev, deleted, updatedAt}",
		Area:        live.AreaDefinitions, Types: []string{TargetType}, Fold: fold,
	})

	register := func(c live.Command, decide func(d live.Decision, t Theme) ([]live.NewEvent, []live.Problem)) {
		c.Source = source
		c.Area, c.TargetType, c.Projection, c.Action, c.NoBranch = live.AreaDefinitions, TargetType, Projector, "theme.write", true
		c.Resource = func(p features.Principal, _ live.Target) string { return authz.Tenant(p) }
		makes := c.NewTarget != nil
		c.Decide = func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			if d.Principal.Kind != features.PrincipalUser {
				return nil, problem("access_denied", "", "only people make and change themes", "")
			}
			var t Theme
			if d.State != nil {
				if err := json.Unmarshal(d.State, &t); err != nil {
					return nil, problem("", "", "the theme cannot be read: "+err.Error(), "")
				}
			}
			// Someone else's own theme is as if it were not there
			seen := d.State != nil && t.VisibleTo(d.Principal)
			switch {
			case makes && d.State != nil:
				return nil, problem("theme_exists", "target", "there is already such a theme", "leave the target out to make a new one")
			case makes:
			case !seen, t.Deleted && c.ID != "theme.restore":
				return nil, problem("theme_not_found", "target", fmt.Sprintf("there is no theme %q", d.Target.ID), "list the themes with the themes.list query")
			case !t.madeBy(d.Principal) && !mayShare(d.Context(), d.Principal):
				return nil, problem("access_denied", "target", fmt.Sprintf("the theme %q is your team's", t.Title), "make a copy of it with theme.duplicate and change that")
			}
			return decide(d, t)
		}
		// What a model left hard to read in a theme of the person's own
		c.Report = func(args features.ServiceArgs, target live.Target, seq uint64) any {
			st := store()
			if st == nil {
				return nil
			}
			t, ok := Read(args.Context(), st, args.Principal.TenantID, target.ID)
			if !ok {
				return nil
			}
			return map[string]any{"id": t.ID, "choose": "custom:" + t.ID, "hardToRead": Check(t.Tokens)}
		}
		live.Commands.Register(reg, c)
	}
	newID := func() string { return strconv.FormatUint(features.NewTSID(), 10) }
	created := func(d live.Decision, title string, tokens Tokens) []live.NewEvent {
		d.Undo("", live.OpOf("theme.delete", d.Target.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventCreated, Data: change{Title: &title, Tokens: &tokens, Owner: d.Principal.UserID}}}
	}

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.create"}, Title: "Make a theme",
		Description: "Makes a theme (colours, corners, density and fonts) that changes how the whole workbench looks for whoever chooses it. It is yours alone until theme.share. Everything that is drawn is worked out from its tokens.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "title":{"type":"string","description":"Its name in the list of themes"},
  "tokens":` + tokensSchema(true) + `},"required":["title","tokens"]}`),
		Examples: []json.RawMessage{json.RawMessage(example)}, Events: []string{EventCreated}, NewTarget: newID,
	}, func(d live.Decision, _ Theme) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Title  string
			Tokens json.RawMessage
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		title, err := titleOf(a.Title)
		if err != nil {
			return nil, problem("", "args.title", err.Error(), "")
		}
		tokens, err := decode(a.Tokens)
		if err != nil {
			return nil, problem("", "args.tokens", err.Error(), "")
		}
		if ps := shape(tokens); ps != nil {
			return nil, ps
		}
		return created(d, title, tokens), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.duplicate"}, Title: "Copy a theme",
		Description: "Makes a copy, yours alone, of a theme somebody made that you see: how to change one your team shares without changing it for everyone.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "of":{"type":"string","description":"The id of the theme to copy, from themes.list"},
  "title":{"type":"string","description":"The copy's name; <name> copy when left out"}},"required":["of"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"of":"812345678901234567","title":"Harbour, darker"}`)}, Events: []string{EventCreated}, NewTarget: newID,
	}, func(d live.Decision, _ Theme) ([]live.NewEvent, []live.Problem) {
		var a struct{ Of, Title string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		var from Theme
		if live.ValidToken(a.Of) {
			raw, err := d.Read(Projector, live.Target{Area: live.AreaDefinitions, Type: TargetType, ID: a.Of})
			if err != nil {
				return nil, problem("", "args.of", err.Error(), "")
			}
			_ = json.Unmarshal(raw, &from)
		}
		if from.ID == "" || from.Deleted || !from.VisibleTo(d.Principal) {
			return nil, problem("theme_not_found", "args.of", fmt.Sprintf("there is no theme %q", a.Of), "list the themes with the themes.list query")
		}
		if a.Title == "" {
			a.Title = from.Title + " copy"
			if r := []rune(a.Title); len(r) > MaxTitle {
				a.Title = string(r[:MaxTitle])
			}
		}
		title, err := titleOf(a.Title)
		if err != nil {
			return nil, problem("", "args.title", err.Error(), "")
		}
		return created(d, title, from.Tokens), nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.set"}, Title: "Change a theme",
		Description: "Changes some of a theme's tokens; those left out keep their value. A theme the team shares is refused a change that makes it hard to read; one of your own is not, and the result says which colours are too close.",
		Args:        json.RawMessage(`{"type":"object","properties":{"tokens":` + tokensSchema(false) + `},"required":["tokens"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"tokens":{"accent":"#965d64","radius":14}}`), json.RawMessage(`{"tokens":{"button":null}}`)},
		Events:      []string{EventSet},
	}, func(d live.Decision, t Theme) ([]live.NewEvent, []live.Problem) {
		var a struct {
			Tokens map[string]json.RawMessage
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		now := map[string]json.RawMessage{}
		raw, _ := json.Marshal(t.Tokens)
		_ = json.Unmarshal(raw, &now)
		before := map[string]json.RawMessage{}
		for k, v := range a.Tokens {
			old, had := now[k]
			if !had {
				old = json.RawMessage("null")
			}
			if string(old) == string(v) {
				continue
			}
			before[k] = old
			if string(v) == "null" {
				delete(now, k)
			} else {
				now[k] = v
			}
		}
		if len(before) == 0 {
			d.Undo("")
			return nil, nil
		}
		raw, _ = json.Marshal(now)
		tokens, err := decode(raw)
		if err != nil {
			return nil, problem("", "args.tokens", err.Error(), "")
		}
		if ps := shape(tokens); ps != nil {
			return nil, ps
		}
		if t.Shared {
			if ps := unreadable(tokens); ps != nil {
				return nil, ps
			}
		}
		d.Undo("", live.OpOf("theme.set", t.ID, map[string]any{"tokens": before}))
		return []live.NewEvent{{Type: EventSet, Data: change{Tokens: &tokens}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.rename"}, Title: "Rename a theme",
		Description: "Changes a theme's name in the list of themes. Whoever chose it keeps it.",
		Args:        json.RawMessage(`{"type":"object","properties":{"title":{"type":"string","description":"The new name"}},"required":["title"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"title":"Harbour at night"}`)}, Events: []string{EventRenamed},
	}, func(d live.Decision, t Theme) ([]live.NewEvent, []live.Problem) {
		var a struct{ Title string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		title, err := titleOf(a.Title)
		if err != nil {
			return nil, problem("", "args.title", err.Error(), "")
		}
		if title == t.Title {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("theme.rename", t.ID, map[string]any{"title": t.Title}))
		return []live.NewEvent{{Type: EventRenamed, Data: change{Title: &title}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.share"}, Title: "Share a theme with the team",
		Description: "Offers a theme you made to everyone in the tenant (shared: true), or makes it yours alone again (false), when those who chose it go back to the default. Needs the right to change the tenant's settings, and a theme whose colours everyone can read.",
		Args:        json.RawMessage(`{"type":"object","properties":{"shared":{"type":"boolean","description":"Whether the team is offered it"}},"required":["shared"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"shared":true}`)}, Events: []string{EventShared},
	}, func(d live.Decision, t Theme) ([]live.NewEvent, []live.Problem) {
		var a struct{ Shared bool }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		if a.Shared == t.Shared {
			d.Undo("")
			return nil, nil
		}
		if a.Shared {
			if !mayShare(d.Context(), d.Principal) {
				return nil, problem("access_denied", "args.shared", "sharing a theme needs the right to change the team's settings", "ask an administrator, or send them the theme as a file")
			}
			if ps := unreadable(t.Tokens); ps != nil {
				return nil, ps
			}
		}
		d.Undo("", live.OpOf("theme.share", t.ID, map[string]any{"shared": t.Shared}))
		return []live.NewEvent{{Type: EventShared, Data: change{Shared: a.Shared}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.delete"}, Title: "Delete a theme",
		Description: "Takes a theme out of the list. Whoever chose it goes back to the default until theme.restore brings it back.",
		Args:        json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)}, Events: []string{EventDeleted},
	}, func(d live.Decision, t Theme) ([]live.NewEvent, []live.Problem) {
		d.Undo("", live.OpOf("theme.restore", t.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventDeleted, Data: change{}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "theme.restore"}, Title: "Bring back a theme",
		Description: "Brings back a deleted theme as it was.",
		Args:        json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)}, Events: []string{EventRestored},
	}, func(d live.Decision, t Theme) ([]live.NewEvent, []live.Problem) {
		if !t.Deleted {
			d.Undo("")
			return nil, nil
		}
		d.Undo("", live.OpOf("theme.delete", t.ID, map[string]any{}))
		return []live.NewEvent{{Type: EventRestored, Data: change{}}}, nil
	})

	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "themes.list", Source: source}, Title: "Made themes",
		Description: "The themes people made that you see, your own and those shared with the team, by name: {themes: [{id, title, tokens, owner, shared, rev, updatedAt}]}. One is chosen as custom:<id> in the ui.theme setting. The themes that come with the app are not here.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "theme.read",
		Model:       live.ModelMay,
		Run:         list,
	})
}

func list(f live.Feed) error {
	p := f.Args().Principal
	entries, err := f.Store().Watch(f.Context(), p.TenantID, Projector, TargetType+".*")
	if err != nil {
		return err
	}
	byKey := map[string]Theme{}
	pos := live.Position{}
	started := false
	last := ""
	send := func() {
		out := []Theme{}
		for _, t := range byKey {
			out = append(out, t)
		}
		sort.Slice(out, func(i, j int) bool {
			return out[i].Title < out[j].Title || (out[i].Title == out[j].Title && out[i].ID < out[j].ID)
		})
		raw, _ := json.Marshal(map[string]any{"themes": out})
		switch {
		case !started:
			f.Snapshot(json.RawMessage(raw), pos)
		case string(raw) == last: // someone else's own theme changed
			return
		default:
			f.Change(live.Delta{Op: "replace", Value: raw}, pos)
		}
		last = string(raw)
	}
	for e := range entries {
		if e == nil {
			send()
			started = true
			continue
		}
		pos = pos.Merge(e.Value.Position())
		var t Theme
		if e.Deleted || json.Unmarshal(e.Value.Value, &t) != nil || t.Deleted || !t.VisibleTo(p) {
			delete(byKey, e.Key)
		} else {
			byKey[e.Key] = t
		}
		if started {
			send()
		}
	}
	return nil
}
