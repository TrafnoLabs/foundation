package story

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	docstools "github.com/SgtFlame/foundation/backend/features/docs/tools"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// What a check may leave on a scene, at most.
const (
	maxFindings = 40
	maxFacts    = 12
	maxHappens  = 700
	maxQuote    = 260 // of a quote or a fact, in characters
	maxMessage  = 700
)

// Answer is what a model says of a scene, to be believed only as far as its
// quotes are there.
type Answer struct {
	Happens  string   `json:"happens"`
	Facts    []Fact   `json:"facts"` // about whom by the entries' short names
	Dies     []string `json:"dies"`  // by the same
	Alive    []string `json:"alive"`
	Shows    []string `json:"shows"` // by the canon facts' short names
	Findings []struct {
		Kind    string `json:"kind"`
		Quote   string `json:"quote"`
		Against string `json:"against"` // what it disagrees with, by its short name, or here
		Other   string `json:"other"`   // the words there, for here
		Message string `json:"message"`
		Sure    string `json:"sure"` // plain, likely or ask
		Dead    string `json:"dead"`
		Now     string `json:"now"`
	} `json:"findings"`
}

// Own is what a check that is a graph of its own found.
type Own struct {
	Check    string // its graph's id
	Findings []docstools.Finding
}

// checksOf are the checks of a story's writing project: the instructions of
// those put to the model together, and the graphs that run alone.
func checksOf(args features.ServiceArgs, d Deps, project string) (together, alone []string, about map[string]any) {
	p, _, ok, _ := d.Docs.WritingContext(args, project)
	if ok {
		about = map[string]any{"name": p.Name, "kind": p.Kind, "tense": p.Tense, "pointOfView": p.PointOfView, "styleNote": p.StyleNote, "hardness": p.Hardness}
	}
	for _, id := range docstools.CheckIDs(p) {
		i := slices.IndexFunc(docstools.ContinuityChecks, func(c docstools.ContinuityCheck) bool { return c.ID == id })
		if i < 0 || docstools.ContinuityChecks[i].Own != nil {
			alone = append(alone, id)
			continue
		}
		c := docstools.ContinuityChecks[i]
		together = append(together, c.Name+" ("+checkKind(id)+"): "+strings.ReplaceAll(c.Instructions, "Look only at", "Look at"))
	}
	return together, alone, about
}

// checkKind is the kind of what one of the built-in checks finds.
func checkKind(id string) string {
	return strings.ToLower(strings.TrimPrefix(id, "docsCheck"))
}

// inText is a quote as the text has it, whatever its spaces, case and
// quotation marks; empty when it is not there.
func inText(in, quote string) string {
	quote = strings.TrimSpace(quote)
	if quote == "" {
		return ""
	}
	if strings.Contains(in, quote) {
		return quote
	}
	for _, q := range []string{quote, strings.Trim(quote, "\"'“”‘’…. ")} {
		if a := text.Resolve(in, q, nil, ""); a.Found && a.Score == 1 {
			return string([]rune(in)[a.Start:a.End])
		}
	}
	return ""
}

func clean(s string, most int) string {
	return cut(strings.Join(strings.Fields(s), " "), most)
}

// Settle is what a check leaves on scene i: the model's answer without what
// is not so. A finding whose words are not in the scene, that names nothing
// it was shown, or that the author has said is meant, is dropped.
func (s *Story) Settle(i int, in CheckInput, a Answer, own []Own) Check {
	sc := s.Scenes[i]
	out := Check{Hash: in.Hash(), Text: hashOf(in.Text), Happens: clean(a.Happens, maxHappens), Facts: []Fact{}, Dies: []string{}, Alive: []string{}, Shows: []string{}, Given: []string{}, Findings: []Finding{}, Skipped: []string{}}
	entries := map[string]string{}
	for _, list := range [][]CheckEntry{in.Entries, in.Rules, in.Societies} {
		for _, e := range list {
			entries[e.Ref] = e.ID
		}
	}
	ref := func(r string) string { return strings.Trim(strings.TrimSpace(r), "[]()") }
	people := func(refs []string) []string {
		list := []string{}
		for _, r := range refs {
			if id := entries[ref(r)]; id != "" && !slices.Contains(list, id) && s.typeOf(id) == "character" {
				list = append(list, id)
			}
		}
		return list
	}
	for _, f := range a.Facts {
		q := inText(in.Text, f.Quote)
		if q == "" || strings.TrimSpace(f.Fact) == "" || len(out.Facts) >= maxFacts {
			continue
		}
		x := Fact{Fact: clean(f.Fact, maxQuote), Quote: cut(q, maxQuote), About: []string{}, Kind: f.Kind, Says: clean(f.Says, 80), Past: f.Past}
		if FactKinds[x.Kind] == "" {
			x.Kind = ByThen // the least it can be held to
		}
		for _, r := range f.About {
			if id := entries[ref(r)]; id != "" && !slices.Contains(x.About, id) {
				x.About = append(x.About, id)
			}
		}
		x.ID = hashOf(strings.ToLower(x.Quote + "|" + x.Fact))[:10]
		out.Facts = append(out.Facts, x)
	}
	out.Dies, out.Alive = people(a.Dies), people(a.Alive)
	for _, r := range a.Shows {
		if n := slices.IndexFunc(in.Canon, func(c CanonFact) bool { return c.Ref == ref(r) && c.Past }); n >= 0 {
			if key := in.Canon[n].Scene + ":" + in.Canon[n].Fact; !slices.Contains(out.Shows, key) {
				out.Shows = append(out.Shows, key)
			}
		}
	}
	for _, e := range in.Entries {
		if e.Here {
			out.Given = append(out.Given, e.ID)
		}
	}
	// The notes are of the text alone: while it is as it was, so are they,
	// so that a change to the bible does not have every later scene read
	// again for a sentence put another way
	if old := sc.Check; old != nil && old.Given != nil && old.Text == out.Text && old.Happens != "" {
		out.Happens, out.Facts, out.Dies = old.Happens, append([]Fact{}, old.Facts...), append([]string{}, old.Dies...)
		for _, id := range old.Alive {
			if !slices.Contains(out.Alive, id) {
				out.Alive = append(out.Alive, id)
			}
		}
	} else if old != nil {
		out.Facts = keepFacts(old.Facts, out.Facts, in.Text)
	}

	var meant []Finding // here
	if sc.Check != nil {
		for _, f := range sc.Check.Findings {
			if f.State == Meant && inText(in.Text, f.Quote) != "" {
				meant = append(meant, f)
				out.Findings = append(out.Findings, f)
			}
		}
	}
	keep := func(f Finding) {
		if f.Quote = inText(in.Text, f.Quote); f.Quote == "" || f.Message == "" || len(out.Findings) >= maxFindings || s.settled(sc.ID, meant, f) {
			return
		}
		f.Quote, f.Message, f.State = cut(f.Quote, maxQuote), clean(f.Message, maxMessage), Open
		if at, is := s.scene[f.Scene]; is && s.Scenes[at].Book != sc.Book {
			f.Other, f.Message = "", "" // that book is not for all who read this one
		}
		f.ID = hashOf(strings.ToLower(f.Kind + "|" + f.Quote + "|" + f.Entry + "|" + f.Scene + "|" + f.Fact))[:12]
		if !slices.ContainsFunc(out.Findings, func(o Finding) bool {
			return o.ID == f.ID || o.Quote == f.Quote && (o.Entry == f.Entry && o.Scene == f.Scene && o.Fact == f.Fact)
		}) {
			out.Findings = append(out.Findings, f)
		}
	}
	for _, m := range a.Findings {
		f := Finding{Kind: strings.TrimSpace(m.Kind), Quote: m.Quote, Message: m.Message, Severity: Likely}
		if Kinds[f.Kind] == "" {
			f.Kind = "other"
		}
		switch m.Sure {
		case "plain":
			f.Severity = Plain
		case "ask":
			f.Severity = Question
		}
		against := ref(m.Against)
		note, fact, _ := strings.Cut(against, ".")
		if at := slices.IndexFunc(in.Before, func(n CheckNote) bool { return n.Ref == note }); at >= 0 {
			n := in.Before[at]
			f.Scene = n.ID
			if k := slices.IndexFunc(n.Facts, func(x NoteFact) bool { return x.Ref == note+"."+fact }); k >= 0 {
				f.Other, f.Fact = n.Facts[k].Quote, n.Facts[k].ID
			}
		} else if at := slices.IndexFunc(in.Canon, func(c CanonFact) bool { return c.Ref == against }); at >= 0 {
			c := in.Canon[at]
			f.Scene, f.Fact = c.Scene, c.Fact
			switch {
			case c.Says != "":
				f.Severity = Question // somebody says so, and may be wrong
			case c.Kind == ByThen && f.Severity == Plain:
				f.Severity = Likely // it may have come about since
			}
		} else if id := entries[against]; id != "" {
			f.Entry = id
		} else if strings.EqualFold(against, "here") {
			if f.Other = cut(inText(in.Text, m.Other), maxQuote); f.Other == "" {
				continue // two places in the scene, and one is not there
			}
			f.Scene = sc.ID
		} else if f.Kind != KindRebirth {
			continue
		}
		switch f.Kind {
		case KindRebirth:
			f.Dead, f.Now = entries[ref(m.Dead)], entries[ref(m.Now)]
			if f.Dead == "" || f.Dead == f.Now || s.sameSoul(f.Dead, f.Now) {
				continue // no telling who, or a life the bible has
			}
			f.Entry, f.Severity = f.Dead, Question
			if in.StayDead {
				f.Severity = Plain
			}
		case "society", "history":
			if f.Severity == Plain && (f.Kind == "history" || s.typeOf(f.Entry) != typeSociety) {
				f.Severity = Question // people break customs, and a model misremembers
			}
		}
		keep(f)
	}
	for _, o := range own {
		for _, x := range o.Findings {
			f := Finding{Kind: o.Check, Quote: x.Quote, Message: x.Message, Severity: Likely}
			if x.Severity == Plain {
				f.Severity = Plain
			}
			if at := slices.IndexFunc(s.View.Entries, func(e chronicleservice.EntryView) bool {
				return !e.Proposed && strings.EqualFold(e.Title, strings.TrimSpace(x.Entry))
			}); at >= 0 {
				f.Entry = s.View.Entries[at].ID
			}
			keep(f)
		}
	}
	return out
}

// sameSoul says whether two entries are lives of one person.
func (s *Story) sameSoul(a, b string) bool {
	return b != "" && slices.ContainsFunc(s.Lives(a), func(l Life) bool { return l.ID == b })
}

// settled says whether there is no more to ask about something: the author
// has said that these words of this scene are meant, or the same two people
// were asked about in another scene.
func (s *Story) settled(scene string, meant []Finding, f Finding) bool {
	quote := strings.ToLower(f.Quote)
	for _, m := range meant {
		q := strings.ToLower(m.Quote)
		if (strings.Contains(q, quote) || strings.Contains(quote, q)) && (m.Kind == f.Kind && m.Fact == f.Fact || m.Entry == f.Entry && m.Scene == f.Scene && m.Fact == f.Fact) {
			return true
		}
	}
	if f.Kind != KindRebirth {
		return false
	}
	for _, sc := range s.Scenes {
		if sc.Check != nil && slices.ContainsFunc(sc.Check.Findings, func(m Finding) bool {
			return (m.State == Meant || sc.ID != scene) && m.Kind == KindRebirth && m.Dead == f.Dead && m.Now == f.Now
		}) {
			return true
		}
	}
	return false
}

// FindingsView is what checks found in a story.
type FindingsView struct {
	Project  string        `json:"project"`
	Story    string        `json:"story"`
	Write    bool          `json:"write"`
	Books    []BookCheck   `json:"books"`
	Findings []FindingView `json:"findings"` // as the scenes are read
	Notices  []Notice      `json:"notices"`
	Open     int           `json:"open"` // findings and notices
	// Run is what a check of the page asked about would read
	Run Estimate `json:"run"`
}

// BookCheck is a book, and how far a check of it is.
type BookCheck struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Check any    `json:"check"`
	Open  int    `json:"open"`
}

// Estimate is about what a check would read, before it is asked for.
type Estimate struct {
	Page   string  `json:"page"`
	Scenes int     `json:"scenes"` // with a text
	Read   int     `json:"read"`   // new or changed since their last check
	Canon  int     `json:"canon"`  // of settled books, read first for what they say
	Calls  int     `json:"calls"`
	Tokens int     `json:"tokens"`
	USD    float64 `json:"usd"` // 0 when there is no telling
}

// FindingView is a finding with what it names.
type FindingView struct {
	Key string `json:"key"`
	Finding
	Label   string    `json:"label"` // its kind
	State   string    `json:"state"` // open, meant or fixed
	In      SceneRef  `json:"in"`
	Book    string    `json:"book"` // by id
	Against *Ref      `json:"against"`
	At      *SceneRef `json:"at"`
	Was     *Ref      `json:"was"`
	Is      *Ref      `json:"is"`
	// Settled is the settled book it is held to, by title; Both says that
	// its own is settled too, so there is no telling which is wrong
	Settled string `json:"settled"`
	Both    bool   `json:"both"`
}

// Notice is something to look at that takes no model to see.
type Notice struct {
	Key     string    `json:"key"`
	Kind    string    `json:"kind"` // names, life, tie, early, death, places or travel
	Message string    `json:"message"`
	Who     []Ref     `json:"who"`
	In      *SceneRef `json:"in"`
	State   string    `json:"state"` // open or meant
	// Of a death: whether it cannot be or only the author can tell, where
	// they are alive, and what is told there of their past
	Severity string    `json:"severity"`
	At       *SceneRef `json:"at"`
	Says     []string  `json:"says"`
}

// FindingsView is what is found in the story, and what checking a page of
// it would take of what a model is given of it (given, from ForAI).
func (s *Story) FindingsView(given *Story, page string, checks, alone []string, price func(in, out int) float64) FindingsView {
	v := FindingsView{Project: s.Project, Story: s.Title, Write: s.View.Write, Books: []BookCheck{}, Findings: []FindingView{}, Notices: s.notices()}
	open := map[int]int{}
	for i, sc := range s.Scenes {
		if sc.Check == nil || len(sc.Check.Findings) == 0 {
			continue
		}
		words := plain(sc.file)
		for _, f := range sc.Check.Findings {
			x := FindingView{Key: sc.ID + "_" + f.ID, Finding: f, Label: cmp.Or(Kinds[f.Kind], strings.TrimPrefix(f.Kind, "docsCheck")), State: cmp.Or(f.State, Open), In: *s.sceneRef(sc.ID), Book: s.Books[sc.Book].ID}
			if x.State == Open && (inText(words, f.Quote) == "" || f.Kind == KindRebirth && s.sameSoul(f.Dead, f.Now)) {
				x.State = Fixed
			}
			if f.Entry != "" {
				x.Against = s.known(f.Entry)
			}
			if at, is := s.scene[f.Scene]; f.Scene != "" && f.Scene != sc.ID {
				x.At = s.sceneRef(f.Scene)
				if is && s.Scenes[at].Book != sc.Book {
					s.across(&x, i, at)
				} else if !is && f.Message == "" {
					continue // of a book this reader has not got
				}
			}
			if f.Dead != "" {
				x.Was = s.known(f.Dead)
			}
			if f.Now != "" {
				x.Is = s.known(f.Now)
			}
			if x.State == Open {
				v.Open++
				open[s.Scenes[i].Book]++
			}
			v.Findings = append(v.Findings, x)
		}
	}
	for _, n := range v.Notices {
		if n.State == Open {
			v.Open++
		}
	}
	for i, b := range s.Books {
		v.Books = append(v.Books, BookCheck{ID: b.ID, Title: b.Title, Check: b.Checked, Open: open[i]})
	}
	if page == "" || page == s.Project && !slices.ContainsFunc(s.Books, func(b Book) bool { return b.ID == page }) {
		if len(s.Books) == 0 {
			return v
		}
		page = s.Books[0].ID
	}
	v.Run = given.estimate(page, checks, alone, price)
	return v
}

// across says of a finding against another book what that book says, which
// is not kept with it: x is of scene i, and at the other book's.
func (s *Story) across(x *FindingView, i, at int) {
	mine, theirs := s.Books[s.Scenes[i].Book], s.Books[s.Scenes[at].Book]
	if theirs.Settled {
		x.Settled, x.Both = theirs.Title, mine.Settled
	}
	f, is := s.fact(x.Scene, x.Fact)
	switch {
	case is:
		x.Other, x.Message = f.Quote, fmt.Sprintf("In “%s”: %s", theirs.Title, said(f))
	case x.Fact != "":
		x.Message = "What it did not agree with is no longer said"
	default:
		x.Message = fmt.Sprintf("It does not agree with what happens in “%s”", x.At.Label)
		if c := s.Scenes[at].Check; c != nil && c.Happens != "" {
			x.Message += ": " + c.Happens
		}
	}
	// Struck out, rewritten there, or no longer the book to go by
	if x.State == Open && (x.Fact != "" && (!is || f.State == Struck || inText(plain(s.Scenes[at].file), f.Quote) == "") || mine.Settled && !theirs.Settled) {
		x.State = Fixed
	}
}

func (s *Story) known(id string) *Ref {
	if _, is := s.entry[id]; !is {
		return nil
	}
	r := s.ref(id)
	return &r
}

// What a call takes besides what the scene is given, and what it answers,
// in tokens: about what was seen of the prompt and of answers.
const (
	askTokens    = 1_600
	answerTokens = 1_100
	perToken     = 4 // characters
)

func (s *Story) estimate(page string, checks, alone []string, price func(in, out int) float64) Estimate {
	e := Estimate{Page: page}
	in, out := 0, 0
	list, first := s.toRead(page)
	for n, i := range list {
		if n < first && s.noted(i) {
			continue
		}
		c := s.CheckInput(i, checks)
		if n < first {
			e.Canon++
		} else {
			e.Scenes++
			if s.checked(i, c) {
				continue
			}
			e.Read++
		}
		raw, _ := json.Marshal(c)
		in += askTokens + len(raw)/perToken
		out += answerTokens
		for range alone {
			in += askTokens/2 + (len(c.Text)+checkBible/2)/perToken
			out += answerTokens / 2
		}
	}
	e.Calls = (e.Read + e.Canon) * (1 + len(alone))
	e.Tokens = in + out
	if price != nil {
		e.USD = price(in, out)
	}
	return e
}

// checked says whether a scene and all it is held to are as they were when
// it was last checked.
func (s *Story) checked(i int, in CheckInput) bool {
	c := s.Scenes[i].Check
	return c != nil && c.Hash == in.Hash()
}

// notices are what can be seen without a model: names too alike, a life in
// a scene before it began, and a tie that ends before it begins.
func (s *Story) notices() []Notice {
	out := []Notice{}
	meant := map[string]bool{}
	for _, b := range s.Books {
		for _, k := range b.Notices {
			meant[k] = true
		}
	}
	put := func(n Notice, key string, who ...string) {
		n.Key, n.State, n.Who = n.Kind+"-"+key, Open, []Ref{}
		for _, id := range who {
			n.Who = append(n.Who, s.ref(id))
		}
		if meant[n.Key] {
			n.State = Meant
		}
		out = append(out, n)
	}
	add := func(kind, key, message string, in *SceneRef, who ...string) {
		put(Notice{Kind: kind, Message: message, In: in}, key, who...)
	}
	s.deaths(put)
	s.whereabouts(put)
	var names []string
	by := map[string]string{}
	for _, e := range s.View.Entries {
		if !e.Proposed && chronicle.Met(e.Type) && by[e.Title] == "" {
			by[e.Title] = e.ID
			names = append(names, e.Title)
		}
	}
	for _, p := range text.SimilarNames(names) {
		a, b := by[p.A], by[p.B]
		if a == "" || b == "" || s.sameSoul(a, b) || s.typeOf(a) != s.typeOf(b) {
			continue
		}
		ids := []string{a, b}
		slices.Sort(ids)
		add("names", ids[0]+"-"+ids[1], fmt.Sprintf("%s and %s are easy to mix up: %s", p.A, p.B, p.Why), nil, a, b)
	}
	for _, l := range s.View.Links {
		if s.proposed(l.From) || s.proposed(l.To) {
			continue
		}
		b, hasBegin := s.scene[l.Begins]
		e, hasEnd := s.scene[l.Ends]
		if hasBegin && hasEnd {
			switch {
			case l.Kind == chronicle.LinkReborn && s.Scenes[b].When < s.Scenes[e].When:
				add("life", l.ID, fmt.Sprintf("%s begins a new life as %s before the old one ends", l.FromTitle, l.ToTitle), s.sceneRef(l.Begins), l.From, l.To)
			case l.Kind != chronicle.LinkReborn && s.Scenes[e].When < s.Scenes[b].When:
				add("tie", l.ID, fmt.Sprintf("“%s %s %s” ends before it begins", l.FromTitle, l.Kind, l.ToTitle), s.sceneRef(l.Begins), l.From, l.To)
			}
		}
		if !hasBegin || l.Kind != chronicle.LinkReborn {
			continue
		}
		// The first scene, as things happen, that has a life not begun yet
		early := -1
		for i, sc := range s.Scenes {
			if sc.When < s.Scenes[b].When && (early < 0 || sc.When < s.Scenes[early].When) && slices.ContainsFunc(sc.Who, func(w Present) bool { return w.Entry == l.To }) {
				early = i
			}
		}
		if early >= 0 {
			add("early", l.To, fmt.Sprintf("%s is here before that life begins, in “%s”", l.ToTitle, s.sceneRef(l.Begins).Label), s.sceneRef(s.Scenes[early].ID), l.To)
		}
	}
	return out
}
