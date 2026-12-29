package story

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// A game as files by their paths (forge 393c-3), as a folder or a git tree
// holds it: what is there, what differs, and what a path is.

// GameFile is the path of the file that says which game it is.
const GameFile = "game.json"

// PartOf is the kind and id of the part whose file is at path.
func PartOf(path string) (Kind, string, bool) {
	name, ok := strings.CutSuffix(path, ".json")
	if !ok {
		return Kind{}, "", false
	}
	for _, k := range Kinds {
		if k.Single {
			if k.ID == name {
				return k, "", true
			}
			continue
		}
		if id, ok := strings.CutPrefix(name, k.Folder+"/"); ok && !strings.Contains(id, "/") {
			return k, id, true
		}
	}
	return Kind{}, "", false
}

// ReadPaths reads a folder's game and checks it as Load does: its files by
// their paths, each value as it is kept. Files that are no part of a game,
// notes and pictures, are left where they are.
func ReadPaths(files fs.FS) (map[string]json.RawMessage, error) {
	g, parts, err := Files(files)
	if err != nil {
		return nil, err
	}
	return Paths(g, parts), nil
}

// Paths are a game's files by their paths.
func Paths(g Game, parts []File) map[string]json.RawMessage {
	raw, _ := json.Marshal(g)
	raw, _ = inOrder(raw)
	out := map[string]json.RawMessage{GameFile: raw}
	for _, p := range parts {
		if k, ok := KindOf(p.Kind); ok {
			// kept in an event it may have been escaped as HTML
			if value, err := inOrder(p.Value); err == nil {
				out[k.Path(p.ID)] = value
			}
		}
	}
	return out
}

// Parts are the game and the parts files by their paths are, each read by
// itself; Build says whether they are a whole game.
func Parts(files map[string]json.RawMessage) (Game, []File, error) {
	g := Game{Format: Format}
	var out []File
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if path == GameFile {
			if err := decode(path, files[path], &g); err != nil {
				return g, nil, err
			}
			continue
		}
		k, id, ok := PartOf(path)
		if !ok {
			return g, nil, fmt.Errorf("%s: a game has no such file", path)
		}
		value, err := k.Read(id, files[path])
		if err != nil {
			return g, nil, err
		}
		out = append(out, File{Kind: k.ID, ID: id, Value: value})
	}
	return g, out, nil
}

// Changes are the files that take a game from have to want: each that is
// another or new, and null for each want does not have. A game keeps its
// id whatever game.json says.
func Changes(have, want map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for path, value := range want {
		if was, ok := have[path]; !ok || !Same(path, was, value) {
			out[path] = value
		}
	}
	for path := range have {
		if _, ok := want[path]; !ok && path != GameFile {
			out[path] = json.RawMessage(`null`)
		}
	}
	return out
}

// Same is whether two values of a file say the same: a layout whose pieces
// have no ids, or stand in another order, is the same layout.
func Same(path string, a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	return bytes.Equal(settled(path, a), settled(path, b))
}

func settled(path string, raw json.RawMessage) []byte {
	var v any
	if path == GameFile {
		var g Game
		if json.Unmarshal(raw, &g) != nil {
			return raw
		}
		v = []string{g.Title, g.Description}
	} else if k, _, ok := PartOf(path); ok && k.ID == "area" {
		var a Area
		if json.Unmarshal(raw, &a) != nil {
			return raw
		}
		if a.Layout != nil {
			a.Layout = a.Layout.Settled()
		}
		v = a
	} else if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	out, _ := json.Marshal(v)
	return out
}

// Settled is the layout with an id for every piece (p1, p2 in their order)
// everybody in it (n1, n2) and every thing (t1, t2), in the order of the ids.
func (l *Layout) Settled() *Layout {
	out := *l
	out.Pieces, out.People, out.Things = slices.Clone(l.Pieces), slices.Clone(l.People), slices.Clone(l.Things)
	if out.Pieces == nil {
		out.Pieces = []LaidPiece{}
	}
	for i := range out.Pieces {
		if out.Pieces[i].ID == "" {
			out.Pieces[i].ID = "p" + strconv.Itoa(i+1)
		}
	}
	for i := range out.People {
		if out.People[i].ID == "" {
			out.People[i].ID = "n" + strconv.Itoa(i+1)
		}
	}
	for i := range out.Things {
		if out.Things[i].ID == "" {
			out.Things[i].ID = "t" + strconv.Itoa(i+1)
		}
	}
	slices.SortStableFunc(out.Things, func(a, b LaidThing) int { return strings.Compare(a.ID, b.ID) })
	slices.SortStableFunc(out.Pieces, func(a, b LaidPiece) int { return strings.Compare(a.ID, b.ID) })
	slices.SortStableFunc(out.People, func(a, b LaidPerson) int { return strings.Compare(a.ID, b.ID) })
	return &out
}
