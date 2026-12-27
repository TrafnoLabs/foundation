package manuscriptapp_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	gitconnector "github.com/SgtFlame/foundation/backend/features/connectors/git"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/manuscript/story"
	"github.com/SgtFlame/foundation/backend/features/messaging"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/nexus/badges"
	"github.com/SgtFlame/foundation/backend/features/nexus/conversations"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/nexus/invites"
	"github.com/SgtFlame/foundation/backend/features/nexus/library"
	"github.com/SgtFlame/foundation/backend/features/reader"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/text/epub"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
)

const (
	global = features.GlobalTenantID
	gina   = 61 // a guest in the author's space
	hank   = 62 // a guest elsewhere in the global tenant
)

// inGlobal is somebody as they are in the global tenant.
func inGlobal(u uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: u, TenantID: global, Guest: u >= 60}}
}

// withChannels gives the stack what Messaging needs, for a global space.
func withChannels(s *stack, reg *extensions.Registry) {
	s.t.Helper()
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == global && user >= 60, nil
	})
	authz.SetMembersAnywhere(func(_ context.Context, user uint64) bool { return user < 50 })
	s.t.Cleanup(func() { authz.SetGuests(nil); authz.SetMembersAnywhere(nil) })
	records := func() data.Deps { return s.data }
	conversationnodes.Contribute(reg)
	conversationnodes.ContributeRunMode(reg, func() toolsnodes.Deps { return toolsnodes.Deps{Calls: noCalls{}, Chat: s.chat, Registry: reg} })
	messaging.Contribute(reg)
	gitconnector.Contribute(reg)
	identity.ContributeAccess(reg)
	invites.Contribute(reg, func() invites.Deps { return invites.Deps{} })
	invites.ContributeAccess(reg, func() invites.AccessDeps { return invites.AccessDeps{} })
	badges.Contribute(reg, records)
	nexusfiles.ContributeNodes(reg, func() nexusfiles.Deps { return s.channels() })
	library.Contribute(reg, func() library.Deps { return library.Deps{Records: s.data, Root: s.root} })
	conversations.Contribute(reg, func() conversations.Deps { return conversations.Deps{Records: records()} })
	kbnodes.ContributeVolumes(reg, func() string { return s.root })
	authz.ContributedRoles.Register(reg, authz.ContributedRole{Descriptor: extensions.Descriptor{ID: "nexus.globalAdmin", Source: "nexus"}, Role: authz.GlobalSpacesAdmin()})
	s.channels = func() nexusfiles.Deps {
		return nexusfiles.Deps{Records: s.data, Files: s.files, Now: time.Now, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return s.js, nil }}
	}
	s.member = func(args features.ServiceArgs, tenant string) (features.ServiceArgs, *features.ServiceResponse) {
		in := inGlobal(args.Principal.UserID)
		in.Ctx = args.Ctx
		return in, nil
	}
}

// town is a global space of the author's, with Gina in it.
func (s *stack) town() {
	s.t.Helper()
	runner := jobs.New(s.jobs, jobs.Options{Name: "g", Discover: 200 * time.Millisecond})
	s.t.Cleanup(runner.Close)
	if err := runner.Serve(global); err != nil {
		s.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.t.Cleanup(cancel)
	if err := nexus.Seed(features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(global)}, s.p, s.apps, s.bus); err != nil {
		s.t.Fatal(err)
	}
	until(s.t, "Messaging runs", func() bool { _, ok := installs.Running(ctx, s.p, global, nexus.AppID); return ok })
	if _, err := s.pol.Grant(ctx, nil, authz.GrantArgs{UserID: owner, RoleID: authz.RoleGlobalSpacesAdmin, Resource: "tenant:2"}); err != nil {
		s.t.Fatal(err)
	}
	s.there(owner, "space.create", "town", map[string]any{"name": "Authors", "private": true})
	s.there(owner, "space.addMember", "town", map[string]any{"user": fmt.Sprint(gina), "role": "writer"})
	until(s.t, "Gina may read there", func() bool {
		return authz.HasRole(ctx, inGlobal(gina).Principal, "channelGuest", "town-general")
	})
}

func (s *stack) there(as uint64, command, target string, a any) {
	s.t.Helper()
	raw, _ := json.Marshal(a)
	if res := s.bus.Execute(bus.Request{ServiceArgs: inGlobal(as), ID: fmt.Sprintf("g%d", s.n.Add(1)), Type: "nexus." + command, Target: target, Args: raw}); res.Common.Code >= 300 {
		s.t.Fatalf("%s %s: %s %+v", command, target, res.Common.Message, res.Problems)
	}
	_ = s.p.Settle(context.Background(), global, data.Projector)
}

func (s *stack) messages() []data.Record {
	s.t.Helper()
	_ = s.p.Settle(context.Background(), global, data.Projector)
	got, err := data.Find(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(global)}, s.data, data.Query{Entity: nexus.EntityMessage, Limit: 100})
	if err != nil {
		s.t.Fatal(err)
	}
	return got.Records
}

func (s *stack) shares(as features.ServiceArgs) []story.ShareView {
	s.t.Helper()
	v, _, fail := s.subs.Once(as, story.SharesQuery, json.RawMessage(`{}`))
	if fail != nil {
		s.t.Fatal(fail.Message)
	}
	var out story.SharesView
	raw, _ := json.Marshal(v)
	_ = json.Unmarshal(raw, &out)
	return out.Shares
}

// sent waits until the channel has what the author wants it to have.
func (s *stack) sent(what string) story.ShareView {
	s.t.Helper()
	var v story.ShareView
	until(s.t, what, func() bool { v = s.shares(s.args())[0]; return !v.Sending })
	return v
}

// atChannel is a browser at a shared book, as somebody signed in.
type atChannel struct {
	reading
	as uint64
}

func (s *stack) atChannel(as uint64) atChannel {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	who := func(*http.Request) (features.Principal, error) {
		if as == 0 {
			return features.Principal{}, errors.New("no session")
		}
		return inGlobal(as).Principal, nil
	}
	r.Use(rest.Middleware(rest.WithAuthenticate(func(r *http.Request) (features.Principal, error) {
		if p, err := who(r); err == nil {
			return p, nil
		}
		return features.AnonymousPrincipal(), nil
	})))
	books := reader.New(func() reader.Deps {
		return reader.Deps{Read: epub.InProcess, JetStreamFor: func(context.Context, uint64) (jetstream.JetStream, error) { return s.js, nil }}
	})
	nexusfiles.RegisterReader(r, s.channels, nexusfiles.Sessions{Guest: who, Member: func(args features.ServiceArgs, _ string) (features.ServiceArgs, *features.ServiceResponse) {
		return args, nil
	}}, books)
	return atChannel{reading{s.t, r}, as}
}

func (a atChannel) book(id, path string) *httptest.ResponseRecorder {
	a.t.Helper()
	base := nexusfiles.MemberReadPath
	if a.as >= 60 {
		base = nexusfiles.GuestReadPath
	}
	return a.do("GET", base+"2/book/"+id+path, nil)
}

// everything is all of a book its reader can turn to.
func (a atChannel) everything(id string) string {
	a.t.Helper()
	var all strings.Builder
	for i := range 50 {
		w := a.book(id, fmt.Sprintf("/p/%d", i))
		if w.Code != 200 {
			if i == 0 {
				a.t.Fatalf("%d cannot read: %d %s", a.as, w.Code, w.Body)
			}
			return all.String()
		}
		all.WriteString(w.Body.String())
	}
	return all.String()
}

// Forge 81n-2: some chapters of a book in a channel of a global space, the
// next one later, corrected, and taken back; and nothing else of the book
// ever leaves its author's tenant.
func TestShareInAChannel(t *testing.T) {
	s := newStack(t, withChannels)
	s.runTriggers()
	s.town()

	book := s.made("createBook", cognition.Values{"title": "The Salt Road", "volume": volumeID})
	s.do("manuscript.book.set", book, map[string]any{"author": "A. Writer"})
	inks := []color.RGBA{{200, 1, 1, 255}, {1, 200, 1, 255}, {1, 1, 200, 255}, {99, 9, 99, 255}}
	texts := []string{"The ferry came in late.", "The wall was moved again.", "Then it was still.", "SECRET of the last chapter."}
	var chapters []string
	for i, title := range []string{"Low water", "High water", "Slack", "HIDDENTITLE"} {
		id := s.made("createSection", cognition.Values{"parent": book, "title": title, "kind": "chapter", "synopsis": "SYNOPSIS"})
		drawing := base64.StdEncoding.EncodeToString(picture(40, 30, inks[i], "png"))
		s.save(id, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"`+texts[i]+`"}]},{"type":"image","attrs":{"src":"data:image/png;base64,`+drawing+`","alt":"Drawing"}}]}`, owner)
		chapters = append(chapters, id)
	}
	hidden := picture(40, 30, inks[3], "png")
	until(t, "every word is counted", func() bool { return s.outline(s.args(), book).Words >= 5+5+4+5 })
	edition := s.made("newEdition", cognition.Values{"book": book})
	about := s.do("manuscript.matter.add", "about", map[string]any{"edition": edition, "side": "back", "title": "About"})
	s.do("manuscript.matter.set", about, map[string]any{"body": json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ABOUTTHEEND of it all."}]}]}`)})

	want := map[string]any{"book": book, "volume": volumeID, "edition": edition, "tenant": "2", "channel": "town-general", "place": "Authors › general", "title": "The Salt Road", "author": "A. Writer", "chapters": chapters[:2], "text": "Tell me what you think."}
	chat := s.args()
	chat.Meta.RoundID = 9
	if res := s.tryAs(chat, "manuscript.share.make", "S0", want); res.Common.Code < 300 {
		t.Error("a model shared a book")
	}
	s.do("manuscript.share.make", "S1", want)
	v := s.sent("the chapters are in the channel")
	if v.Problem != "" || v.Label != "Chapters 1 to 2 of 4" || v.Cards != 1 || v.NextTitle != "Chapter 3: Slack" {
		t.Fatalf("shared: %+v", v)
	}
	if len(s.shares(person(guest))) != 0 {
		t.Error("somebody else sees where the author shares")
	}
	id := nexusfiles.BookID(1, "S1")
	posted := s.messages()
	if len(posted) != 1 || said(posted[0], "author") != fmt.Sprint(owner) || said(posted[0], "text") != "Tell me what you think." || !strings.Contains(string(posted[0]["card"]), id) {
		t.Fatalf("the card: %s", mustJSON(posted))
	}

	// nothing of the rest of the book is in the global tenant, in any form
	nothingElse := func(secrets ...string) {
		t.Helper()
		for name, raw := range s.kept2() {
			for _, no := range append(secrets, "SYNOPSIS", book, edition, chapters[0], string(hidden)) {
				if bytes.Contains(raw, []byte(no)) {
					t.Errorf("%s of the global tenant holds %.20q", name, no)
				}
			}
		}
	}
	nothingElse("SECRET", "HIDDENTITLE", "ABOUTTHEEND", texts[2])

	reads := s.atChannel(gina)
	if got := reads.everything(id); !strings.Contains(got, texts[0]) || !strings.Contains(got, texts[1]) || strings.Contains(got, "Slack") {
		t.Errorf("what Gina reads: %.300s", got)
	}
	for who, code := range map[uint64]int{hank: 404, 0: 401, 5: 404} { // elsewhere, nobody, a member not in the space
		if w := s.atChannel(who).book(id, "/p/0"); w.Code != code {
			t.Errorf("%d reads the book: %d, not %d", who, w.Code, code)
		}
	}
	if w := reads.book(id, "/file"); w.Code != 403 {
		t.Errorf("the file is given out: %d", w.Code)
	}
	copy1, _, _ := s.channels().SharedBook(context.Background(), global, id)
	if w := reads.do("GET", nexusfiles.GuestPath+"2/"+id+"/"+copy1.File, nil); w.Code != 404 {
		t.Errorf("the file is given out by another address: %d", w.Code)
	}
	until(t, "its author sees how many opened it", func() bool {
		v := s.shares(s.args())[0]
		return v.People == 1 && slices.Equal(v.Opened, []story.ShareOpened{{Title: "Low water", Count: 1}, {Title: "High water", Count: 1}})
	})

	// a passage said something about, in the thread of the card
	page := 0
	for !strings.Contains(reads.book(id, fmt.Sprintf("/p/%d", page)).Body.String(), texts[1]) {
		page++
	}
	if w := reads.do("POST", nexusfiles.GuestReadPath+"2/book/"+id+"/quote", url.Values{"page": {fmt.Sprint(page)}, "text": {"wall was moved"}, "words": {"Who moved it?"}}); w.Code != 200 {
		t.Fatalf("a passage quoted: %d %s", w.Code, w.Body)
	}
	i := slices.IndexFunc(s.messages(), func(m data.Record) bool { return said(m, "author") == fmt.Sprint(gina) })
	if i < 0 {
		t.Fatal("no message quotes it")
	}
	if m := s.messages()[i]; said(m, "parent") != said(posted[0], "_id") || !strings.Contains(string(m["docQuote"]), "wall was moved") || !strings.Contains(string(m["docQuote"]), "The Salt Road › High water") {
		t.Errorf("the quote: %s", mustJSON(m))
	}

	// the next chapter, sent by three processes at once
	s.do("manuscript.share.next", "S1", map[string]any{"chapter": chapters[2]})
	var all sync.WaitGroup
	for range 3 {
		all.Go(func() { _ = story.SendShare(s.args(), s.shareDeps(), "S1") })
	}
	all.Wait()
	v = s.sent("the next chapter is there")
	cards := 0
	for _, m := range s.messages() {
		if strings.Contains(string(m["card"]), id) {
			cards++
		}
	}
	if v.Label != "Chapters 1 to 3 of 4" || v.Problem != "" || cards != 2 {
		t.Errorf("%d cards, %+v", cards, v)
	}
	if got := reads.everything(id); !strings.Contains(got, texts[2]) || strings.Contains(got, "HIDDENTITLE") {
		t.Error("the third chapter is not there, or the fourth is")
	}
	if n := s.epubs(); n != 1 {
		t.Errorf("%d copies are kept", n)
	}
	b2, _, _ := s.channels().SharedBook(context.Background(), global, id)
	if len(b2.Chapters) != 3 || b2.Chapters[0].Message == b2.Chapters[2].Message || b2.Chapters[0].Key != copy1.Chapters[0].Key {
		t.Errorf("the chapters: %+v", b2.Chapters)
	}
	nothingElse("SECRET", "HIDDENTITLE", "ABOUTTHEEND")

	// corrected for everybody, with no new card
	time.Sleep(time.Second) // when a page was saved is kept to the second
	s.save(chapters[0], paragraphs("The ferry came in early."), owner)
	until(t, "its author is told the text moved on", func() bool { return s.shares(s.args())[0].Newer })
	s.do("manuscript.share.text", "S1", map[string]any{})
	if v = s.sent("the corrected text is there"); v.Newer || v.Cards != 2 || !strings.Contains(reads.everything(id), "in early") {
		t.Errorf("corrected: %+v", v)
	}
	s.do("manuscript.share.set", "S1", map[string]any{"download": true})
	s.sent("it may be downloaded")
	if w := reads.book(id, "/file"); w.Code != 200 || w.Header().Get("Content-Type") != "application/epub+zip" || len(epub.Check(w.Body.Bytes())) > 0 {
		t.Errorf("the download: %d", w.Code)
	}

	// the last chapter goes by itself, once, and then there is none
	s.do("manuscript.share.set", "S1", map[string]any{"schedule": map[string]any{"frequency": "weekly", "weekday": "fri", "hour": 9, "zone": "America/Chicago"}})
	at := s.shares(s.args())[0].Next
	if when, err := time.Parse(time.RFC3339, at); err != nil || when.Before(time.Now()) || when.After(time.Now().Add(8*24*time.Hour)) {
		t.Fatalf("the next one goes at %q", at)
	}
	for range 2 {
		s.run("manuscript-shareNext", cognition.Values{"share": "S1", "at": at})
	}
	if v = s.sent("the last chapter is there"); v.Label != "The whole book" || v.Cards != 3 || v.NextID != "" {
		t.Errorf("by itself: %+v", v)
	}
	if got := reads.everything(id); !strings.Contains(got, "SECRET") || !strings.Contains(got, "ABOUTTHEEND") {
		t.Error("the whole book has no last chapter, or not the page after it")
	}
	if s.try("manuscript.share.next", "S1", map[string]any{"chapter": chapters[3]}).Common.Code < 300 {
		t.Error("a chapter was shared twice")
	}

	// Gina leaves; then the author takes it back
	s.there(owner, "space.removeMember", "town", map[string]any{"user": fmt.Sprint(gina)})
	until(t, "who left reads nothing", func() bool { return reads.book(id, "/p/0").Code == 404 })
	author := s.atChannel(owner)
	if w := author.book(id, "/p/0"); w.Code != 200 {
		t.Errorf("its author: %d", w.Code)
	}
	s.do("manuscript.share.set", "S1", map[string]any{"ended": true})
	s.sent("it is taken back")
	if w := author.book(id, "/p/0"); w.Code != 410 {
		t.Errorf("after it was taken back: %d", w.Code)
	}
	if n := s.epubs(); n != 0 {
		t.Errorf("%d copies are kept after it was taken back", n)
	}
	for _, c := range []string{"next", "text", "set"} {
		if s.try("manuscript.share."+c, "S1", map[string]any{"chapter": chapters[3]}).Common.Code < 300 {
			t.Errorf("%s changes what was taken back", c)
		}
	}

	// a channel its author may not post in: said, and nothing left there
	s.do("manuscript.share.make", "S2", map[string]any{"book": book, "edition": edition, "tenant": "2", "channel": "nowhere", "all": true})
	if v := s.sent("the second is refused"); v.ID != "S2" || !strings.Contains(v.Problem, "no such channel") {
		t.Errorf("a channel that is not there: %+v", v)
	}
	if n := s.epubs(); n != 0 {
		t.Errorf("%d copies are kept of a book that was refused", n)
	}
}

func (s *stack) shareDeps() story.Deps {
	d := s.storyDeps()
	d.Channels, d.Member = s.channels, s.member
	return d
}

// run runs one of the app's job graphs as the local user.
func (s *stack) run(graph string, in cognition.Values) {
	s.t.Helper()
	s.call(graph, in)
	_ = s.p.Settle(context.Background(), 1, data.Projector)
}

func mustJSON(v any) json.RawMessage { raw, _ := json.Marshal(v); return raw }

func said(m data.Record, field string) string {
	var v string
	_ = json.Unmarshal(m[field], &v)
	return v
}

// epubs is how many books are kept in the global tenant's file store.
func (s *stack) epubs() int {
	n := 0
	for _, raw := range s.files2() {
		if bytes.HasPrefix(raw, []byte("PK")) {
			n++
		}
	}
	return n
}

func (s *stack) files2() map[string][]byte {
	out := map[string][]byte{}
	ctx := context.Background()
	store, err := s.js.ObjectStore(ctx, "FILES_2")
	if err != nil {
		return out
	}
	list, _ := store.List(ctx)
	for _, o := range list {
		if raw, err := store.GetBytes(ctx, o.Name); err == nil {
			out[o.Name] = raw
		}
	}
	return out
}

// kept2 is everything the global tenant has: its events, and its files, the
// books taken apart.
func (s *stack) kept2() map[string][]byte {
	s.t.Helper()
	ctx := context.Background()
	out := map[string][]byte{}
	streams := s.js.ListStreams(ctx)
	for info := range streams.Info() {
		name := info.Config.Name
		if !strings.HasPrefix(name, "EVT_2_") && !strings.Contains(name, "PRJ_2_records") {
			continue
		}
		st, err := s.js.Stream(ctx, name)
		if err != nil {
			s.t.Fatal(err)
		}
		if strings.HasSuffix(name, "_def") {
			continue
		}
		for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
			if m, err := st.GetMsg(ctx, seq); err == nil {
				out[name] = append(out[name], m.Data...)
			}
		}
	}
	files := s.files2()
	if len(out) == 0 || len(files) == 0 {
		s.t.Fatal("nothing of the global tenant was looked at")
	}
	for name, raw := range files {
		out[name] = raw
		for part, data := range parts(s.t, raw) {
			out[name+"/"+part] = data
		}
	}
	return out
}

func parts(t *testing.T, raw []byte) map[string][]byte {
	out := map[string][]byte{}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return out
	}
	for _, f := range z.File {
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(in)
		in.Close()
		out[f.Name] = data
	}
	return out
}
