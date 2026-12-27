package story

import (
	"strings"
	"testing"
)

func TestAssets(t *testing.T) {
	hash := strings.Repeat("0a", 32)
	for _, c := range []struct {
		asset Asset
		part  Part
		want  string
	}{
		{Asset{Type: "glb"}, Part{Asset: "oak"}, ""},
		{Asset{Type: "glb", SHA256: hash, Size: 9}, Part{Parts: []Part{{Asset: "oak"}}}, ""},
		{Asset{Type: "png"}, Part{Shape: "plane", Picture: "oak"}, ""},
		{Asset{Type: "png"}, Part{Asset: "oak"}, `models/tree.json: "oak" is a picture, not a model`},
		{Asset{Type: "glb"}, Part{Shape: "plane", Picture: "elm"}, `models/tree.json: there is no file "elm"`},
		{Asset{Type: "exe"}, Part{}, `assets/oak.json: a game holds no "exe" files`},
		{Asset{Type: "glb", SHA256: "abc", Size: 1}, Part{}, "assets/oak.json: sha256 is"},
		{Asset{Type: "glb", SHA256: hash}, Part{}, "assets/oak.json: sha256 and size go together"},
	} {
		c.asset.ID = "oak"
		p := empty()
		p.Assets["oak"] = &c.asset
		p.Models["tree"] = &Model{ID: "tree", Parts: []Part{c.part}}
		err := p.checkAssets()
		if err != nil && !strings.HasPrefix(err.Error(), c.want) || c.want == "" && err != nil || c.want != "" && err == nil {
			t.Errorf("%+v in %+v: %v, want %q", c.asset, c.part, err, c.want)
		}
	}
	for path, want := range map[string]string{
		"assets/oak.glb": "oak glb", "assets/old-oak.png": "old-oak png", "assets/oak.json": "", "assets/oak.exe": "",
		"assets/castle/oak.glb": "", "models/oak.glb": "", "assets/Oak.glb": "", "assets/oak": "",
	} {
		id, typ, ok := AssetOf(path)
		if got := strings.TrimSpace(id + " " + typ); ok != (want != "") || ok && got != want {
			t.Errorf("%s is %q %v, want %q", path, got, ok, want)
		}
	}
}
