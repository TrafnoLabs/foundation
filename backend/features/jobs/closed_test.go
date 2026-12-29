package jobs_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
)

// What a job handled is told to a model outside Axiom only when its runs
// read nothing that is closed to AI (forge 77g-1); that it ran, and how it
// went, always is. A person reads both as before.
func TestAModelIsNotToldWhatAClosedRunHandled(t *testing.T) {
	f := setup(t, fast)
	for name, closed := range map[string]bool{"plain": false, "shut": true} {
		f.publishGraph(name, map[string]any{"name": name, "kind": livenodes.KindAction,
			"nodes": []any{
				node("event", cognition.EventCall, map[string]any{"outputs": []any{map[string]any{"id": "about", "type": "string"}}}),
				node("hit", "test.hit", map[string]any{"name": name, "closed": closed}),
				node("fail", "jobs.fail", map[string]any{"retryable": false}),
			},
			"edges": edges("event.then -> hit.then", "event.about -> hit.value", "hit.then -> fail.then", "event.about -> fail.message")})
	}
	f.start("r", time.Second)
	model := args()
	model.Ctx = dataclass.ForModel(model.Ctx)
	for name, told := range map[string]bool{"plain": true, "shut": false} {
		words := "Zanthe of " + name
		f.enqueue(jobs.Request{ID: name + "1", Graph: name, Inputs: json.RawMessage(`{"about":"` + words + `"}`)})
		j := f.until(name+"1", "dead", 5*time.Second, status(jobs.StatusDead))
		for query, params := range map[string]map[string]any{"jobs.list": {}, "jobs.trace": {"id": j.ID, "runId": fmt.Sprint(j.Runs[0].RunID)}} {
			raw, _ := json.Marshal(params)
			for reader, sees := range map[string]bool{"person": true, "model": told} {
				a := args()
				if reader == "model" {
					a = model
				}
				v, _, fail := f.subs.Once(a, query, raw)
				if fail != nil {
					t.Fatalf("%s for a %s: %s", query, reader, fail.Message)
				}
				if got, _ := json.Marshal(v); strings.Contains(string(got), words) != sees {
					t.Errorf("%s of %s for a %s: %s", query, name, reader, got)
				}
			}
		}
	}
}
