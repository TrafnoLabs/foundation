package diff

import (
	"encoding/json"
	"strings"
	"testing"
)

// A declared type's state is its definition: what is kept about it is
// left out of a diff and stays as the target has it, and its lists are
// keyed as it says.
func TestDeclaredKind(t *testing.T) {
	Declare("tune", Kind{Kept: []string{"plays"}, Keys: map[string]string{"bars": "at"}, Name: "Tune",
		Strip:  func(def map[string]any) { delete(def, "heard") },
		Landed: func(state, now map[string]any) { state["heard"] = now["heard"] },
		Say: func(id string, c Change) string {
			if strings.HasSuffix(c.Path, ".notes") {
				return "The notes changed"
			}
			return ""
		}})
	a := json.RawMessage(`{"name":"Reel","plays":1,"updatedAt":"x","bars":[{"at":"one","notes":"c d"},{"at":"two","notes":"e"}]}`)
	b := json.RawMessage(`{"name":"Reel","plays":7,"heard":3,"updatedAt":"y","bars":[{"at":"two","notes":"e"},{"at":"one","notes":"c e"}]}`)
	changes := Part("tune", "reel", a, b)
	var notes, moved bool
	for _, c := range changes {
		switch {
		case c.Path == "tune:reel.bars[one].notes" && c.Kind == Changed:
			notes = Say("tune", "reel", c) == "The notes changed"
		case c.Kind == Moved:
			moved = true
		case strings.Contains(c.Path, "plays"), strings.Contains(c.Path, "updatedAt"), strings.Contains(c.Path, "heard"):
			t.Errorf("what is kept is in the diff: %+v", c)
		}
	}
	if !notes || !moved {
		t.Errorf("changes = %+v", changes)
	}
	if got := PartName("tune", "reel", a); got != "Tune Reel" {
		t.Errorf("name = %q", got)
	}
	out, err := WithDefinition("tune", b, Definition("tune", a))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	_ = json.Unmarshal(out, &v)
	if v["plays"] != float64(7) || v["bars"].([]any)[0].(map[string]any)["at"] != "one" {
		t.Errorf("with the definition: %s", out)
	}
	state := map[string]any{}
	Landed("tune", state, map[string]any{"heard": 3})
	if state["heard"] != 3 {
		t.Errorf("landed: %v", state)
	}
	if Declared("song") || !Declared("tune") {
		t.Error("Declared")
	}
}
