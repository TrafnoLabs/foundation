package docstools

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
)

// GenreMode is a writer mode for one kind of writing (forge 35f-2 to
// 35f-5): a copy of writerModeTemplate with its own instructions (after
// the template's) and tools, offered wherever the Writer is and chosen by
// its purpose. Its graph is an editable built-in.
type GenreMode struct {
	ID      string
	Label   string
	Icon    string
	Purpose string
	// Kind is the writing project kind it serves (docsProject.kind)
	Kind string
	// Tools are added to the template's
	Tools []string
	file  string
}

//go:embed modes/*.md
var genreFiles embed.FS

// GenreModes are the genre writer modes, in the mode menu's order.
var GenreModes = []GenreMode{
	{ID: "docsTechWriter", Label: "Technical writer", Icon: "📘", Kind: "technical", Tools: []string{"kb.search"}, file: "technical.md",
		Purpose: "Writes and edits technical documentation (manuals, how-tos, references, SOPs, release notes, decision records) in a house style, with the glossary's terms, citing its sources."},
	{ID: "docsFictionWriter", Label: "Fiction writer", Icon: "📖", Kind: "fiction", file: "fiction.md",
		Tools:   []string{"chronicle.search", "chronicle.getEntry", "chronicle.proposeEntry", "docs.checkContinuity"},
		Purpose: "Helps write a novel or story of any genre but fantasy and science fiction (contemporary, mystery, romance, historical) in the author's voice, against its story bible: continuity checks, bible proposals, and what a character knows."},
	{ID: "docsFantasyWriter", Label: "Fantasy writer", Icon: "🐉", Kind: "fantasy", file: "fantasy.md",
		Tools:   []string{"chronicle.search", "chronicle.getEntry", "chronicle.proposeEntry", "docs.checkContinuity"},
		Purpose: "Helps write a fantasy novel in the author's voice, against its story bible: continuity checks, bible proposals for what a chapter brings in, names that fit, and what a character knows."},
	{ID: "docsSciFiWriter", Label: "Sci-fi writer", Icon: "🚀", Kind: "scifi", file: "scifi.md",
		Tools:   []string{"chronicle.search", "chronicle.getEntry", "chronicle.proposeEntry", "docs.checkContinuity", TravelTimeID, LightDelayID},
		Purpose: "Helps write a science fiction novel in the author's voice, against its story bible and the setting's science: plausibility of travel times and light delay, technology limits, the timeline, and bible proposals."},
	{ID: "docsPoetryWriter", Label: "Poetry writer", Icon: "🪶", Kind: "poetry", file: "poetry.md",
		Tools:   []string{ScanID, RhymesID, CheckFormID},
		Purpose: "Helps write poems in fixed forms and free verse in the poet's voice: scansion, rhyme schemes and form checks counted by a dictionary, and alternatives per line that keep the meter and rhyme."},
}

// ModeForKind is the genre mode a project kind uses; empty for the Writer.
func ModeForKind(kind string) string {
	for _, m := range GenreModes {
		if m.Kind == kind {
			return m.ID
		}
	}
	return ""
}

// Graph is the mode's graph made from the template: its id, name and
// description, its heading and instructions after the template's, and its
// tools added.
func (m GenreMode) Graph(template cognition.Graph) (cognition.Graph, error) {
	var g cognition.Graph
	raw, _ := json.Marshal(template)
	if err := json.Unmarshal(raw, &g); err != nil {
		return g, err
	}
	text, err := genreFiles.ReadFile("modes/" + m.file)
	if err != nil {
		return g, err
	}
	if strings.Contains(string(text), "{{") {
		return g, fmt.Errorf("modes/%s holds {{, which the template would run", m.file)
	}
	g.ID, g.Name, g.Description, g.Version = m.ID, m.Label, m.Purpose+" ("+m.Icon+" "+m.Label+", a writer mode made from "+TemplateID+")", 0
	set := func(node string, fn func(c map[string]any) error) error {
		i := slices.IndexFunc(g.Nodes, func(n cognition.Node) bool { return n.ID == node })
		if i < 0 {
			return fmt.Errorf("the template has no node %q", node)
		}
		c := map[string]any{}
		if err := json.Unmarshal(g.Nodes[i].Config, &c); err != nil {
			return err
		}
		if err := fn(c); err != nil {
			return err
		}
		g.Nodes[i].Config, _ = json.Marshal(c)
		return nil
	}
	if err := set("instructions", func(c map[string]any) error {
		t, _ := c["template"].(string)
		if !strings.Contains(t, "# Mode: ✍️ Writer") {
			return fmt.Errorf("the template's instructions have no Writer heading to replace")
		}
		c["template"] = strings.Replace(t, "# Mode: ✍️ Writer", "# Mode: "+m.Icon+" "+m.Label, 1) + "\n\n" + strings.TrimSpace(string(text))
		return nil
	}); err != nil {
		return g, err
	}
	if len(m.Tools) > 0 {
		if err := set("toolList", func(c map[string]any) error {
			var list []string
			if err := json.Unmarshal([]byte(fmt.Sprint(c["expr"])), &list); err != nil {
				return fmt.Errorf("the template's toolList is not a plain list: %v", err)
			}
			for _, t := range m.Tools {
				if !slices.Contains(list, t) {
					list = append(list, t)
				}
			}
			expr, _ := json.Marshal(list)
			c["expr"] = string(expr)
			return nil
		}); err != nil {
			return g, err
		}
	}
	return g, nil
}
