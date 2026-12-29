package impl

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
)

// A connection whose answers go to a model outside Axiom reads only what is
// marked for models, and changes nothing by a command of its own (forge
// 77g-1).
func TestModelFrames(t *testing.T) {
	svc := guestCore(t)
	ctx, cancel := context.WithCancel(dataclass.ForModel(context.Background()))
	defer cancel()
	sock := &chanSocket{in: make(chan []byte, 16), out: make(chan []byte, 256)}
	go svc.Serve(liveservice.ServeArgs{ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.LocalPrincipal()}, Socket: sock})
	g := guestConn{t, sock}
	g.send(liveservice.CommandFrame{ID: "c", Command: "test.increment", Target: "main"})
	if r := g.expect2("c"); r["type"] != "rejected" || r["errorCode"] != "not_for_models" {
		t.Fatalf("a command: %v", r)
	}
	g.send(liveservice.SubscribeFrame{Sub: "s1", Query: "test.count"})
	g.expect("snapshot", "s1")
	g.send(liveservice.SubscribeFrame{Sub: "s2", Query: "test.secret"})
	if e := g.expect("subError", "s2"); e["errorCode"] != "not_for_models" {
		t.Fatalf("an unmarked query: %v", e)
	}
	g.send(liveservice.SubscribeFrame{Sub: "s3", Query: "live.presence", Params: json.RawMessage(`{"object":"people.online"}`)})
	if e := g.expect("subError", "s3"); e["errorCode"] != "not_for_models" {
		t.Fatalf("who is here: %v", e)
	}
}
