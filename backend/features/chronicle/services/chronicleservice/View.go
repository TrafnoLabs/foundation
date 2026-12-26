package chronicleservice

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
)

// BibleView is a project's story bible as pages and graphs read it (forge
// 81b-1: the Story bible node, the writing app), ids as text.
type BibleView struct {
	Write   bool         `json:"write"` // the reader may change it
	Types   []TypeView   `json:"types"`
	Entries []EntryView  `json:"entries"` // by type, then title
	Links   []LinkView   `json:"links"`
	Offered []OfferedSet `json:"offered"` // the starter sets with what each would add
}

// TypeView is a kind of entry the project has.
type TypeView struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Icon        string `json:"icon"`
	Description string `json:"description"`
	Fields      any    `json:"fields"` // the records' field catalog
	Count       int    `json:"count"`  // of accepted entries
}

// EntryView is one entry; Notes and Context are given by EntryOf alone.
type EntryView struct {
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Title    string                 `json:"title"`
	Names    []string               `json:"names"` // the title, then what else it goes by
	Summary  string                 `json:"summary"`
	Notes    string                 `json:"notes,omitempty"`
	Fields   json.RawMessage        `json:"fields"`
	Shown    []chronicle.ShownField `json:"shown"`
	Parent   string                 `json:"parent,omitempty"`
	Proposed bool                   `json:"proposed"` // waits for a writer's yes
}

// LinkView is a typed link between two entries of the project.
type LinkView struct {
	ID        string `json:"id"`
	From      string `json:"from"`
	To        string `json:"to"`
	FromTitle string `json:"fromTitle"`
	ToTitle   string `json:"toTitle"`
	Kind      string `json:"kind"`
	Begins    string `json:"begins"`
	Ends      string `json:"ends"`
	Secret    bool   `json:"secret"`
	Revealed  string `json:"revealed"`
	Note      string `json:"note"`
}

// OfferedSet is a starter set, with those of its types the project lacks.
type OfferedSet struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Types       []TypeView `json:"types"`
}

// View is the bible as pages read it.
func (r BibleResponse) View() BibleView {
	v := BibleView{Write: r.Write, Types: []TypeView{}, Entries: []EntryView{}, Links: []LinkView{}, Offered: []OfferedSet{}}
	types, counts, titles := map[string]chronicle.EntryType{}, map[string]int{}, map[uint64]string{}
	for _, e := range r.Entries {
		titles[e.ID] = e.Title
		if e.Status == chronicle.StatusActive {
			counts[e.Type]++
		}
	}
	for _, t := range r.Types {
		types[t.ID] = t
		v.Types = append(v.Types, typeView(t, counts[t.ID]))
	}
	for _, e := range r.Entries {
		v.Entries = append(v.Entries, entryView(e, types[e.Type], titles))
	}
	for _, l := range r.Links {
		if titles[l.FromID] == "" || titles[l.ToID] == "" {
			continue // an end its reader does not see: not accepted yet
		}
		v.Links = append(v.Links, LinkView{ID: text(l.ID), From: text(l.FromID), To: text(l.ToID), FromTitle: titles[l.FromID], ToTitle: titles[l.ToID],
			Kind: l.Kind, Begins: l.Begins, Ends: l.Ends, Secret: l.Secret, Revealed: l.Revealed, Note: l.Note})
	}
	for _, s := range chronicle.Starters {
		o := OfferedSet{ID: s.ID, Title: s.Title, Description: s.Description, Types: []TypeView{}}
		for _, t := range s.Types {
			if _, has := types[t.ID]; !has {
				o.Types = append(o.Types, TypeView{ID: t.ID, Title: t.Title, Icon: t.Icon, Description: t.Description, Fields: []any{}})
			}
		}
		if len(o.Types) > 0 {
			v.Offered = append(v.Offered, o)
		}
	}
	return v
}

// EntryOf is one entry of the bible in full, with its links and its type;
// ok is false when there is none.
func (r BibleResponse) EntryOf(id string) (entry EntryView, links []LinkView, typ TypeView, ok bool) {
	i := slices.IndexFunc(r.Entries, func(e chronicle.Entry) bool { return text(e.ID) == id })
	if i < 0 {
		return EntryView{}, nil, TypeView{}, false
	}
	v := r.View()
	entry = v.Entries[i]
	entry.Notes = r.Entries[i].FullSummary
	links = slices.DeleteFunc(v.Links, func(l LinkView) bool { return l.From != id && l.To != id })
	if t := slices.IndexFunc(v.Types, func(t TypeView) bool { return t.ID == entry.Type }); t >= 0 {
		typ = v.Types[t]
	}
	return entry, links, typ, true
}

func typeView(t chronicle.EntryType, count int) TypeView {
	return TypeView{ID: t.ID, Title: t.Title, Icon: t.Icon, Description: t.Description, Fields: t.RecordFields, Count: count}
}

func entryView(e chronicle.Entry, t chronicle.EntryType, titles map[uint64]string) EntryView {
	fields := map[string]json.RawMessage{}
	raw := json.RawMessage(e.Fields)
	if json.Unmarshal(raw, &fields) != nil {
		raw = json.RawMessage(`{}`)
	}
	v := EntryView{ID: text(e.ID), Type: e.Type, Title: e.Title, Names: e.Names(), Summary: e.ShortSummary, Fields: raw,
		Shown: chronicle.Shown(t, fields, titles), Proposed: e.Status == chronicle.StatusProposed}
	if e.ParentID != 0 {
		v.Parent = text(e.ParentID)
	}
	return v
}

func text(id uint64) string { return strconv.FormatUint(id, 10) }
