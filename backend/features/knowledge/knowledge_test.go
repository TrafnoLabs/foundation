package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chronicleimpl "github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice/impl"
	chronicletools "github.com/SgtFlame/foundation/backend/features/chronicle/tools"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	conversationsettings "github.com/SgtFlame/foundation/backend/features/conversation/settings"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	kbtools "github.com/SgtFlame/foundation/backend/features/kb/tools"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	retrievalcontext "github.com/SgtFlame/foundation/backend/features/retrieval/context"
	"github.com/SgtFlame/foundation/backend/features/retrieval/retrievaltest"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	retrievalsettings "github.com/SgtFlame/foundation/backend/features/retrieval/settings"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

const chatDefaults = `{"enabled": true, "preset": "", "lexicalSemantic": 0, "chronicleLibrary": 0, "topK": 8, "sources": {"library": true, "chronicle": true, "records": false, "web": true}}`

// settings are a person's; what is not there is the retrieval's default.
type settings map[string]string

func (s settings) Resolved(args features.ServiceArgs, section string) (json.RawMessage, error) {
	if v, ok := s[section]; ok {
		return json.RawMessage(v), nil
	}
	return retrievaltest.Config{}.Resolved(args, section)
}

// asked keeps what the retrieval was asked, which it then does.
type asked struct {
	retrievalservice.Service
	got retrievalservice.RetrieveArgs
}

func (a *asked) Retrieve(args retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	a.got = args
	return a.Service.Retrieve(args)
}

const notes, plans, guides = 7, 8, 9

type desk struct {
	t         *testing.T
	base      string
	reg       *extensions.Registry
	library   *retrievaltest.Library
	conf      settings
	asked     *asked
	unchecked []uint64
	entry     string // a Chronicle's id
	entries   chronicleservice.Service
	ticked    []uint64
}

// newDesk is a person with two Volumes, a Chronicle and Axiom's guides, the
// real sources and reading tools over them, and no AI key.
func newDesk(t *testing.T) *desk {
	d := &desk{t: t, base: t.TempDir(), reg: extensions.NewRegistry(), conf: settings{
		DefaultsID: chatDefaults, aisettings.PolicyID: `{}`,
		retrievalsettings.PresetsID: `{"presets": [{"id": "code", "title": "Look things up exactly", "lexicalSemantic": -4, "chronicleLibrary": 3, "topK": 5}]}`,
	}}
	d.reg.Declare(tools.Tools)
	d.reg.Declare(tools.Sources)
	d.reg.Declare(retrieval.Sources)
	d.reg.Declare(live.Calls)
	d.reg.Declare(conversation.ContextProviders)
	stores := retrievaltest.Contribute(d.reg, d.base)
	d.library = stores.Library
	d.asked = &asked{Service: retrievaltest.Service(d.reg, nil)}
	retrievalcontext.Contribute(d.reg, func() retrievalservice.Service { return d.asked })
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "t.db")))
	if err == nil {
		err = db.Migrate(gdb, chronicle.Models()...)
	}
	if err != nil {
		t.Fatal(err)
	}
	entries := chronicleimpl.New(chronicleimpl.WithDB(gdb))
	d.entries = entries
	kbtools.Contribute(d.reg, func() kbtools.Deps { return kbtools.Deps{Root: d.base, Retrieval: d.asked} })
	chronicletools.Contribute(d.reg, func() chronicletools.Deps { return chronicletools.Deps{Retrieval: d.asked, Entries: entries} })
	Contribute(d.reg, d.deps)

	d.mark("notes", volumeservice.Marker{ID: notes})
	d.mark("plans", volumeservice.Marker{ID: plans})
	global := filepath.Join(kbservice.TenantRoot(d.base, features.GlobalTenantID), volumeservice.ManagedFolder, "axiom-docs")
	mark(t, global, volumeservice.Marker{ID: guides, Managed: &volumeservice.Managed{Name: "axiom-docs", Title: "Axiom Documentation", Global: true}})
	d.write("notes/pricing.md", notes, "Prices", "We decided that pricing starts at twelve dollars a month.")
	d.write("plans/launch.md", plans, "Launch", "The launch pricing page goes live in March.")
	got := entries.Create(chronicleservice.CreateArgs{ServiceArgs: d.args(), EntryInput: chronicleservice.EntryInput{Type: "note", Title: "Pricing",
		ShortSummary: "Pricing is per person", FullContext: "Tried per seat and per company; per person won.", Fields: json.RawMessage(`{}`)}})
	if got.Common.Code >= 300 {
		t.Fatal(got.Common.Message)
	}
	d.entry = text(got.Entry.ID)
	_ = stores.Memory.Put(t.Context(), chronicle.Row{EntryID: got.Entry.ID, TenantID: 1, OwnerID: 1, Title: "Pricing", Text: "Pricing is per person"})
	_ = stores.Memory.Put(t.Context(), chronicle.Row{EntryID: 99, TenantID: 1, OwnerID: 2, Title: "Pricing doubts", Text: "Somebody else's private pricing doubts"})
	return d
}

func text(id uint64) string { b, _ := json.Marshal(id); return string(b) }

func (d *desk) args() features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.LocalPrincipal()}
}

func (d *desk) deps() Deps {
	return Deps{Root: d.base, Retrieval: d.asked, Config: d.conf, Unchecked: func(features.ServiceArgs) []uint64 { return d.unchecked },
		Entries: func() chronicleservice.Service { return d.entries },
		Person: func(features.ServiceArgs) Person {
			return Person{Name: "Maya Patel", Zone: "Pacific/Auckland", Apps: []string{"CRM"}, Checked: d.ticked}
		}}
}

func mark(t *testing.T, dir string, m volumeservice.Marker) {
	t.Helper()
	raw, _ := json.Marshal(m)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, volumeservice.MarkerFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (d *desk) mark(name string, m volumeservice.Marker) {
	mark(d.t, filepath.Join(kbservice.TenantRoot(d.base, 1), name), m)
}

func (d *desk) write(path string, volume uint64, heading, text string) {
	d.t.Helper()
	if err := d.library.AddFile(d.base, volume, path, heading, 1, text); err != nil {
		d.t.Fatal(err)
	}
}

// ask makes one of the live calls as a browser would.
func ask[T any](d *desk, id string, args any) (T, string) {
	d.t.Helper()
	var out T
	raw, _ := json.Marshal(args)
	for _, c := range live.Calls.All(d.reg) {
		if c.ID != id {
			continue
		}
		failed := c.Run(live.CallRun{ServiceArgs: d.args(), Args: raw, Emit: func(_ string, data any) {
			b, _ := json.Marshal(data)
			_ = json.Unmarshal(b, &out)
		}})
		if failed != nil {
			return out, failed.Message
		}
		return out, ""
	}
	d.t.Fatalf("no %s", id)
	return out, ""
}

func (d *desk) search(a SearchArgs) Found {
	d.t.Helper()
	got, failed := ask[Found](d, SearchID, a)
	if failed != "" {
		d.t.Fatalf("%+v: %s", a, failed)
	}
	return got
}

func titles(f Found) string {
	var out []string
	for _, p := range f.Passages {
		out = append(out, p.Title)
	}
	return strings.Join(out, " | ")
}

// A search finds what the person's chat finds, in its order, and says how
// it searched, what could not be done, and where each passage opens.
func TestSearchAsChat(t *testing.T) {
	d := newDesk(t)
	got := d.search(SearchArgs{Query: "what did we decide about pricing"})
	var chat []string
	for _, p := range conversation.ContextProviders.All(d.reg) {
		items, err := p.Gather(conversation.GatherArgs{ServiceArgs: d.args(), Text: "what did we decide about pricing", Settings: json.RawMessage(chatDefaults)})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			if it.Segment != nil {
				chat = append(chat, it.Title)
			}
		}
	}
	if titles(got) != strings.Join(chat, " | ") || len(chat) != 3 {
		t.Errorf("found %s, and chat %s", titles(got), strings.Join(chat, " | "))
	}
	if got.How != "Searched Libraries, Chronicles and Axiom's guides by words alone, up to 8 passages." {
		t.Errorf("how: %s", got.How)
	}
	if !strings.Contains(strings.Join(got.Notes, " "), "Only the words could be searched for") {
		t.Errorf("no key is not told: %v", got.Notes)
	}
	if f := d.asked.got.Meta.Feature; f != "" {
		t.Errorf("the chat's own search counts as %q", f)
	}
	for _, p := range got.Passages {
		if strings.Contains(p.Text, "private pricing doubts") {
			t.Error("another person's Chronicle")
		}
		switch {
		case p.Read == "notes/pricing.md":
			if p.Link != "workbench:volumeFile/notes%2Fpricing.md?line=1" || p.Where != "line 1" {
				t.Errorf("a file's passage: %+v", p)
			}
		case p.Read == "chronicle:"+d.entry:
			if p.Link != "workbench:chronicle/"+d.entry {
				t.Errorf("a Chronicle's: %+v", p)
			}
		}
	}
}

// What a call names wins over the preset it names, and that over the
// person's own settings; what is not there is refused with what is.
func TestSettings(t *testing.T) {
	d := newDesk(t)
	n := func(v int) *int { return &v }
	d.conf[DefaultsID] = `{"lexicalSemantic": 2, "chronicleLibrary": -1, "topK": 6, "sources": {"library": false, "chronicle": true}}`
	check := func(a SearchArgs, words, memory, count int, sources string) {
		t.Helper()
		a.Query = "pricing"
		d.search(a)
		q := d.asked.got
		slices.Sort(q.Sources)
		if q.LexicalSemantic != words || q.ChronicleLibrary != memory || q.TopK != count || strings.Join(q.Sources, " ") != sources || q.Meta.Feature != Feature {
			t.Errorf("%+v searched with %d %d %d %v as %q", a, q.LexicalSemantic, q.ChronicleLibrary, q.TopK, q.Sources, q.Meta.Feature)
		}
	}
	check(SearchArgs{}, 2, -1, 6, "chronicle library")
	if !slices.Equal(d.asked.got.VolumeIDs, []uint64{guides}) {
		t.Errorf("Libraries kept out of chat are searched: %v", d.asked.got.VolumeIDs)
	}
	check(SearchArgs{Preset: "look things up exactly"}, -4, 3, 5, "chronicle library")
	check(SearchArgs{Preset: "code", Words: n(5), Count: 3}, 5, 3, 3, "chronicle library")
	check(SearchArgs{In: []string{"volumes"}, Memory: n(-5)}, 2, -5, 6, "library")
	if d.asked.got.VolumeIDs != nil || !slices.Contains(d.asked.got.ExceptVolumeIDs, guides) {
		t.Errorf("only Libraries: %+v", d.asked.got)
	}
	check(SearchArgs{In: []string{"records"}}, 2, -1, 6, "records")
	for says, a := range map[string]SearchArgs{
		`code (Look things up exactly)`:                    {Preset: "deep"},
		`volumes, chronicles, guides, records`:             {In: []string{"mail"}},
		`there are notes, plans, Axiom Documentation`:      {Volume: "legal"},
		"words_or_meaning is from -5 to 5":                 {Words: n(6)},
		"count is from 1 to 20":                            {Count: 40},
		"a Library is looked in with in: volumes":          {Volume: "notes", In: []string{"records"}},
		"a book is looked for in Libraries and Chronicles": {Book: "Tides", In: []string{"guides"}},
	} {
		a.Query = "pricing"
		if _, failed := ask[Found](d, SearchID, a); !strings.Contains(failed, says) {
			t.Errorf("%+v: %q", a, failed)
		}
	}
}

// A connection's own settings (forge 77g-5) stand in for the chat's, under
// what a search names; without any it follows the chat.
func TestConnectionSettings(t *testing.T) {
	d := newDesk(t)
	d.conf[DefaultsID] = `{"lexicalSemantic": 2, "chronicleLibrary": -1, "topK": 50, "sources": {"library": false, "chronicle": true, "web": true}}`
	c, failed := ask[Choices](d, SettingsID, map[string]any{})
	if want := (Settings{LexicalSemantic: 2, ChronicleLibrary: -1, TopK: 20, Sources: map[string]bool{"library": false, "chronicle": true, "records": false}}); failed != "" || !reflect.DeepEqual(c.Chat, want) || len(c.Presets) != 1 {
		t.Errorf("%+v %s", c, failed)
	}
	own := &Settings{LexicalSemantic: 5, ChronicleLibrary: 1, TopK: 3, Sources: map[string]bool{"chronicle": false}}
	sent := func(words, memory, count int, sources string) {
		t.Helper()
		q := d.asked.got
		slices.Sort(q.Sources)
		if q.LexicalSemantic != words || q.ChronicleLibrary != memory || q.TopK != count || strings.Join(q.Sources, " ") != sources {
			t.Errorf("searched with %d %d %d %v", q.LexicalSemantic, q.ChronicleLibrary, q.TopK, q.Sources)
		}
	}
	d.search(SearchArgs{Query: "pricing", Settings: own})
	sent(5, 1, 3, "library")
	d.search(SearchArgs{Query: "pricing", Settings: own, Preset: "code", In: []string{"records"}})
	sent(-4, 3, 5, "records")
	if _, failed := ask[Found](d, RecallID, RecallArgs{Message: "what did we decide about pricing", Settings: own}); failed != "" {
		t.Error(failed)
	}
	sent(5, 1, 3, "library")
	for says, s := range map[string]Settings{
		"lexicalSemantic is from":       {LexicalSemantic: 6, TopK: 8},
		"passages is from 1 to 20":      {TopK: 21},
		`cannot be set to search "web"`: {TopK: 8, Sources: map[string]bool{"web": true}},
	} {
		if err := s.Check(); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%+v: %v", s, err)
		}
		if raw, _ := json.Marshal(s); ParseSettings(string(raw)) != nil {
			t.Errorf("%s is followed", raw)
		}
	}
}

// What a person closed to AI, unchecked in their workspace, or a rule keeps
// from AI outside, is in no answer; a rule is told, and an unchecked Volume
// is searched when it is named.
func TestLeftOut(t *testing.T) {
	d := newDesk(t)
	d.unchecked = []uint64{plans}
	if got := d.search(SearchArgs{Query: "pricing"}); strings.Contains(titles(got), "launch") {
		t.Errorf("an unchecked Library: %s", titles(got))
	}
	if got := d.search(SearchArgs{Query: "pricing", Volume: "Plans"}); len(got.Passages) != 1 || !strings.Contains(got.How, "the Library plans") {
		t.Errorf("an unchecked Library named: %s: %s", got.How, titles(got))
	}
	d.unchecked = nil

	d.mark("plans", volumeservice.Marker{ID: plans, Closed: true})
	if got := d.search(SearchArgs{Query: "pricing"}); strings.Contains(titles(got), "launch") {
		t.Errorf("a closed Library: %s", titles(got))
	}
	if _, failed := ask[Found](d, SearchID, SearchArgs{Query: "pricing", Volume: "plans"}); failed == "" || strings.Contains(failed, "notes, plans") {
		t.Errorf("a closed Library named: %q", failed)
	}
	if _, failed := ask[Text](d, ReadID, ReadArgs{What: "plans/launch.md"}); !strings.Contains(failed, "closed to AI") {
		t.Errorf("a closed file: %q", failed)
	}

	d.mark("plans", volumeservice.Marker{ID: plans, Class: dataclass.Confidential})
	d.conf[aisettings.PolicyID] = `{"rules": [{"class": "confidential", "noTraining": true}]}`
	got := d.search(SearchArgs{Query: "pricing"})
	if strings.Contains(titles(got), "launch") || len(got.Passages) != 2 || !strings.Contains(strings.Join(got.Notes, " "), "1 of what was found is left out: a rule") {
		t.Errorf("a class a rule keeps in: %s, %v", titles(got), got.Notes)
	}
	if _, failed := ask[Text](d, ReadID, ReadArgs{What: "plans/launch.md"}); !strings.Contains(failed, "keeps confidential data") {
		t.Errorf("a file a rule keeps in: %q", failed)
	}
	delete(d.conf, aisettings.PolicyID)
	if _, failed := ask[Found](d, SearchID, SearchArgs{Query: "pricing"}); !strings.Contains(failed, "rules for AI cannot be read") {
		t.Errorf("without its rules: %q", failed)
	}
}

// Everything a search gives can be read whole, in parts when it is long.
func TestRead(t *testing.T) {
	d := newDesk(t)
	read := func(a ReadArgs) Text {
		t.Helper()
		got, failed := ask[Text](d, ReadID, a)
		if failed != "" {
			t.Fatalf("%+v: %s", a, failed)
		}
		return got
	}
	for _, p := range d.search(SearchArgs{Query: "pricing"}).Passages {
		for _, what := range []string{p.Read, p.Link, "https://axiom.example/workbench?open=" + strings.NewReplacer("%", "%25", "?", "%3F", "=", "%3D").Replace(p.Link)} {
			if got := read(ReadArgs{What: what}); !strings.Contains(got.Text, p.Text) || got.Link == "" {
				t.Errorf("%s: %+v", what, got)
			}
		}
	}
	if got := read(ReadArgs{What: "chronicle:" + d.entry}); !strings.Contains(got.Text, "per person won") || !strings.Contains(got.Text, "Type: note") {
		t.Errorf("a Chronicle: %s", got.Text)
	}

	long := strings.TrimSpace(strings.Repeat("A line of the long report.\n", 900)) + "\nThe end."
	d.write("notes/report.md", notes, "Report", long)
	var whole strings.Builder
	from, parts := 1, 0
	for more := "go"; more != "" && parts < 9; parts++ {
		got := read(ReadArgs{What: "notes/report.md", From: from})
		whole.WriteString(strings.TrimSuffix(got.Text, "\n") + "\n")
		more, from = got.More, from+maxLines
	}
	if strings.TrimSpace(whole.String()) != long || parts != 3 {
		t.Errorf("read in %d parts, %d bytes of %d", parts, whole.Len(), len(long))
	}
	d.write("notes/wide.md", notes, "Wide", strings.Repeat("wide ", 30_000)+"\nnext")
	if got := read(ReadArgs{What: "notes/wide.md"}); len(got.Text) > MaxText || len(got.Notes) != 1 || !strings.Contains(got.More, "from line 2") {
		t.Errorf("a line too long: %d bytes, %v, %q", len(got.Text), got.Notes, got.More)
	}

	for what, says := range map[string]string{"": "say what to read", "workbench:crmDeal/5": "cannot be read here", "https://elsewhere.example/x": "opens nothing", "../../etc/passwd.md": "not", "notes/none.md": "there is no file"} {
		if _, failed := ask[Text](d, ReadID, ReadArgs{What: what}); !strings.Contains(failed, says) {
			t.Errorf("%q: %q", what, failed)
		}
	}
}

// An answer stays within what a program takes, dropping whole passages from
// the end and saying so.
func TestLength(t *testing.T) {
	d := newDesk(t)
	d.conf[retrievalsettings.ID] = `{"rrfK": 60, "candidateFactor": 5, "minCandidates": 50, "axisBase": 4, "defaultTopK": 8, "budgetShare": 0.5, "maxBudgetTokens": 100000}`
	d.asked.Service = many{}
	got := d.search(SearchArgs{Query: "pricing"})
	size := 0
	for _, p := range got.Passages {
		size += len(p.Text)
	}
	if size > MaxText || len(got.Passages) != 7 || !strings.Contains(strings.Join(got.Notes, " "), "3 more passages") {
		t.Errorf("%d passages, %d bytes, %v", len(got.Passages), size, got.Notes)
	}
}

type many struct{ retrievalservice.Service }

func (many) Retrieve(retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	resp := retrievalservice.RetrieveResponse{Common: features.OK()}
	for range 10 {
		resp.Segments = append(resp.Segments, retrieval.Scored{Segment: retrieval.Segment{Text: strings.Repeat("x", 10_000)}})
	}
	return resp
}

// Who the person is, as their chat knows them: what is ticked comes with
// its text, the rest by title; none of it unless it is asked for, and
// nothing a book invents.
func TestAbout(t *testing.T) {
	d := newDesk(t)
	d.conf[conversationsettings.YouID] = `{"callMe": "May", "tone": "relaxed"}`
	parent, _ := strconv.ParseUint(d.entry, 10, 64)
	made := func(in chronicleservice.EntryInput) uint64 {
		t.Helper()
		in.Fields = json.RawMessage(`{}`)
		got := d.entries.Create(chronicleservice.CreateArgs{ServiceArgs: d.args(), EntryInput: in})
		if got.Common.Code >= 300 {
			t.Fatal(got.Common.Message)
		}
		return got.Entry.ID
	}
	d.ticked = []uint64{made(chronicleservice.EntryInput{Type: "note", Title: "Discounts", ShortSummary: "Ten percent for schools", ParentID: parent})}
	for i := range 40 {
		made(chronicleservice.EntryInput{Type: "note", Title: fmt.Sprint("Idea ", i), ShortSummary: "Untold"})
	}
	bare, failed := ask[About](d, AboutID, AboutArgs{})
	if failed != "" || bare.CallMe != "May" || bare.Tone != "relaxed" || bare.Zone != "Pacific/Auckland" || bare.Now == "" || len(bare.Apps) != 1 || bare.Checked != nil || bare.Others != nil || bare.Volumes != nil {
		t.Errorf("without knowledge: %s %+v", failed, bare)
	}
	got, failed := ask[About](d, AboutID, AboutArgs{Knowledge: true})
	if failed != "" || len(got.Checked) != 2 || !slices.Equal(got.Volumes, []string{"notes", "plans"}) {
		t.Fatalf("%s %+v", failed, got)
	}
	for _, c := range got.Checked {
		if c.Title == "Pricing" && c.Text != "Pricing is per person" || c.Title == "Discounts" && c.Text != "Ten percent for schools" || !strings.HasPrefix(c.Read, "chronicle:") {
			t.Errorf("ticked: %+v", c)
		}
	}
	if len(got.Others) != 1 || got.Others[0].Count != 40 || len(got.Others[0].Titles) != maxTitles || got.Others[0].Titles[0] != "Idea 39" {
		t.Errorf("the rest: %+v", got.Others)
	}
	if raw, _ := json.Marshal(got); strings.Contains(string(raw), "Untold") || strings.Contains(string(raw), "doubts") {
		t.Errorf("said too much: %s", raw)
	}

	// What they switched off in their Default workspace is not told, nor
	// read (forge 16e); nothing is when that cannot be known
	t.Cleanup(func() { chronicle.SetSwitched(nil) })
	chronicle.SetSwitched(func(args features.ServiceArgs) (map[uint64]bool, error) {
		if args.Meta.Workspace != (features.WorkspaceRef{UserID: args.Principal.UserID, ID: features.DefaultWorkspace}) {
			t.Errorf("asked of %v", args.Meta.Workspace)
		}
		return map[uint64]bool{d.ticked[0]: true}, nil
	})
	got, failed = ask[About](d, AboutID, AboutArgs{Knowledge: true})
	if raw, _ := json.Marshal(got); failed != "" || strings.Contains(string(raw), "Discounts") || len(got.Others) != 1 || got.Others[0].Count != 41 {
		t.Errorf("one switched off: %s %s", failed, raw)
	}
	if _, failed := ask[Text](d, ReadID, ReadArgs{What: "chronicle:" + strconv.FormatUint(d.ticked[0], 10)}); !strings.Contains(failed, "switched off") {
		t.Errorf("reading it: %q", failed)
	}
	chronicle.SetSwitched(func(features.ServiceArgs) (map[uint64]bool, error) { return nil, errors.New("down") })
	if got, failed := ask[About](d, AboutID, AboutArgs{Knowledge: true}); failed == "" || len(got.Others) > 0 {
		t.Errorf("when it cannot be told: %q %+v", failed, got)
	}
}

// What a message is about comes back by itself; thanks and orders to the
// program bring nothing, nor do the guides unless Axiom is named.
func TestRecall(t *testing.T) {
	d := newDesk(t)
	d.write("notes/guide.md", guides, "Buttons", "Press the button to add a booking form.")
	for message, want := range map[string]string{
		"what did we decide about our pricing?": "notes/pricing",
		"thanks":                                "",
		"ok, go ahead and fix the tests":        "",
		"/compact":                              "",
		"":                                      "",
		"rewrite the parser so that unicode launch angles are escaped": "",
		"the booking form button does not press":                       "",
		"how do I add a booking form in Axiom":                         "Buttons",
	} {
		got, failed := ask[Found](d, RecallID, RecallArgs{Message: message})
		if failed != "" || want == "" && len(got.Passages) > 0 || want != "" && !strings.Contains(titles(got), want) || len(got.Notes) > 0 || len(got.Passages) > recallMost {
			t.Errorf("%q: %s %q %v", message, failed, titles(got), got.Notes)
		}
	}
	d.conf[aisettings.PolicyID] = `not json`
	if got, failed := ask[Found](d, RecallID, RecallArgs{Message: "our pricing decision"}); failed == "" {
		t.Errorf("recalled without the tenant's rules: %+v", got)
	}
}
