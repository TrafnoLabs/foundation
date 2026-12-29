// Package pages finds what a made theme's colours were copied to (forge
// 82g-3, documentation/Themes.md › Themes on public pages): a landing page,
// an email design, a form, the shop or the business's invoices keep a copy
// of their own, so a theme that changes repaints none of them until
// somebody asks. The browser works out a page's look from a theme
// (theme/pageLook.ts) and sends the kind's own command.
package pages

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Query is the live query of the pages with a copy of a theme.
const Query = "themes.pages"

// From is the field that says which theme a page's look was copied from.
const From = "themeFrom"

// Kind is one kind of page that can take a theme's look.
type Kind struct {
	Entity string
	Look   string // which look it takes: landing, email, form or document
	Name   string // the field a person knows it by
	Theme  string // the field with its look, or with its one colour
	// Command keeps a new look: record.update, or the type's own command
	Command string
	// Where is what else must hold for its look to be changed
	Where map[string]json.RawMessage
}

// Kinds are the pages of the library apps; one whose app is not installed,
// or that the caller may not change, gives nothing.
var Kinds = []Kind{
	{Entity: "gtmLandingPage", Look: "landing", Name: "name", Theme: "theme", Command: "record.update"},
	{Entity: "storeShop", Look: "landing", Name: "name", Theme: "theme", Command: "store.shop.design"},
	{Entity: "formsForm", Look: "form", Name: "title", Theme: "theme", Command: "record.update"},
	{Entity: "gtmSend", Look: "email", Name: "name", Theme: "theme", Command: "record.update", Where: map[string]json.RawMessage{"status": json.RawMessage(`"draft"`)}},
	{Entity: "billingSettings", Look: "document", Name: "name", Theme: "brandColor", Command: "record.update"},
}

// Page is one page with a copy of the theme.
type Page struct {
	Entity  string          `json:"entity"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Look    string          `json:"look"`
	Theme   json.RawMessage `json:"theme"` // as the page has it now
	From    json.RawMessage `json:"from"`
	Command string          `json:"command"`
	Field   string          `json:"field"`
}

// Of is the pages the caller may change that have a copy of the theme.
func Of(args features.ServiceArgs, d data.Deps, theme string) []Page {
	out := []Page{}
	if theme == "" {
		return out
	}
	for _, k := range Kinds {
		if !authz.Check(args.Context(), args.Principal, "record.update", records.Resource(args.Principal, k.Entity)).Allowed {
			continue
		}
		res, err := data.Find(args, d, data.Query{Entity: k.Entity, Where: k.Where, Fields: []string{k.Name, k.Theme, From},
			Filter: &data.Filter{Field: From, Op: "ne", Value: json.RawMessage("null")}})
		if err != nil {
			// Not installed, not theirs to read, or a version of the app from
			// before its pages kept where their look came from
			continue
		}
		for _, r := range res.Records {
			var from struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(r[From], &from) != nil || from.ID != theme {
				continue
			}
			p := Page{Entity: k.Entity, Look: k.Look, Theme: r[k.Theme], From: r[From], Command: k.Command, Field: k.Theme}
			_ = json.Unmarshal(r["_id"], &p.ID)
			_ = json.Unmarshal(r[k.Name], &p.Name)
			out = append(out, p)
		}
	}
	return out
}

// Contribute registers themes.pages; deps is called when it is read.
func Contribute(reg *extensions.Registry, deps func() data.Deps) {
	var entities []string
	for _, k := range Kinds {
		entities = append(entities, k.Entity)
	}
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: Query, Source: "ui"}, Title: "Pages with a theme's look",
		Description: "The landing pages, forms, email drafts, shop and invoice settings the caller may change whose colours were copied from a made theme: {pages: [{entity, id, name, look (landing, email, form or document), theme (its look now; the one colour of a document), from ({id, title, theme}: the copy as it was taken), command (what keeps a new look), field}]}. They keep their copy when the theme changes.",
		Params:      json.RawMessage(`{"type":"object","properties":{"theme":{"type":"string","description":"The made theme's id, from themes.list"}},"required":["theme"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"theme":"812345678901234567"}`)},
		Action:      "theme.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var q struct{ Theme string }
			if err := json.Unmarshal(f.Params(), &q); err != nil {
				return err
			}
			d := deps()
			return data.RerunKeys(f, d, entities, func() (map[string]json.RawMessage, error) {
				raw, err := json.Marshal(Of(f.Args(), d, q.Theme))
				return map[string]json.RawMessage{"pages": raw}, err
			})
		},
	})
}
