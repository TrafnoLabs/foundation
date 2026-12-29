package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/nexus/library"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"sync"
)

// libSearch stands in for retrieval in the library's search: it finds a
// passage in every Volume of tenant 1, so the search must drop those the
// space does not attach, and records what it was asked.
var libSearch = &librarySearch{}

// libGuides leaves out the guides of every application but messaging.
var libGuides = &volumeservice.Guides{Installed: func(_ context.Context, _ uint64, app string) bool { return app == "messaging" }}

type librarySearch struct {
	mu   sync.Mutex
	last retrievalservice.RetrieveArgs
}

func (l *librarySearch) Retrieve(args retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	l.mu.Lock()
	l.last = args
	l.mu.Unlock()
	return retrievalservice.RetrieveResponse{Common: features.OK(), Segments: []retrieval.Scored{
		{Segment: retrieval.Segment{Text: "Be kind.", Location: retrieval.Location{VolumeID: 9001, Path: "handbook/guides/welcome.md", StartLine: 10, EndLine: 10, Heading: "Rules"}}},
		{Segment: retrieval.Segment{Text: "A year.", Location: retrieval.Location{VolumeID: 9001, Path: "handbook/guides/Lease.pdf", StartLine: 3, EndLine: 3, Page: 2, PageEnd: 3}}},
		{Segment: retrieval.Segment{Text: "The plan.", Location: retrieval.Location{VolumeID: 9002, Path: "secret/plan.md", StartLine: 1, EndLine: 1}}},
	}}
}

func (l *librarySearch) VoteOnce(retrievalservice.VoteOnceArgs) retrievalservice.VoteOnceResponse {
	return retrievalservice.VoteOnceResponse{Common: features.OK()}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// makeVolume makes a Volume folder with its marker and files under root.
func makeVolume(t *testing.T, root, name string, id uint64, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".volume.json"), []byte(fmt.Sprintf(`{"id":"%d","created":"2026-12-13T00:00:00Z"}`, id)), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// oneDocument reads every Word file as the same.
type oneDocument struct{ parseservice.Service }

func (oneDocument) ParseDocx(parseservice.ParseDocxArgs) parseservice.ParseDocxResponse {
	return parseservice.ParseDocxResponse{Common: features.OK(), File: json.RawMessage(`{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"A year."}]}]}}`)}
}

// libraryPictures asks the library's routes for lib's pictures, or with
// "file:" before it for what shows its files, as a guest or a member.
func (s *stack) libraryPictures() func(as features.ServiceArgs, path string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	who := func(r *http.Request) (features.Principal, error) {
		p := features.AnonymousPrincipal()
		_ = json.Unmarshal([]byte(r.Header.Get("X-Principal")), &p)
		return p, nil
	}
	r.Use(rest.Middleware(rest.WithAuthenticate(who)))
	deps := func() library.Deps { return library.Deps{Records: s.data, Root: s.kb} }
	sessions := files.Sessions{Guest: who,
		Member: func(args features.ServiceArgs, _ string) (features.ServiceArgs, *features.ServiceResponse) {
			return args, nil
		}}
	library.RegisterPictures(r, deps, sessions)
	volumes := volumeimpl.New(volumeimpl.WithRoot(s.kb), volumeimpl.WithViewer(&pages.Viewer{Parse: func() parseservice.Service { return oneDocument{} }}))
	library.RegisterFiles(r, deps, func() volumeservice.Service { return volumes }, sessions)
	return func(as features.ServiceArgs, path string) *httptest.ResponseRecorder {
		at := library.MemberPicturePath
		if as.Principal.Guest {
			at = library.GuestPicturePath
		}
		if file, ok := strings.CutPrefix(path, "file:"); ok {
			at, path = strings.Replace(at, "/library/", "/library-files/", 1), file
		}
		req := httptest.NewRequest(http.MethodGet, at+"1/lib/"+path, nil)
		if as.Principal.UserID != 0 {
			raw, _ := json.Marshal(as.Principal)
			req.Header.Set("X-Principal", string(raw))
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
}

// Forge 68s-2: a space attaches Volumes read only. Only its owner or a
// tenant administrator attaches them, and only Volumes they read
// themselves; whoever reads the space then reads them (guests included),
// through the library queries and authz (volume.read, never write), until
// they are detached or the reader leaves.
func TestSpaceLibrary(t *testing.T) {
	const gil = uint64(31) // a guest of tenant 1
	const dee = uint64(40) // a member, not in the space
	authz.SetGuests(func(_ context.Context, _ *gorm.DB, tenant, user uint64) (bool, error) {
		return tenant == 1 && user == gil, nil
	})
	t.Cleanup(func() { authz.SetGuests(nil) })
	s := newStack(t)
	root := kbservice.TenantRoot(s.kb, 1)
	makeVolume(t, root, "handbook", 9001, map[string]string{
		"guides/welcome.md": "# Welcome\n\nHello and welcome.\n\n```\n# not a heading\n```\n\n## Rules\n\nBe kind.\n",
		"guides/.hidden.md": "hidden",
		"top.md":            "Top",
		"picture.png":       "png",
		"guides/board.png":  pngHead,
	})
	makeVolume(t, root, "secret", 9002, map[string]string{"plan.md": "# Plan\n", "plan.png": pngHead})
	if _, err := s.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: ana, RoleID: authz.RoleViewer, Resource: "tenant:1/volume:9001"}); err != nil {
		t.Fatal(err)
	}
	s.pol.Changed()
	s.ok(ana, "space.create", "lib", map[string]any{"name": "Learn"})
	s.ok(ana, "space.addMember", "lib", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	s.ok(ana, "space.addMember", "lib", map[string]any{"user": fmt.Sprint(cy), "role": "moderator"})
	s.ok(ana, "space.addMember", "lib", map[string]any{"user": fmt.Sprint(gil), "role": "viewer"})
	guest := user(gil)
	guest.Principal.Guest = true
	until(t, "Cy's moderator role", func() bool { return authz.HasRole(t.Context(), user(cy).Principal, "spaceModerator", "lib") })
	until(t, "Gil in the space", func() bool { return authz.HasRole(t.Context(), guest.Principal, "spaceMember", "lib") })

	reads := func(who features.ServiceArgs, volume uint64) bool {
		return authz.Check(t.Context(), who.Principal, "volume.read", fmt.Sprintf("tenant:1/volume:%d", volume)).Allowed
	}
	if reads(guest, 9001) || reads(user(bo), 9001) {
		t.Fatal("a Library was read before the space attached it")
	}

	// Who attaches: the owner, with Volumes they read; never a moderator,
	// a writer, or a Volume they cannot read
	attach := map[string]any{"volumes": []any{map[string]any{"id": "9001", "title": "Handbook"}}}
	s.refused(bo, "space.setVolumes", "lib", attach, "only those the space lets attach Libraries")
	s.refused(cy, "space.setVolumes", "lib", attach, "only those the space lets attach Libraries")
	s.refused(ana, "space.setVolumes", "lib", map[string]any{"volumes": []any{map[string]any{"id": "9002"}}}, "you may not read Library 9002")
	s.refused(ana, "space.setVolumes", "lib", map[string]any{"volumes": []any{map[string]any{"id": "9001"}, map[string]any{"id": "9001"}}}, "listed twice")
	makeVolume(t, kbservice.TenantRoot(s.kb, 5), "elsewhere", 9003, map[string]string{"x.md": "x"})
	s.refused(ana, "space.setVolumes", "lib", map[string]any{"volumes": []any{map[string]any{"id": "9003"}}}, "you may not read Library 9003")
	s.ok(ana, "space.setVolumes", "lib", attach)
	until(t, "the space attaching the handbook", func() bool {
		return strings.Contains(string(s.get(ana, nexus.EntitySpace, "lib")["volumes"]), "9001")
	})

	// Readers of the space read it, guests included; never write it
	if !reads(guest, 9001) || !reads(user(bo), 9001) || !reads(user(cy), 9001) {
		t.Fatal("the space's readers do not read the attached Library")
	}
	if reads(user(dee), 9001) || reads(guest, 9002) {
		t.Fatal("a Library was vouched beyond the space or its Libraries")
	}
	if authz.Check(t.Context(), guest.Principal, "volume.write", "tenant:1/volume:9001").Allowed {
		t.Fatal("a space's reader may write its Library")
	}

	lib := func(as features.ServiceArgs, params map[string]any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(params)
		v, _, fail := s.subs.Once(as, "nexus.space.library", raw)
		if fail != nil {
			t.Fatalf("library: %s", fail.Message)
		}
		b, _ := json.Marshal(v)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}
	file := func(as features.ServiceArgs, path string) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"space": "lib", "volume": "9001", "path": path})
		v, _, fail := s.subs.Once(as, "nexus.space.file", raw)
		if fail != nil {
			t.Fatalf("file: %s", fail.Message)
		}
		b, _ := json.Marshal(v)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}
	top := lib(guest, map[string]any{"space": "lib", "volume": "9001"})
	if b, _ := json.Marshal(top); !strings.Contains(string(b), `"volumes":[{"id":"9001","name":"handbook","title":"Handbook"}]`) ||
		!strings.Contains(string(b), `"folders":[{"name":"guides","path":"guides"}]`) || !strings.Contains(string(b), `"files":[{"name":"top","path":"top.md","type":"markdown"}]`) || top["refused"] != nil {
		t.Fatalf("the library's top: %s", b)
	}
	if top["attach"] != nil {
		t.Fatalf("a guest may not attach Libraries: %v", top)
	}
	if o := lib(user(ana), map[string]any{"space": "lib"}); o["attach"] != true {
		t.Fatalf("the space's owner attaches Libraries: %v", o)
	}
	if m := lib(user(cy), map[string]any{"space": "lib"}); m["attach"] != nil {
		t.Fatalf("a moderator does not attach Libraries: %v", m)
	}
	if g := lib(guest, map[string]any{"space": "lib", "volume": "9001", "path": "guides"}); len(g["files"].([]any)) != 1 {
		t.Fatalf("guides: %v", g)
	}
	for _, bad := range []map[string]any{
		{"space": "lib", "volume": "9002"},
		{"space": "lib", "volume": "9001", "path": "../secret"},
		{"space": "nowhere", "volume": "9001"},
	} {
		if lib(guest, bad)["refused"] == nil {
			t.Fatalf("%v was listed", bad)
		}
	}
	if lib(user(dee), map[string]any{"space": "lib", "volume": "9001"})["refused"] == nil {
		t.Fatal("someone outside the space listed its library")
	}
	f := file(guest, "guides/welcome.md")
	if !strings.Contains(fmt.Sprint(f["text"]), "Hello and welcome.") || len(f["outline"].([]any)) != 2 || f["name"] != "welcome" {
		t.Fatalf("the file: %v", f)
	}
	for _, bad := range []string{"guides/.hidden.md", "picture.png", "../secret/plan.md", "guides"} {
		if file(guest, bad)["refused"] == nil {
			t.Fatalf("%s was shown", bad)
		}
	}

	// A PDF is read as what it says, once it was read (forge 84b-3)
	pdf := filepath.Join(root, "handbook", "guides", "Lease.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := file(guest, "guides/Lease.pdf"); !strings.Contains(fmt.Sprint(f["refused"]), "not been read yet") {
		t.Fatalf("a PDF not read yet: %v", f)
	}
	sum, _ := volumeservice.HashFile(pdf)
	st, _ := os.Stat(pdf)
	if err := volumeservice.Keep(pdf, volumeservice.KeptState{Hash: sum, Size: st.Size(), Modified: st.ModTime(), State: volumeservice.Ready}, &volumeservice.KeptText{Pages: []int{1}, Text: "# Lease\n\nA year.\n"}, nil); err != nil {
		t.Fatal(err)
	}
	if f := file(guest, "guides/Lease.pdf"); f["text"] != "# Lease\n\nA year.\n" || f["type"] != "pdf" {
		t.Fatalf("a PDF: %v", f)
	}

	// Its pages' pictures, for the same readers (forge 170j-11)
	pictures := s.libraryPictures()
	for _, c := range []struct {
		as     features.ServiceArgs
		path   string
		status int
	}{
		{guest, "9001/guides/board.png", 200}, {user(bo), "9001/guides/board.png", 200},
		{user(dee), "9001/guides/board.png", 404}, {features.ServiceArgs{}, "9001/guides/board.png", 401},
		{guest, "9002/plan.png", 404}, {guest, "9001/picture.png", 404}, {guest, "9001/guides/welcome.md", 404},
		{guest, "9001/guides/..%2F..%2Fsecret%2Fplan.png", 404}, {guest, "9001/.volume.json", 404},
	} {
		w := pictures(c.as, c.path)
		if w.Code != c.status {
			t.Errorf("%s for user %d is %d, not %d", c.path, c.as.Principal.UserID, w.Code, c.status)
		}
		if w.Code == 200 && (w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Body.String() != pngHead) {
			t.Errorf("%s: %v", c.path, w.Header())
		}
	}

	// A Word file is shown as a document, to the same readers (forge 84c-3)
	for _, at := range []string{"handbook/guides/Notes.docx", "secret/Notes.docx"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(at)), []byte("PK"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		as     features.ServiceArgs
		path   string
		status int
	}{
		{guest, "9001/document?path=guides/Notes.docx", 200}, {user(bo), "9001/document?path=guides/Notes.docx", 200},
		{user(dee), "9001/document?path=guides/Notes.docx", 404}, {features.ServiceArgs{}, "9001/document?path=guides/Notes.docx", 401},
		{guest, "9002/document?path=Notes.docx", 404}, {guest, "9001/document?path=../secret/Notes.docx", 404},
		{guest, "9001/document?path=guides/None.docx", 404}, {guest, "9001/document?path=", 404},
		{guest, "9001/document?path=guides/Lease.pdf", 400}, {guest, "9001/pages?path=guides/welcome.md", 400},
		{guest, "9001/content?path=guides/Notes.docx", 404}, // the file itself is not given
	} {
		w := pictures(c.as, "file:"+c.path)
		if w.Code != c.status || (w.Code == 200) != strings.Contains(w.Body.String(), "A year.") {
			t.Errorf("%s for user %d is %d, not %d: %s", c.path, c.as.Principal.UserID, w.Code, c.status, w.Body)
		}
	}

	// Search finds only the space's Volumes, for a guest too
	raw, _ := json.Marshal(map[string]any{"space": "lib", "query": "kindness"})
	v, _, fail := s.subs.Once(guest, "nexus.space.search", raw)
	if fail != nil {
		t.Fatal(fail.Message)
	}
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), `"path":"guides/welcome.md"`) || strings.Contains(string(b), "The plan.") || len(libSearch.last.VolumeIDs) != 1 || libSearch.last.VolumeIDs[0] != 9001 {
		t.Fatalf("the search: %s (asked %v)", b, libSearch.last.VolumeIDs)
	}

	// The guides of applications that are not installed are left out, unless
	// all is asked for (forge 170j-12); a link still opens one
	index := "# Guides\n\n- [CRM](crm.md)\n- [Messaging](messaging.md)\n"
	makeVolume(t, root, "handbook", 9001, map[string]string{"index.md": index, "crm.md": "# CRM", "crm/roles.md": "# Roles", "messaging.md": "# Messaging"})
	marker := `{"id":"9001","created":"2026-12-13T00:00:00Z","managed":{"name":"handbook","guides":{"crm":["sales"],"messaging":["messaging"]}}}`
	if err := os.WriteFile(filepath.Join(root, "handbook", ".volume.json"), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, all := range []bool{false, true} {
		b, _ := json.Marshal(lib(guest, map[string]any{"space": "lib", "volume": "9001", "all": all}))
		if strings.Contains(string(b), `"crm.md"`) != all || strings.Contains(string(b), `"path":"crm"`) != all || !strings.Contains(string(b), `"messaging.md"`) || !strings.Contains(string(b), `"left":1`) {
			t.Fatalf("the guides, all %v: %s", all, b)
		}
		raw, _ := json.Marshal(map[string]any{"space": "lib", "volume": "9001", "path": "index.md", "all": all})
		v, _, _ := s.subs.Once(guest, "nexus.space.file", raw)
		if b, _ := json.Marshal(v); strings.Contains(string(b), "[CRM]") != all || !strings.Contains(string(b), "[Messaging]") {
			t.Fatalf("the index, all %v: %s", all, b)
		}
		raw, _ = json.Marshal(map[string]any{"space": "lib", "query": "deals", "all": all})
		s.subs.Once(guest, "nexus.space.search", raw)
		if got := strings.Join(libSearch.last.ExceptPaths, " "); (got == "") != all || !all && got != "handbook/crm.md handbook/crm/" {
			t.Fatalf("searched without %q, all %v", got, all)
		}
	}
	if file(guest, "crm.md")["refused"] != nil {
		t.Fatal("a link to a guide left out does not open it")
	}

	// A channel agent in the space reads it too
	res := s.record(ana, "record.create", "", map[string]any{"entity": nexus.EntityAgent, "values": map[string]any{"name": "Guide", "instructions": "Answer from the handbook.", "level": "fast"}})
	if res.Common.Code >= 300 {
		t.Fatalf("making the agent: %s %+v", res.Common.Message, res.Problems)
	}
	s.ok(ana, "channel.addAgent", "lib-general", map[string]any{"agent": res.Target})
	var agent uint64
	fmt.Sscan(res.Target, &agent)
	until(t, "the agent in the space's channel", func() bool { return s.agentReads(agent, "lib-general") })
	if !authz.Check(t.Context(), features.AgentPrincipal(1, agent, bo), "volume.read", "tenant:1/volume:9001").Allowed {
		t.Fatal("the space's agent does not read its Library")
	}

	// A guest raised to moderator still attaches nothing
	s.ok(ana, "space.setRole", "lib", map[string]any{"user": fmt.Sprint(gil), "role": "moderator"})
	until(t, "Gil a moderator", func() bool { return authz.HasRole(t.Context(), guest.Principal, "spaceModerator", "lib") })
	if res := s.bus.Execute(bus.Request{ServiceArgs: guest, ID: "gil-attach", Type: "nexus.space.setVolumes", Target: "lib", Args: mustJSON(attach)}); res.Common.Code < 300 && len(res.Problems) == 0 {
		t.Fatal("a guest moderator attached a Library")
	}

	// Leaving the space, or detaching, ends it at once
	s.ok(ana, "space.removeMember", "lib", map[string]any{"user": fmt.Sprint(bo)})
	until(t, "Bo out", func() bool { return !reads(user(bo), 9001) })
	s.ok(ana, "space.setVolumes", "lib", map[string]any{"volumes": []any{}})
	until(t, "the handbook detached", func() bool { return !reads(guest, 9001) })
	for _, who := range []features.ServiceArgs{guest, user(bo)} {
		if w := pictures(who, "file:9001/document?path=guides/Notes.docx"); w.Code != 404 {
			t.Fatalf("a file is still shown to user %d: %d", who.Principal.UserID, w.Code)
		}
	}
	if lib(guest, map[string]any{"space": "lib", "volume": "9001"})["refused"] == nil {
		t.Fatal("a detached Library was still listed")
	}
	if !reads(user(ana), 9001) {
		t.Fatal("the owner lost their own grant")
	}
}
