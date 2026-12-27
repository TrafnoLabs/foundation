package gamerepo_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// model is a .glb of one triangle and n bytes more, which mark makes its
// own.
func model(n int, mark string) []byte {
	says := `{"asset":{"version":"2.0","generator":"` + mark + `"},"nodes":[{"mesh":0}],"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],"accessors":[{"count":3}],"buffers":[{"byteLength":36}],"bufferViews":[{"buffer":0,"byteLength":36}]}`
	says += strings.Repeat(" ", -len(says)&3)
	n = (36 + n + 3) &^ 3
	var b bytes.Buffer
	for _, v := range []uint32{0x46546c67, 2, uint32(20 + len(says) + 8 + n), uint32(len(says)), 0x4e4f534a} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString(says)
	_ = binary.Write(&b, binary.LittleEndian, []uint32{uint32(n), 0x004e4942})
	b.Write(make([]byte, n))
	return b.Bytes()
}

func picture(w int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, w)))
	return b.Bytes()
}

// put puts a file into a branch of the game, as the editor does.
func (st *stack) put(branch, id, typ string, data []byte) {
	st.t.Helper()
	kept, err := st.deps.Kept.Put(context.Background(), 1, bytes.NewReader(data))
	if err != nil {
		st.t.Fatal(err)
	}
	st.ok(1, branch, "game.putPart", "", obj{"game": "the-mill", "kind": "asset", "id": id, "value": obj{"id": id, "type": typ, "title": id, "sha256": kept.SHA256, "size": kept.Size}})
}

func (st *stack) commit(branch, message string) {
	st.t.Helper()
	st.ok(1, "", "game.commit", "", obj{"game": "the-mill", "branch": branch, "message": message})
}

// asset is what a branch here says of a file.
func (st *stack) asset(branch, id string) story.Asset {
	st.t.Helper()
	states, err := st.deps.States(user(1), st.head(branch))
	if err != nil {
		st.t.Fatal(err)
	}
	files, err := game.FilesOf(states)
	if err != nil {
		st.t.Fatal(err)
	}
	var a story.Asset
	_ = json.Unmarshal(files["assets/"+id+".json"], &a)
	return a
}

// there is a file of the repository.
func (st *stack) there(ref, path string) git.File {
	st.t.Helper()
	var f git.File
	_ = json.Unmarshal(st.host(git.RepoRef, "readFile", obj{"repository": repository, "ref": ref, "path": path, "pointer": true}), &f)
	return f
}

// lent are the copies of files left in the tenant's file store.
func (st *stack) lent() int {
	st.t.Helper()
	b, err := st.p.JetStream().ObjectStore(context.Background(), "FILES_1")
	if err != nil {
		return 0
	}
	l, _ := b.List(context.Background())
	return len(l)
}

const large = 6 << 20

// Models, pictures and sounds go into the repository beside the parts that
// tell of them, large ones through Git LFS, and come out of it
func TestFiles(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "pump"})
	pump, sail := model(large, "pump"), picture(16)
	st.put("pump", "pump", "glb", pump)
	st.put("pump", "sail", "png", sail)
	st.commit("pump", "A pump and a sail")
	st.sync("pump", gamerepo.SyncWritten)
	st.inStep("pump")
	if got := st.there("pump", "assets/pump.glb"); got.LFS == nil || *got.LFS != git.PointerTo(pump) {
		t.Fatalf("the large file there: %+v", got)
	}
	if got := st.there("pump", "assets/sail.png"); got.LFS != nil || got.Content != base64.StdEncoding.EncodeToString(sail) {
		t.Fatalf("the small file there: %+v", got)
	}
	if got := st.file("pump", ".gitattributes"); got != git.Attribute("assets/pump.glb")+"\n" {
		t.Fatalf(".gitattributes says %q", got)
	}
	if got := st.file("pump", "assets/pump.json"); strings.Contains(got, "sha256") || !strings.Contains(got, `"type": "glb"`) {
		t.Fatalf("the part there: %s", got)
	}
	if n := st.lent(); n != 0 {
		t.Fatalf("%d copies were left", n)
	}

	// Saved over in a clone: nothing else needs writing down
	other := model(large, "other")
	st.ctl("push", obj{"branch": "pump", "message": "A better pump", "changes": []obj{
		{"path": "assets/pump.glb", "content": base64.StdEncoding.EncodeToString(other), "encoding": "base64", "lfs": true},
		{"path": "assets/bell.wav", "content": base64.StdEncoding.EncodeToString([]byte("RIFF\x04\x00\x00\x00WAVEfmt ")), "encoding": "base64"},
		{"path": "assets/bell.json", "content": `{"id":"bell","type":"wav","title":"The bell"}`},
	}})
	st.sync("pump", gamerepo.SyncTaken)
	st.inStep("pump")
	if a := st.asset("pump", "pump"); a.SHA256 != git.PointerTo(other).SHA256 || a.Title != "pump" {
		t.Fatalf("the pump here: %+v", a)
	}
	if here, err := st.deps.Kept.Has(context.Background(), 1, st.asset("pump", "bell").SHA256); err != nil || !here {
		t.Fatalf("the bell is not here: %v", err)
	}
	if n := st.lent(); n != 0 {
		t.Fatalf("%d copies were left", n)
	}

	// A new title is the part's alone, and a file taken away goes there too
	st.ok(1, "pump", "game.changePart", "", obj{"game": "the-mill", "kind": "asset", "id": "pump", "set": obj{"title": "The pump"}})
	st.ok(1, "pump", "game.removePart", "", obj{"game": "the-mill", "kind": "asset", "id": "bell"})
	st.commit("pump", "Tidy")
	was := st.commits("pump")[0].SHA
	st.sync("pump", gamerepo.SyncWritten)
	if got := strings.Join(st.changed(was, "pump"), " "); got != "assets/bell.json assets/bell.wav assets/pump.json" {
		t.Fatalf("written: %s", got)
	}

	// The game there is the game here, files and all
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "bare"})
	st.ctl("push", obj{"branch": "bare", "message": "A part alone", "changes": []obj{{"path": "assets/later.json", "content": `{"id":"later","type":"png"}`}}})
	st.sync("bare", gamerepo.SyncTaken)
	if a := st.asset("bare", "later"); a.Type != "png" || a.SHA256 != "" {
		t.Fatalf("a part whose file is not there: %+v", a)
	}
	st.ctl("push", obj{"branch": "bare", "message": "And its file", "changes": []obj{{"path": "assets/later.png", "content": base64.StdEncoding.EncodeToString(sail), "encoding": "base64"}}})
	st.sync("bare", gamerepo.SyncTaken)
	if a := st.asset("bare", "later"); a.SHA256 != git.PointerTo(sail).SHA256 {
		t.Fatalf("its file came later: %+v", a)
	}
}

// What the repository will not take leaves it as it was, and a file that
// cannot be used or was never sent is named
func TestFilesRefused(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "pump"})
	st.put("pump", "pump", "glb", model(large, "pump"))
	st.commit("pump", "A pump")
	st.ctl("setRepository", obj{"lfsFull": true})
	st.sync("pump", gamerepo.SyncStopped)
	st.problem("pump", gamerepo.ProblemRefused)
	if p := st.state().Branches["pump"].Problem; !strings.Contains(p.Message, "assets/pump.glb") || !strings.Contains(p.Message, "used up") {
		t.Fatalf("it says %q", p.Message)
	}
	if n := st.lent(); n != 0 {
		t.Fatalf("%d copies were left", n)
	}
	st.ctl("setRepository", obj{"lfsFull": false})
	st.sync("pump", gamerepo.SyncWritten)
	st.inStep("pump")

	wrong := func(what string, change obj) {
		t.Helper()
		was := st.head("pump")
		change["path"], change["encoding"] = "assets/pump.glb", "base64"
		st.ctl("push", obj{"branch": "pump", "message": what, "changes": []obj{change}})
		st.sync("pump", gamerepo.SyncStopped)
		st.problem("pump", gamerepo.ProblemWrong)
		if p := st.state().Branches["pump"].Problem; !strings.Contains(p.Message, "assets/pump.glb") || !strings.Contains(p.Message, what) {
			t.Fatalf("it says %q, want %q", p.Message, what)
		}
		if st.head("pump") != was {
			t.Fatal("something was taken in")
		}
	}
	wrong("cannot be used in a game", obj{"content": base64.StdEncoding.EncodeToString([]byte("not a model"))})
	wrong("is a png file", obj{"content": base64.StdEncoding.EncodeToString(picture(8))})
	wrong("never sent there", obj{"content": base64.StdEncoding.EncodeToString(model(large, "unsent")), "lfs": true, "unsent": true})
}

// A game is made of a repository with its files, and one that is linked
// again is found to be the same
func TestFilesLinked(t *testing.T) {
	st := newStack(t)
	st.makeRepository()
	st.makeMill()
	st.put("", "pump", "glb", model(large, "pump"))
	st.link(gamerepo.LinkArgs{Game: "the-mill"})
	st.sync("main", gamerepo.SyncWritten)
	st.ok(1, "", "game.repo.unlink", "the-mill", obj{})
	if got := st.link(gamerepo.LinkArgs{Game: "the-mill"}); got.Found != gamerepo.FoundSame {
		t.Fatalf("linked again: %+v", got)
	}
	// Rewritten there: the side that stays keeps its file
	first := st.commits("main")[1].SHA
	st.ctl("push", obj{"branch": "main", "message": "Another", "changes": []obj{{"path": "assets/pump.glb", "content": base64.StdEncoding.EncodeToString(picture(8)), "encoding": "base64"}}})
	st.ctl("reset", obj{"branch": "main", "to": first})
	st.sync("main", gamerepo.SyncStopped)
	st.problem("main", gamerepo.ProblemRewritten)
	st.keep("main", "here", gamerepo.SyncWritten)
	if got := st.there("main", "assets/pump.glb"); got.LFS == nil {
		t.Fatalf("the file there: %+v", got)
	}
}
