package manuscriptapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	chatimpl "github.com/SgtFlame/foundation/backend/features/ai/services/chatservice/impl"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	conversationimpl "github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice/impl"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamelore "github.com/SgtFlame/foundation/backend/features/game/lore"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	kbtools "github.com/SgtFlame/foundation/backend/features/kb/tools"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/manuscript/companion"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
	recordsimpl "github.com/SgtFlame/foundation/backend/features/records/services/recordservice/impl"
	recordstools "github.com/SgtFlame/foundation/backend/features/records/tools"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/retrievaltest"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/SgtFlame/foundation/backend/features/wiring"
	workbenchcontext "github.com/SgtFlame/foundation/backend/features/workbench/context"
)

// listener stands in for a model provider's API behind the real chat
// service: it keeps every word it is sent, and calls the tools it is told
// to before it answers.
type listener struct {
	mu    sync.Mutex
	heard strings.Builder
	calls int
	pry   []chatservice.ToolCall // called one after another when offered
}

func (l *listener) ChatModel() string { return "listener" }

func (l *listener) Complete(_ context.Context, in chatservice.ChatInput) (chatservice.ChatOutput, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	// What it said itself, such as a name it asks a tool about, is no leak
	sent := in
	sent.Messages = slices.DeleteFunc(slices.Clone(in.Messages), func(m chatservice.Message) bool { return m.Role == chatservice.RoleAssistant })
	raw, _ := json.Marshal(sent)
	l.heard.Write(raw)
	for i, c := range l.pry {
		if slices.ContainsFunc(in.Tools, func(t chatservice.ToolSpec) bool { return t.Name == c.Name }) {
			l.pry = slices.Delete(l.pry, i, i+1)
			c.ID = "pry" + strconv.Itoa(l.calls)
			return chatservice.ChatOutput{ToolCalls: []chatservice.ToolCall{c}, FinishReason: "stop"}, nil
		}
	}
	return chatservice.ChatOutput{Content: "{}", FinishReason: "stop"}, nil
}

func (l *listener) Stream(ctx context.Context, in chatservice.ChatInput, onDelta func(chatservice.Delta) error) (chatservice.ChatOutput, error) {
	out, err := l.Complete(ctx, in)
	return out, errors.Join(err, onDelta(chatservice.Delta{Text: out.Content}))
}

// hear is text sent to a model that is asked for no reply, as to compare
// what texts mean.
func (l *listener) hear(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	l.heard.WriteString(text)
}

// take is all that was sent since the last take, and in how many calls.
func (l *listener) take(pry ...chatservice.ToolCall) (string, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	heard, calls := l.heard.String(), l.calls
	l.heard.Reset()
	l.calls, l.pry = 0, pry
	return heard, calls
}

type leakSettings struct{}

func (leakSettings) Resolved(args features.ServiceArgs, section string) (json.RawMessage, error) {
	if v, ok := map[string]string{
		"chat":              `{"systemPrompt": "Be kind.", "titleLevel": "fast", "historyRounds": 5}`,
		"chat.modes":        `{"modes": [{"id": "nosy", "label": "Nosy", "graphRef": "nosy", "default": true}, {"id": "storyCompanion", "label": "Companion", "graphRef": "storyCompanion"}]}`,
		aisettings.LevelsID: `{"levels": [{"id": "fast", "modelRef": "m"}, {"id": "standard", "modelRef": "m", "default": true}, {"id": "deep", "modelRef": "m"}]}`,
		aisettings.PolicyID: `{}`,
		aisettings.ModelsID: `{"models": [{"id": "m", "model": "m", "kind": "chat"}]}`,
	}[section]; ok {
		return json.RawMessage(v), nil
	}
	return retrievaltest.Config{}.Resolved(args, section)
}

// nosy is a chat mode offered every tool there is.
const nosy = `{"id":"nosy","name":"Nosy","kind":"mode","spec":{"settings":["workbench"]},"nodes":[
	{"id":"on","type":"event.userMessage"},{"id":"gather","type":"chat.gather","config":{"providers":["workbench"]}},
	{"id":"tools","type":"tools.select","config":{}},{"id":"system","type":"text.template","config":{"template":"Be kind."}},
	{"id":"add","type":"chat.addContext"},{"id":"reply","type":"chat.reply"}],
	"edges":[
	{"from":{"node":"system","pin":"text"},"to":{"node":"add","pin":"system"}},
	{"from":{"node":"on","pin":"then"},"to":{"node":"gather","pin":"then"}},
	{"from":{"node":"gather","pin":"then"},"to":{"node":"add","pin":"then"}},
	{"from":{"node":"gather","pin":"items"},"to":{"node":"add","pin":"items"}},
	{"from":{"node":"add","pin":"then"},"to":{"node":"reply","pin":"then"}},
	{"from":{"node":"add","pin":"system"},"to":{"node":"reply","pin":"system"}},
	{"from":{"node":"tools","pin":"tools"},"to":{"node":"reply","pin":"tools"}}]}`

// told is one book with words of its own in its title, a scene, its text
// and its bible.
type told struct {
	book, scene, entry, edition string
	game                        string // one whose world is from it
	pdf                         string // its path in the knowledge base
	words                       []string
}

// pdfIn puts a PDF that says text in a Volume, as read, and gives its path.
func (s *stack) pdfIn(volume uint64, name, text string) string {
	s.t.Helper()
	root := kbservice.TenantRoot(s.root, features.LocalTenantID)
	var rel string
	_ = filepath.WalkDir(root, func(at string, e fs.DirEntry, _ error) error {
		if m, err := volumeservice.ReadMarker(at); err == nil && m.ID == volume {
			rel, _ = filepath.Rel(root, at)
		}
		return nil
	})
	file := filepath.Join(root, rel, name+".pdf")
	if err := os.WriteFile(file, []byte("%PDF-1.7 "+name), 0o644); err != nil || rel == "" {
		s.t.Fatal(rel, err)
	}
	sum, _ := volumeservice.HashFile(file)
	st, _ := os.Stat(file)
	if err := volumeservice.Keep(file, volumeservice.KeptState{Hash: sum, Size: st.Size(), Modified: st.ModTime(), State: volumeservice.Ready}, &volumeservice.KeptText{Pages: []int{1}, Text: text + "\n"}, nil); err != nil {
		s.t.Fatal(err)
	}
	return filepath.ToSlash(filepath.Join(rel, name+".pdf"))
}

// Not one word of a book that is off reaches a model, whatever asks (forge
// 81c-1): a check, a look for new people, names, an agent and its scheduled
// run, a chat in either mode, or a search from another book. The same is
// done with a book that is not off, whose words do arrive: what is tested
// is the switch, not that nothing was asked.
func TestNoWordOfABookThatIsOff(t *testing.T) {
	var lore func() gamelore.Deps
	s := newStack(t, func(s *stack, reg *extensions.Registry) {
		// Games whose worlds are from the books (forge 394b-3)
		game.ContributeAccess(reg)
		game.Contribute(reg, func() game.Deps { return game.Deps{Store: s.data.Projections.(live.Store)} })
		lore = func() gamelore.Deps {
			return gamelore.Deps{Store: s.data.Projections.(ops.Store),
				Bible: func(args features.ServiceArgs, project string) chronicleservice.BibleResponse {
					return s.entries.Bible(chronicleservice.BibleArgs{ServiceArgs: args, Scope: chronicle.ScopeProject + project})
				},
				Look: story.LookInWords,
				Title: func(_ features.ServiceArgs, project string) string {
					return str(s.record("docsPage", project)["title"])
				},
				Stories:  func(features.ServiceArgs) ([]gamelore.Offer, error) { return nil, nil },
				MayStart: func(features.ServiceArgs) bool { return false }}
		}
		gamelore.Contribute(reg, lore)
	})
	ear := &listener{}
	real := chatimpl.New(chatimpl.WithProvider(ear), chatimpl.WithConfig(leakSettings{}))
	s.chat.real, s.chat.Service = real, real
	conversationnodes.Contribute(s.reg)
	workbenchcontext.Contribute(s.reg)
	found := retrievaltest.Contribute(s.reg, s.root)
	s.retrieval = retrievaltest.Service(s.reg, nil)
	kbtools.Contribute(s.reg, func() kbtools.Deps { return kbtools.Deps{Root: s.root, Retrieval: s.retrieval} })
	env := &wiring.Env{Records: &s.data, KB: &kbtools.Deps{Root: s.root}, Chronicle: func() chronicleservice.Service { return s.entries }}
	things.SetClosed(func(args features.ServiceArgs, open []things.Thing) []bool {
		return wiring.ClosedThings(env, args, open)
	})
	t.Cleanup(func() { things.SetClosed(nil) })
	recs := recordsimpl.New(recordsimpl.WithRecords(s.bus, s.subs, s.data))
	recordstools.ContributeRecords(s.reg, func() recordservice.Service { return recs })
	var g cognition.Graph
	if err := json.Unmarshal([]byte(nosy), &g); err != nil {
		t.Fatal(err)
	}
	cognition.Graphs.Register(s.reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: g.ID}, Graph: g})
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "chat.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, slices.Concat(conversation.Models(), retrieval.Models(), tools.Models(), cognition.Models(), usage.Models())...); err != nil {
		t.Fatal(err)
	}
	chats := conversationimpl.New(conversationimpl.WithDB(gdb), conversationimpl.WithChat(real), conversationimpl.WithConfig(leakSettings{}),
		conversationimpl.WithRegistry(s.reg), conversationimpl.WithEngine(engine.New(traces.In(gdb), s.reg, leakSettings{})))
	s.runTriggers()
	s.rooms()
	authz.SetAgents(data.Agents{Deps: func() data.Deps { return s.data }})
	t.Cleanup(func() { authz.SetAgents(nil) })

	write := func(ai, title, scene, text, who string) told {
		b := told{words: []string{title, scene, who, strings.Fields(text)[0]}}
		b.book = s.made("createBook", cognition.Values{"title": title, "ai": ai})
		b.scene = s.made("createSection", cognition.Values{"parent": b.book, "title": scene, "markdown": "## " + scene + "\n\n" + text})
		b.entry = s.entry(b.book, "place", who, `{}`)
		// How it looks, in a line of its author's own (forge 394f-1)
		s.look(b.entry, map[string]any{"lines": []any{map[string]any{"text": "all " + strings.ToLower(title) + " and slate"}}})
		b.words = append(b.words, "all "+strings.ToLower(title)+" and slate")
		b.edition = s.made("newEdition", cognition.Values{"book": b.book})
		s.do("manuscript.edition.set", b.edition, map[string]any{"description": "All of " + scene + ", with " + who + "."})
		s.do("manuscript.matter.add", strconv.FormatUint(features.NewTSID(), 10), map[string]any{"edition": b.edition, "side": "front", "title": "To " + who})
		n, _ := strconv.ParseUint(str(s.record("docsPage", b.book)["volume"]), 10, 64)
		found.Library.Add(n, "Books/"+title+"/pages/"+b.scene+".doc", text)
		b.game = "g" + b.book
		s.do("game.create", b.game, map[string]any{"title": "A game"})
		s.do("game.lore.link", b.game, map[string]any{"project": b.book})
		// A PDF somebody put in the book's Volume, read (forge 84b-3)
		b.pdf = s.pdfIn(n, title+" notes", text)
		found.Library.Add(n, b.pdf, text)
		return b
	}
	open := write("advise", "Lampwright", "Tallowmere", "Quenby lit every lamp by the harbour wall of Osterley.", "Osterley")
	shut := write("off", "Underharbour", "Drownstairs", "Zanthe hid every lamp by the harbour wall of Morwenna.", "Morwenna")

	aGame := false // what is asked about is a game whose world is from the book
	pry := func(b told) []chatservice.ToolCall {
		var out []chatservice.ToolCall
		add := func(name string, args map[string]any) {
			raw, _ := json.Marshal(args)
			out = append(out, chatservice.ToolCall{Name: name, Args: raw})
		}
		if aGame {
			add("game_lore_read", map[string]any{"game": b.game})
			add("game_lore_read", map[string]any{"game": b.game, "find": b.words[2]})
			add("game_lore_read", map[string]any{"game": b.game, "id": b.entry})
			add("game_lore_check", map[string]any{"game": b.game})
			return out
		}
		add("story_read", map[string]any{"page": b.scene, "at": b.scene})
		add("story_search", map[string]any{"query": "harbour lamp", "at": b.scene})
		add("story_entry", map[string]any{"name": b.words[2], "at": b.scene})
		add("kb_search", map[string]any{"query": "harbour lamp"})
		add("kb_read", map[string]any{"path": b.pdf})
		add("records_get", map[string]any{"entity": "docsPage", "id": b.scene})
		add("records_query", map[string]any{"entity": "docsPage", "where": map[string]any{"_id": b.scene}})
		add("records_query", map[string]any{"entity": "msEdition", "where": map[string]any{"_id": b.edition}})
		add("records_query", map[string]any{"entity": "msMatter", "where": map[string]any{"edition": b.edition}})
		return out
	}
	// hears compares what arrives when each book is asked about the same way
	arrived := map[string]string{} // of the open book, by who asked
	hears := func(what string, ask func(b told)) {
		t.Helper()
		for _, b := range []told{open, shut} {
			ear.take(pry(b)...)
			ask(b)
			heard, calls := ear.take()
			for _, w := range shut.words {
				if strings.Contains(heard, w) {
					t.Errorf("%s: a model was sent %q", what, w)
				}
			}
			if b.book == open.book && !slices.ContainsFunc(open.words, func(w string) bool { return strings.Contains(heard, w) }) {
				t.Errorf("%s: nothing of the open book arrived in %d calls, so this tests nothing", what, calls)
			}
			if b.book == open.book {
				arrived[what] = heard
			}
			t.Logf("%s of %s: %d calls", what, b.words[0], calls)
		}
	}
	ends := func(state func() any) {
		t.Helper()
		until(t, "it ended", func() bool { v := str(state()); return v != "" && v != "working" && v != "asked" })
	}

	hears("a check", func(b told) {
		if out := s.call("fn-manuscript-checkStory", cognition.Values{"book": b.book}); str(out["error"]) == "" {
			ends(func() any { return s.checked(b.book)["state"] })
		}
	})
	hears("a look for new people", func(b told) {
		if out := s.call("fn-manuscript-findInStory", cognition.Values{"book": b.book}); str(out["error"]) == "" {
			ends(func() any { return looked(s, b.book)["state"] })
		}
	})
	hears("names", func(b told) {
		if out := s.call("fn-manuscript-suggestNames", cognition.Values{"project": b.book, "entry": b.entry}); str(out["error"]) == "" {
			ends(func() any { return s.names(b.entry, nil).Asked.State })
		}
	})

	hears("how something looks", func(b told) {
		_, _ = s.lookCall(s.args(), story.LookFindCall, map[string]any{"entry": b.entry})
	})

	// jobs is how many runs of a page keeper have ended
	jobs := func() (n int) {
		v, _, _ := s.subs.Once(s.args(), "jobs.list", json.RawMessage(`{}`))
		raw, _ := json.Marshal(v)
		all := map[string]struct{ Graph, Status string }{}
		_ = json.Unmarshal(raw, &all)
		for _, j := range all {
			if j.Graph == "docs-keeperRun" && slices.Contains([]string{"done", "failed", "dead"}, j.Status) {
				n++
			}
		}
		return n
	}
	hears("an agent", func(b told) {
		s.do("docs.keep", b.scene, map[string]any{"name": "Keeper", "sections": []string{b.words[1]}, "instructions": "Keep it short."})
		id, _ := strconv.ParseUint(b.scene, 10, 64)
		agent := features.Principal{Kind: features.PrincipalAgent, TenantID: features.LocalTenantID, AgentID: id}
		until(t, "the agent has its page", func() bool { return authz.HasRole(s.args().Ctx, agent, docs.RoleMember, b.scene) })
		n := jobs()
		s.do("docs.keeper.run", b.scene, map[string]any{})
		until(t, "the agent's run ended", func() bool { return jobs() > n })
	})
	hears("its scheduled run", func(b told) {
		other := open.scene
		if b.scene == open.scene {
			other = shut.scene
		}
		now := time.Now().UTC()
		s.do("docs.keep", other, map[string]any{"schedule": "off"})
		s.do("docs.keep", b.scene, map[string]any{"schedule": "daily", "hour": now.Hour(), "zone": "UTC"})
		hour := s.graphs["docs-onKeeperHour"]
		n := jobs()
		app := features.ServiceArgs{Ctx: t.Context(), Principal: features.AppPrincipal(features.LocalTenantID, docs.AppID)}
		if _, err := s.eng.Run(engine.RunArgs{ServiceArgs: app, Graph: &hour, Event: "live.onSchedule", Inputs: cognition.Values{"time": now.Format(time.RFC3339)}}); err != nil {
			t.Fatal(err)
		}
		until(t, "the scheduled run ended", func() bool { return jobs() > n })
	})

	for i, mode := range []string{"nosy", companion.ID, "nosy"} {
		what := "a chat, " + mode
		if aGame = i == 2; aGame {
			what = "a chat about a game"
		}
		hears(what, func(b told) {
			snap, _ := json.Marshal(map[string]any{"focused": "chat:main", "previous": "b", "editors": []any{map[string]any{"tab": "b", "kind": "app:manuscriptapp:book", "title": b.words[0],
				"subject": map[string]any{"type": "record", "id": "msBook." + b.book, "label": b.words[0], "details": map[string]any{"book": b.book, "section": b.scene}}}}})
			for e := range chats.Send(conversationservice.SendArgs{ServiceArgs: s.args(), Mode: mode, ModeChosen: true, Text: "What of the wall?", Workbench: snap,
				ContextSettings: map[string]json.RawMessage{"workbench": json.RawMessage(`{"enabled":true}`), companion.ID: json.RawMessage(`{"enabled":true}`)}}).Events {
				if e.Kind == conversationservice.EventFailed {
					t.Logf("%s of %s: %s", mode, b.words[0], e.Common.Message)
				}
			}
		})
	}

	// Finding a passage by meaning compares paragraphs with a model's help
	// (forge 81a-8)
	hears("find by meaning", func(b told) {
		s.near = func(string) ([]story.Near, bool) {
			return []story.Near{{Page: open.scene, Text: "Quenby lit every lamp by the harbour wall."}, {Page: shut.scene, Text: "Zanthe hid every lamp by the harbour wall."}}, true
		}
		s.closest = func(_ features.ServiceArgs, words string, texts []string) ([]int, bool) {
			ear.hear(words + strings.Join(texts, " "))
			return nil, true
		}
		readStory[story.SearchView](s, s.args(), story.SearchQuery, map[string]any{"book": b.book, "words": "the wall", "meaning": true})
	})

	for _, w := range []string{"All of Tallowmere", "To Osterley"} {
		if !strings.Contains(arrived["a chat, nosy"], w) {
			t.Errorf("nothing of how the open book is published arrived, so that tests nothing: %s", w)
		}
	}

	aGame = false
	for _, w := range []string{"Osterley (place, entry", "In the story bible, for who makes the game", "How it looks: all lampwright and slate"} {
		if !strings.Contains(arrived["a chat about a game"], w) {
			t.Errorf("the lore of the open book's game did not arrive, so that tests nothing: %s", w)
		}
	}

	// A model or a picture is made of how something looks (forge 394f-2, 394f-3): every call of it
	// is told what this gives, and nothing else of the story
	for _, b := range []told{open, shut} {
		s.do("game.putPart", b.game+"_lore_wall", map[string]any{"game": b.game, "kind": "lore", "id": "wall", "value": map[string]any{"id": "wall", "title": "The wall", "kind": "place", "entry": b.entry}})
		brief, err := gamelore.BriefOf(s.args(), lore(), b.game, "", "wall")
		if told := strings.Join(brief.Look, " "); b.book == open.book && (err != nil || !strings.Contains(told, "all lampwright and slate")) {
			t.Errorf("no model can be made of the open book's: %v %q", err, told)
		} else if b.book == shut.book && (err == nil || told+brief.Summary+brief.Unsaid != "") {
			t.Errorf("a model is made of what the book that is off says: %v %+v", err, brief)
		}
		// So is what lays a place out from its words (forge 394g-3)
		place, err := gamelore.PlaceBriefOf(s.args(), lore(), b.game, "", "wall")
		if told := strings.Join(slices.Concat(place.Look, place.Unseen), " "); b.book == open.book && (err != nil || !strings.Contains(told, "all lampwright and slate")) {
			t.Errorf("no place can be laid out from the open book's: %v %q", err, told)
		} else if b.book == shut.book && (err == nil || told+place.Summary+place.Unsaid != "" || len(place.People) > 0) {
			t.Errorf("a place is laid out from what the book that is off says: %v %+v", err, place)
		}
	}
	s.asked(open, shut)

	// A chat about the open book, whose tools find what they can
	ear.take(pry(shut)...)
	for range chats.Send(conversationservice.SendArgs{ServiceArgs: s.args(), Mode: "nosy", Text: "Where is the lamp?"}).Events {
	}
	heard, _ := ear.take()
	if slices.ContainsFunc(shut.words, func(w string) bool { return strings.Contains(heard, w) }) || !strings.Contains(heard, open.words[3]) {
		t.Errorf("a search from elsewhere sent a model the book that is off, or not the other:\n%.2000s", heard)
	}

	// A chat that spoke of a book goes on once the book is off, without what
	// was said of it; what is said after that is remembered, and all of it is
	// again when the book is opened
	var chat uint64
	say := func(b told, text string) string {
		ear.take()
		snap, _ := json.Marshal(map[string]any{"focused": "chat:main", "previous": "b", "editors": []any{map[string]any{"tab": "b", "kind": "app:manuscriptapp:book", "title": b.words[0],
			"subject": map[string]any{"type": "record", "id": "msBook." + b.book, "label": b.words[0], "details": map[string]any{"book": b.book, "section": b.scene}}}}})
		for e := range chats.Send(conversationservice.SendArgs{ServiceArgs: s.args(), ConversationID: chat, Mode: companion.ID, ModeChosen: true, Text: text, Workbench: snap}).Events {
			if e.Kind == conversationservice.EventStarted {
				chat = e.Round.ConversationID
			}
		}
		heard, _ := ear.take()
		return heard
	}
	// A book is turned off alone only in a Volume that holds nothing else
	pdf := filepath.Join(kbservice.TenantRoot(s.root, features.LocalTenantID), filepath.FromSlash(open.pdf))
	if err := errors.Join(os.Remove(pdf), volumeservice.DropKept(pdf)); err != nil {
		t.Fatal(err)
	}
	say(open, "Who is Quenby to the harbour?")
	if out := s.call("fn-manuscript-setAi", cognition.Values{"page": open.book, "ai": "off"}); str(out["error"]) != "" {
		t.Fatal(out)
	}
	if heard := say(open, "And what of the weather?"); strings.Contains(heard, "Quenby") {
		t.Errorf("a book turned off was still in what the chat remembers:\n%.2000s", heard)
	}
	if heard := say(open, "Thank you."); !strings.Contains(heard, "the weather") || strings.Contains(heard, "Quenby") {
		t.Errorf("the chat remembers not what came after the book was off, or what came before:\n%.2000s", heard)
	}
	if out := s.call("fn-manuscript-setAi", cognition.Values{"page": open.book, "ai": "advise"}); str(out["error"]) != "" {
		t.Fatal(out)
	}
	if heard := say(open, "Now again?"); !strings.Contains(heard, "Who is Quenby") {
		t.Errorf("a book opened again is not back in what the chat remembers:\n%.2000s", heard)
	}
}

// asked asks every query there is, Axiom's and the installed apps', about
// both books as a model outside Axiom does (forge 77g-1), and finds no word
// of the one that is off; a person who asks the same finds it.
func (s *stack) asked(open, shut told) {
	s.t.Helper()
	type query struct {
		name   string
		params json.RawMessage
	}
	var all []query
	for _, q := range live.Queries.All(s.reg) {
		all = append(all, query{q.ID, q.Params})
	}
	for _, app := range []string{"chronicle", docs.AppID, "manuscript", "nexus", "tasks"} {
		in, ok := installs.Get(s.args().Ctx, s.p, features.LocalTenantID, app)
		if !ok {
			continue
		}
		for _, q := range in.Version.Manifest.Queries {
			if lq, ok := s.subs.Resolve(s.args(), app+"."+q.Name); ok {
				all = append(all, query{app + "." + q.Name, lq.Params})
			}
		}
	}
	// hears is who hears a word of b's in which queries' answers
	hears := func(who string, a features.ServiceArgs, b told) map[string]bool {
		out := map[string]bool{}
		for _, q := range all {
			var schema struct{ Properties map[string]json.RawMessage }
			_ = json.Unmarshal(q.params, &schema)
			for _, id := range [][2]string{{"docsPage", b.book}, {"docsPage", b.scene}, {"msBook", b.book}, {"msSection", b.scene}, {"msEdition", b.edition}, {"msMatter", b.edition}} {
				bag := map[string]any{"entity": id[0], "id": id[1], "record": id[1], "book": b.book, "project": b.book, "page": id[1], "at": b.scene, "game": b.game,
					"section": b.scene, "scene": b.scene, "entry": b.entry, "edition": b.edition, "query": "harbour lamp", "search": b.words[0], "text": "harbour",
					"path": b.pdf, "aggregates": []any{map[string]any{"op": "count"}}}
				if q.name == "records.aggregate" {
					bag["groupBy"] = "title"
				}
				params := map[string]any{}
				for k := range schema.Properties {
					if v, ok := bag[k]; ok {
						params[k] = v
					}
				}
				raw, _ := json.Marshal(params)
				ctx, cancel := context.WithTimeout(a.Context(), 3*time.Second)
				one := a
				one.Ctx = ctx
				v, _, fail := s.subs.Once(one, q.name, raw)
				cancel()
				said, _ := json.Marshal(v)
				if fail != nil {
					said = []byte(fail.Message)
				}
				for _, w := range b.words {
					if strings.Contains(string(said), w) {
						if b.book == shut.book && who == "a model" && !out[q.name] {
							s.t.Errorf("%s %s told a model %q", q.name, raw, w)
						}
						out[q.name] = true
					}
				}
			}
		}
		return out
	}
	model := s.args()
	model.Ctx = dataclass.ForModel(model.Ctx)
	hears("a model", model, shut)
	person, ofOpen := hears("a person", s.args(), shut), hears("a model", model, open)
	s.t.Logf("%d queries; a person hears of the book that is off in %d, a model of the open one in %d", len(all), len(person), len(ofOpen))
	for _, name := range []string{"records.find", "records.get", "records.aggregate", "manuscript.outline"} {
		if !person[name] || !ofOpen[name] {
			s.t.Errorf("%s: a person hears of the book that is off (%v) and a model of the open one (%v), or this tests nothing", name, person[name], ofOpen[name])
		}
	}
}
