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

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/game"
	gamerepo "github.com/SgtFlame/foundation/backend/features/game/repo"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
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
}

// A file whose pointer alone came is named and the rest is taken in; it
// comes when it is sent, with nothing else to be done
func TestFilesMissing(t *testing.T) {
	st := newStack(t)
	st.linked()
	st.ok(1, "", "game.branch.create", "", obj{"game": "the-mill", "name": "pump"})
	st.put("pump", "pump", "glb", model(large, "pump"))
	st.commit("pump", "A pump")
	st.sync("pump", gamerepo.SyncWritten)
	unsent := model(large, "unsent")
	push := func(branch, path string, more obj) {
		change := obj{"path": path, "content": base64.StdEncoding.EncodeToString(unsent), "encoding": "base64", "lfs": true}
		for k, v := range more {
			change[k] = v
		}
		st.ctl("push", obj{"branch": branch, "message": "By hand", "changes": []obj{change, {"path": miller, "content": st.spoken("pump", "greet", "The rest.")}}})
	}
	push("pump", "assets/pump.glb", obj{"unsent": true})
	st.sync("pump", gamerepo.SyncTaken)
	st.inStep("pump")
	if st.words("pump", "greet") != "The rest." || st.asset("pump", "pump").SHA256 != git.PointerTo(unsent).SHA256 {
		t.Fatal("the rest was not taken in")
	}
	missing := func(branch string) []game.RepoMissing { return st.state().Branches[branch].Missing }
	if m := missing("pump"); len(m) != 1 || m[0].Path != "assets/pump.glb" || !strings.Contains(m[0].Why, "never sent there") {
		t.Fatalf("missing: %+v", m)
	}

	// Each look asks again, and what is committed meanwhile goes on
	jobs := 0
	d := st.deps
	d.Send = func(r bus.Request) bus.Result {
		if r.Type == "job.enqueue" {
			jobs++
			return bus.Result{Common: features.OK()}
		}
		return st.bus.Execute(r)
	}
	look := func() int {
		jobs = 0
		gamerepo.Look(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(1)}, d, st.state())
		return jobs
	}
	if n := look(); n != 1 {
		t.Fatalf("%d jobs ask for it", n)
	}
	st.say("pump", "Meanwhile.")
	st.commit("pump", "Meanwhile")
	st.sync("pump", gamerepo.SyncWritten)
	if len(missing("pump")) != 1 {
		t.Fatal("it is not said any more")
	}

	// Sent, on a branch of its own there: the store is one
	st.ctl("push", obj{"branch": "other", "message": "Sent", "changes": []obj{{"path": "pump.glb", "content": base64.StdEncoding.EncodeToString(unsent), "encoding": "base64", "lfs": true}}})
	st.sync("pump", gamerepo.SyncCurrent)
	if m := missing("pump"); len(m) != 0 {
		t.Fatalf("still missing: %+v", m)
	}
	if here, _ := st.deps.Kept.Has(context.Background(), 1, git.PointerTo(unsent).SHA256); !here {
		t.Fatal("the file is not here")
	}
	if n := look(); n != 0 || st.lent() != 0 {
		t.Fatalf("%d jobs, %d copies left", n, st.lent())
	}
}

// What a commit would send is said before it is made
func TestWeigh(t *testing.T) {
	st := newStack(t)
	st.linked()
	weigh := func() gamerepo.Weight {
		t.Helper()
		w, err := gamerepo.Weigh(user(1), st.deps, "the-mill", "")
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if w := weigh(); len(w.Files) != 0 || len(w.Says) != 0 || w.Repository != repository {
		t.Fatalf("nothing changed: %+v", w)
	}
	pump, sail := model(large, "pump"), picture(16)
	st.put("", "pump", "glb", pump)
	st.put("", "sail", "png", sail)
	w := weigh()
	if len(w.Files) != 2 || w.Files[0] != (gamerepo.Weighed{ID: "pump", Title: "pump", Path: "assets/pump.glb", Size: len(pump), LFS: true}) || w.Files[1].LFS || len(w.Says) != 0 {
		t.Fatalf("a model and a picture: %+v", w)
	}
	st.ctl("setRepository", obj{"size": 980 << 20})
	st.ok(1, "", "game.putPart", "", obj{"game": "the-mill", "kind": "asset", "id": "lost", "value": obj{"id": "lost", "type": "png", "title": "Lost", "sha256": strings.Repeat("ab", 32), "size": 9}})
	w = weigh()
	if len(w.Files) != 3 || len(w.Says) != 2 || !strings.Contains(w.Says[0], "assets/lost.png is not here") || !strings.Contains(w.Says[1], "holds 980 MB") {
		t.Fatalf("nearly full: %+v", w)
	}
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
