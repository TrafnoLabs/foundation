package story

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
)

// QuestionsQuery is the questions that build a world (forge 81b-4).
const QuestionsQuery = "story.questions"

//go:embed questions.json
var questionsFile []byte

// WorldQuestion helps an author think a place, a people or their world through.
// They are fixed and asked without a model.
type WorldQuestion struct {
	ID    string   `json:"id"`
	Of    string   `json:"of"`   // place, society or world
	Real  bool     `json:"real"` // only of a society that is real or based on one
	Title string   `json:"title"`
	Ask   string   `json:"ask"`
	Field string   `json:"field"` // the entry's field the answer goes in; its notes when empty
	Words []string `json:"words"` // a passage about it with one of these may answer it
}

// Questions are all there are, in the order they are asked.
var Questions = func() []WorldQuestion {
	var out []WorldQuestion
	if err := json.Unmarshal(questionsFile, &out); err != nil {
		panic(err)
	}
	return out
}()

// QuestionsArgs say what is asked about.
type QuestionsArgs struct {
	Entry string   // a place or society; the whole world when empty
	Skip  []string // questions to pass over, by id
	Again []string // those to ask though the books may answer them
}

// QuestionsView is one question to answer, with those answered.
type QuestionsView struct {
	Project  string     `json:"project"`
	Write    bool       `json:"write"`
	Entry    string     `json:"entry"`
	Has      bool       `json:"has"`  // the bible has a kind for what an answer makes
	Ask      *AskView   `json:"ask"`  // nil when none is left
	Left     int        `json:"left"` // with this one
	Of       int        `json:"of"`
	Skipped  int        `json:"skipped"`
	Answered []Answered `json:"answered"` // those the author answered
	Told     []Answered `json:"told"`     // those the books seem to
}

// AskView is a question as it is asked, with where its answer goes.
type AskView struct {
	ID    string `json:"id"`
	Ask   string `json:"ask"`
	Field string `json:"field"`
	Title string `json:"title"` // of the rule of the world it makes
	Notes string `json:"notes"` // the entry's notes, for the answer to be added to
}

// Answered is a question with its answer or with a passage that may be one.
type Answered struct {
	ID    string    `json:"id"`
	Ask   string    `json:"ask"`
	Text  string    `json:"text"`
	Scene *SceneRef `json:"scene"`
	Rule  string    `json:"rule"` // the rule of the world it is in, by id
}

// QuestionsView is the next question about a place, a society or the world;
// false for an entry that is not there or that none are asked about.
func (s *Story) QuestionsView(a QuestionsArgs) (QuestionsView, bool) {
	v := QuestionsView{Project: s.Project, Write: s.View.Write, Entry: a.Entry, Answered: []Answered{}, Told: []Answered{}}
	v.Has = a.Entry != "" || slices.ContainsFunc(s.View.Types, func(t chronicleservice.TypeView) bool { return t.ID == chronicle.TypeWorldRule })
	of, notes, fields, model := "world", "", map[string]string{}, ""
	if a.Entry != "" {
		i, ok := s.entry[a.Entry]
		if !ok || s.View.Entries[i].Type != "place" && s.View.Entries[i].Type != typeSociety {
			return v, false
		}
		of, notes = s.View.Entries[i].Type, s.Bible.Entries[i].FullSummary
		var raw map[string]any
		_ = json.Unmarshal(s.View.Entries[i].Fields, &raw)
		for id, x := range raw {
			fields[id] = strings.TrimSpace(str(x))
		}
		if fields["real_or_not"] == "real" || fields["real_or_not"] == "based_on_a_real_one" {
			if model = fields["modelled_on"]; model == "" {
				model = s.View.Entries[i].Title
			}
		}
	}
	var told func(q WorldQuestion) *Answered
	for _, q := range Questions {
		if q.Of != of || q.Real && model == "" {
			continue
		}
		v.Of++
		q.Ask = strings.ReplaceAll(q.Ask, "{model}", model)
		x := Answered{ID: q.ID, Ask: q.Ask}
		if a.Entry != "" {
			if x.Text = fields[q.Field]; q.Field == "" {
				x.Text = answerIn(notes, q.Ask)
			}
		} else if i := slices.IndexFunc(s.View.Entries, func(e chronicleservice.EntryView) bool {
			return e.Type == chronicle.TypeWorldRule && !e.Proposed && strings.EqualFold(e.Title, q.Title)
		}); i >= 0 {
			x.Rule, x.Text = s.View.Entries[i].ID, s.View.Entries[i].Summary
			if x.Text == "" {
				x.Text = clean(s.Bible.Entries[i].FullSummary, 400)
			}
			if x.Text == "" {
				x.Text = clean(s.checkEntry(x.Rule, false, 400).Text, 400)
			}
		}
		if x.Text != "" || x.Rule != "" {
			v.Answered = append(v.Answered, x)
			continue
		}
		if !slices.Contains(a.Again, q.ID) {
			if told == nil {
				told = s.telling(a.Entry)
			}
			if t := told(q); t != nil {
				t.ID, t.Ask = q.ID, q.Ask
				v.Told = append(v.Told, *t)
				continue
			}
		}
		if slices.Contains(a.Skip, q.ID) {
			v.Skipped++
			continue
		}
		if v.Left++; v.Ask == nil {
			v.Ask = &AskView{ID: q.ID, Ask: q.Ask, Field: q.Field, Title: q.Title, Notes: notes}
		}
	}
	return v, true
}

// answerIn is what notes say under a question; empty when it is not there.
func answerIn(notes, ask string) string {
	_, after, ok := strings.Cut(notes, ask)
	if !ok {
		return ""
	}
	answer, _, _ := strings.Cut(strings.TrimSpace(after), "\n\n")
	return strings.TrimSpace(answer)
}

// telling finds the words of the books that may answer a question of an
// entry, or of the world when it is empty: what a check noted of it, or a
// sentence that names it, with one of the question's words.
func (s *Story) telling(entry string) func(q WorldQuestion) *Answered {
	type line struct {
		text  string
		scene int
		words map[string]bool
	}
	var lines []line
	for i, sc := range s.Scenes {
		if sc.Check != nil {
			for _, f := range sc.Check.Facts {
				if about := s.about(i, f); f.State != Struck && f.Quote != "" && (entry == "" && len(about) == 0 || entry != "" && slices.Contains(about, entry)) {
					lines = append(lines, line{f.Quote, i, lowerWords(f.Said() + " " + f.Quote)})
				}
			}
		}
	}
	if entry != "" {
		s.naming(entry, func(text string, scene int) bool {
			lines = append(lines, line{text, scene, lowerWords(text)})
			return true
		})
	}
	return func(q WorldQuestion) *Answered {
		for _, l := range lines {
			if slices.ContainsFunc(q.Words, func(w string) bool { return l.words[w] || l.words[w+"s"] }) {
				return &Answered{Text: clean(l.text, 400), Scene: s.sceneRef(s.Scenes[l.scene].ID)}
			}
		}
		return nil
	}
}

// naming gives each sentence that names an entry, with its scene, in the
// order they are read, until yield says that is enough.
func (s *Story) naming(entry string, yield func(text string, scene int) bool) {
	var names []string
	for _, n := range s.View.Entries[s.entry[entry]].Names {
		names = append(names, strings.ToLower(n))
	}
	for i := range s.Scenes {
		if !s.isIn(i, entry) {
			continue
		}
		for _, t := range sentences(plain(s.Scenes[i].file)) {
			low := strings.ToLower(t)
			if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(low, n) }) && !yield(t, i) {
				return
			}
		}
	}
}

func lowerWords(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range split(text) {
		out[w.lower] = true
	}
	return out
}

// sentences are a text's, near enough to quote one.
func sentences(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		from := 0
		for i := 0; i < len(line); i++ {
			if strings.IndexByte(".!?", line[i]) >= 0 && i+1 < len(line) && line[i+1] == ' ' {
				out, from = append(out, strings.TrimSpace(line[from:i+1])), i+1
			}
		}
		if s := strings.TrimSpace(line[from:]); s != "" {
			out = append(out, s)
		}
	}
	return out
}
