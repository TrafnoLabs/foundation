package story

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// What an AI may do with a book, and the other books of its series (forge
// 81c-1). Off is the mark on the Volume they are kept in, which holds for
// everything that calls a model; the rest is the writing project's.
const (
	AIOff    = "off"
	AIAdvise = "advise" // the default: reads and suggests, and drafts nothing new
	AIDraft  = "draft"
)

const (
	// WorksQuery lists a reader's writing projects, for the Context view.
	WorksQuery = "story.works"
	// AIQuery tells what an AI may do with a book.
	AIQuery = "story.ai"
	// SetAIID is Set AI for a book.
	SetAIID = "manuscript.setAi"
	// AgainID is Look again after AI.
	AgainID = "manuscript.aiAgain"
)

// AIView is what an AI may do with a book.
type AIView struct {
	Project string `json:"project"`
	Title   string `json:"title"`
	Series  bool   `json:"series"` // whether it holds for a whole series
	AI      string `json:"ai"`     // off, advise or draft
	Write   bool   `json:"write"`  // whether the reader may change it
	// Fiction is whether it is invented, so that an AI is given it only when
	// it is named, and marked (forge 77g-8)
	Fiction bool `json:"fiction"`
	// Beside is what else is kept in its Volume, for which it cannot be
	// turned off alone; empty when nothing is
	Beside string `json:"beside"`
}

// aiOf is what an AI may do with a writing project the caller may read; nil
// when there is none.
func aiOf(args features.ServiceArgs, d Deps, project string) (*AIView, error) {
	pages, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", []string{project}), Fields: []string{"title", "volume", "ancestors"}})
	if err != nil || len(pages) == 0 {
		return nil, err
	}
	page, volume := pages[0], str(pages[0]["volume"])
	v := &AIView{Project: project, Title: titled(str(page["title"])), AI: AIAdvise, Write: docs.MayPage(args.Context(), args.Principal, volume, page, "write")}
	series, err := find(args, d.Docs.Records, data.Query{Entity: manuscript.EntitySeries, Filter: oneOf("_id", []string{project}), Fields: []string{"_id"}})
	if err != nil {
		return nil, err
	}
	v.Series = len(series) > 0
	projects, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityProject, Filter: oneOf("page", []string{project}), Fields: []string{"draft", "factual"}})
	if err != nil {
		return nil, err
	}
	if len(projects) > 0 && projects[0]["draft"] == true {
		v.AI = AIDraft
	}
	v.Fiction = len(projects) == 0 || projects[0]["factual"] != true
	if d.Docs.VolumeClosed(args.Principal, volume) {
		v.AI = AIOff
	}
	v.Beside, err = beside(args, d, project, volume)
	return v, err
}

// beside is what else is in the Volume a project is kept in, in words;
// empty when it has the Volume to itself.
func beside(args features.ServiceArgs, d Deps, project, volume string) (string, error) {
	value, _ := json.Marshal(volume)
	svc := features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipalFor(args.Principal.TenantID, manuscript.AppID)}
	pages, err := find(svc, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: &data.Filter{Field: "volume", Op: "eq", Value: value}, Fields: []string{"title", "volume", "ancestors", "parent", "trashedAt"}})
	if err != nil {
		return "", err
	}
	var names []string
	others := 0
	for _, p := range pages {
		if str(p["_id"]) == project || slices.Contains(strs(p["ancestors"]), project) || p["trashedAt"] != nil {
			continue
		}
		others++
		if len(names) < 3 && docs.MayPage(args.Context(), args.Principal, volume, p, "read") {
			names = append(names, "“"+titled(str(p["title"]))+"”")
		}
	}
	files := 0
	if dir, err := docs.VolumeDir(d.Docs.Root, args.Principal, volume); err == nil {
		volumeservice.EachFile(dir, func(file string) {
			if filepath.Base(filepath.Dir(file)) != docs.PagesFolder {
				files++
			}
		})
	}
	switch {
	case others == 0 && files == 0:
		return "", nil
	case others == 0:
		return count(files, "file", "files") + " that are not pages", nil
	case len(names) == 0:
		return count(others, "other page", "other pages"), nil
	case others > len(names):
		return strings.Join(names, ", ") + " and " + count(others-len(names), "more page", "more pages"), nil
	}
	return strings.Join(names, ", "), nil
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// setAI closes the Volume of a book or series to AI, or opens it.
func setAI(args features.ServiceArgs, d Deps, page, ai string) (project string, err error) {
	if !slices.Contains([]string{AIOff, AIAdvise, AIDraft}, ai) {
		return "", fmt.Errorf("what an AI may do is %s, %s or %s", AIOff, AIAdvise, AIDraft)
	}
	// Whether a model may read a book is for a person to say, never for one
	if args.Principal.Kind != features.PrincipalUser {
		return "", errors.New("only a person may say what an AI may do with a book")
	}
	if project, err = ProjectOf(args, d, page); err != nil {
		return "", err
	}
	if project == "" {
		return "", ErrNone
	}
	v, err := aiOf(args, d, project)
	if err != nil {
		return "", err
	}
	if v == nil {
		return "", ErrNone
	}
	if !v.Write {
		return "", errors.New("you may read this book and not change what an AI may do with it")
	}
	if (ai == AIOff) == (v.AI == AIOff) {
		return project, nil
	}
	if ai == AIOff && v.Beside != "" {
		return "", fmt.Errorf("AI cannot be turned off for %s alone, because it is kept in one Library with %s", v.Title, v.Beside)
	}
	pages, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", []string{project}), Fields: []string{"volume"}})
	if err != nil || len(pages) == 0 {
		return "", errors.Join(ErrNone, err)
	}
	volume, err := strconv.ParseUint(str(pages[0]["volume"]), 10, 64)
	if err != nil {
		return "", errors.New("the book's Library is not known")
	}
	if d.Docs.Volumes == nil {
		return "", errors.New("there are no Libraries here")
	}
	resp := d.Docs.Volumes.SetClosed(volumeservice.SetClosedArgs{ServiceArgs: args, VolumeID: volume, Closed: ai == AIOff})
	switch {
	case resp.Common.Code == http.StatusForbidden:
		return "", errors.New("only those who may change the Library the book is kept in may turn AI off or on for it")
	case resp.Common.Code >= 300:
		return "", errors.New(resp.Common.Message)
	}
	return project, nil
}

// WorkView is a writing project as the Context view lists it: its switch
// covers its text and its story bible (forge 16e-6).
type WorkView struct {
	Scope   string `json:"scope"`
	Title   string `json:"title"`
	Fiction bool   `json:"fiction"`
	Closed  bool   `json:"closed"` // to AI, by those who may change it
}

func worksFor(args features.ServiceArgs, d Deps) ([]WorkView, error) {
	all, err := works(args.Context(), d, args.Principal.TenantID)
	if err != nil {
		return nil, err
	}
	of := map[string]fiction.Work{}
	for _, w := range all {
		if w.Page == w.Project {
			of[w.Page] = w
		}
	}
	out := []WorkView{}
	if len(of) == 0 {
		return out, nil
	}
	pages, err := find(args, d.Docs.Records, data.Query{Entity: docs.EntityPage, Filter: oneOf("_id", slices.Sorted(maps.Keys(of))), Fields: []string{"volume", "ancestors", "trashedAt"}})
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if w := of[str(p["_id"])]; p["trashedAt"] == nil && docs.MayPage(args.Context(), args.Principal, str(p["volume"]), p, "read") {
			out = append(out, WorkView{Scope: w.Scope(), Title: w.Title, Fiction: w.Fiction, Closed: d.Docs.VolumeClosed(args.Principal, str(p["volume"]))})
		}
	}
	slices.SortFunc(out, func(a, b WorkView) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), strings.Compare(a.Scope, b.Scope))
	})
	return out, nil
}

func contributeAI(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: WorksQuery, Source: manuscript.AppID},
		Title:       "Writing projects",
		Description: "The writing projects the reader may read, books and series among them, by title: {works: [{scope (project:<page>, the switch of its text and story bible in a workspace's context), title, fiction (whether it is invented: an AI is given such a one only where it is named, worked in or switched on), closed (whether it is closed to AI everywhere)}]}. For the Context view.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelNever, // it names what is closed to AI
		Run: func(f live.Feed) error {
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				got, err := worksFor(args, d)
				return map[string]any{"works": got}, err
			}, manuscript.EntitySeries)
		},
	})
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: AIQuery, Source: manuscript.AppID},
		Title:       "What an AI may do with a book",
		Description: "What an AI may do with the book a page is in, or with every book of its series: {project, title, series (whether it holds for a whole series), ai: off (no model is ever given a word of it), advise (reads and suggests when asked, and drafts nothing new) or draft (drafts new text too, as suggestions), fiction (whether it is invented: such a book is left out of a search that does not name it, and what is given of it is marked), write (whether the reader may change it), beside (what else is kept in its Library, for which AI cannot be turned off for it alone)}. For those who may read the book; null for anyone else.",
		Params:      json.RawMessage(`{"type":"object","properties":{"page":{"type":"string","description":"A page of the book, by id"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"page":"0N3K"}`)},
		Model:       live.ModelMay,
		Run: func(f live.Feed) error {
			var p struct{ Page string }
			_ = json.Unmarshal(f.Params(), &p)
			return follow(f, deps(), func(args features.ServiceArgs, d Deps) (any, error) {
				if p.Page == "" {
					return nil, nil
				}
				project, err := ProjectOf(args, d, p.Page)
				if err != nil || project == "" {
					return nil, err
				}
				v, err := aiOf(args, d, project)
				if v == nil {
					return nil, err
				}
				return v, err
			})
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SetAIID, Source: manuscript.AppID, Order: 1470}, Title: "Set AI for a book", Category: "Writing",
		Description: "Closes a book, or the whole series it is in, to AI, or opens it, as the run's principal, who must be a person: with off, no model is given a word of it from then on, whoever asks. It marks the Library the book is kept in, so it is refused while other things are kept there. Whether an AI may draft is the writing project's, set after it with docs.project.set.",
		Example:     "Set AI for a book to off, when its author chooses Off on its Setup page",
		Tags:        []string{"book", "ai", "off", "privacy", "switch"},
		Kinds:       []string{uinodes.KindHandler, livenodes.KindAction, cognition.KindFunction},
		Effects:     true, External: true,
		Sample: cognition.Values{"project": "0N3K", "message": ""},
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("page", "Page", "string", "A page of the book"),
			cognition.DataPin("ai", "AI", "string", "off, advise or draft"),
		}, Out: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.ExecPin("failed", "Failed"),
			cognition.DataPin("project", "Project", "string", "The writing project it holds for"),
			cognition.DataPin("message", "Message", "string", "Why not, in a sentence for the person"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			ai, _ := cognition.Get[string](in, "ai")
			project, err := setAI(x.ServiceArgs, deps(), page, ai)
			if err != nil {
				return cognition.Values{"project": "", "message": err.Error()}, "failed", nil
			}
			return cognition.Values{"project": project, "message": ""}, cognition.Then, nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: AgainID, Source: manuscript.AppID, Order: 1471}, Title: "Look again after AI", Category: "Writing",
		Description: "Brings what search keeps of a book's story bible and pages in step with what an AI may do with it, after that changed: closed, the numbers a model made of them are dropped and only words find them; opened, they are made again. Its document files are looked at by the index itself. The run fails when it could not, so a job tries again.",
		Example:     "Look again after AI, in the job a change of a writing project's AI starts",
		Tags:        []string{"book", "ai", "search", "index"},
		Kinds:       []string{livenodes.KindTrigger, livenodes.KindAction},
		Effects:     true, External: true,
		Pins: cognition.Pins{In: []cognition.Pin{
			cognition.ExecPin(cognition.Then, "Then"),
			cognition.DataPin("project", "Project", "string", "The writing project, by its page's id"),
		}, Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			project, _ := cognition.Get[string](in, "project")
			d := deps()
			svc := features.ServiceArgs{Ctx: x.Context(), Principal: features.ServicePrincipalFor(x.Principal.TenantID, manuscript.AppID), Meta: x.Meta}
			resp := d.Chronicle().Reindex(chronicleservice.ReindexArgs{ServiceArgs: svc, Scope: chronicle.ScopeProject + project})
			if resp.Common.Code >= 300 {
				return nil, "", fmt.Errorf("the story bible: %s", resp.Common.Message)
			}
			if s, ok := d.Docs.Records.Search.(interface {
				Again(args features.ServiceArgs) error
			}); ok {
				if err := s.Again(svc); err != nil {
					return nil, "", fmt.Errorf("the pages: %w", err)
				}
			}
			return nil, cognition.Then, nil
		},
	})
}
