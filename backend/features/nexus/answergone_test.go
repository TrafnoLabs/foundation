package nexus_test

import (
	"fmt"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/messaging/msgtest"
	"github.com/SgtFlame/foundation/backend/features/nexus"
)

// open is whether a topic is neither solved nor has an accepted answer.
func (s *stack) open(topic string) bool {
	m := s.get(ana, nexus.EntityMessage, topic)
	return m != nil && str(m, "solved") != "true" && blank(str(m, "answer"))
}

// solve has bo accept a reply as the answer of his topic.
func (s *stack) solve(topic, reply string) {
	s.t.Helper()
	s.ok(bo, "topic.setFlags", topic, map[string]any{"answer": reply})
	until(s.t, topic+" solved by "+reply, func() bool {
		m := s.get(ana, nexus.EntityMessage, topic)
		return str(m, "solved") == "true" && str(m, "answer") == reply
	})
}

// Forge 099-153: a topic is no longer solved once its accepted answer is
// deleted by its author or removed by a moderator; deleting another reply,
// or one of a topic marked solved without an answer, changes nothing. One
// left solved by an answer deleted earlier is mended by the hourly sweep.
func TestAnswerDeleted(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "channel.create", "help", map[string]any{"name": "help", "style": "forum"})
	s.ok(bo, "channel.join", "help", nil)
	s.ok(cy, "channel.join", "help", nil)
	s.ok(ana, "board.create", "hw", map[string]any{"channel": "help", "name": "Homework"})
	s.ok(bo, "message.post", "t1", map[string]any{"channel": "help", "board": "hw", "subject": "Mitosis?"})
	for _, r := range []string{"r1", "r2", "r3", "r4"} {
		s.ok(cy, "message.post", r, map[string]any{"channel": "help", "parent": "t1", "text": "Reply " + r})
	}
	s.ok(bo, "topic.setFlags", "t1", map[string]any{"solved": true})
	until(t, "t1 solved", func() bool { return str(s.get(ana, nexus.EntityMessage, "t1"), "solved") == "true" })

	// Its author deletes another reply: nothing changes, and it cannot be
	// accepted any more
	s.ok(cy, "message.delete", "r1", nil)
	s.refused(bo, "topic.setFlags", "t1", map[string]any{"answer": "r1"}, "was deleted")
	s.solve("t1", "r2")
	if marks := s.find(ana, nexus.EntityTopicMark, map[string]any{"topic": "t1"}); len(marks) != 2 {
		t.Fatalf("%d marks of t1, not the two bo made", len(marks))
	}

	// Its author deletes the answer
	s.ok(cy, "message.delete", "r2", nil)
	until(t, "t1 open after its answer was deleted", func() bool { return s.open("t1") })

	// A moderator removes the answer accepted next
	s.solve("t1", "r3")
	s.ok(ana, "message.remove", "r3", map[string]any{"reason": "Wrong"})
	until(t, "t1 open after its answer was removed", func() bool { return s.open("t1") })

	// Deleted before this was so: the sweep mends it, and leaves the others
	s.ok(bo, "message.post", "t2", map[string]any{"channel": "help", "board": "hw", "subject": "Meiosis?"})
	s.ok(cy, "message.post", "a2", map[string]any{"channel": "help", "parent": "t2", "text": "Halves them."})
	s.ok(bo, "message.post", "t3", map[string]any{"channel": "help", "board": "hw", "subject": "Solved by itself"})
	s.solve("t1", "r4")
	s.solve("t2", "a2")
	s.ok(bo, "topic.setFlags", "t3", map[string]any{"solved": true})
	until(t, "t3 solved", func() bool { return str(s.get(ana, nexus.EntityMessage, "t3"), "solved") == "true" })
	if res := s.raw(cy, "record.update", "a2", map[string]any{"entity": nexus.EntityMessage, "set": map[string]any{"deleted": true, "text": ""}}); res.Common.Code >= 300 {
		t.Fatalf("deleting a2 as it was before: %s", res.Common.Message)
	}
	if s.open("t2") {
		t.Fatal("t2 is not stuck as solved, so the sweep is not tested")
	}
	s.tick("onAnswerSweep")
	until(t, "t2 mended", func() bool { return s.open("t2") })
	if s.open("t1") || str(s.get(ana, nexus.EntityMessage, "t3"), "solved") != "true" {
		t.Fatal("the sweep opened a topic whose answer is there, or that has none")
	}
}

// Forge 099-153: the same when the answer is deleted in the outside forum a
// channel is bridged to.
func TestAnswerDeletedOutside(t *testing.T) {
	s := newStack(t)
	conn := s.serveChat()
	out := fmt.Sprint(s.mustChat(conn, msgtest.ControlRef, "addChannel", map[string]any{"name": "questions", "style": "forum"})["id"])
	s.ok(features.LocalUserID, "channel.create", "help", map[string]any{"name": "help", "style": "forum"})
	s.ok(features.LocalUserID, "board.create", "hw", map[string]any{"channel": "help", "name": "Homework"})
	if res := s.raw(features.LocalUserID, "record.update", "help", map[string]any{"entity": nexus.EntityChannel,
		"set": map[string]any{"bridgeConnection": conn, "bridgeChannel": out}}); res.Common.Code >= 300 {
		t.Fatalf("bridging: %s", res.Common.Message)
	}
	s.ok(ana, "channel.join", "help", nil)
	here := func(outside string) string {
		for _, r := range s.find(ana, nexus.EntityMessage, map[string]any{"channel": "help"}) {
			if str(r, "outsideId") == outside {
				return str(r, "_id")
			}
		}
		return ""
	}
	topic := fmt.Sprint(s.mustChat(conn, msgtest.ControlRef, "post", map[string]any{"channel": out, "user": "u-dana", "text": "1/2 + 1/3?", "subject": "Fractions"})["id"])
	until(t, "the topic here", func() bool { return here(topic) != "" })
	reply := fmt.Sprint(s.mustChat(conn, msgtest.ControlRef, "post", map[string]any{"channel": out, "user": "u-lee", "text": "5/6", "thread": topic})["id"])
	until(t, "the reply here", func() bool { return here(reply) != "" })
	s.ok(features.LocalUserID, "topic.setFlags", here(topic), map[string]any{"answer": here(reply)})
	until(t, "solved", func() bool { return str(s.get(ana, nexus.EntityMessage, here(topic)), "answer") == here(reply) })
	s.mustChat(conn, msgtest.ControlRef, "delete", map[string]any{"channel": out, "id": reply})
	until(t, "open after the answer was deleted outside", func() bool { return s.open(here(topic)) })
}
