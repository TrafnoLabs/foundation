package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// A game's lore beside the story bible it is from (forge 394b-1), read as
// whoever looks.
func init() {
	var registry *extensions.Registry
	Register(Feature{
		Name: "gamelore",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			if env != nil {
				registry = reg // the serving registry, not a catalog's
			}
			gamelore.Contribute(reg, func() gamelore.Deps { return gameLoreDeps(registry, env) })
			return nil
		},
	})
}

func gameLoreDeps(reg *extensions.Registry, env *Env) gamelore.Deps {
	// Story Desk's own tool starts a story, as the person who asks for one
	start := func(args foundation.ServiceArgs) (tools.Tool, bool) {
		if reg == nil {
			return tools.Tool{}, false
		}
		for _, t := range tools.Available(reg, args) {
			if t.ID == manuscript.AppID+".createSeries" {
				return t, true
			}
		}
		return tools.Tool{}, false
	}
	find := func(args foundation.ServiceArgs, entity, field string, ids []string, fields ...string) ([]data.Record, error) {
		value, _ := json.Marshal(ids)
		got, err := data.Find(args, env.RecordDeps(), data.Query{Entity: entity, Filter: &data.Filter{Field: field, Op: "in", Value: value}, Fields: fields, Limit: len(ids)})
		return got.Records, err
	}
	text := func(r data.Record, field string) (s string) {
		_ = json.Unmarshal(r[field], &s)
		return s
	}
	var store ops.Store
	if p := env.RecordDeps().Projections; p != nil {
		store, _ = p.(ops.Store)
	}
	return gamelore.Deps{
		Store:   store,
		Changes: env.ChronicleChanges,
		Bible: func(args foundation.ServiceArgs, project string) chronicleservice.BibleResponse {
			return env.Chronicle().Bible(chronicleservice.BibleArgs{ServiceArgs: args, Scope: chronicle.ScopeProject + project})
		},
		Look: story.LookInWords,
		Maps: func(args foundation.ServiceArgs, project string) ([]gamelore.StoryMap, error) {
			maps, err := story.ReaderMaps(args, storyDepsOf(env)(), project)
			if err != nil {
				return nil, err
			}
			out := make([]gamelore.StoryMap, len(maps))
			for i, m := range maps {
				out[i] = gamelore.StoryMap{Entry: m.Entry, Title: m.Title, Of: m.Of, Mark: m.Mark, Places: map[string][2]float64{}}
				for id, at := range m.Places {
					out[i].Places[id] = at
				}
				// the sheet's fields are the part's
				raw, err := json.Marshal(m.Sheet)
				if err == nil {
					err = json.Unmarshal(raw, &out[i].Value)
				}
				if err != nil {
					return nil, err
				}
			}
			return out, nil
		},
		MapsChange: func(ctx context.Context, tenant uint64, ring func()) error {
			return recordsChange(ctx, env, tenant, ring, manuscript.EntityMap, manuscript.EntityMapChange)
		},
		Title: func(args foundation.ServiceArgs, project string) string {
			id, _ := json.Marshal(project)
			got, err := data.Find(args, env.RecordDeps(), data.Query{Entity: docs.EntityPage, Filter: &data.Filter{Field: "_id", Op: "eq", Value: id}, Fields: []string{"title"}, Limit: 1})
			if err != nil || len(got.Records) == 0 {
				return ""
			}
			var title string
			_ = json.Unmarshal(got.Records[0]["title"], &title)
			return title
		},
		Stories: func(args foundation.ServiceArgs) ([]gamelore.Offer, error) {
			var ids []string
			for scope := range chronicle.Projects(args.Context(), args.Principal) {
				ids = append(ids, strings.TrimPrefix(scope, chronicle.ScopeProject))
			}
			if len(ids) == 0 {
				return nil, nil
			}
			// What a project is of is read as Docs: who may read it is settled
			projects, err := find(foundation.ServiceArgs{Ctx: args.Context(), Principal: foundation.ServicePrincipalFor(args.Principal.TenantID, docs.AppID)}, docs.EntityProject, "page", ids, "page", "kind")
			if err != nil {
				return nil, err
			}
			told := map[string]bool{}
			for _, r := range projects {
				if kind := text(r, "kind"); kind != "general" && kind != "technical" {
					told[text(r, "page")] = true
				}
			}
			pages, err := find(args, docs.EntityPage, "_id", ids, "title", "trashedAt")
			if err != nil {
				return nil, err
			}
			titles := map[string]string{}
			for _, r := range pages {
				if id := text(r, "_id"); told[id] && text(r, "trashedAt") == "" {
					titles[id] = text(r, "title")
				}
			}
			return gamelore.StoriesOf(args.Context(), args.Principal, func(project string) (string, bool) {
				t, ok := titles[project]
				return t, ok
			}), nil
		},
		StoriesChange: func(ctx context.Context, tenant uint64, ring func()) error {
			return recordsChange(ctx, env, tenant, ring, docs.EntityProject, docs.EntityPage)
		},
		MayStart: func(args foundation.ServiceArgs) bool { _, ok := start(args); return ok },
		Start: func(args foundation.ServiceArgs, title string) (string, error) {
			t, ok := start(args)
			if !ok {
				return "", errors.New("there is no Story Desk here to start one in")
			}
			raw, _ := json.Marshal(map[string]string{"title": title})
			res, err := t.Run(tools.Call{ServiceArgs: args, ID: "start", Name: t.ID, Args: raw})
			if err != nil {
				return "", err
			}
			if why, _ := res.Content["error"].(string); why != "" {
				return "", errors.New(why)
			}
			id, _ := res.Content["id"].(string)
			if id == "" {
				return "", errors.New("the story was not made")
			}
			return id, nil
		},
	}
}

// recordsChange rings at each change of records of these types, until ctx
// ends.
func recordsChange(ctx context.Context, env *Env, tenant uint64, ring func(), entities ...string) error {
	for _, entity := range entities {
		updates, err := env.RecordDeps().Projections.Updates(ctx, tenant, data.Projector, entity+".*")
		if err != nil {
			return err
		}
		go func() {
			for range updates {
				ring()
			}
		}()
	}
	return nil
}
