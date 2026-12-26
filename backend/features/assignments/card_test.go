package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/amounts"
	"github.com/SgtFlame/foundation/backend/features/assignments"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// sends records each call of the test write tool test.send.
var sends struct {
	mu   sync.Mutex
	args []string
}

func registerTestSend(reg *extensions.Registry) {
	tools.Tools.Register(reg, tools.Tool{Descriptor: extensions.Descriptor{ID: "test.send"}, Title: "Send a note",
		Description: "Sends a note outside (a test write tool).", Effect: tools.EffectWrite,
		Input: json.RawMessage(`{"type":"object","properties":{"to":{"type":"string","description":"Who"}}}`),
		Run: func(call tools.Call) (tools.Result, error) {
			sends.mu.Lock()
			sends.args = append(sends.args, string(call.Args))
			sends.mu.Unlock()
			return tools.Result{Content: map[string]any{"sent": true}, Summary: "sent"}, nil
		}})
}

func sent() []string {
	sends.mu.Lock()
	defer sends.mu.Unlock()
	return append([]string(nil), sends.args...)
}

// card reads an assignment's status card as someone.
func (f *fixture) card(as features.ServiceArgs, id string) (map[string]any, string) {
	f.t.Helper()
	raw, _ := json.Marshal(map[string]any{"assignment": id})
	v, _, failed := f.subs.Once(as, "assignments.card", raw)
	if failed != nil {
		return nil, failed.Message
	}
	b, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if r, ok := out["result"].(map[string]any); ok {
		return r, ""
	}
	return out, ""
}

// Forge 49b-2: an assignment taken on in a thread keeps its card message
// as its status, edited in place and pinned, and its status card query
// gives its plan; the asker's one-word replies pause, resume and stop it,
// and anyone's "status" is answered.
func TestStatusCardAndControlReplies(t *testing.T) {
	f := setup(t)
	f.chat.hold(false)
	agent := f.nexusHome()
	f.chat.route("## Assignment: plan a launch",
		toolCall("assignments.addStep", `{"text":"List channels"}`),
		toolCall("assignments.addStep", `{"text":"Draft posts"}`),
		say("Planned."))
	f.nx(bo, "message.post", "m1", map[string]any{"channel": "work", "text": "@Scout take this on: plan a launch", "mentions": []string{agent}})
	id := "tk-m1-" + agent
	f.eventually("the assignment", func() bool { return f.get(assignments.EntityAssignment, id) != nil })
	f.statusIs(id, "waiting")

	c, msg := f.card(user(bo), id)
	if msg != "" {
		t.Fatalf("the card: %s", msg)
	}
	steps, _ := c["steps"].([]any)
	if len(steps) != 2 || !strings.Contains(fmt.Sprint(c["status"]), "0 of 2 steps") {
		t.Fatalf("the card: %v", c)
	}
	if may, _ := c["may"].(map[string]any); may["manage"] != true {
		t.Fatalf("the asker may not manage it: %v", c)
	}
	// A tenant that pays for AI with credits reads its spending in them (forge 250b-3)
	if s := fmt.Sprint(c["status"]); !strings.Contains(s, " of $") {
		t.Errorf("the spending is not in dollars: %s", s)
	}
	amounts.SetInCredits(func(_ context.Context, p features.Principal) bool { return p.TenantID == user(bo).Principal.TenantID })
	c, _ = f.card(user(bo), id)
	amounts.SetInCredits(func(context.Context, features.Principal) bool { return false })
	if s := fmt.Sprint(c["status"]); !strings.Contains(s, "00 credits, ") || strings.Contains(s, "$") {
		t.Errorf("the spending is not in credits: %s", s)
	}
	f.eventually("the status message", func() bool {
		ack := byID(f.thread("m1"), "ack-"+id)
		return ack != nil && strings.Contains(fmt.Sprint(ack["text"]), "📋") && strings.Contains(fmt.Sprint(ack["text"]), "0 of 2 steps")
	})
	f.eventually("the status message pinned", func() bool {
		p := f.get(nexus.EntityPin, "pin-ack-"+id)
		return p != nil
	})

	// Ana is not the asker: her "pause" is a steer
	f.nx(ana, "message.post", "c0", map[string]any{"channel": "work", "parent": "m1", "text": "pause"})
	f.eventually("Ana's steer", func() bool { e := f.get(assignments.EntityEntry, id+"-hc0"); return e != nil && e["kind"] == "steer" })

	f.statusIs(id, "waiting")
	f.nx(bo, "message.post", "c1", map[string]any{"channel": "work", "parent": "m1", "text": "pause"})
	f.statusIs(id, "paused")
	f.eventually("Paused.", func() bool {
		r := byID(f.thread("m1"), id+"-hc1-r")
		return r != nil && strings.Contains(fmt.Sprint(r["text"]), "Paused")
	})
	if e := f.get(assignments.EntityEntry, id+"-hc1"); e["kind"] != "control" || e["control"] != "pause" {
		t.Fatalf("the control entry: %v", e)
	}

	f.nx(ana, "message.post", "c2", map[string]any{"channel": "work", "parent": "m1", "text": "status"})
	f.eventually("the status answer", func() bool {
		r := byID(f.thread("m1"), id+"-hc2-r")
		return r != nil && strings.Contains(fmt.Sprint(r["text"]), "📋")
	})

	f.nx(bo, "message.post", "c3", map[string]any{"channel": "work", "parent": "m1", "text": "resume"})
	f.eventually("resumed", func() bool { s := f.get(assignments.EntityAssignment, id)["status"]; return s != "paused" })
	f.statusIs(id, "waiting")

	f.nx(bo, "message.post", "c4", map[string]any{"channel": "work", "parent": "m1", "text": "stop"})
	f.statusIs(id, "cancelled")
	f.eventually("the status message ended", func() bool {
		ack := byID(f.thread("m1"), "ack-"+id)
		return ack != nil && strings.Contains(strings.ToLower(fmt.Sprint(ack["text"])), "cancel")
	})
}

// Forge 49b-2: an agent with autonomy propose holds its writes; the card
// lists each, the asker approves or dismisses it, the app makes an approved
// one as the agent, and the agent is woken either way.
func TestHeldWrites(t *testing.T) {
	f := setup(t)
	f.chat.hold(false)
	f.nexusHome()
	res := f.doAs(user(ana), "record.create", "", map[string]any{"entity": nexus.EntityAgent, "values": map[string]any{
		"name": "Clerk", "instructions": "Sends notes.", "level": "fast", "listenSeconds": 0, "autonomy": "propose", "tools": []string{"test.send"}}})
	if res.Common.Code >= 300 {
		t.Fatalf("the agent: %s %+v", res.Common.Message, res.Problems)
	}
	clerk := res.Target
	f.nx(ana, "channel.addAgent", "work", map[string]any{"agent": clerk})
	f.eventually("Clerk in #work", func() bool { return f.get(nexus.EntityMember, "work-"+clerk) != nil })

	f.chat.route("## Assignment: tell the press",
		toolCall("test.send", `{"to":"press"}`),
		say("Held a note to the press."),
	)
	before := len(sent())
	f.nx(bo, "message.post", "m1", map[string]any{"channel": "work", "text": "@Clerk take this on: tell the press", "mentions": []string{clerk}})
	id := "tk-m1-" + clerk
	f.eventually("the assignment", func() bool { return f.get(assignments.EntityAssignment, id) != nil })
	f.statusIs(id, "waiting")
	if len(sent()) != before {
		t.Fatalf("a held write was made: %v", sent())
	}
	var held []any
	f.eventually("the held write on the card", func() bool {
		c, _ := f.card(user(bo), id)
		held, _ = c["held"].([]any)
		return len(held) == 1
	})
	call := fmt.Sprint(held[0].(map[string]any)["id"])

	// only the asker (and followers, managers) decide
	f.refused(user(cy), "assignments.held.decide", call, map[string]any{"decision": "approve"}, "cannot be read")
	f.chat.route("## Assignment: tell the press", say("Noted it was sent."))
	if r := f.doAs(user(bo), "assignments.held.decide", call, map[string]any{"decision": "approve", "note": "fine"}); r.Common.Code >= 300 {
		t.Fatalf("approve: %s %+v", r.Common.Message, r.Problems)
	}
	f.eventually("the held write made", func() bool { return f.get(assignments.EntityCall, call)["held"] == "made" })
	if s := sent(); len(s) != before+1 || !strings.Contains(s[len(s)-1], "press") {
		t.Fatalf("the approved write: %v", s)
	}
	f.eventually("the agent woken with it", func() bool {
		for _, p := range f.chat.seen() {
			if strings.Contains(p, "approved") && strings.Contains(p, "made") {
				return true
			}
		}
		return false
	})
	f.refused(user(bo), "assignments.held.decide", call, map[string]any{"decision": "dismiss"}, "already decided")

	// a dismissed one is never made, and the agent hears so
	f.statusIs(id, "waiting")
	f.chat.route("## Assignment: tell the press", toolCall("test.send", `{"to":"blog"}`), say("Held another."))
	f.nx(bo, "message.post", "m2", map[string]any{"channel": "work", "parent": "m1", "text": "also tell the blog"})
	var second string
	f.eventually("a second held write", func() bool {
		c, _ := f.card(user(bo), id)
		h, _ := c["held"].([]any)
		if len(h) == 1 {
			second = fmt.Sprint(h[0].(map[string]any)["id"])
		}
		return second != "" && second != call
	})
	f.statusIs(id, "waiting")
	if r := f.doAs(user(bo), "assignments.held.decide", second, map[string]any{"decision": "dismiss", "note": "not the blog"}); r.Common.Code >= 300 {
		t.Fatalf("dismiss: %s %+v", r.Common.Message, r.Problems)
	}
	f.eventually("the agent hears it was dismissed", func() bool {
		for _, p := range f.chat.seen() {
			if strings.Contains(p, "dismissed") && strings.Contains(p, "not the blog") {
				return true
			}
		}
		return false
	})
	time.Sleep(300 * time.Millisecond)
	for _, s := range sent()[before:] {
		if strings.Contains(s, "blog") {
			t.Fatalf("a dismissed write was made: %v", sent())
		}
	}
}

func TestPlanExempt(t *testing.T) {
	ex := []string{"assignments.", "kb.read"}
	for tool, want := range map[string]bool{"assignments.wait": true, "kb.read": true, "kb.readMore": false, "test.send": false} {
		if tools.PlanExempt(ex, tool) != want {
			t.Errorf("%s: want %v", tool, want)
		}
	}
}
