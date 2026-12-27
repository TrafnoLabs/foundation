package impl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// writablePage is a page users 7 and 8 may change and user 9 may read.
type writablePage struct{ pageLike }

func (p writablePage) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	switch args.Principal.UserID {
	case 7, 8:
		return false, nil
	case 9:
		return true, nil
	}
	return false, args.Fail(http.StatusForbidden, log.Code("forbidden").Errorf("not shared with you"))
}

// A version goes into the file while nobody has it open, kept whole, and
// to the writer once someone does; the restorer and whoever edited count
// among the save's editors; a reader may not restore (forge 35b-4).
func TestRestoreDoc(t *testing.T) {
	base := t.TempDir()
	root := kbservice.TenantRoot(base, 1)
	_ = os.MkdirAll(root, 0o755)
	volume := filepath.Join(root, "vol")
	file := filepath.Join(volume, "page.doc.json")
	_ = os.MkdirAll(volume, 0o755)
	_ = os.WriteFile(filepath.Join(volume, volumeservice.MarkerFile), []byte("{}"), 0o644)
	_ = os.WriteFile(file, []byte(`{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Now."}]}]}}`), 0o644)
	kinds := func(kind string) (collabservice.DocumentKind, bool) {
		return collabservice.DocumentKind{Open: func(features.ServiceArgs, json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return writablePage{pageLike{file: file}}, nil
		}}, kind == "page"
	}
	events := volumeservice.NewFileEvents()
	saves := make(chan volumeservice.FileEvent, 8)
	events.Subscribe(func(e volumeservice.FileEvent) { saves <- e })
	s := newService(WithRoot(base), WithGracePeriod(time.Hour), WithFileEvents(events), WithDocumentKinds(kinds))
	as := func(user uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: features.LocalTenantID}}
	}
	version := json.RawMessage(`{"format":1,"doc":{"type":"doc","attrs":{"page":{"size":"a4"}},"content":[{"type":"paragraph","content":[{"type":"text","text":"Then."}]}]}}`)
	restore := func(user uint64, doc json.RawMessage) collabservice.RestoreDocResponse {
		return s.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: as(user), Kind: "page", Ref: json.RawMessage(`{}`), Doc: doc})
	}

	if resp := restore(7, version); resp.Common.Code != 200 || resp.Live {
		t.Fatalf("RestoreDoc = %+v", resp.Common)
	}
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), `"Then."`) || !strings.Contains(string(raw), `"size":"a4"`) {
		t.Fatalf("file %s", raw)
	}
	if e := <-saves; !slices.Equal(e.By, []uint64{7}) {
		t.Errorf("the save names %v", e.By)
	}
	if resp := restore(9, version); resp.Common.Code != http.StatusForbidden {
		t.Fatalf("a reader gave %+v", resp.Common)
	}
	if resp := restore(7, json.RawMessage(`{"type":"paragraph"}`)); resp.Common.Code != http.StatusBadRequest {
		t.Fatalf("a paragraph gave %+v", resp.Common)
	}

	// Made from another version of the file, or checked against one, it is
	// refused and nothing changes (forge 81a-1)
	hash := func() string {
		raw, _ := os.ReadFile(file)
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:])
	}
	expecting := func(expect string, doc json.RawMessage) collabservice.RestoreDocResponse {
		return s.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: as(8), Kind: "page", Ref: json.RawMessage(`{}`), Doc: doc, Expect: expect})
	}
	was := hash()
	if resp := expecting("another", version); resp.Common.Code != http.StatusConflict || resp.Common.ErrorCode != "doc_changed" || hash() != was {
		t.Fatalf("a version made from another file gave %+v", resp.Common)
	}
	if resp := expecting(was, nil); resp.Common.Code != 200 || hash() != was {
		t.Fatalf("only checking gave %+v", resp.Common)
	}
	if resp := expecting(was, version); resp.Common.Code != 200 {
		t.Fatalf("the expected file gave %+v", resp.Common)
	}
	if e := <-saves; !slices.Equal(e.By, []uint64{8}) {
		t.Errorf("the save names %v", e.By)
	}

	// Open: 7 is the writer, 8 edits, then restores
	id := s.OpenDoc(collabservice.OpenDocArgs{ServiceArgs: as(7), Kind: "page", Ref: json.RawMessage(`{}`)}).FileID
	writer := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: as(7), FileID: id, Conn: writer})
	writer.expectControl(t, "writer role", func(c control) bool { return c.Op == "role" && c.Writer })
	writer.in <- controlMessage(control{Op: "seeded"})
	writer.expectControl(t, "ready", func(c control) bool { return c.Op == "ready" })
	other := newFakeConn()
	go s.Collaborate(collabservice.CollaborateArgs{ServiceArgs: as(8), FileID: id, Conn: other})
	other.expectControl(t, "reader role", func(c control) bool { return c.Op == "role" && !c.Writer })
	// The browser answers the room with a document it does not have yet,
	// which is no edit: 7 is not among the save's editors (forge 81e-1)
	writer.in <- syncMessage(syncStep2, emptyUpdate)
	if resp := expecting(hash(), nil); resp.Common.Code != 200 || !resp.Live {
		t.Fatalf("an open page nobody typed in gave %+v", resp.Common)
	}
	other.in <- syncMessage(syncUpdate, []byte{1, 2, 3})
	deadline := time.Now().Add(5 * time.Second)
	for expecting(hash(), nil).Common.Code != http.StatusConflict {
		if time.Now().After(deadline) {
			t.Fatal("typing not saved yet did not stop it")
		}
		time.Sleep(10 * time.Millisecond)
	}

	answered := make(chan collabservice.RestoreDocResponse, 1)
	go func() { answered <- restore(8, version) }()
	var asked control
	writer.expectControl(t, "edit", func(c control) bool { asked = c; return c.Op == "edit" })
	if !strings.Contains(string(asked.Restore), `"Then."`) {
		t.Fatalf("edit sent = %+v", asked)
	}
	writer.in <- controlMessage(control{Op: "edited", ID: asked.ID, Code: 200})
	if resp := <-answered; resp.Common.Code != 200 || !resp.Live {
		t.Fatalf("live RestoreDoc = %+v", resp.Common)
	}
	writer.in <- controlMessage(control{Op: "save", Markdown: string(version)})
	select {
	case e := <-saves:
		if !slices.Equal(e.By, []uint64{8}) {
			t.Errorf("the room's save names %v, want 8", e.By)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the room did not save")
	}
}

// recordLike is a document that is not a file (forge 170j-7: a lesson's
// working copy): user 7 changes it, user 9 reads it.
type recordLike struct{ saved *[]string }

func (d recordLike) Key() string                               { return "lesson:1" }
func (d recordLike) Name() string                              { return "lesson 1" }
func (d recordLike) Load(features.ServiceArgs) (string, error) { return "", nil }
func (d recordLike) Save(_ features.ServiceArgs, text string) error {
	*d.saved = append(*d.saved, text)
	return nil
}
func (d recordLike) Access(args features.ServiceArgs) (bool, *features.ServiceResponse) {
	return args.Principal.UserID != 7, nil
}

// A document of another kind is restored by its own Save while nobody has
// it open, and refused to a reader (forge 170j-7).
func TestRestoreOtherDoc(t *testing.T) {
	var saved []string
	kinds := func(kind string) (collabservice.DocumentKind, bool) {
		return collabservice.DocumentKind{Open: func(features.ServiceArgs, json.RawMessage) (collabservice.Document, *features.ServiceResponse) {
			return recordLike{saved: &saved}, nil
		}}, kind == "lesson"
	}
	s := newService(WithRoot(t.TempDir()), WithGracePeriod(time.Hour), WithDocumentKinds(kinds))
	as := func(user uint64) features.ServiceArgs {
		return features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: features.LocalTenantID}}
	}
	restore := func(user uint64) collabservice.RestoreDocResponse {
		return s.RestoreDoc(collabservice.RestoreDocArgs{ServiceArgs: as(user), Kind: "lesson", Ref: json.RawMessage(`{}`),
			Doc: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Then."}]}]}`)})
	}
	if resp := restore(7); resp.Common.Code != 200 || resp.Live {
		t.Fatalf("RestoreDoc = %+v", resp.Common)
	}
	if len(saved) != 1 || !strings.Contains(saved[0], `"format":1`) || !strings.Contains(saved[0], `"Then."`) {
		t.Fatalf("saved %q", saved)
	}
	if resp := restore(9); resp.Common.Code != http.StatusForbidden || len(saved) != 1 {
		t.Fatalf("a reader gave %+v", resp.Common)
	}
}
