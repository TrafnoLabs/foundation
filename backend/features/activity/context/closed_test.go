package activitycontext

import (
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/activity"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// forge 81c-1: what a person did to something closed to AI is not among
// what a chat is told they did.
func TestGesturesOnClosedThingsAreLeftOut(t *testing.T) {
	things.SetClosed(func(_ features.ServiceArgs, open []things.Thing) []bool {
		out := make([]bool, len(open))
		for i, o := range open {
			out[i] = o.ID == "7"
		}
		return out
	})
	t.Cleanup(func() { things.SetClosed(nil) })
	store := activity.NewStore(natsd.StartTest(t).JS())
	now := time.Now().UTC()
	for _, e := range []activity.Entry{
		{ID: "a", Kind: activity.KindFocus, Subject: &activity.Thing{Type: "document", ID: "f1", Label: "The harbour burns", Details: map[string]string{"page": "7"}}, Summary: "opened"},
		{ID: "b", Kind: activity.KindCommand, Entity: "docsPage", Target: "7", Summary: "changed"},
		{ID: "c", Kind: activity.KindCommand, Entity: "docsPage", Target: "8", Summary: "changed"},
	} {
		e.Request, e.Time = e.ID, now.Add(-time.Minute)
		if err := store.Append(t.Context(), 1, 2, e, activity.Defaults); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := Reader(func() activity.Deps { return activity.Deps{Store: store} })(person(2), now.Add(-time.Hour))
	if err != nil || len(got) != 1 || got[0].ID != "c" {
		t.Errorf("told %+v, %v", got, err)
	}
}
