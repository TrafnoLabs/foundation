package game_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// on sends a command on a branch of the game mill.
func (st *stack) on(branch, typ, target string, args any) bus.Result {
	st.t.Helper()
	res := st.sendOn(game.BranchOwner("mill"), branch, 1, typ, target, args)
	if res.Common.Code >= 300 {
		st.t.Fatalf("%s %s on %s: %s %+v", typ, target, branch, res.Common.Message, res.Problems)
	}
	return res
}

func (st *stack) refusedOn(code, app, branch, typ, target string, args any) {
	st.t.Helper()
	res := st.sendOn(app, branch, 1, typ, target, args)
	if res.Common.Code < 300 {
		st.t.Fatalf("%s %s on %s: committed, expected a refusal", typ, target, branch)
	}
	if code != "" && res.Common.ErrorCode != code {
		st.t.Fatalf("%s %s on %s: refused with %s (%s), not %s", typ, target, branch, res.Common.ErrorCode, res.Common.Message, code)
	}
}

func (st *stack) branch(name string) live.Store {
	return live.OnBranch(st.p, st.reg, live.Branch{App: game.BranchOwner("mill"), Name: name})
}

// areaOn is an area as a branch has it ("" for main).
func (st *stack) areaOn(branch, id string) game.GameArea {
	st.t.Helper()
	_ = st.p.Settle(context.Background(), 1, game.AreasProjector)
	v, ok, err := st.branch(branch).Get(context.Background(), 1, game.AreasProjector, game.AreaType+"."+id)
	var a game.GameArea
	if err != nil || !ok || json.Unmarshal(v.Value, &a) != nil {
		st.t.Fatalf("no area %s on %q: %v", id, branch, err)
	}
	return a
}

// said is what a node of the miller's dialogue says on a branch.
func (st *stack) said(branch, node string) string {
	st.t.Helper()
	_ = st.p.Settle(context.Background(), 1, game.PartsProjector)
	w, err := game.ReadGame(context.Background(), st.branch(branch), 1, "mill")
	if err != nil || w == nil {
		st.t.Fatalf("no game on %q: %v", branch, err)
	}
	var d struct {
		Nodes map[string]struct{ Text string }
	}
	_ = json.Unmarshal(w.Parts["dialogue/miller"].Value, &d)
	return d.Nodes[node].Text
}

func say(node, text string) obj {
	return obj{"game": "mill", "kind": "dialogue", "id": "miller", "set": obj{"nodes": obj{node: obj{"text": text}}}}
}

func (st *stack) merge(res bus.Result) branches.Merge {
	st.t.Helper()
	var m branches.Merge
	st.read(branches.MergeProjector, branches.MergeType+"."+res.Target, res.Seq, &m)
	return m
}

func (st *stack) mill() {
	st.ok("game.create", "", obj{"title": "Mill", "from": "sample"})
	st.ok("game.layOutAreas", "mill", obj{})
	for _, name := range []string{"snow", "thaw"} {
		st.ok("game.branch.create", "", obj{"game": "mill", "name": name})
	}
}

// Two branches change two nodes of one dialogue and two pieces of one
// area; both merge, main meanwhile as it was
func TestGameBranchesMerge(t *testing.T) {
	st := newStack(t)
	st.mill()
	greeting := st.said("", "greet")
	parts := st.follow("game.parts", obj{"game": "mill", "kind": "dialogue"})
	thaw := st.follow("game.parts", obj{"game": "mill", "kind": "dialogue", "branch": "thaw"})
	st.on("snow", "game.changePart", "", say("greet", "Mind the ice."))
	st.on("thaw", "game.changePart", "", say("shed", "It drips. All week."))
	st.on("snow", "game.placePiece", "mill_mill", obj{"id": "fir", "piece": "tree", "x": 0, "z": 0})
	st.on("thaw", "game.movePiece", "mill_mill", obj{"id": "sign", "x": 3, "z": 1})
	if st.said("", "greet") != greeting || st.said("snow", "greet") != "Mind the ice." || st.said("thaw", "greet") != greeting {
		t.Fatal("a branch's change is seen elsewhere, or not on it")
	}
	if a := st.areaOn("", "mill_mill"); a.Pieces["fir"].ID != "" || a.Pieces["sign"].Z != 0 {
		t.Fatal("main's area changed")
	}
	thaw.until("the branch's dialogue", func(v any) bool {
		return at(v, "dialogue/miller", "value", "nodes", "shed", "text") == "It drips. All week."
	})

	for _, name := range []string{"snow", "thaw"} {
		st.refused("game.merge.request", "", obj{"game": "mill", "source": name}) // nothing committed
		st.ok("game.commit", "", obj{"game": "mill", "branch": name, "message": "The " + name})
		m := st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": name}))
		if m.Status != branches.MergeReady || len(m.Parts) != 2 || !m.Approved {
			t.Fatalf("the merge of %s is %+v", name, m)
		}
		st.ok("game.merge.complete", "", obj{"merge": m.ID})
		st.ok("game.commit", "", obj{"game": "mill", "message": "Merges " + name, "merge": m.ID})
	}
	if st.said("", "greet") != "Mind the ice." || st.said("", "shed") != "It drips. All week." {
		t.Errorf("the miller says %q and %q", st.said("", "greet"), st.said("", "shed"))
	}
	if a := st.areaOn("", "mill_mill"); a.Pieces["fir"].Piece != "tree" || a.Pieces["sign"].Z != 1 || a.Version < 3 {
		t.Errorf("the merged area is %+v", a)
	}
	parts.until("both nodes for who follows main", func(v any) bool {
		return at(v, "dialogue/miller", "value", "nodes", "greet", "text") == "Mind the ice." &&
			at(v, "dialogue/miller", "value", "nodes", "shed", "text") == "It drips. All week."
	})
	list := st.follow("game.branches", obj{"game": "mill"})
	list.until("both merged, main with nothing uncommitted", func(v any) bool {
		l, _ := at(v, "branches").([]any)
		if len(l) != 3 {
			return false
		}
		changed, _ := at(l[0], "changed").([]any)
		return at(v, "app") == "game_mill" && at(l[0], "name") == "main" && len(changed) == 0 &&
			at(l[1], "status") == "merged" && at(l[2], "status") == "merged"
	})
	st.follow("game.history", obj{"game": "mill"}).until("five commits", func(v any) bool {
		l, _ := at(v, "commits").([]any)
		return len(l) == 5
	})
	st.refusedOn("branch_closed", "game_mill", "snow", "game.changePart", "", say("greet", "Gone."))
}

// The same node changed on both is a conflict that names it, and one
// removed on one side; two pieces on one cell do not land
func TestGameBranchConflicts(t *testing.T) {
	st := newStack(t)
	st.mill()
	st.on("snow", "game.changePart", "", say("greet", "Mind the ice."))
	st.on("thaw", "game.changePart", "", say("greet", "Mind the mud."))
	st.on("snow", "game.placePiece", "mill_mill", obj{"id": "fir", "piece": "tree", "x": 0, "z": 0})
	st.on("thaw", "game.placePiece", "mill_mill", obj{"id": "elm", "piece": "tree", "x": 0, "z": 0})
	st.on("snow", "game.removePart", "", obj{"game": "mill", "kind": "card", "id": "kite"})
	for _, name := range []string{"snow", "thaw"} {
		st.ok("game.commit", "", obj{"game": "mill", "branch": name, "message": "The " + name})
	}
	m := st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "snow"}))
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	st.ok("game.commit", "", obj{"game": "mill", "message": "Merges snow", "merge": m.ID})
	var p game.Part
	st.read(game.PartsProjector, "gamePart.mill_card_kite", 0, &p)
	if !p.Deleted {
		t.Error("a part removed on the branch is still main's")
	}

	req := st.ok("game.merge.request", "", obj{"game": "mill", "source": "thaw"})
	m = st.merge(req)
	path := "gamePart:mill_dialogue_miller.nodes.greet.text"
	if m.Status != branches.MergeConflicts || m.Open != 1 {
		t.Fatalf("the merge is %+v", m)
	}
	wrong := ""
	for _, p := range m.Parts {
		for _, c := range p.Conflicts {
			if c.Path != path {
				t.Errorf("a conflict at %s", c.Path)
			}
		}
		wrong += p.Wrong
	}
	if !strings.Contains(wrong, "Tree") {
		t.Errorf("two trees on one cell: %q", wrong)
	}
	st.refusedOn("merge_conflicts", "", "", "game.merge.complete", "", obj{"merge": m.ID})
	st.ok("game.merge.resolve", "", obj{"merge": m.ID, "type": "gamePart", "id": "mill_dialogue_miller", "path": path, "take": "theirs"})
	st.refusedOn("merge_wrong", "", "", "game.merge.complete", "", obj{"merge": m.ID})
	st.on("thaw", "game.removePiece", "mill_mill", obj{"id": "elm"})
	st.ok("game.commit", "", obj{"game": "mill", "branch": "thaw", "message": "No elm"})
	st.refusedOn("merge_stale", "", "", "game.merge.complete", "", obj{"merge": m.ID})
	m = st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "thaw", "again": m.ID}))
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	st.ok("game.commit", "", obj{"game": "mill", "message": "Merges thaw", "merge": m.ID})
	if got := st.said("", "greet"); got != "Mind the mud." {
		t.Errorf("the miller says %q", got)
	}
}

// What a branch takes: its own game's parts and areas, several files at
// once, a discard; and neither an app's commands nor another game's parts
func TestGameBranchBounds(t *testing.T) {
	st := newStack(t)
	st.mill()
	st.ok("game.create", "", obj{"title": "Barn", "from": "sample"})
	st.ok("game.layOutAreas", "barn", obj{})
	mine := game.BranchOwner("mill")
	st.refusedOn("not_on_branch", mine, "snow", "game.createArea", "", obj{"name": "Field"})
	st.refusedOn("not_owned", mine, "snow", "game.setArea", "barn_mill", obj{"name": "Field"})
	st.refusedOn("not_on_branch", mine, "snow", "game.setArea", "mill_mill", obj{"game": ""})
	st.refusedOn("", mine, "snow", "game.putPart", "", obj{"game": "barn", "kind": "item", "id": "rope", "value": obj{"title": "Rope"}})
	st.refusedOn("", mine, "snow", "game.delete", "mill", obj{})
	st.refusedOn("", mine, "rain", "game.set", "mill", obj{"title": "Wet"})
	st.refusedOn("", "", "", "app.branch.create", "", obj{"app": mine, "name": "mine"})
	st.refusedOn("", "", "", "game.branch.create", "", obj{"game": "nowhere", "name": "mine"})
	st.refusedOn("", "", "", "game.branch.create", "", obj{"game": "mill", "name": "snow"})
	st.refusedOn("", "", "", "game.commit", "", obj{"game": "mill", "branch": "snow", "message": "Nothing"})

	st.on("snow", "game.createArea", "loft", obj{"name": "Loft", "game": "mill"})
	st.on("snow", "game.putFiles", "mill", obj{"files": obj{"items/rope.json": obj{"id": "rope", "title": "A rope"}, "items/mint.json": nil}})
	files := st.follow("game.files", obj{"game": "mill", "branch": "snow"})
	files.until("its files", func(v any) bool {
		return at(v, "files", "items/rope.json", "title") == "A rope" && at(v, "files", "items/mint.json") == nil
	})
	st.follow("game.areas", obj{"game": "mill", "branch": "snow"}).until("three areas of its own", func(v any) bool {
		m, _ := v.(map[string]any)
		return len(m) == 3 && m["gameArea.loft"] != nil
	})
	st.follow("game.areas", obj{}).until("main's four", func(v any) bool {
		m, _ := v.(map[string]any)
		return len(m) == 4 && m["gameArea.loft"] == nil
	})
	st.ok("game.discard", "", obj{"game": "mill", "branch": "snow", "type": "gamePart", "id": "mill_item_mint"})
	files.until("the mint again", func(v any) bool { return at(v, "files", "items/mint.json") != nil })
	st.refusedOn("", "", "", "game.discard", "", obj{"game": "mill", "branch": "snow", "type": "prefab", "id": "x"})

	// Laid out on a branch, from what the branch says
	st.on("thaw", "game.deleteArea", "mill_spare", obj{})
	st.on("thaw", "game.layOutAreas", "mill", obj{})
	if st.areaOn("thaw", "mill_spare").Deleted {
		t.Error("the spare room is not laid out again")
	}
	st.ok("game.branch.abandon", "", obj{"game": "mill", "branch": "thaw"})
	st.refusedOn("branch_closed", mine, "thaw", "game.set", "mill", obj{"title": "Wet"})
}

// What was changed and not committed goes along to a new branch: what was
// changed, made and removed, and main is as it was committed
func TestTakeChangesAlong(t *testing.T) {
	st := newStack(t)
	st.mill()
	const area, piece = "mill_mill", "p1"
	st.ok("game.removePiece", area, obj{"id": piece})
	st.ok("game.changePart", "", say("greet", "Taken along."))
	st.ok("game.putPart", "", obj{"game": "mill", "kind": "item", "id": "lantern", "value": obj{"id": "lantern", "title": "A lantern"}})
	st.ok("game.branch.create", "", obj{"game": "mill", "name": "along", "changes": true})
	if got := st.said("along", "greet"); got != "Taken along." {
		t.Fatalf("the branch says %q", got)
	}
	if got := st.said("", "greet"); got == "Taken along." {
		t.Fatal("main still says it")
	}
	if _, on := st.areaOn("along", area).Pieces[piece]; on {
		t.Fatal("the piece stands on the branch")
	}
	if _, on := st.areaOn("", area).Pieces[piece]; !on {
		t.Fatal("the piece is gone from main")
	}
	for branch, want := range map[string]bool{"": false, "along": true} {
		w, err := game.ReadGame(context.Background(), st.branch(branch), 1, "mill")
		if _, has := w.Parts["item/lantern"]; err != nil || has != want {
			t.Fatalf("the lantern on %q: %v %v", branch, has, err)
		}
	}
	st.ok("game.commit", "", obj{"game": "mill", "branch": "along", "message": "All of it"})
	if res := st.send(1, "game.commit", "", obj{"game": "mill", "message": "Nothing"}); res.Common.ErrorCode != "nothing_to_commit" {
		t.Fatalf("main has something to commit: %s", res.Common.Message)
	}
}

// A branch of a game is played as it has the game, and a player's place
// there is not their place in the game itself (393h-1)
func TestPlaceOnBranch(t *testing.T) {
	st := newStack(t)
	st.mill()
	here := func(step, area string) obj { return obj{"step": step, "area": area, "x": 5, "z": 5} }
	st.on("snow", "game.putPart", "", obj{"game": "mill", "kind": "step", "id": "slip", "value": obj{"title": "Slip on the ice", "how": "Walk on"}})
	st.on("snow", "game.putPart", "", obj{"game": "mill", "kind": "line", "id": "ice", "value": obj{"title": "The ice", "steps": []string{"slip"}}})
	made := st.on("snow", "game.createArea", "", obj{"name": "The pond", "game": "mill", "part": ""})
	pond := live.PartID(made.Target)
	st.follow("game.areas", obj{"game": "mill", "branch": "snow"}).until("the pond", func(v any) bool { return at(v, "gameArea."+pond) != nil })
	st.follow("game.parts", obj{"game": "mill", "branch": "snow"}).until("the step", func(v any) bool { return at(v, "line/ice") != nil })
	snow := game.StoryOn("mill_mill", "mill", "snow")
	st.refused("game.reachStory", "mill_mill", here("slip", "mill_mill"))
	st.refused("game.reachStory", "mill_mill", here("arrive", pond))
	st.refused("game.reachStory", game.StoryOn("mill_mill", "mill", "thaw"), here("slip", "mill_mill"))
	st.refused("game.reachStory", game.StoryOn("mill_mill", "barn", "snow"), here("arrive", "mill_mill"))
	st.ok("game.reachStory", snow, here("slip", "mill_mill"))
	res := st.ok("game.reachStory", snow, here("arrive", pond))
	var p game.StoryPlace
	if !st.read(game.StoriesProjector, game.PackKey(snow, 1), res.Seq, &p) || !p.Done["slip"] || !p.Done["arrive"] || p.Area != pond {
		t.Fatalf("the place on the branch is %+v", p)
	}
	res = st.ok("game.reachStory", "mill_mill", here("arrive", "mill_mill"))
	if p = (game.StoryPlace{}); !st.read(game.StoriesProjector, game.PackKey("mill_mill", 1), res.Seq, &p) || p.Done["slip"] || !p.Done["arrive"] {
		t.Fatalf("the place in the game is %+v", p)
	}
	st.on("snow", "game.set", "mill", obj{"title": "Mill in the snow"})
	st.follow("game.games", obj{"game": "mill", "branch": "snow"}).until("its title there", func(v any) bool { return at(v, "game.mill", "title") == "Mill in the snow" })
	st.follow("game.games", obj{}).until("its title", func(v any) bool { return at(v, "game.mill", "title") == "Mill" })
	mine := st.follow("game.story", obj{"story": snow})
	mine.until("the place on the branch", func(v any) bool { return at(v, "done", "slip") == true })
}

// What changed on a branch, not committed, committed and since main; and an
// earlier version brought back, whole and a part alone, undone as one
func TestChangesAndBringBack(t *testing.T) {
	st := newStack(t)
	st.mill()
	head := func(branch string) string {
		t.Helper()
		rec, ok := branches.GetRecord(context.Background(), st.p, 1, game.BranchOwner("mill"), branch)
		if !ok || rec.Head == "" {
			t.Fatalf("%s has no commit", branch)
		}
		return rec.Head
	}
	parts := func(v any) map[string]any {
		m, _ := v.(map[string]any)
		list, _ := m["parts"].([]any)
		out := map[string]any{}
		for _, p := range list {
			p := p.(map[string]any)
			out[p["id"].(string)] = p
		}
		return out
	}
	first := head("snow")
	greeting := st.said("snow", "greet")
	now := st.follow("game.changes", obj{"game": "mill", "branch": "snow"})
	all := st.follow("game.changes", obj{"game": "mill", "branch": "snow", "since": "main"})
	now.until("nothing", func(v any) bool { return at(v, "from") == first && len(parts(v)) == 0 })

	st.on("snow", "game.changePart", "", say("greet", "Mind the ice."))
	st.on("snow", "game.placePiece", "mill_mill", obj{"id": "fir", "piece": "tree", "x": 0, "z": 0})
	now.until("a talk and an area", func(v any) bool {
		p := parts(v)
		talk, area := p["mill_dialogue_miller"], p["mill_mill"]
		return len(p) == 2 && at(talk, "state") == "changed" && at(talk, "title") != nil && at(talk, "before") == nil &&
			at(area, "before", "pieces", "fir") == nil && at(area, "after", "pieces", "fir", "piece") == "tree"
	})
	st.ok("game.commit", "", obj{"game": "mill", "branch": "snow", "message": "Ice"})
	second := head("snow")
	now.until("nothing any more", func(v any) bool { return at(v, "from") == second && len(parts(v)) == 0 })
	st.on("snow", "game.putFiles", "mill", obj{"files": obj{"items/rope.json": obj{"id": "rope", "title": "A rope"}, "cards/kite.json": nil}})
	all.until("four parts since main", func(v any) bool {
		p := parts(v)
		return len(p) == 4 && at(v, "from") == first && at(p["mill_item_rope"], "state") == "added" && at(p["mill_card_kite"], "state") == "removed"
	})
	st.follow("game.changes", obj{"game": "mill", "commit": second}).until("the commit's two", func(v any) bool {
		return len(parts(v)) == 2 && at(v, "from") == first && at(v, "to") == second
	})

	// One part of the first commit, then all of it
	st.ok("game.commit", "", obj{"game": "mill", "branch": "snow", "message": "Rope"})
	st.on("snow", "game.createArea", "loft", obj{"name": "Loft", "game": "mill"})
	st.on("snow", "game.deleteArea", "mill_spare", obj{})
	st.on("snow", "game.bringBack", "mill", obj{"commit": first, "parts": []obj{{"type": "gamePart", "id": "mill_dialogue_miller"}}})
	if got := st.said("snow", "greet"); got != greeting {
		t.Errorf("the miller says %q", got)
	}
	if st.areaOn("snow", "mill_mill").Pieces["fir"].ID == "" {
		t.Error("the area came back with the talk")
	}
	st.on("snow", "game.bringBack", "mill", obj{"commit": first})
	all.until("as main", func(v any) bool { return len(parts(v)) == 0 })
	if st.areaOn("snow", "mill_spare").Deleted || !st.areaOn("snow", "loft").Deleted || st.areaOn("snow", "mill_mill").Pieces["fir"].ID != "" {
		t.Error("the areas are not as they stood")
	}
	if head("snow") == first {
		t.Error("a commit is lost")
	}
	st.refusedOn("nothing_changed", game.BranchOwner("mill"), "snow", "game.bringBack", "mill", obj{"commit": first})
	st.refusedOn("commit_not_found", game.BranchOwner("mill"), "snow", "game.bringBack", "mill", obj{"commit": "game_other-c1"})
}

// What a merge changes, both sides with an area moved two ways, and what is
// chosen for each thing, kept while the others are chosen and to be chosen
// again; and main merged into a branch stays open
func TestSettleAMerge(t *testing.T) {
	st := newStack(t)
	st.mill()
	yard := st.areaOn("snow", "mill_mill")
	tree := ""
	for id, p := range yard.Pieces {
		if p.Piece == "tree" && (tree == "" || id < tree) {
			tree = id
		}
	}
	was := yard.Pieces[tree]
	set, _ := game.PieceSetOf(yard.PieceSet)
	x, z := -1, 0 // a free cell beside 0, 0
	for i := range yard.Width * yard.Depth {
		p := was
		if p.X, p.Z = i%yard.Width, i/yard.Width; i > 0 && x < 0 && game.Fit(set, yard.Width, yard.Depth, yard.Pieces, p) == "" {
			x, z = p.X, p.Z
		}
	}
	st.on("snow", "game.changePart", "", say("greet", "Mind the ice."))
	st.on("snow", "game.movePiece", "mill_mill", obj{"id": tree, "x": 0, "z": 0, "rot": was.Rot})
	st.ok("game.commit", "", obj{"game": "mill", "branch": "snow", "message": "Ice"})
	st.ok("game.changePart", "", say("greet", "Mind the mud."))
	st.ok("game.movePiece", "mill_mill", obj{"id": tree, "x": x, "z": z, "rot": was.Rot})
	st.ok("game.commit", "", obj{"game": "mill", "message": "Mud"})

	m := st.merge(st.ok("game.merge.request", "", obj{"game": "mill", "source": "main", "target": "snow"}))
	place, words := "gameArea:mill_mill.pieces."+tree+".place", "gamePart:mill_dialogue_miller.nodes.greet.text"
	if m.Open != 2 {
		t.Fatalf("the merge is %+v", m)
	}
	changes := st.follow("game.changes", obj{"game": "mill", "merge": m.ID})
	part := func(v any, id string) any {
		m, _ := v.(map[string]any)
		list, _ := m["parts"].([]any)
		for _, p := range list {
			if at(p, "id") == id {
				return p
			}
		}
		return nil
	}
	changes.until("three yards", func(v any) bool {
		p := part(v, "mill_mill")
		return at(v, "branch") == "snow" && at(p, "before", "pieces", tree, "x") == 0.0 && at(p, "after", "pieces", tree, "x") == 0.0 &&
			at(p, "theirs", "pieces", tree, "x") == float64(x) && at(p, "base", "pieces", tree, "x") == float64(was.X) && at(part(v, "mill_dialogue_miller"), "base") == nil
	})
	settle := func(typ, id, path, take string) {
		t.Helper()
		m = st.merge(st.ok("game.merge.resolve", "", obj{"merge": m.ID, "type": typ, "id": id, "path": path, "take": take}))
	}
	settle("gamePart", "mill_dialogue_miller", words, "ours")
	settle("gameArea", "mill_mill", place, "ours")
	settle("gameArea", "mill_mill", place, "theirs")
	if m.Open != 0 || m.Status != branches.MergeReady {
		t.Fatalf("chosen: %+v", m)
	}
	st.follow("game.merges", obj{"game": "mill"}).until("what was chosen, with both sides", func(v any) bool {
		m, _ := v.(map[string]any)
		list, _ := m["merges"].([]any)
		if len(list) != 1 {
			return false
		}
		talk, yard := part(list[0], "mill_dialogue_miller"), part(list[0], "mill_mill")
		one := func(p any) any {
			l, _ := at(p, "settled").([]any)
			if len(l) != 1 {
				return nil
			}
			return l[0]
		}
		return at(one(talk), "take") == "ours" && at(one(talk), "theirs") == "Mind the mud." && at(one(yard), "take") == "theirs"
	})
	changes.until("the tree at its new place", func(v any) bool {
		return at(part(v, "mill_mill"), "after", "pieces", tree, "x") == float64(x)
	})
	st.ok("game.merge.complete", "", obj{"merge": m.ID})
	st.ok("game.commit", "", obj{"game": "mill", "branch": "snow", "message": "What is new on main", "merge": m.ID})
	if got := st.said("snow", "greet"); got != "Mind the ice." {
		t.Errorf("the miller says %q", got)
	}
	if got := st.areaOn("snow", "mill_mill").Pieces[tree]; got.X != x || got.Z != z {
		t.Errorf("the tree stands at %d, %d", got.X, got.Z)
	}
	main, _ := branches.GetRecord(context.Background(), st.p, 1, game.BranchOwner("mill"), "main")
	if main.Status != branches.StatusOpen {
		t.Errorf("main is %s", main.Status)
	}
}
