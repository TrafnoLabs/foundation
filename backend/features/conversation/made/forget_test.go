package made_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/conversation/made"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// The modes a person made for themselves go with their account, with their
// graphs, their events and what the operation log says of them; one they
// shared stays, and so do somebody else's.
func TestForget(t *testing.T) {
	f := setup(t)
	for _, m := range []struct {
		who   int
		label string
	}{{0, "Private bread"}, {0, "Shared bread"}, {1, "Ben's bread"}} {
		who := ana
		if m.who == 1 {
			who = ben
		}
		args := maps.Clone(support)
		args["label"], args["purpose"] = m.label, m.label+" answers about bread and nothing else."
		if _, err := f.tool(who, "chat.mode.create", args); err != nil {
			t.Fatal(err)
		}
	}
	f.modes(ana, 1)
	all, err := made.All(t.Context(), f.p, 1)
	if err != nil || len(all) != 3 {
		t.Fatalf("%v %v", all, err)
	}
	ids := map[string]string{}
	for _, m := range all {
		ids[m.Label] = m.ID
	}
	if got := f.bus.Execute(bus.Request{ServiceArgs: ana, ID: "share", Type: "chat.mode.share", Target: ids["Shared bread"], Args: json.RawMessage(`{"shared":true}`)}); got.Common.Code >= 300 {
		t.Fatal(got.Common.Message)
	}
	f.modes(ana, 1)
	for range 2 {
		if err := made.Forget(t.Context(), f.p, 1, 7, func(ids []string) error {
			return ops.Forget(t.Context(), f.p, 1, []string{made.TargetType, drafts.TargetType}, ids)
		}); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := made.Kept(t.Context(), f.p, 1, 7); err != nil || len(left) != 0 {
		t.Errorf("left: %v %v", left, err)
	}
	for label, there := range map[string]bool{"Private bread": false, "Shared bread": true, "Ben's bread": true} {
		for _, at := range [][2]string{{made.Projector, made.TargetType}, {drafts.DraftProjector, drafts.TargetType}, {drafts.PublishedProjector, drafts.TargetType}} {
			if v, _, err := f.p.Get(t.Context(), 1, at[0], at[1]+"."+ids[label]); err != nil || (v.Value != nil) != there {
				t.Errorf("%s of %s: %s (%v)", at[0], label, v.Value, err)
			}
		}
	}
	stream, err := f.p.Stream(t.Context(), 1, live.AreaDefinitions)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := stream.Info(t.Context())
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
		if m, err := stream.GetMsg(t.Context(), seq); err == nil && bytes.Contains(m.Data, []byte("Private bread")) {
			t.Errorf("event %d is still there: %.200s", seq, m.Data)
		}
	}
	in, err := f.p.Watch(t.Context(), 1, ops.Projector, ">")
	if err != nil {
		t.Fatal(err)
	}
	kept := 0
	for e := range in {
		if e == nil {
			break
		}
		if strings.Contains(string(e.Value.Value), "Private bread") {
			t.Errorf("the operation log still has %s", e.Key)
		}
		if strings.Contains(string(e.Value.Value), "Shared bread") {
			kept++
		}
	}
	if kept == 0 {
		t.Error("the operation log lost what stays")
	}
}
