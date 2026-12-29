package guides

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Summary is a guide as guide.list gives it.
type Summary struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Steps       int    `json:"steps"`
	Rev         int    `json:"rev"`
	Version     int    `json:"version,omitempty"` // the last published, 0 for none
	Deleted     bool   `json:"deleted,omitempty"`
	Global      bool   `json:"global,omitempty"`
	UpdatedAt   string `json:"updatedAt"`
}

func summaryOf(g Guide, global bool) Summary {
	s := Summary{ID: g.ID, Title: g.Title, Description: g.Description, Steps: len(g.Steps), Rev: g.Rev, Deleted: g.Deleted, Global: global, UpdatedAt: g.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")}
	if g.Published != nil {
		s.Version = g.Published.Version
	}
	return s
}

// tenantOf is where a query reads: the global tenant for global: true.
func tenantOf(p features.Principal, global bool) uint64 {
	if global {
		return features.GlobalTenantID
	}
	return p.TenantID
}

const globalParam = `"global":{"type":"boolean","description":"Read Axiom's own guides, kept in the global tenant, in place of this tenant's"}`

func contributeQueries(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "guide.list", Source: source}, Title: "Guides",
		Description: "The tenant's guides (or with global: true Axiom's own), by key guide.<id>: {id, title, description, steps (a count), rev, version (the last published, 0 for none), deleted, global, updatedAt}; deleted ones only with deleted: true.",
		Params:      json.RawMessage(`{"type":"object","properties":{` + globalParam + `,"deleted":{"type":"boolean","description":"Also list deleted guides"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"global":true}`)},
		Action:      "guide.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Global, Deleted bool }
			_ = json.Unmarshal(f.Params(), &p)
			entries, err := f.Store().Watch(f.Context(), tenantOf(f.Args().Principal, p.Global), Projector, TargetType+".*")
			if err != nil {
				return err
			}
			out := map[string]Summary{}
			pos := live.Position{}
			started := false
			for e := range entries {
				if e == nil {
					started = true
					f.Snapshot(out, pos)
					continue
				}
				pos = pos.Merge(e.Value.Position())
				var g Guide
				if e.Deleted || json.Unmarshal(e.Value.Value, &g) != nil || (g.Deleted && !p.Deleted) {
					if _, had := out[e.Key]; had {
						delete(out, e.Key)
						if started {
							f.Change(live.Delta{Op: "remove", Key: e.Key}, pos)
						}
					}
					continue
				}
				s := summaryOf(g, p.Global)
				out[e.Key] = s
				if started {
					raw, _ := json.Marshal(s)
					f.Change(live.Delta{Op: "upsert", Key: e.Key, Value: raw}, pos)
				}
			}
			return nil
		},
	})

	// one runs fn over one guide as it changes: null when there is none
	one := func(f live.Feed, fn func(g *Guide, global bool) any) error {
		var p struct {
			ID     string `json:"id"`
			Global bool   `json:"global"`
		}
		if err := json.Unmarshal(f.Params(), &p); err != nil || !live.ValidToken(p.ID) {
			return fmt.Errorf("a guide's id is needed")
		}
		entries, err := f.Store().Watch(f.Context(), tenantOf(f.Args().Principal, p.Global), Projector, TargetType+"."+p.ID)
		if err != nil {
			return err
		}
		var cur *Guide
		pos := live.Position{}
		started := false
		send := func() {
			v := fn(cur, p.Global)
			if !started {
				f.Snapshot(v, pos)
				return
			}
			raw, _ := json.Marshal(v)
			f.Change(live.Delta{Op: "replace", Value: raw}, pos)
		}
		for e := range entries {
			if e == nil {
				send()
				started = true
				continue
			}
			pos = pos.Merge(e.Value.Position())
			var g Guide
			if e.Deleted || json.Unmarshal(e.Value.Value, &g) != nil {
				cur = nil
			} else {
				cur = &g
			}
			if started {
				send()
			}
		}
		return nil
	}

	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "guide.describe", Source: source}, Title: "A guide",
		Description: "One guide's draft (with published: true, its last published version's content with version), or null when there is none: " + guideFields + "; a draft also has clipStatus: {<step>: {<segment>: spoken|recorded|stale|none}}, each narrated segment's clip against what it now says",
		Params: json.RawMessage(`{"type":"object","properties":{
  "id":{"type":"string","description":"The guide's id"},` + globalParam + `,
  "published":{"type":"boolean","description":"The last published version in place of the draft: {id, version, publishedAt, title, description, voice, steps}"}},"required":["id"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"id":"create-a-lesson"}`), json.RawMessage(`{"id":"create-a-lesson","global":true,"published":true}`)},
		Action:   "guide.read",
		Model:    live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Published bool }
			_ = json.Unmarshal(f.Params(), &p)
			return one(f, func(g *Guide, _ bool) any {
				if g == nil || g.Deleted && p.Published {
					return nil
				}
				if !p.Published {
					return draftView{Guide: g, ClipStatus: ClipStatus(*g)}
				}
				if g.Published == nil {
					return nil
				}
				return publishedView(*g)
			})
		},
	})

	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "guide.lesson", Source: source}, Title: "A guided lesson's guide",
		Description: "The published version of the guide a guided lesson names (forge 170k-7), for whoever may read the lesson, guests too: {id, version, publishedAt, title, description, voice, steps}, kept current as it is published again; null while it is not published. Its clips play through guide.clip with the lesson.",
		Params:      json.RawMessage(`{"type":"object","properties":{"lesson":{"type":"string","description":"The guided lesson's id (a post of a lessons channel)"}},"required":["lesson"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"lesson":"127884010707431428"}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Lesson string }
			_ = json.Unmarshal(f.Params(), &p)
			id, ok := lessonGuide(f.Args(), deps(), p.Lesson)
			if !ok {
				return log.Code("lesson_not_found").Errorf("there is no guided lesson %q you may read", p.Lesson)
			}
			entries, err := f.Store().Watch(f.Context(), f.Args().Principal.TenantID, Projector, TargetType+"."+id)
			if err != nil {
				return err
			}
			pos := live.Position{}
			started := false
			var cur any
			send := func() {
				if !started {
					started = true
					f.Snapshot(cur, pos)
					return
				}
				raw, _ := json.Marshal(cur)
				f.Change(live.Delta{Op: "replace", Value: raw}, pos)
			}
			for e := range entries {
				if e == nil {
					send()
					continue
				}
				pos = pos.Merge(e.Value.Position())
				var g Guide
				cur = nil
				if !e.Deleted && json.Unmarshal(e.Value.Value, &g) == nil && !g.Deleted && g.Published != nil {
					cur = publishedView(g)
				}
				if started {
					send()
				}
			}
			return nil
		},
	})

	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "guide.check", Source: source}, Title: "A guide's problems",
		Description: "What guide.publish would refuse in a guide's draft, kept current as it changes: {rev, problems: [{path, message}]} with paths like steps.3.until, or null when there is no guide.",
		Params:      json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The guide's id"},` + globalParam + `},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"create-a-lesson"}`)},
		Action:      "guide.read",
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			cat := Catalog{Command: func(name string) bool {
				if registered(reg, name) {
					return true
				}
				d := deps()
				return d.Command != nil && d.Command(f.Args(), name)
			}}
			return one(f, func(g *Guide, _ bool) any {
				if g == nil {
					return nil
				}
				ps := Check(g.ContentOf(), cat)
				if ps == nil {
					ps = []live.Problem{}
				}
				return map[string]any{"rev": g.Rev, "problems": ps}
			})
		},
	})
}

// publishedView is a guide's last published version as guide.describe
// and guide.lesson give it.
func publishedView(g Guide) any {
	return struct {
		ID          string `json:"id"`
		Version     int    `json:"version"`
		PublishedAt string `json:"publishedAt"`
		Content
	}{g.ID, g.Published.Version, g.Published.PublishedAt.UTC().Format("2006-01-02T15:04:05Z"), g.Published.Content}
}

// draftView is guide.describe's draft: the guide with each narrated
// segment's clip status (forge 170k-6, the Lesson editor's timeline).
type draftView struct {
	*Guide
	ClipStatus map[string]map[string]string `json:"clipStatus"`
}

// Clip statuses: what a segment's clip is against what it now says.
const (
	ClipSpoken   = "spoken"   // a current clip made by text to speech
	ClipRecorded = "recorded" // the author's recording
	ClipStale    = "stale"    // a clip of other words or another voice
	ClipNone     = "none"     // no clip yet
)

// ClipStatus gives each step's narrated segments' clip status, by step id
// then segment id.
func ClipStatus(g Guide) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, s := range g.Steps {
		if s.Narration == nil || len(s.Narration.Segments) == 0 {
			continue
		}
		m := map[string]string{}
		for _, seg := range s.Narration.Segments {
			c, current := Current(s, seg.ID, g.Voice)
			_, has := s.Clips[seg.ID]
			switch {
			case current && c.Recorded:
				m[seg.ID] = ClipRecorded
			case current:
				m[seg.ID] = ClipSpoken
			case has:
				m[seg.ID] = ClipStale
			default:
				m[seg.ID] = ClipNone
			}
		}
		out[s.ID] = m
	}
	return out
}
