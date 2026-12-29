package toolsnodes

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// ListQuery is the live query of the tools an agent may be given.
const ListQuery = "tools.list"

// ToolInfo is one tool as tools.list gives it.
type ToolInfo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Effect      string `json:"effect"`
}

// toolsRefresh is how often tools.list looks again (installed apps add
// and remove their tools).
var toolsRefresh = 30 * time.Second

// contributeListQuery registers tools.list (forge 26j-2: picking an
// agent's tools from a list).
func contributeListQuery(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: ListQuery, Source: "tools"}, Title: "List tools",
		Description: "The server tools the subscriber's agents may be given, by name, sorted: {tools: [{id, title, description, effect}]}, the built-in ones and those of the tenant's installed apps; search narrows them by words in the id, title or description. It looks again every half minute and sends the list when it changed.",
		Params:      json.RawMessage(`{"type":"object","properties":{"search":{"type":"string","description":"Words the id, title or description must contain"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"search":"calendar"}`)},
		Action:      "ui.read", // who sees the installed applications sees the tools they offer
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Search string }
			_ = json.Unmarshal(f.Params(), &p)
			list := func() json.RawMessage {
				out := []ToolInfo{}
				words := strings.Fields(strings.ToLower(p.Search))
				for _, t := range tools.Available(reg, f.Args()) {
					if t.Client() {
						continue
					}
					hay := strings.ToLower(t.ID + " " + t.Title + " " + t.Description)
					if slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(hay, w) }) {
						continue
					}
					out = append(out, ToolInfo{ID: t.ID, Title: t.Title, Description: t.Description, Effect: string(t.Effect)})
				}
				slices.SortFunc(out, func(a, b ToolInfo) int { return strings.Compare(a.ID, b.ID) })
				b, _ := json.Marshal(map[string]any{"tools": out})
				return b
			}
			last := list()
			f.Snapshot(last, live.Position{})
			tick := time.NewTicker(toolsRefresh)
			defer tick.Stop()
			for {
				select {
				case <-f.Context().Done():
					return nil
				case <-tick.C:
					if now := list(); !bytes.Equal(now, last) {
						last = now
						f.Change(live.Delta{Op: "replace", Value: now}, live.Position{})
					}
				}
			}
		},
	})
}
