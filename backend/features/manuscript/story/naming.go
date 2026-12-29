package story

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/naming"
)

const (
	// NamesQuery is names for an entry, made without a model, with what a
	// model gave and what each is marked for (forge 81b-4).
	NamesQuery = "story.names"
	// NameBriefID is Name brief.
	NameBriefID = "manuscript.nameBrief"
)

// howMany names are offered at a time.
const howMany = 12

// StyleTyped is the style of names the author types.
const StyleTyped = "typed"

// NamesArgs say what names are wanted.
type NamesArgs struct {
	Entry string
	From  string // the style's id; the nearest when empty
	Like  string // names the author typed, with commas between
	Seed  uint64 // another gives others
	Check string // a name of the author's own, to look at
}

// NamesView is names for one entry.
type NamesView struct {
	Project  string      `json:"project"`
	Write    bool        `json:"write"`
	Off      bool        `json:"off"` // no AI may be asked: it is off for the story (forge 81c-1)
	Entry    Ref         `json:"entry"`
	Nameless bool        `json:"nameless"` // it is only called what it is
	Aliases  string      `json:"aliases"`  // what else it is called, as its field has it
	Styles   []NameStyle `json:"styles"`
	From     string      `json:"from"`   // the style the names are in
	Sounds   string      `json:"sounds"` // what the author says of how they sound
	Made     []Candidate `json:"made"`   // with no model
	Short    bool        `json:"short"`  // there are too few names to make any from
	Check    *Candidate  `json:"check"`  // the author's own
	Asked    Asked       `json:"asked"`
	Looked   Looked      `json:"looked"`
}

// NameStyle is names that belong together, for others to sound like.
type NameStyle struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Names  []string `json:"names"`
	Sounds string   `json:"sounds"`

	near bool
}

// Candidate is a name with why it is offered and what is to be known of it.
// Nothing is forbidden.
type Candidate struct {
	Name  string `json:"name"`
	Why   string `json:"why"`
	Marks []Mark `json:"marks"`
}

// Mark is something to know of a name before it is used.
type Mark struct {
	Kind string `json:"kind"` // used, text, alike or hard
	Text string `json:"text"`
}

// Asked is what a model gave.
type Asked struct {
	State   string      `json:"state"` // working, done, failed, or empty when never asked
	Meaning string      `json:"meaning"`
	Error   string      `json:"error"`
	Names   []Candidate `json:"names"`
}

// Looked is what the web has under a name.
type Looked struct {
	State   string `json:"state"`
	Name    string `json:"name"`
	Error   string `json:"error"`
	Results []struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		Site  string `json:"site"`
		Text  string `json:"text"`
	} `json:"results"`
}

// styles are the names there are to sound like, those of whom and what an
// entry stands to first.
func (s *Story) styles(id string) []NameStyle {
	e := s.View.Entries[s.entry[id]]
	near := map[string][]string{} // whom each entry is tied to, or named by, or names
	join := func(a, b string) {
		near[a], near[b] = append(near[a], b), append(near[b], a)
	}
	for _, r := range s.fieldRefs() {
		join(r.from, r.to)
	}
	for _, l := range s.View.Links {
		join(l.From, l.To)
	}
	// Names of this kind of thing: a person's are not a town's
	take := func(ok func(id string) bool) []string {
		var out []string
		for _, o := range s.View.Entries {
			if o.ID == id || o.Proposed || o.Type != e.Type || nameless(o.Title) || !ok(o.ID) {
				continue
			}
			for i, w := range split(o.Title) {
				if e.Type != "character" { // Harbour Street is one name
					w.text = o.Title
				} else if titles[w.lower] {
					continue
				}
				if e.Type != "character" && i > 0 || slices.Contains(out, w.text) {
					continue
				}
				out = append(out, w.text)
			}
		}
		return out
	}
	var out []NameStyle
	for _, o := range s.View.Entries {
		if o.ID == id || o.Proposed || o.Type != "society" && o.Type != "place" {
			continue
		}
		st := NameStyle{ID: o.ID, near: slices.Contains(near[id], o.ID), Names: take(func(x string) bool { return slices.Contains(near[x], o.ID) })}
		for _, f := range o.Shown {
			if f.ID == "speech_and_names" {
				st.Sounds = f.Text
			}
		}
		r := s.ref(o.ID)
		st.Label = "Near " + o.Title
		if o.Type == "society" {
			st.Label = "Of " + o.Title
		}
		st.Label = strings.TrimSpace(r.Icon + " " + st.Label)
		if len(st.Names) > 1 || st.Sounds != "" {
			out = append(out, st)
		}
	}
	slices.SortStableFunc(out, func(a, b NameStyle) int { return btoi(b.near) - btoi(a.near) })
	r := s.ref(id)
	if all := take(func(string) bool { return true }); len(all) > 0 {
		out = append(out, NameStyle{ID: "all", Label: strings.TrimSpace(r.Icon + " All " + strings.ToLower(r.Kind) + " there are"), Names: all})
	}
	return append(out, NameStyle{ID: StyleTyped, Label: "✍️ Names I type", Names: []string{}})
}

// style is the one asked for, else the nearest with names enough.
func (s *Story) style(a NamesArgs, styles []NameStyle) NameStyle {
	i := slices.IndexFunc(styles, func(st NameStyle) bool { return st.ID == a.From })
	if i < 0 {
		i = slices.IndexFunc(styles, func(st NameStyle) bool { return (st.near || st.ID == "all") && len(st.Names) > 2 })
	}
	if i < 0 {
		i = len(styles) - 1
	}
	st := styles[i]
	if st.ID == StyleTyped {
		st.Names = []string{}
		for _, n := range strings.FieldsFunc(a.Like, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
			if n = clean(n, 80); n != "" && len(st.Names) < 60 {
				st.Names = append(st.Names, n)
			}
		}
	}
	return st
}

// NamesView is names for an entry; false when there is none.
func (s *Story) NamesView(a NamesArgs, record map[string]any) (NamesView, bool) {
	i, ok := s.entry[a.Entry]
	if !ok {
		return NamesView{}, false
	}
	e := s.View.Entries[i]
	v := NamesView{Project: s.Project, Write: s.View.Write, Entry: s.ref(a.Entry), Nameless: nameless(e.Title), Made: []Candidate{}, Asked: Asked{Names: []Candidate{}}}
	if len(e.Names) > 1 {
		v.Aliases = strings.Join(e.Names[1:], ", ")
	}
	v.Styles = s.styles(a.Entry)
	st := s.style(a, v.Styles)
	v.From, v.Sounds = st.ID, st.Sounds
	for i := range v.Styles { // enough to tell what they are like
		v.Styles[i].Names = v.Styles[i].Names[:min(6, len(v.Styles[i].Names))]
	}

	var avoid []string
	for _, o := range s.View.Entries {
		if o.ID != a.Entry {
			avoid = append(avoid, o.Names...)
			for _, w := range split(o.Title) {
				if capital(w.text) && !titles[w.lower] {
					avoid = append(avoid, w.text)
				}
			}
		}
	}
	others := s.others()
	for w := range others {
		avoid = append(avoid, w)
	}
	made := naming.Make(naming.Args{Like: st.Names, Count: howMany * 2, Seed: a.Seed, Avoid: avoid})
	v.Short = len(made) == 0
	raw, _ := json.Marshal(record["asked"])
	_ = json.Unmarshal(raw, &v.Asked)
	raw, _ = json.Marshal(record["looked"])
	_ = json.Unmarshal(raw, &v.Looked)

	own := clean(a.Check, 120)
	look := []string{own}
	for _, m := range made {
		look = append(look, m.Name)
	}
	for _, m := range v.Asked.Names {
		look = append(look, m.Name)
	}
	written := s.written(look)
	for _, m := range made {
		if _, is := written[strings.ToLower(m.Name)]; !is && len(v.Made) < howMany {
			v.Made = append(v.Made, Candidate{Name: m.Name, Why: m.Why, Marks: s.marks(a.Entry, m.Name, written, others)})
		}
	}
	names := v.Asked.Names
	v.Asked.Names = []Candidate{}
	for _, c := range names {
		if c.Name = clean(c.Name, 120); c.Name != "" && len(v.Asked.Names) < howMany {
			c.Why, c.Marks = clean(c.Why, 300), s.marks(a.Entry, c.Name, written, others)
			v.Asked.Names = append(v.Asked.Names, c)
		}
	}
	if own != "" {
		v.Check = &Candidate{Name: own, Marks: s.marks(a.Entry, own, written, others)}
	}
	return v, true
}

// written says which of some names a text of the story has already, and in
// which scene first, by the name in small letters.
func (s *Story) written(names []string) map[string]int {
	by := map[string][][]string{}
	for _, n := range names {
		var ws []string
		for _, w := range split(n) {
			ws = append(ws, w.lower)
		}
		if len(ws) > 0 {
			by[ws[0]] = append(by[ws[0]], ws)
		}
	}
	out := map[string]int{}
	for i, sc := range s.Scenes {
		words := sc.text.words
		for at, w := range words {
			for _, ws := range by[w.lower] {
				if !capital(w.text) || at+len(ws) > len(words) || !slices.EqualFunc(ws, words[at:at+len(ws)], func(a string, b word) bool { return a == b.lower }) {
					continue
				}
				if key := strings.Join(ws, " "); !has(out, key) {
					out[key] = i
				}
			}
		}
	}
	return out
}

func has(m map[string]int, k string) bool { _, is := m[k]; return is }

// others are the names the text has that the story bible does not, and the
// scene each is in first: words with a capital inside a sentence that are
// written so everywhere and are no part of an entry's name.
func (s *Story) others() map[string]int {
	known := map[string]bool{}
	for _, e := range s.View.Entries {
		for _, n := range e.Names {
			for _, w := range split(n) {
				known[w.lower] = true
			}
		}
	}
	out := map[string]int{}
	for i, sc := range s.Scenes {
		for _, w := range sc.text.words {
			if len([]rune(w.text)) >= 4 && !w.starts && capital(w.text) && !titles[w.lower] && !known[w.lower] && !s.finder.texts[w.lower] && !has(out, w.text) {
				out[w.text] = i
			}
		}
	}
	return out
}

// marks are what is to be known of a name for an entry.
func (s *Story) marks(entry, name string, written, others map[string]int) []Mark {
	out := []Mark{}
	add := func(kind, format string, a ...any) {
		out = append(out, Mark{Kind: kind, Text: fmt.Sprintf(format, a...)})
	}
	mine := split(name)
	used := false
	alike := map[string]bool{}
	for _, e := range s.View.Entries {
		for _, n := range e.Names {
			if strings.EqualFold(n, name) && e.ID != entry {
				used = true
				add("used", "%s is called that", e.Title)
				break
			}
		}
		if e.ID == entry || used {
			continue
		}
		for _, n := range e.Names {
			if nameless(n) || alike[e.Title] {
				continue
			}
			why := text.Alike(name, n)
			for _, a := range mine {
				for _, b := range split(n) {
					if why == "" && capital(a.text) && capital(b.text) && !titles[a.lower] && !titles[b.lower] {
						why = text.Alike(a.text, b.text)
					}
				}
			}
			if why != "" {
				alike[e.Title] = true
				add("alike", "Easy to mix up with %s: %s", n, why)
			}
		}
	}
	for _, n := range slices.Sorted(maps.Keys(others)) {
		for _, w := range mine {
			if why := text.Alike(w.text, n); why != "" && capital(w.text) && !titles[w.lower] {
				add("alike", "Easy to mix up with %s, in “%s”: %s", n, s.sceneRef(s.Scenes[others[n]].ID).Label, why)
			}
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	var ws []string
	for _, w := range mine {
		ws = append(ws, w.lower)
	}
	if i, is := written[strings.Join(ws, " ")]; is && !used && !slices.ContainsFunc(s.View.Entries[s.entry[entry]].Names, func(n string) bool { return strings.EqualFold(n, name) }) {
		add("text", "Already in the text, in “%s”", s.sceneRef(s.Scenes[i].ID).Label)
	}
	if why := naming.Hard(name); why != "" {
		add("hard", "Hard to say aloud: %s", why)
	}
	return out
}

// NamingID is the id of the record that keeps what was asked for an entry.
func NamingID(project, entry string) string { return project + "_" + entry }

// asked is what a model gave for an entry and what the web has. It is read
// as the app, for whoever may read the bible.
func asked(args features.ServiceArgs, d Deps, project, entry string) map[string]any {
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, manuscript.AppID)}
	got, err := find(svc, d.Docs.Records, data.Query{Entity: manuscript.EntityNaming, Filter: oneOf("_id", []string{NamingID(project, entry)})})
	if err != nil || len(got) == 0 {
		return nil
	}
	return got[0]
}

// Brief is what a model is told of an entry to name it.
type Brief struct {
	Project string   `json:"project"`
	Kind    string   `json:"kind"`
	Called  string   `json:"called"`
	About   string   `json:"about"` // what the bible says of it
	Said    []string `json:"said"`  // the first few sentences that name it
	Near    string   `json:"near"`  // the people or region whose names it is to be like
	Sounds  string   `json:"sounds"`
	Like    []string `json:"like"`
	Taken   []string `json:"taken"`
	World   []string `json:"world"`
}

func (s *Story) brief(a NamesArgs) (Brief, bool) {
	i, ok := s.entry[a.Entry]
	if !ok {
		return Brief{}, false
	}
	e := s.View.Entries[i]
	st := s.style(a, s.styles(a.Entry))
	b := Brief{Project: s.Project, Kind: s.ref(a.Entry).Kind, Called: e.Title, Sounds: st.Sounds, Like: st.Names[:min(40, len(st.Names))], Taken: []string{}, World: []string{}}
	if _, is := s.entry[st.ID]; is {
		b.Near = s.checkEntry(st.ID, false, 1500).Text
	}
	b.About = cmp.Or(s.checkEntry(a.Entry, true, 3000).Text, "nothing yet")
	b.Said = []string{}
	s.naming(a.Entry, func(text string, _ int) bool {
		b.Said = append(b.Said, clean(text, 400))
		return len(b.Said) < 6
	})
	for _, o := range s.View.Entries {
		if o.ID != a.Entry && chronicle.Met(o.Type) && len(b.Taken) < 300 {
			b.Taken = append(b.Taken, o.Title)
		}
		if isRule(o.Type) && !o.Proposed && len(b.World) < 20 {
			b.World = append(b.World, o.Title+": "+s.checkEntry(o.ID, false, 400).Text)
		}
	}
	return b, true
}

func contributeNaming(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NameBriefID, Source: manuscript.AppID, Order: 1424}, Title: "Name brief", Category: "Writing",
		Description: "Gathers what a model needs to suggest names for one entry of a story bible, as the run's principal: what the bible says of it, the first sentences that speak of it, the people or region whose names it should sound like with how the author says they sound and names they have, the names already taken, and the rules of the world.",
		Example:     "Name brief of the place the harbour, for a model that is asked for a dozen names",
		Tags:        []string{"book", "names", "world building", "story bible", "places", "characters"},
		Sample:      cognition.Values{"found": true, "brief": map[string]any{"project": "0N3K", "kind": "Places", "called": "the harbour", "about": "Where the boats come in.", "said": []any{"Ada came to the harbour."}, "near": "", "sounds": "", "like": []any{"Tolland"}, "taken": []any{"Tolland"}, "world": []any{}}, "off": []any{}, "message": ""},
		External:    true,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("entry", "Entry", "string", "The entry, by id"),
			{ID: "from", Name: "Like whose", Type: "string", Optional: true, Description: "Whose names it should sound like: a society's or place's entry id, all, or typed; the nearest when empty"},
			{ID: "like", Name: "Like these", Type: "string", Optional: true, Description: "Names to sound like, with commas between, when Like whose is typed"},
		}, Out: []cognition.Pin{
			cognition.DataPin("found", "Found", "bool", "Whether there is such an entry they may read"),
			cognition.DataPin("brief", "Brief", "json", "{project, kind, called, about, said: [sentence], near, sounds, like: [name], taken: [name], world: [rule]}"),
			cognition.DataPin("off", "Switched off", "json", "Names taken by entries that are switched off for AI in the workspace this was asked for in: [name]. Leave them out of the answer, and never tell them to the model"),
			cognition.DataPin("message", "Message", "string", "Why there is no brief, when the entry itself is switched off there"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			str := func(pin string) string { s, _ := cognition.Get[string](in, pin); return s }
			entry := str("entry")
			s, err := storyIn(x.ServiceArgs, deps(), "", "", entry, ForAI)
			if err != nil {
				return nil, "", err
			}
			if s == nil {
				message := ""
				if of := projectOfEntry(x.ServiceArgs, deps(), entry); of != "" {
					if err := chronicle.PageOff(x.ServiceArgs, of); err != nil {
						message = "No names were made: " + err.Error() + "."
					}
				}
				return cognition.Values{"found": false, "brief": nil, "off": []any{}, "message": message}, "", nil
			}
			b, ok := s.brief(NamesArgs{Entry: entry, From: str("from"), Like: str("like")})
			message := ""
			if s.off[entry] {
				message = "It is switched off for AI in this workspace. Check it in the Context view to ask about it here."
			}
			brief, err := asJSON(b)
			return cognition.Values{"found": ok, "brief": brief, "off": s.names(), "message": message}, "", err
		},
	})
}
