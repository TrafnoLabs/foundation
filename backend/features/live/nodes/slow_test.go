package livenodes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
)

type heard struct{ got chan string }

func (h heard) Snapshot(d any, _ live.Position)      { h.got <- fmt.Sprint(d) }
func (h heard) Change(d live.Delta, _ live.Position) { h.got <- "change " + string(d.Value) }
func (h heard) Failed(r features.ServiceResponse)    { h.got <- "failed " + r.Message }

// A query that runs out of time on a busy server is asked again, and its
// subscriber hears only the answer, never an error (part 97h-1).
func TestAQueryOutOfTimeIsAskedAgain(t *testing.T) {
	livenodes.SetQueryWall(150)
	defer livenodes.SetQueryWall(10_000)
	var slow atomic.Int32
	reg := extensions.NewRegistry()
	cognitionnodes.Contribute(reg)
	var deps livenodes.Deps
	livenodes.Contribute(reg, func() livenodes.Deps { return deps })
	cognition.Nodes.Register(reg, cognition.NodeType{Descriptor: extensions.Descriptor{ID: "test.slow"}, Title: "Slow", Category: "Test",
		Description: "Answers late while the server is busy.", Example: "Answers at once, once the server has time.", Pins: cognition.Pins{Out: []cognition.Pin{{ID: "value", Type: "string", Description: "Its answer"}}},
		Run: func(x *cognition.Exec, _ cognition.Values) (cognition.Values, string, error) {
			if slow.Add(-1) >= 0 {
				<-x.Context().Done()
				return nil, "", x.Context().Err()
			}
			return cognition.Values{"value": "answered"}, "", nil
		}})
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	pin := func(n, p string) cognition.PinRef { return cognition.PinRef{Node: n, Pin: p} }
	g := cognition.Graph{ID: "qry-late", Name: "late", Kind: livenodes.KindQuery,
		Nodes: []cognition.Node{{ID: "event", Type: livenodes.OnQuery}, {ID: "slow", Type: "test.slow"},
			{ID: "ret", Type: "flow.return", Config: raw(map[string]any{"outputs": []any{map[string]any{"id": "result", "type": "string"}}})}},
		Edges: []cognition.Edge{{From: pin("event", "then"), To: pin("ret", "then")}, {From: pin("slow", "value"), To: pin("ret", "result")}},
		Spec:  raw(livenodes.QuerySpec{Query: "late", Title: "Late", Description: "Answers late.", Action: "record.read"})}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: g.ID}, Graph: g})
	p := project.New(natsd.StartTest(t).JS(), reg)
	t.Cleanup(p.Close)
	subs := subscribe.New(p, reg)
	deps = livenodes.Deps{Engine: engine.New(nil, reg, nil), Subscriptions: subs, Store: p}
	subs.Resolve = livenodes.QueryFor(func() livenodes.Deps { return deps })

	ask := func(late int32) string {
		slow.Store(late)
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		h := heard{got: make(chan string, 4)}
		if fail := subs.Open(subscribe.OpenArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.LocalPrincipal()}, Query: "late", Sink: h}); fail != nil {
			t.Fatal(fail.Message)
		}
		select {
		case s := <-h.got:
			return s
		case <-time.After(20 * time.Second):
			return "nothing"
		}
	}
	if got := ask(2); got != "answered" {
		t.Fatalf("after running out of time twice: %q", got)
	}
}
