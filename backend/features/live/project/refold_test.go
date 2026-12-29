package project

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// What an older release leaves out of a value it folds is there again when
// the newer one is back, with what was changed meanwhile (forge 394i-1).
func TestFoldedAgainAfterAnOlderRelease(t *testing.T) {
	js, ctx := natsd.StartTest(t).JS(), t.Context()
	folds := 0
	// start is a release that knows only the fields named
	start := func(format int, knows ...string) *Projections {
		reg := extensions.NewRegistry()
		live.Projectors.Register(reg, live.Projector{Descriptor: extensions.Descriptor{ID: "area"}, Area: live.AreaDefinitions, Types: []string{"area"}, Branchable: true, Format: format,
			Fold: func(f live.Fold) (json.RawMessage, error) {
				folds++
				var had, set map[string]any
				_ = json.Unmarshal(f.State, &had)
				if err := json.Unmarshal(f.Event.Data, &set); err != nil {
					return nil, err
				}
				if set["gone"] != nil {
					return nil, nil
				}
				is := map[string]any{}
				for _, k := range knows {
					if v, ok := had[k]; ok {
						is[k] = v
					}
					if v, ok := set[k]; ok {
						is[k] = v
					}
				}
				return json.Marshal(is)
			}})
		return New(js, reg)
	}
	target := func(id string) live.Target {
		return live.Target{Area: live.AreaDefinitions, Type: "area", ID: id}
	}
	publish := func(id, data string) uint64 {
		t.Helper()
		raw, _ := json.Marshal(live.Event{Type: "changed", Target: target(id), TenantID: 1, Data: json.RawMessage(data)})
		ack, err := js.Publish(ctx, target(id).Subject(1, "changed"), raw)
		if err != nil {
			t.Fatal(err)
		}
		return ack.Sequence
	}
	is := func(p *Projections, id string, seq uint64, want string) {
		t.Helper()
		v, err := p.WaitFor(ctx, 1, "area", target(id).Key(), seq, 10*time.Second)
		if err != nil || string(v.Value) != want || v.Seq != seq {
			t.Errorf("%s is %s at %d (%v), want %s at %d", id, v.Value, v.Seq, err, want, seq)
		}
	}

	newer := start(1, "land", "name")
	if _, err := newer.Stream(ctx, 1, live.AreaDefinitions); err != nil {
		t.Fatal(err)
	}
	publish("landing", `{"name":"The landing","land":[1,2]}`)
	inn := publish("inn", `{"name":"The inn","land":[3]}`)
	is(newer, "inn", inn, `{"land":[3],"name":"The inn"}`)
	newer.Close()

	older := start(0, "name")
	seq := publish("landing", `{"name":"The harbour"}`)
	is(older, "landing", seq, `{"name":"The harbour"}`)
	gone := publish("shed", `{"name":"The shed"}`)
	is(older, "shed", gone, `{"name":"The shed"}`)
	publish("shed", `{"gone":true}`)
	last := publish("quay", `{"name":"The quay"}`)
	is(older, "quay", last, `{"name":"The quay"}`)
	older.Close()

	folds = 0
	again := start(1, "land", "name")
	is(again, "landing", seq, `{"land":[1,2],"name":"The harbour"}`)
	is(again, "inn", inn, `{"land":[3],"name":"The inn"}`)
	if _, there, err := again.Get(ctx, 1, "area", "area.shed"); there || err != nil {
		t.Errorf("a deleted value is back (%v)", err)
	}
	seq = publish("landing", `{"name":"The landing"}`)
	is(again, "landing", seq, `{"land":[1,2],"name":"The landing"}`)
	if folds != 4 { // the harbour's two, the quay's one, and the change
		t.Errorf("%d folds, want 4: a value that is whole is not folded again", folds)
	}
	again.Close()

	folds = 0
	once := start(1, "land", "name")
	defer once.Close()
	is(once, "landing", seq, `{"land":[1,2],"name":"The landing"}`)
	if folds != 0 {
		t.Errorf("%d folds at a start with nothing to do", folds)
	}
}
