package prefabs_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/ui"
)

// A handler that goes on (forge 099-123) counts to five in runs of its
// own, each shown before the next, and stops when the page is closed.
func TestAHandlerGoesOn(t *testing.T) {
	st := newRender(t)
	cfg := func(s string) map[string]any { var m map[string]any; _ = json.Unmarshal([]byte(s), &m); return m }
	st.graph("counter-onStep", "ui.handler", [][3]any{
		{"event", "ui.onEvent", cfg(`{"outputs":[]}`)},
		{"n", "ui.getState", cfg(`{"path":"n"}`)},
		{"more", "data.expression", cfg(`{"expr":"int(n ?? 0) + 1","type":"number"}`)},
		{"set", "ui.setState", cfg(`{"path":"n"}`)},
		{"left", "data.expression", cfg(`{"expr":"int(n ?? 0) < 5","type":"bool"}`)},
		{"if", "flow.branch", cfg(`{}`)},
		{"now", "ui.getState", cfg(`{"path":"n"}`)},
		{"on", "ui.goOn", cfg(`{"handler":"onStep"}`)},
	}, "event.then>set.then", "n.value>more.n", "more.value>set.value", "set.then>if.then", "now.value>left.n", "left.value>if.condition", "if.true>on.then")
	st.do("prefab.create", "counter", map[string]any{"name": "Counter"})
	st.do("prefab.setInterface", "counter", map[string]any{"state": map[string]any{"n": map[string]any{"type": "number", "default": 0}}})
	st.insert("counter", "", map[string]any{"type": "mui.text", "key": "text", "props": map[string]any{"text": ""}, "bind": map[string]any{"text": "=string(state.n)"}})
	st.do("prefab.attachGraph", "counter", map[string]any{"name": "onStep", "graph": "counter-onStep"})
	st.publish("counter")

	ss := st.open(ui.PrefabPage("counter", "", nil))
	ss.s.Event(user(), "prefab:root#onStep", nil, nil)
	seen := map[string]bool{}
	for end := time.After(10 * time.Second); !seen["5"]; {
		select {
		case f := <-ss.frames:
			raw, _ := json.Marshal(f)
			for _, n := range []string{"1", "2", "3", "4", "5"} {
				if strings.Contains(string(raw), `"text":"`+n+`"`) {
					seen[n] = true
				}
			}
			if e, ok := f.(ui.ErrorFrame); ok {
				t.Fatal(e.Message)
			}
		case <-end:
			t.Fatalf("it stopped at %v", seen)
		}
	}
	if len(seen) != 5 {
		t.Errorf("not every step was shown: %v", seen)
	}
}
