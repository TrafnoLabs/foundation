package story

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// Form is an entry as a record form edits it: its name, summary and notes
// beside its type's own fields, whose references to other entries are
// chosen from the bible.
type Form struct {
	Fields []records.Field `json:"fields"`
	Record map[string]any  `json:"record"`
}

// The form's fields that are the entry's own, not its type's.
const (
	FormTitle   = "entry_title"
	FormSummary = "entry_summary"
	FormNotes   = "entry_notes"
)

func (s *Story) form(e chronicleservice.EntryView) Form {
	f := Form{
		Fields: []records.Field{{ID: FormTitle, Name: "Name", Type: "text"}, {ID: FormSummary, Name: "In a sentence or two", Type: "longText"}},
		Record: map[string]any{},
	}
	_ = json.Unmarshal(e.Fields, &f.Record)
	if i := slices.IndexFunc(s.Bible.Types, func(t chronicle.EntryType) bool { return t.ID == e.Type }); i >= 0 {
		for _, field := range s.Bible.Types[i].RecordFields {
			if field.Hidden {
				continue
			}
			if field.Relation != nil && field.Relation.Entity == chronicle.EntryRelation {
				field = s.choose(field, e.ID, f.Record)
			}
			if field.ID == chronicle.FieldAliases {
				field.Name += ", with commas between"
			}
			f.Fields = append(f.Fields, field)
		}
	}
	f.Fields = append(f.Fields, records.Field{ID: FormNotes, Name: "Notes", Type: "longText"})
	f.Record[FormTitle], f.Record[FormSummary], f.Record[FormNotes] = e.Title, e.Summary, e.Notes
	// A form follows a record by its sequence, which an entry has none of
	raw, _ := json.Marshal(f.Record)
	h := fnv.New64a()
	_, _ = h.Write(raw)
	f.Record["_id"], f.Record["_seq"] = e.ID, fmt.Sprintf("%x", h.Sum64())
	return f
}

// choose makes a reference to entries a choice of the bible's, keeping
// those it names that are not there any more out of its value.
func (s *Story) choose(field records.Field, of string, values map[string]any) records.Field {
	many := field.Relation.Many
	field.Type, field.Relation = "enum", nil
	if many {
		field.Type = "multiEnum"
	}
	for _, e := range s.View.Entries {
		if e.ID != of && !e.Proposed {
			r := s.ref(e.ID)
			field.Options = append(field.Options, records.Option{ID: e.ID, Name: strings.TrimSpace(r.Icon + " " + r.Title)})
		}
	}
	offered := func(id string) bool {
		return slices.ContainsFunc(field.Options, func(o records.Option) bool { return o.ID == id })
	}
	if !many {
		if v := values[field.ID]; v != nil {
			if delete(values, field.ID); offered(str(v)) {
				values[field.ID] = str(v)
			}
		}
		return field
	}
	named := []string{}
	for _, id := range strs(values[field.ID]) {
		if offered(id) {
			named = append(named, id)
		}
	}
	values[field.ID] = named
	return field
}

// tieForm are the fields of a tie from an entry to another: whom, which way
// it reads, how, and what is said of it. To whom and which way are chosen
// once, when it is made.
func (s *Story) tieForm(e chronicleservice.EntryView) []records.Field {
	other := records.Field{ID: "other", Name: "Who or what", Type: "enum"}
	for _, o := range s.View.Entries {
		if o.ID != e.ID && !o.Proposed {
			r := s.ref(o.ID)
			other.Options = append(other.Options, records.Option{ID: o.ID, Name: strings.TrimSpace(r.Icon + " " + r.Title)})
		}
	}
	scene := func(id, name string) records.Field {
		f := records.Field{ID: id, Name: name, Type: "enum"}
		for _, r := range s.happen() {
			f.Options = append(f.Options, records.Option{ID: r.ID, Name: r.Label})
		}
		return f
	}
	return []records.Field{other,
		{ID: "way", Name: "It reads", Type: "enum", Options: []records.Option{{ID: "out", Name: e.Title + " … them"}, {ID: "in", Name: "They … " + e.Title}}},
		{ID: "kind", Name: "How: sister of, loves, works for", Type: "text"},
		scene("begins", "From this scene on"), scene("ends", "Until this scene"),
		{ID: "secret", Name: "The reader is not told at first", Type: "bool"}, scene("revealed", "The reader learns it in"),
		{ID: "note", Name: "Notes", Type: "longText"}}
}
