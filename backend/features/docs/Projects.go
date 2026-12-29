package docs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// EntityProject is the writing project entity type's id (forge 35f-1).
const EntityProject = "docsProject"

// Project is a writing project (forge 35f-1): a page subtree with its
// kind, mode, style profile, glossary and reference subpage.
type Project struct {
	ID    string `json:"_id"`
	Page  string `json:"page"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Mode  string `json:"mode,omitempty"`
	Draft bool   `json:"draft"`
	// AI is what the app that made it says an AI may do with it (forge
	// 81c-1): off, advise or draft; empty when none does, as Docs' own
	AI string `json:"ai,omitempty"`
	// Factual is whether what it tells is true rather than invented, when
	// somebody chose (forge 77g-8)
	Factual     *bool       `json:"factual,omitempty"`
	Audience    string      `json:"audience,omitempty"`
	Voice       string      `json:"voice,omitempty"`
	Tense       string      `json:"tense,omitempty"`
	PointOfView string      `json:"pointOfView,omitempty"`
	Spelling    string      `json:"spelling,omitempty"`
	Avoid       []string    `json:"avoid,omitempty"`
	Prefer      []string    `json:"prefer,omitempty"`
	StyleNote   string      `json:"styleNote,omitempty"`
	Examples    []string    `json:"examples,omitempty"`
	Glossary    []text.Term `json:"glossary,omitempty"`
	Reference   string      `json:"reference,omitempty"`
	StyleGuide  string      `json:"styleGuide,omitempty"`
	// Checks are the continuity checks it runs (forge 35f-3), by graph id;
	// the built-ins for its kind when empty
	Checks []string `json:"checks,omitempty"`
	// Hardness is a sci-fi project's (forge 35f-4): soft, medium or hard
	Hardness string `json:"hardness,omitempty"`
}

// ReferencePage is one page of a project's reference subpage, as its
// derived Markdown with suggestions rejected.
type ReferencePage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Markdown string `json:"markdown"`
}

// MaxReferenceBytes caps the reference a round reads, in all.
const MaxReferenceBytes = 64 << 10

// WritingContext is the writing project pageID is in, nearest first, and
// its reference pages the caller may read (the reference page and its
// subpages, out of the trash, depth first by rank, at most
// MaxReferenceBytes), for the writer modes (forge 35f-1). ok is false
// when the page is in no project or the caller may not read it.
func (d Deps) WritingContext(args features.ServiceArgs, pageID string) (Project, []ReferencePage, bool, error) {
	if d.Records.Projections == nil {
		return Project{}, nil, false, nil
	}
	page, failed := readPage(args, CollabDeps{Root: d.Root, Records: d.Records}, pageID)
	if failed != nil {
		return Project{}, nil, false, nil
	}
	if !MayPage(args.Context(), args.Principal, fmt.Sprint(page["volume"]), page, "read") {
		return Project{}, nil, false, nil
	}
	chain := []string{pageID}
	if anc, ok := page["ancestors"].([]any); ok {
		for i := len(anc) - 1; i >= 0; i-- {
			chain = append(chain, fmt.Sprint(anc[i]))
		}
	}
	value, _ := json.Marshal(chain)
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, "docs")}
	res, err := data.Find(svc, d.Records, data.Query{Entity: EntityProject, Filter: &data.Filter{Field: "page", Op: "in", Value: value}, Limit: 50})
	if err != nil {
		return Project{}, nil, false, err
	}
	byPage := map[string]Project{}
	for _, r := range res.Records {
		raw, _ := json.Marshal(r)
		var p Project
		if json.Unmarshal(raw, &p) == nil {
			byPage[p.Page] = p
		}
	}
	var project Project
	found := false
	for _, id := range chain {
		if p, ok := byPage[id]; ok {
			project, found = p, true
			break
		}
	}
	if !found {
		return Project{}, nil, false, nil
	}
	return project, d.referencePages(args, project.Reference), true, nil
}

func (d Deps) referencePages(args features.ServiceArgs, ref string) []ReferencePage {
	if ref == "" {
		return nil
	}
	root, failed := readPage(args, CollabDeps{Root: d.Root, Records: d.Records}, ref)
	if failed != nil || root["trashedAt"] != nil {
		return nil
	}
	value, _ := json.Marshal(ref)
	svc := features.ServiceArgs{Ctx: args.Context(), Principal: features.ServicePrincipalFor(args.Principal.TenantID, "docs")}
	res, err := data.Find(svc, d.Records, data.Query{Entity: EntityPage, Filter: &data.Filter{Field: "ancestors", Op: "contains", Value: value}})
	byParent := map[string][]map[string]any{}
	if err == nil {
		for _, r := range res.Records {
			p := map[string]any{}
			for k, v := range r {
				var x any
				_ = json.Unmarshal(v, &x)
				p[k] = x
			}
			if p["trashedAt"] == nil {
				byParent[fmt.Sprint(p["parent"])] = append(byParent[fmt.Sprint(p["parent"])], p)
			}
		}
	}
	for _, kids := range byParent {
		sort.SliceStable(kids, func(i, j int) bool { return fmt.Sprint(kids[i]["rank"]) < fmt.Sprint(kids[j]["rank"]) })
	}
	var out []ReferencePage
	total := 0
	var add func(p map[string]any) bool
	add = func(p map[string]any) bool {
		id := fmt.Sprint(p["_id"])
		volume := fmt.Sprint(p["volume"])
		if MayPage(args.Context(), args.Principal, volume, p, "read") {
			if dir, err := VolumeDir(d.Root, args.Principal, volume); err == nil {
				volumeservice.Hold(args.Context(), dir, dir)
				if raw, err := os.ReadFile(dir + "/" + PagesFolder + "/" + id + ".doc.json"); err == nil {
					if doc, err := prosemirror.Parse(raw); err == nil {
						md := strings.TrimSpace(prosemirror.BriefPictures(prosemirror.Markdown(prosemirror.RejectSuggestions(doc))))
						title := strings.TrimSpace(fmt.Sprint(p["title"]))
						if title == "" || title == "<nil>" {
							title = "Untitled"
						}
						if total+len(md) > MaxReferenceBytes {
							return false
						}
						total += len(md)
						out = append(out, ReferencePage{ID: id, Title: title, Markdown: md})
					}
				}
			}
		}
		for _, k := range byParent[id] {
			if !add(k) {
				return false
			}
		}
		return true
	}
	add(root)
	return out
}

// ProjectAccess gives the writing projects p may read, and which of them p
// may write (forge 81b-1: chronicle.SetProjectAccess, so a book's story
// bible is read and kept by those who read and write the book). Who may is
// asked of each project's page as it is now, wherever it was moved.
func ProjectAccess(ctx context.Context, d data.Deps, p features.Principal) []chronicle.ProjectGrant {
	if d.Projections == nil {
		return nil
	}
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(p.TenantID, "docs")}
	find := func(q data.Query) []map[string]any {
		var out []map[string]any
		for {
			res, err := data.Find(svc, d, q)
			if err != nil {
				return out // no access rather than a guess: Docs is not installed, for one
			}
			for _, r := range res.Records {
				m := map[string]any{}
				for k, v := range r {
					var x any
					_ = json.Unmarshal(v, &x)
					m[k] = x
				}
				out = append(out, m)
			}
			if res.Next == "" {
				return out
			}
			q.Cursor = res.Next
		}
	}
	var pages []string
	for _, r := range find(data.Query{Entity: EntityProject, Fields: []string{"page"}}) {
		if id, _ := r["page"].(string); id != "" {
			pages = append(pages, id)
		}
	}
	if len(pages) == 0 {
		return nil
	}
	value, _ := json.Marshal(pages)
	var out []chronicle.ProjectGrant
	for _, page := range find(data.Query{Entity: EntityPage, Filter: &data.Filter{Field: "_id", Op: "in", Value: value}, Fields: []string{"volume", "ancestors"}}) {
		volume := fmt.Sprint(page["volume"])
		if !MayPage(ctx, p, volume, page, "read") {
			continue
		}
		out = append(out, chronicle.ProjectGrant{Scope: chronicle.ScopeProject + fmt.Sprint(page["_id"]), Write: MayPage(ctx, p, volume, page, "write")})
	}
	return out
}

// Closed tells whether the page's Volume is closed to AI (forge 81c-1). A
// page that is gone is, since nobody can say otherwise any more; an error
// says that it cannot be told now.
func (d Deps) Closed(ctx context.Context, tenant uint64, page string) (bool, error) {
	if d.Records.Projections == nil {
		return false, errors.New("pages are not available here")
	}
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "docs")}
	r, _, err := data.Get(svc, d.Records, EntityPage, page)
	if err != nil {
		return false, err
	}
	var volume string
	if r == nil || json.Unmarshal(r["volume"], &volume) != nil {
		return true, nil
	}
	return d.VolumeClosed(svc.Principal, volume), nil
}

// VolumeClosed tells whether a Volume of p's tenant is closed to AI, as one
// that is gone is.
func (d Deps) VolumeClosed(p features.Principal, volume string) bool {
	dir, err := VolumeDir(d.Root, p, volume)
	return err != nil || volumeservice.ClosedToAI(dir, dir)
}

// Words an AI may add to a project whose AI is advise, in one go, beside
// what it replaces: a clause mended, never a passage drafted.
const adviseWords = 40

// AIAdvise is a project's AI that reads and suggests, and drafts nothing new.
const AIAdvise = "advise"

// MayAdd tells whether an AI may put in the words it wants to where was
// words were (forge 81c-1); the error says where a person changes that.
func (p Project) MayAdd(was, words int) error {
	if p.AI != AIAdvise || words-was <= max(adviseWords, was/2) {
		return nil
	}
	return errors.New("this is new text, and what an AI may do with “" + p.Name + "” is check and advise: it may mend a sentence or shorten one, and not draft new passages. Say so in a sentence, and that its author may choose “Draft too” under AI on the book’s Setup page; then say in words what the passage could do, or ask questions that help them write it")
}

// Profile is the project's style profile as plain text for a prompt.
func (p Project) Profile() string {
	var b strings.Builder
	line := func(name, v string) {
		if strings.TrimSpace(v) != "" {
			fmt.Fprintf(&b, "- %s: %s\n", name, strings.TrimSpace(v))
		}
	}
	fmt.Fprintf(&b, "Writing project %q (%s)\n", p.Name, p.Kind)
	if p.Draft {
		b.WriteString("- Drafting: you may draft new text, always as suggestions.\n")
	} else {
		b.WriteString("- Drafting: do not draft new prose; critique, and suggest edits to the person's own text.\n")
	}
	line("Audience", p.Audience)
	line("Voice", p.Voice)
	line("Tense", p.Tense)
	line("Point of view", p.PointOfView)
	line("Spelling", map[string]string{"us": "US English", "uk": "UK English"}[p.Spelling])
	line("Avoid", strings.Join(p.Avoid, ", "))
	line("Prefer", strings.Join(p.Prefer, ", "))
	line("Style note", p.StyleNote)
	if len(p.Glossary) > 0 {
		var terms []string
		for _, t := range p.Glossary {
			s := t.Term
			if len(t.Avoid) > 0 {
				s += " (not " + strings.Join(t.Avoid, ", ") + ")"
			}
			terms = append(terms, s)
		}
		line("Glossary", strings.Join(terms, "; "))
	}
	for i, e := range p.Examples {
		if strings.TrimSpace(e) != "" {
			fmt.Fprintf(&b, "\nExample of the person's voice %d:\n%s\n", i+1, strings.TrimSpace(e))
		}
	}
	return b.String()
}

// StyleGuide is the house style a technical project follows (forge
// 35f-2): its styleGuide page's text when the caller may read it, else the
// built-in house style; nothing for a project of another kind without a
// style guide page.
func (d Deps) StyleGuide(args features.ServiceArgs, p Project) (string, string) {
	if p.StyleGuide != "" {
		if pages := d.referencePages(args, p.StyleGuide); len(pages) > 0 {
			return pages[0].Title, pages[0].Markdown
		}
	}
	if p.Kind == "technical" {
		return "House style", HouseStyle()
	}
	return "", ""
}
