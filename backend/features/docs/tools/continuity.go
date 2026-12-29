package docstools

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// Continuity checks (forge 35f-3): each is a graph of the docs.check kind,
// given a chapter, the story bible entries it touches and the project, and
// giving findings; Check continuity runs a project's chosen checks and
// turns their findings into comments on their quotes.
const (
	// KindCheck is the continuity check graph kind.
	KindCheck = "docs.check"
	// CheckTemplateID is the check the built-ins are copies of.
	CheckTemplateID = "docsCheckTemplate"
	// ContinuityID is the Check continuity node.
	ContinuityID = "docs.checkContinuity"
	// SimilarNamesID is the node finding names too alike.
	SimilarNamesID = "text.similarNames"
)

//go:embed checks/docsCheckTemplate.json
var checkTemplateJSON []byte

//go:embed checks/docsCheckPhysics.json
var checkPhysicsJSON []byte

// ContinuityCheck is a built-in continuity check: the template with its
// own instructions.
type ContinuityCheck struct {
	ID           string
	Name         string
	Instructions string
	// Kinds are the project kinds it runs in by default (forge 35f-4);
	// every fiction kind when empty
	Kinds []string
	// Own is a graph of its own in place of the template's copy (forge
	// 35f-4: Physics and distances)
	Own []byte
}

// ContinuityChecks are the built-in checks, in the order they run.
var ContinuityChecks = []ContinuityCheck{
	{ID: "docsCheckTraits", Name: "Physical traits",
		Instructions: "Look only at physical facts: eye and hair colour, height, build, scars, age and how it changes with the story's time, and distances and travel times between places. A character's eyes green in the bible and grey in the chapter is a finding; so is a two-day ride that the chapter makes in an hour."},
	{ID: "docsCheckKnowledge", Name: "Who knows what",
		Instructions: "Look only at knowledge: a character acting on, or saying, something they cannot know yet by this point (a secret told them only later, an event they did not see and nobody told them), and a character forgetting what they already learnt."},
	{ID: "docsCheckTimeline", Name: "Timeline",
		Instructions: "Look only at time: the order of events against the bible's story events and dates in the story's calendar, seasons, moons and days of the week, a character's age against the years that passed, and a day that has two mornings."},
	{ID: "docsCheckMagic", Name: "Magic rules", Kinds: []string{"fantasy"},
		Instructions: "Look only at the rules of the world: magic, technology or physics used in a way a magic rule, technology or physical rule entry forbids, without paying its cost, or beyond its limits. A spell the bible says needs blood worked without any is a finding."},
	{ID: "docsCheckAbsent", Name: "Dead and absent characters",
		Instructions: "Look only at who is present: a character whose Status is Dead or Missing speaking or acting (other than in a memory, a dream or a flashback the text marks), and a character the chapter placed elsewhere appearing in a scene without getting there."},
	{ID: "docsCheckNames", Name: "Names and spellings",
		Instructions: "Look only at names: a character, place, faction or object spelled differently from its bible entry or from elsewhere in the chapter (Corwin and Corwen), an alias used before the character earned it, and a title or rank that changes without cause."},
	{ID: "docsCheckTech", Name: "Technology", Kinds: []string{"scifi"},
		Instructions: "Look only at technology and the setting's rules of physics: a technology used beyond what its bible entry says it can do, without its cost or limits, by someone the bible says does not have it, or before it exists on the timeline; and a physical rule entry broken (no faster-than-light messages, jump drives that need a gravity well) without cause. A ship jumping from deep space when jumps need a gravity well is a finding. Leave travel times and light delay to the Physics and distances check."},
	{ID: "docsCheckPhysics", Name: "Physics and distances", Kinds: []string{"scifi"}, Own: checkPhysicsJSON},
}

// Graph is the check's graph made from the template.
func (c ContinuityCheck) Graph(template cognition.Graph) (cognition.Graph, error) {
	var g cognition.Graph
	if c.Own != nil {
		if err := json.Unmarshal(c.Own, &g); err != nil {
			return g, err
		}
		g.ID, g.Name, g.Version = c.ID, c.Name, 0
		return g, nil
	}
	raw, _ := json.Marshal(template)
	if err := json.Unmarshal(raw, &g); err != nil {
		return g, err
	}
	if strings.Contains(c.Instructions, "{{") {
		return g, fmt.Errorf("%s's instructions hold {{, which the template would run", c.ID)
	}
	i := slices.IndexFunc(g.Nodes, func(n cognition.Node) bool { return n.ID == "instructions" })
	if i < 0 {
		return g, fmt.Errorf("the check template has no instructions node")
	}
	cfg := map[string]any{}
	if err := json.Unmarshal(g.Nodes[i].Config, &cfg); err != nil {
		return g, err
	}
	cfg["template"] = c.Instructions
	g.Nodes[i].Config, _ = json.Marshal(cfg)
	g.ID, g.Name, g.Version = c.ID, c.Name, 0
	g.Description = "A continuity check (forge 35f-3), " + c.Name + ": " + c.Instructions + " Made from " + CheckTemplateID + "; copy it to make a check of your own."
	return g, nil
}

// CheckIDs are the checks a project runs: its own choice, else the
// built-ins for its kind (a sci-fi project's, forge 35f-4, those of
// other fiction, forge 81b-1, else a fantasy one's).
func CheckIDs(p docs.Project) []string {
	if len(p.Checks) > 0 {
		return p.Checks
	}
	kind := p.Kind
	if kind != "scifi" && kind != "fiction" {
		kind = "fantasy"
	}
	var ids []string
	for _, c := range ContinuityChecks {
		if len(c.Kinds) == 0 || slices.Contains(c.Kinds, kind) {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// Finding is one finding of a check, as Check continuity gives it.
type Finding struct {
	Check    string `json:"check"`
	Quote    string `json:"quote"`
	Entry    string `json:"entry,omitempty"`
	Message  string `json:"message"`
	Severity string `json:"severity,omitempty"`
	Found    bool   `json:"found"`             // the quote is in the chapter
	Comment  string `json:"comment,omitempty"` // the comment made of it
}

// maxBible caps the bible a check reads.
const maxBible = 16 << 10

// Bible is the story bible entries a chapter touches, as the checks read
// them: the Chronicle entries the caller may read (theirs, the tenant's
// shared and the project's) found by the chapter's text, one paragraph
// each. Of fiction, those of the page's own work (forge 77g-8).
func Bible(args features.ServiceArgs, r retrievalservice.Service, page, chapter string) string {
	if r == nil || strings.TrimSpace(chapter) == "" {
		return ""
	}
	q := chapter
	if len([]rune(q)) > 4000 {
		q = string([]rune(q)[:4000])
	}
	res := r.Retrieve(retrievalservice.RetrieveArgs{ServiceArgs: args, Query: q, TopK: 40, Sources: []string{"chronicle"},
		Fiction: fiction.Rule{Also: fiction.Scope(args.Context(), args.Principal.TenantID, page)}})
	if res.Common.Code >= 300 {
		return ""
	}
	var b strings.Builder
	for _, s := range res.Segments {
		para := "## " + s.Title + "\n" + strings.TrimSpace(s.Text) + "\n\n"
		if b.Len()+len(para) > maxBible {
			break
		}
		b.WriteString(para)
	}
	return strings.TrimSpace(b.String())
}

func contributeContinuity(reg *extensions.Registry, deps func() Deps) {
	cognition.Kinds.Register(reg, cognition.Kind{
		Descriptor: extensions.Descriptor{ID: KindCheck, Order: 40, Source: source},
		Title:      "Continuity check",
		Events:     []string{cognition.EventCall},
		Description: "A continuity check of the fiction writer modes (forge 35f-3), run by Check continuity from On call with the chapter's Markdown, the story bible entries it touches and the writing project. " +
			"Keep it to one kind of fact and one model call; copy a built-in check and choose the copy in the project's checks to make your own",
		Returns: "findings: [{quote, entry, message, severity}], each quote copied exactly from the chapter",
	})
	var template cognition.Graph
	if err := json.Unmarshal(checkTemplateJSON, &template); err != nil {
		panic("docstools: docsCheckTemplate.json: " + err.Error()) // embedded, so a test catches it
	}
	template.ID = CheckTemplateID
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: CheckTemplateID, Order: 730, Source: source}, Graph: template, Editable: true})
	for i, c := range ContinuityChecks {
		g, err := c.Graph(template)
		if err != nil {
			panic("docstools: " + c.ID + ": " + err.Error())
		}
		cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: c.ID, Order: 731 + i, Source: source}, Graph: g, Editable: true})
	}

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: ContinuityID, Source: source, Order: 485}, Title: "Check continuity", Category: "Docs",
		Description: "Checks a Docs page (a chapter) against its story bible (forge 35f-3): reads the page as the run's principal, finds the Chronicle entries it touches, runs each continuity check (the writing project's checks, else the built-ins for its kind, sci-fi's or fantasy's; or Checks when given) one after another, and with Comment on adds a comment on each finding's quote that is in the page. " +
			"Gives the findings [{check, quote, entry, message, severity, found, comment}] and how many comments it added; a check that fails is skipped and named in skipped.",
		Example: "Check continuity of the open chapter with Comment on, then a toast saying how many comments it added",
		Tags:    []string{"docs", "writing", "fiction", "continuity", "story bible", "check", "comments"},
		Model:   true, Effects: true,
		Kinds:  []string{cognition.KindFunction, cognition.KindAgent, livenodes.KindAction, livenodes.KindTrigger, "ui.handler"},
		Sample: cognition.Values{"findings": []any{}, "comments": 0, "skipped": []any{}, "error": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, "Then"),
				{ID: "page", Name: "Page", Type: "string", Description: "The chapter's page id"},
				{ID: "checks", Name: "Checks", Type: "json", Optional: true, Description: "The check graphs' ids to run, in place of the project's"},
				{ID: "comment", Name: "Comment", Type: "bool", Optional: true, Description: "Add a comment on each finding's quote, as the run's principal"},
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, "Then"),
				cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("findings", "Findings", "json", "[{check, quote, entry, message, severity, found, comment}]"),
				cognition.DataPin("comments", "Comments", "number", "How many comments it added"),
				cognition.DataPin("skipped", "Skipped", "json", "The checks that failed or do not exist, by id"),
				cognition.DataPin("error", "Error", "string", "Why the page could not be read"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			page, _ := cognition.Get[string](in, "page")
			fail := func(msg string) (cognition.Values, string, error) {
				return cognition.Values{"findings": []any{}, "comments": 0, "skipped": []any{}, "error": msg}, "failed", nil
			}
			d := deps()
			read, err := Read(x.ServiceArgs, d, page)
			if err != nil {
				return fail(err.Error())
			}
			chapter := fmt.Sprint(read["markdown"])
			project, _, inProject, _ := docs.Deps{Root: d.Root, Records: d.Records}.WritingContext(x.ServiceArgs, page)
			checks := CheckIDs(project)
			if raw, ok := in["checks"]; ok && raw != nil {
				var given []string
				b, _ := json.Marshal(raw)
				if json.Unmarshal(b, &given) == nil && len(given) > 0 {
					checks = given
				}
			}
			var projectValue any
			if inProject {
				projectValue = map[string]any{"name": project.Name, "kind": project.Kind, "tense": project.Tense, "pointOfView": project.PointOfView, "styleNote": project.StyleNote, "hardness": project.Hardness}
			}
			bible := Bible(x.ServiceArgs, d.Retrieval, page, chapter)
			findings := []Finding{}
			skipped := []any{}
			for _, id := range checks {
				out, err := x.Call(id, cognition.Values{"chapter": chapter, "bible": bible, "project": projectValue})
				if err != nil {
					skipped = append(skipped, id)
					continue
				}
				var got []Finding
				b, _ := json.Marshal(out["findings"])
				_ = json.Unmarshal(b, &got)
				for _, f := range got {
					f.Check, f.Quote, f.Message = id, strings.TrimSpace(f.Quote), strings.TrimSpace(f.Message)
					if f.Quote == "" || f.Message == "" {
						continue
					}
					f.Found = strings.Contains(chapter, f.Quote)
					findings = append(findings, f)
				}
			}
			comments := 0
			if c, _ := cognition.Get[bool](in, "comment"); c && d.Bus != nil {
				if b := d.Bus(); b != nil {
					for i, f := range findings {
						if !f.Found {
							continue
						}
						if id, ok := comment(x.ServiceArgs, b, page, f); ok {
							findings[i].Comment = id
							comments++
						}
					}
				}
			}
			list := make([]any, len(findings))
			for i, f := range findings {
				var m map[string]any
				b, _ := json.Marshal(f)
				_ = json.Unmarshal(b, &m)
				list[i] = m
			}
			return cognition.Values{"findings": list, "comments": comments, "skipped": skipped, "error": ""}, cognition.Then, nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: SimilarNamesID, Source: source, Order: 486}, Title: "Similar names", Category: "Text",
		Description: "Finds names too alike to tell apart on the page, without a model (forge 35f-3): pairs whose spellings differ by a letter or two for their length, or that share their opening and ending (Corwin and Corwen, Kael and Kaelen), ignoring case and accents. For checking a book's characters and places, or a generated name against them.",
		Example:     `Similar names of the story bible's character titles ["Corwin", "Corwen", "Sela"], giving [{a: "Corwin", b: "Corwen", why: "one letter apart"}]`,
		Tags:        []string{"writing", "fiction", "names", "check", "similarity"},
		Sample:      cognition.Values{"pairs": []any{}},
		Pins: cognition.Pins{
			In:  []cognition.Pin{{ID: "names", Name: "Names", Type: "json", Description: "The names, as a list of strings"}},
			Out: []cognition.Pin{cognition.DataPin("pairs", "Pairs", "json", "[{a, b, why}], each pair once, in the names' order")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var names []string
			b, _ := json.Marshal(in["names"])
			_ = json.Unmarshal(b, &names)
			pairs := []any{}
			for _, p := range text.SimilarNames(names) {
				pairs = append(pairs, map[string]any{"a": p.A, "b": p.B, "why": p.Why})
			}
			return cognition.Values{"pairs": pairs}, "", nil
		},
	})
}

// comment adds a comment on f's quote as args' principal.
func comment(args features.ServiceArgs, b *bus.Bus, page string, f Finding) (string, bool) {
	body := f.Message
	if f.Entry != "" {
		body += "\n\n*Story bible: " + f.Entry + "*"
	}
	name := f.Check
	for _, c := range ContinuityChecks {
		if c.ID == f.Check {
			name = c.Name
		}
	}
	body = "**Continuity (" + name + ")**: " + body
	raw, _ := json.Marshal(map[string]any{"page": page, "body": body, "quote": f.Quote})
	id := fmt.Sprint(features.NewTSID())
	res := b.Execute(bus.Request{ServiceArgs: args, ID: "continuity-" + id, Type: "docs.comment.add", Target: id, Args: raw})
	return id, res.Common.Code < 300
}
