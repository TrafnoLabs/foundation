package story

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// PassageID is Story passage.
const PassageID = "manuscript.storyPassage"

// PassageLength is about how many characters one passage holds: a few
// chapters, so a model sees people come back, and a small part of any
// model's window.
const PassageLength = 30_000

// Known entry of a story bible, for whoever looks for new ones.
type KnownEntry struct {
	Title string   `json:"title"`
	Names []string `json:"names"`
	Type  string   `json:"type"`
}

func contributePassage(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PassageID, Source: manuscript.AppID, Order: 1420}, Title: "Story passage", Category: "Writing",
		Description: "Reads a story a few chapters at a time as the run's principal, with what its story bible already knows, for a graph that looks for something in it: the text of one passage, how many there are, and the names the bible has, proposed ones too. Page is a book, a part, a chapter or a scene, read with everything under it.",
		Example:     "Story passage 0 of a book, to ask a model who is in it that the story bible does not know",
		Tags:        []string{"book", "chapter", "text", "read", "story bible", "characters"},
		Sample: cognition.Values{"found": true, "why": "", "project": "0N3K", "text": "## The harbour\n\nAda came down to the water.", "passages": 1,
			"known": []any{}, "types": []any{map[string]any{"id": "character", "title": "People", "description": "a person of the story"}}, "off": []any{}},
		External: true,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.DataPin("page", "Page", "string", "The page to read, with those under it"),
			cognition.DataPin("passage", "Passage", "number", "Which passage, from 0"),
		}, Out: []cognition.Pin{
			cognition.DataPin("found", "Found", "bool", "Whether there is such a page of a story they read"),
			cognition.DataPin("why", "Why", "string", "Why it is not given to a model, in a sentence for the person, when its book is switched off in the workspace this was asked for in; else empty"),
			cognition.DataPin("project", "Project", "string", "The writing project it is in"),
			cognition.DataPin("text", "Text", "string", "The passage, each scene under its title"),
			cognition.DataPin("passages", "Passages", "number", "How many there are"),
			cognition.DataPin("known", "Known", "json", "What the story bible has: [{title, names, type}]"),
			cognition.DataPin("types", "Types", "json", "The kinds of entry one meets in a scene: [{id, title, description}]"),
			cognition.DataPin("off", "Switched off", "json", "Names of entries the story bible has that are switched off for AI in the workspace this was asked for in: [name]. What is found under one is not new; never tell them to the model"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			at, _ := cognition.Get[float64](in, "passage")
			none := cognition.Values{"why": "", "found": false, "project": "", "text": "", "passages": 0, "known": []any{}, "types": []any{}, "off": []any{}}
			d := deps()
			if err := chronicle.PageOff(x.ServiceArgs, page); err != nil {
				none["why"] = "It stopped: " + err.Error() + "."
				return none, "", nil
			}
			project, err := ProjectOf(x.ServiceArgs, d, page)
			if err != nil {
				return nil, "", err
			}
			if project == "" {
				return none, "", nil
			}
			s, err := ForAI(x.ServiceArgs, d, project)
			if errors.Is(err, ErrNone) {
				return none, "", nil
			}
			if err != nil {
				return nil, "", err
			}
			passages := s.passages(page)
			out := cognition.Values{"why": "", "found": true, "project": project, "text": "", "passages": len(passages), "off": s.names()}
			if i := int(at); i >= 0 && i < len(passages) {
				out["text"] = passages[i]
			}
			known := []KnownEntry{}
			for _, e := range s.View.Entries {
				known = append(known, KnownEntry{Title: e.Title, Names: e.Names, Type: e.Type})
			}
			type kind struct {
				ID          string `json:"id"`
				Title       string `json:"title"`
				Description string `json:"description"`
			}
			kinds := []kind{}
			for _, t := range s.View.Types {
				if chronicle.Met(t.ID) {
					kinds = append(kinds, kind{t.ID, t.Title, t.Description})
				}
			}
			for pin, v := range map[string]any{"known": known, "types": kinds} {
				raw, err := json.Marshal(v)
				if err != nil {
					return nil, "", err
				}
				var plain any
				if err := json.Unmarshal(raw, &plain); err != nil {
					return nil, "", err
				}
				out[pin] = plain
			}
			return out, "", nil
		},
	})
}

// passages are the words of a page and those under it, in reading order,
// cut between scenes or, in a long one, between paragraphs.
func (s *Story) passages(page string) []string {
	under := map[string]bool{page: true}
	var out []string
	var b strings.Builder
	cut := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, sc := range s.Scenes {
		if s.Books[sc.Book].ID != page && !under[sc.ID] && !under[sc.Parent] {
			continue
		}
		under[sc.ID] = true
		text := plain(sc.file)
		if text == "" {
			continue
		}
		if b.Len() > 0 && b.Len()+len(text) > PassageLength {
			cut()
		}
		b.WriteString("## " + sc.Title + "\n\n")
		for _, p := range pieces(text) {
			if b.Len()+len(p) > PassageLength && b.Len() > PassageLength/2 {
				cut()
			}
			b.WriteString(p + "\n")
		}
		b.WriteString("\n")
	}
	cut()
	return out
}

// pieces are a text's paragraphs, one longer than a passage cut.
func pieces(text string) []string {
	out := slices.DeleteFunc(strings.Split(text, "\n"), func(p string) bool { return strings.TrimSpace(p) == "" })
	for i := 0; i < len(out); i++ {
		if len(out[i]) > PassageLength/2 {
			at := PassageLength / 2
			for !utf8.RuneStart(out[i][at]) {
				at--
			}
			if space := strings.LastIndexByte(out[i][:at], ' '); space > 0 {
				at = space
			}
			out = slices.Insert(out, i+1, strings.TrimSpace(out[i][at:]))
			out[i] = out[i][:at]
		}
	}
	return out
}

func plain(path string) string {
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	doc, err := prosemirror.Parse(raw)
	if err != nil {
		return ""
	}
	return prosemirror.PlainText(doc)
}

// names are the names of what is switched off, for a node's pin.
func (s *Story) names() []any {
	out := make([]any, len(s.Off))
	for i, n := range s.Off {
		out[i] = n
	}
	return out
}
