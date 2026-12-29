package story

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// A map is in the story bible in words too (forge 394g-1): an entry for each
// of a story's maps, which says what the map shows, so that search and a
// model find it, and a workspace switches it off like any other. The land
// itself stays the map's own records. Story Desk alone writes the entry, from
// the map and the names of its places, again whenever either changes.

var log = logging.In("manuscript")

// KeepMapID is Keep the map's entry.
const KeepMapID = "manuscript.keepMapEntry"

const (
	// mapNeighbours is how many of the places nearest to one the entry says
	// the way to, and mostWays how many it says in all.
	mapNeighbours = 3
	mostWays      = 240
)

// bibleOnly is a story with its bible and nothing of its books, read as the
// server; nil when there is no such project.
func bibleOnly(svc features.ServiceArgs, d Deps, project string) (*Story, error) {
	pages, err := find(svc, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", []string{project}), Fields: []string{"title"}})
	if err != nil || len(pages) == 0 {
		return nil, err
	}
	s := &Story{Project: project, Title: titled(str(pages[0]["title"])), scene: map[string]int{}, entry: map[string]int{}, abouts: map[string][]string{}, off: map[string]bool{}}
	s.Bible = d.Chronicle().Bible(chronicleservice.BibleArgs{ServiceArgs: svc, Scope: chronicle.ScopeProject + project})
	if s.Bible.Common.Code != http.StatusOK {
		return nil, fmt.Errorf("the story bible: %s", s.Bible.Common.Message)
	}
	s.leaveKept()
	s.View = s.Bible.View()
	for i, e := range s.View.Entries {
		s.entry[e.ID] = i
	}
	return s, nil
}

// KeepMaps writes the entries of a project's maps, or of one of them, as the
// maps are now. It may be run again, and writes nothing that is so already.
func KeepMaps(args features.ServiceArgs, d Deps, project string, only ...string) error {
	svc := features.ServiceArgs{Ctx: args.Context(), Meta: args.Meta, Principal: features.ServicePrincipalFor(args.Principal.TenantID, manuscript.AppID)}
	was := ""
	if err := d.Docs.Records.Projections.Settle(args.Context(), args.Principal.TenantID, data.Projector); err != nil {
		return err
	}
	// A change made while an entry was written may have been written before
	// it by another: read again until nothing is new
	for range 5 {
		s, err := bibleOnly(svc, d, project)
		if err != nil {
			return err
		}
		if s == nil {
			if was != "" { // deleted while its map was written
				if resp := d.Chronicle().ForgetProject(chronicleservice.ForgetProjectArgs{ServiceArgs: svc, Scope: chronicle.ScopeProject + project}); resp.Common.Code >= 300 {
					return errors.New(resp.Common.Message)
				}
			}
			return nil // its entries go with the project (Forget)
		}
		maps, err := readMaps(svc, d, s, only...)
		if err != nil {
			return err
		}
		entries := s.mapEntries(maps, only)
		if now := fmt.Sprintf("%+v", entries); now == was {
			return nil
		} else {
			was = now
		}
		for _, k := range entries {
			k.ServiceArgs = svc
			if resp := d.Chronicle().Keep(k); resp.Common.Code >= 300 {
				return fmt.Errorf("the map's entry: %s", resp.Common.Message)
			}
		}
	}
	return nil
}

// calm is how long a story bible is left alone after a change before its
// maps' entries are looked at again: somebody still types.
const calm = 2 * time.Second

// WatchMaps keeps the entries of maps in step with the story bibles, whose
// places the maps show by their names now, until ctx ends; the app's own
// triggers follow the maps themselves. It first writes the entries of maps
// made before there were any. What each process does of it another may do
// too: an entry that is so already is not written.
func WatchMaps(ctx context.Context, deps func() Deps, tenants func() ([]uint64, error)) {
	as := func(tenant uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, manuscript.AppID)}
	}
	type bible struct {
		tenant  uint64
		project string
	}
	var mu sync.Mutex
	at := map[bible]*time.Timer{}
	if ch := deps().Changes; ch != nil {
		defer ch.Subscribe(func(c chronicle.Changed) {
			project, is := strings.CutPrefix(c.Scope, chronicle.ScopeProject)
			if !is || project == "" || ctx.Err() != nil {
				return
			}
			b := bible{c.TenantID, project}
			mu.Lock()
			defer mu.Unlock()
			if t := at[b]; t != nil {
				t.Stop()
			}
			at[b] = time.AfterFunc(calm, func() {
				mu.Lock()
				delete(at, b)
				mu.Unlock()
				if err := KeepLooks(as(b.tenant), deps(), b.project); err != nil && ctx.Err() == nil {
					log.Error(ctx, err, "cannot rename the looks of a story")
				}
				if has, err := mapped(as(b.tenant), deps(), b.project); ctx.Err() == nil && err == nil && len(has) > 0 {
					if err := KeepMaps(as(b.tenant), deps(), b.project); err != nil && ctx.Err() == nil {
						log.Error(ctx, err, "cannot write the entries of a story's maps")
					}
				}
			})
		})()
	}
	ids, err := tenants()
	if err != nil {
		log.Error(ctx, err, "cannot list the tenants whose stories have maps")
	}
	for _, tenant := range ids {
		if ctx.Err() != nil {
			return
		}
		projects, err := mapped(as(tenant), deps(), "")
		if err != nil {
			continue // it has no writing app
		}
		for _, p := range projects {
			if err := KeepMaps(as(tenant), deps(), p); err != nil && ctx.Err() == nil {
				log.Error(ctx, err, "cannot write the entries of a story's maps")
			}
		}
	}
	<-ctx.Done()
}

// mapped are the projects of a tenant that have a map, or the one asked for
// when it has.
func mapped(svc features.ServiceArgs, d Deps, project string) ([]string, error) {
	q := data.Query{Entity: manuscript.EntityMap, Fields: []string{"project"}}
	if project != "" {
		q.Filter = oneOf("project", []string{project})
	}
	rows, err := find(svc, d.Docs.Records, q)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if p := str(r["project"]); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

func mapKey(id string) string { return "map:" + id }

// mapEntries are the entries the maps are to have, those above first; one
// asked for that is no longer there is gone.
func (s *Story) mapEntries(maps []Map, only []string) []chronicleservice.KeepArgs {
	var out []chronicleservice.KeepArgs
	scope := chronicle.ScopeProject + s.Project
	for _, m := range maps {
		if m.World == nil {
			continue
		}
		title, short, full := s.mapText(m)
		fields := map[string]any{"map": m.ID}
		if _, is := s.entry[m.Place]; is {
			fields["map_of"] = m.Place
		}
		raw, _ := json.Marshal(fields)
		k := chronicleservice.KeepArgs{Key: mapKey(m.ID), EntryInput: chronicleservice.EntryInput{Type: chronicle.TypeWorldMap, Scope: scope, Title: title, ShortSummary: short, FullSummary: full, Fields: raw}}
		if m.Parent != "" && slices.ContainsFunc(maps, func(o Map) bool { return o.ID == m.Parent }) {
			k.ParentKey = mapKey(m.Parent)
		}
		out = append(out, k)
	}
	for _, id := range only {
		if !slices.ContainsFunc(maps, func(m Map) bool { return m.ID == id }) {
			out = append(out, chronicleservice.KeepArgs{Key: mapKey(id), Gone: true, EntryInput: chronicleservice.EntryInput{Scope: scope}})
		}
	}
	return out
}

// mapText is a map in words.
func (s *Story) mapText(m Map) (title, short, full string) {
	w, places := m.World, s.places()
	of := cmp.Or(strings.TrimSpace(m.Title), s.Title)
	if title = of; !strings.Contains(strings.ToLower(title), "map") {
		title = "Map of " + title
	}
	hidden := func(id string) string {
		if w.Reader[id] {
			return ""
		}
		return " (hidden from readers)"
	}
	// A place the bible no longer has is not told of
	type spot struct {
		place
		at worldmap.Point
	}
	var on []spot
	for id, at := range w.Places {
		if p, is := places[id]; is {
			on = append(on, spot{p, at})
		}
	}
	slices.SortFunc(on, func(a, b spot) int { return cmp.Or(strings.Compare(a.title, b.title), strings.Compare(a.id, b.id)) })
	regions := slices.Clone(w.Regions)
	slices.SortStableFunc(regions, func(a, b worldmap.Region) int { return strings.Compare(a.Name, b.Name) })

	short = "What the map of " + of + " shows: " + count(len(on), "place", "places")
	if len(regions) > 0 {
		short += " in " + count(len(regions), "region", "regions")
	}
	short += ", " + worldmap.Length(w.Width) + " across."

	var b strings.Builder
	list := func(heading string, lines []string) {
		if len(lines) > 0 {
			b.WriteString("\n## " + heading + "\n\n- " + strings.Join(lines, "\n- ") + "\n")
		}
	}
	fmt.Fprintf(&b, "%s across, north at the top. A day takes somebody %s on foot, %s on horseback and %s by ship.\n",
		worldmap.Length(w.Width), worldmap.Length(w.Speeds.Foot), worldmap.Length(w.Speeds.Horse), worldmap.Length(w.Speeds.Ship))
	var lines []string
	for _, r := range regions {
		lines = append(lines, r.Name+hidden(r.ID))
	}
	list("Regions", lines)
	lines = nil
	for _, p := range on {
		var is []string
		if p.kind != "" && p.kind != "other" {
			is = append(is, p.kind)
		}
		if in := s.ref(p.in).Title; in != "" {
			is = append(is, "in "+in)
		} else if r := within(regions, p.at); r != "" {
			is = append(is, "in "+r)
		}
		line := p.title
		if len(is) > 0 {
			line += ": " + strings.Join(is, ", ")
		}
		lines = append(lines, line+hidden(p.id))
	}
	list("Places", lines)
	lines = nil
	for _, l := range w.Lines {
		if l.Name != "" {
			lines = append(lines, l.Name+": a "+l.Line+hidden(l.ID))
		}
	}
	slices.Sort(lines)
	list("Rivers, roads and borders", lines)

	// How far each place is from those nearest to it, each way said once
	lines = nil
	said := map[[2]string]bool{}
	for _, p := range on {
		near := slices.DeleteFunc(slices.Clone(on), func(o spot) bool { return o.id == p.id })
		far := func(o spot) float64 { return math.Hypot(o.at[0]-p.at[0], o.at[1]-p.at[1]) }
		slices.SortStableFunc(near, func(a, b spot) int { return cmp.Compare(far(a), far(b)) })
		for _, o := range near[:min(mapNeighbours, len(near))] {
			key := [2]string{min(p.id, o.id), max(p.id, o.id)}
			if said[key] || len(lines) >= mostWays {
				continue
			}
			said[key] = true
			line := o.title + " is " + wayNames[worldmap.Way(p.at, o.at)] + " of " + p.title
			var ways []string
			for _, by := range []string{worldmap.Foot, worldmap.Horse, worldmap.Ship} {
				if t := w.Travel(p.at, o.at, by); t.Can() {
					ways = append(ways, daily(t.Days)+" "+byNames[by])
				}
			}
			lines = append(lines, line+", "+worldmap.Length(far(o)*w.Width)+" away: "+cmp.Or(strings.Join(ways, ", "), "there is no way between them"))
		}
	}
	list("How far apart they are", lines)
	return title, short, b.String()
}

// within is the region whose name lies over a point; empty when none does.
func within(regions []worldmap.Region, at worldmap.Point) string {
	name, best := "", math.Inf(1)
	for _, r := range regions {
		if far := math.Hypot(r.At[0]-at[0], r.At[1]-at[1]); far <= r.Size/2 && far < best {
			name, best = r.Name, far
		}
	}
	return name
}

func contributeMapEntry(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: KeepMapID, Source: manuscript.AppID, Order: 1427}, Title: "Keep the map's entry", Category: "Writing",
		Description: "Writes the entry a story bible has of one of its maps, in words: its regions, its places and what they are in, how far apart they are, and what the author hides from readers; or deletes it when the map is gone. It writes nothing that is so already, and only the writing app's own trigger may.",
		Example:     "Keep the map's entry, whenever somebody changed the map",
		Tags:        []string{"book", "map", "world building", "story bible", "chronicle"},
		Kinds:       []string{livenodes.KindTrigger}, Effects: true, External: true,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			{ID: "map", Name: "Map", Type: "string", Description: "The map, by id"},
		}, Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			if x.Principal.Kind != features.PrincipalApp || x.Principal.App != manuscript.AppID {
				return nil, "", errors.New("only the writing app keeps the entry of a map")
			}
			id, _ := cognition.Get[string](in, "map")
			project, _, _ := strings.Cut(id, "_") // msMap's id
			if project == "" {
				return nil, cognition.Then, nil
			}
			if err := KeepMaps(x.ServiceArgs, deps(), project, id); err != nil {
				return nil, "", tryAgain{err}
			}
			return nil, cognition.Then, nil
		},
	})
}
