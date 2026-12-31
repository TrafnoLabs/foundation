package ops_test

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps/ops"
)

// TestGuideItems: a guide's ops are items per step (and per info field), so
// undoing one person's step edit never takes back another's (forge 170k-6).
func TestGuideItems(t *testing.T) {
	entry := func(command, args string) ops.Entry {
		return ops.Entry{Command: command, TargetType: "guide", Target: "g", Args: json.RawMessage(args)}
	}
	cases := []struct {
		e    ops.Entry
		want string
	}{
		{entry("guide.setNarration", `{"step":"s1","text":"Hi."}`), "guide:g step s1"},
		{entry("guide.updateStep", `{"id":"s2","say":"x"}`), "guide:g step s2"},
		{entry("guide.addStep", `{"step":{"id":"s3","do":"read"}}`), "guide:g step s3"},
		{entry("guide.setCue", `{"step":"s1","cue":{"id":"c1"}}`), "guide:g step s1"},
		{entry("guide.setInfo", `{"voice":"v"}`), "guide:g field voice"},
		{entry("guide.create", `{"title":"x"}`), "guide:g"},
	}
	for _, c := range cases {
		items := ops.Items(c.e)
		if len(items) != 1 || items[0].String() != c.want {
			t.Errorf("%s: items %v, want %s", c.e.Command, items, c.want)
		}
	}
	if ops.Items(cases[0].e)[0].Overlaps(ops.Items(cases[1].e)[0]) {
		t.Error("two steps overlap")
	}
	s, err := ops.ParseScope("guide:g")
	if err != nil || !s.Has(cases[0].e) {
		t.Fatalf("scope guide:g: %v", err)
	}
}

// A feature's own definitions get an undo scope by declaring their target
// type: until then the kind is refused, afterwards it holds the ops on
// that target and no other.
func TestDeclaredScopeKind(t *testing.T) {
	if _, err := ops.ParseScope("opsTestWidget:w1"); err == nil {
		t.Fatal("a kind nobody declared was taken as a scope")
	}
	ops.DeclareScopeKind("opsTestWidget")
	s, err := ops.ParseScope("opsTestWidget:w1")
	if err != nil {
		t.Fatal(err)
	}
	if !s.Has(ops.Entry{TargetType: "opsTestWidget", Target: "w1"}) {
		t.Error("the scope does not hold an op on its target")
	}
	if s.Has(ops.Entry{TargetType: "opsTestWidget", Target: "w2"}) || s.Has(ops.Entry{TargetType: "guide", Target: "w1"}) {
		t.Error("the scope holds an op on another target")
	}
	if s.Has(ops.Entry{TargetType: "opsTestWidget", Target: "w1", Branch: "b"}) {
		t.Error("the scope holds an op of a branch")
	}
}
