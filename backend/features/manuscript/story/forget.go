package story

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// What goes with a book or a series that is deleted (forge 81e-3). In the
// trash of Docs everything waits: only its pages are marked, and what else
// is kept about it is found through them. Once the pages are deleted for
// good, Forget lets go of what no page leads to any more.

const (
	WithItQuery = "story.withIt"
	ForgetID    = "manuscript.forget"
)

// WithItView is what goes with a book or a series, as its author is told
// before it is deleted.
type WithItView struct {
	Title    string `json:"title"`
	Series   bool   `json:"series"`
	Books    int    `json:"books"` // in the series; 0 for a book
	Chapters int    `json:"chapters"`
	Words    int    `json:"words"`
	Entries  int    `json:"entries"` // in its own story bible
	Maps     int    `json:"maps"`
	Shares   int    `json:"shares"` // the caller's own that channels have
	Timed    int    `json:"timed"`  // of those, how many send chapters by themselves
	Links    int    `json:"links"`  // the caller's own that can be read
	Write    bool   `json:"write"`
	Days     int    `json:"days"` // it stays in the trash
}

// withIt is nil when there is no such book or series for the caller.
func withIt(args features.ServiceArgs, d Deps, id string) (*WithItView, error) {
	if id == "" {
		return nil, nil
	}
	rec := d.Docs.Records
	pages, err := find(args, rec, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", []string{id}), Fields: []string{"title", "volume", "ancestors", "trashedAt"}})
	if err != nil || len(pages) == 0 {
		return nil, err
	}
	under, _ := json.Marshal(id)
	books, err := find(args, rec, data.Query{Entity: manuscript.EntityBook, Filter: &data.Filter{Field: "scope", Op: "contains", Value: under}, Fields: []string{"trashed"}})
	if err != nil {
		return nil, err
	}
	series, err := find(args, rec, data.Query{Entity: manuscript.EntitySeries, Filter: oneOf("_id", []string{id}), Fields: []string{"trashed"}})
	if err != nil || len(books)+len(series) == 0 {
		return nil, err
	}
	v := &WithItView{Title: titled(str(pages[0]["title"])), Series: len(series) > 0, Write: docs.MayPage(args.Context(), args.Principal, str(pages[0]["volume"]), pages[0], "write")}
	if v.Days = 30; d.TrashDays != nil {
		v.Days = d.TrashDays(args)
	}
	in := []string{"none"}
	for _, r := range books {
		if r["trashed"] == true {
			continue // it went before, and comes back by itself
		}
		in = append(in, str(r["_id"]))
		b, err := loadBook(args, d, str(r["_id"]))
		if errors.Is(err, ErrNoBook) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if v.Series {
			v.Books++
		}
		v.Chapters += b.outline.Counts["chapter"]
		v.Words += b.outline.Words
	}
	if bible := d.Chronicle().Bible(chronicleservice.BibleArgs{ServiceArgs: args, Scope: chronicle.ScopeProject + id}); bible.Common.Code < 300 {
		for _, e := range bible.Entries {
			if !chronicle.Kept(e.Type) { // its maps are counted as such
				v.Entries++
			}
		}
	}
	maps, err := find(args, rec, data.Query{Entity: manuscript.EntityMap, Where: map[string]json.RawMessage{"project": under}, Fields: []string{"project"}})
	if err != nil {
		return nil, err
	}
	v.Maps = len(maps)
	me := data.Filter{Field: "user", Op: "eq", Value: json.RawMessage(strconv.Quote(fmt.Sprint(args.Principal.UserID)))}
	mine := &data.Filter{And: []data.Filter{me, *oneOf("book", in)}}
	shares, err := find(args, rec, data.Query{Entity: manuscript.EntityShare, Filter: mine, Fields: []string{"ended", "next", "tenant"}})
	if err != nil {
		return nil, err
	}
	for _, r := range shares {
		if r["ended"] == true {
			continue
		}
		if d.Channels != nil { // taken back on its card (forge 81n-3)
			if shared, here, err := d.Channels().SharedBook(args.Context(), tenantOfShare(args, r), nexusfiles.BookID(args.Principal.TenantID, str(r["_id"]))); err != nil {
				return nil, err
			} else if here && shared.Ended {
				continue
			}
		}
		v.Shares++
		if str(r["next"]) != "" {
			v.Timed++
		}
	}
	links, err := find(args, rec, data.Query{Entity: manuscript.EntityLink, Filter: mine, Fields: []string{"ended"}})
	if err != nil {
		return nil, err
	}
	for _, r := range links {
		if r["ended"] != true {
			v.Links++
		}
	}
	return v, nil
}

// Forget lets go of what is kept about a book or a series whose page was
// deleted for good: it takes back what was shared of it in channels, ends
// the links it is read by, and deletes its story bible, its maps, how it was
// published, what was replaced in it, and what was said of it as a writing
// project. Run again it goes on where it stopped.
func Forget(args features.ServiceArgs, d Deps, page string) error {
	if page == "" || page == "none" {
		return errors.New("which book?")
	}
	ctx, tenant := args.Context(), args.Principal.TenantID
	svc := features.ServiceArgs{Ctx: args.Ctx, Meta: args.Meta, Principal: features.ServicePrincipalFor(tenant, manuscript.AppID)}
	of, _ := json.Marshal(page)
	remove := func(entity, id string) error {
		raw, _ := json.Marshal(map[string]any{"entity": entity})
		res := d.Docs.Records.Bus.Execute(bus.Request{ServiceArgs: svc, ID: "forget-" + strconv.FormatUint(features.NewTSID(), 10), Type: "record.delete", Target: id, Args: raw})
		if res.Common.Code >= 300 {
			return fmt.Errorf("%s of %s: %s", entity, page, res.Common.Message)
		}
		return nil
	}
	shares, err := find(svc, d.Docs.Records, data.Query{Entity: manuscript.EntityShare, Where: map[string]json.RawMessage{"book": of}})
	if err != nil {
		return err
	}
	for _, r := range shares {
		if d.Channels != nil {
			if err := d.Channels().TakeBack(ctx, tenantOfShare(svc, r), nexusfiles.BookID(tenant, str(r["_id"])), str(r["user"])); err != nil {
				return err
			}
		}
		if err := remove(manuscript.EntityShare, str(r["_id"])); err != nil {
			return err
		}
	}
	// here and not in a loop of the trigger's graph, which a long map's changes
	// would take past the nodes a run may have
	for entity, field := range map[string]string{
		manuscript.EntityLink: "book", docs.EntityProject: "page",
		"msEdition": "book", "msMatter": "book", "msEditionFile": "book", "msReplace": "book", "msGoal": "book",
		"msNaming": "project", manuscript.EntityMap: "project", "msMapChange": "project",
	} {
		got, err := find(svc, d.Docs.Records, data.Query{Entity: entity, Where: map[string]json.RawMessage{field: of}, Fields: []string{field}})
		if err != nil {
			return err
		}
		for _, r := range got {
			if err := remove(entity, str(r["_id"])); err != nil {
				return err
			}
		}
	}
	if resp := d.Chronicle().ForgetProject(chronicleservice.ForgetProjectArgs{ServiceArgs: svc, Scope: chronicle.ScopeProject + page}); resp.Common.Code >= 300 {
		return errors.New("the story bible: " + resp.Common.Message)
	}
	return nil
}

func contributeForget(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: WithItQuery, Source: manuscript.AppID},
		Title:       "What goes with a book",
		Description: "What goes with a book or a series when it is deleted (forge 81e-3), live: {title, series (whether it is one), books (in the series), chapters, words, entries (in its own story bible), maps, shares (of the caller's, that channels have), timed (of those, how many send chapters by themselves), links (of the caller's, that can be read), write (whether the caller may delete it), days (it stays in the trash before it is deleted for good)}, or null when there is no such book or series they may read; params {page}.",
		Params:      json.RawMessage(`{"type":"object","properties":{"page":{"type":"string","description":"The book or the series, by its page id"}},"required":["page"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"page":"0N3K"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Page string }
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) { return withIt(args, d, p.Page) }, manuscript.EntitySeries, manuscript.EntityShare, manuscript.EntityLink)
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ForgetID, Source: manuscript.AppID, Order: 1436}, Title: "Forget a book", Category: "Writing",
		Description: "Lets go of what is kept about a book or a series whose page was deleted for good (forge 81e-3): takes back what was shared of it in channels, ends the links it is read by, and deletes its story bible, its maps, its editions and what was replaced in it. Only the writing app's own trigger may, and it may be run again.",
		Example:     "Forget a book, before the trigger that follows Docs' pages deletes the book's own records",
		Tags:        []string{"book", "novel", "series", "delete", "purge", "trash", "bible", "share"},
		Kinds:       []string{livenodes.KindTrigger}, Effects: true, External: true,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, ""),
			{ID: "page", Name: "Page", Type: "string", Description: "The page that is gone, the book's or the series'"},
		}, Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			if x.Principal.Kind != features.PrincipalApp || x.Principal.App != manuscript.AppID {
				return nil, "", errors.New("only the writing app forgets a book")
			}
			page, _ := cognition.Get[string](in, "page")
			if err := Forget(x.ServiceArgs, deps(), page); err != nil {
				return nil, "", tryAgain{err}
			}
			return nil, cognition.Then, nil
		},
	})
}
