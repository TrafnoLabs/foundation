package assignments_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/assignments"
)

// in is who works in one of their workspaces.
func in(as features.ServiceArgs, workspace string) features.ServiceArgs {
	as.Meta.Workspace = features.WorkspaceRef{UserID: as.Principal.UserID, ID: workspace}
	return as
}

// must sends a command that is not refused.
func (f *fixture) must(as features.ServiceArgs, typ, target string, a any) {
	f.t.Helper()
	if res := f.doAs(as, typ, target, a); res.Common.Code >= 300 {
		f.t.Fatalf("%s: %s %+v", typ, res.Common.Message, res.Problems)
	}
}

// heardIn are the workspaces the turns of an assignment by its title were
// asked in, a turn each.
func (f *fixture) heardIn(title string) []string {
	f.chat.mu.Lock()
	defer f.chat.mu.Unlock()
	var out []string
	for i, p := range f.chat.prompts {
		if strings.Contains(p, "## Assignment: "+title) {
			out = append(out, f.chat.places[i].String())
		}
	}
	return out
}

// Forge 16e-4: an assignment works in the workspace it was given in, every
// turn of it and all it hands on, wherever its people are when they steer it.
func TestAssignmentsKeepTheirWorkspace(t *testing.T) {
	f := setup(t)
	f.chat.hold(false)
	agent := f.agent("Scout", "")
	f.chat.route("## Assignment: Parent job",
		toolCall("assignments.spawn", spawn("Child A", `,"costUsd":0.5`)), toolCall("assignments.wait", `{"for":"children"}`), say("Handed on."),
		toolCall("assignments.wait", `{"for":"message"}`), say("Waiting."),
		toolCall("assignments.finish", `{"result":"Settled"}`), say("Done."))
	f.chat.route("## Assignment: Child A", toolCall("assignments.finish", `{"result":"A done"}`), say("Finished."))
	f.must(in(user(ana), "novel"), "assignments.create", "kept", map[string]any{"title": "Parent job", "goal": "look into it", "agentEntity": "bot", "agent": agent})
	f.status("kept", "waiting", 2)
	f.must(in(user(ana), "work"), "assignments.steer", "kept", map[string]any{"text": "Go on"})
	f.statusIs("kept", "done")
	novel := fmt.Sprintf("%d/novel", ana)
	if got := strings.Join(f.heardIn("Parent job"), " "); got != strings.Join([]string{novel, novel, novel}, " ") {
		t.Errorf("the parent's turns were in %q", got)
	}
	if got := strings.Join(f.heardIn("Child A"), " "); got != novel {
		t.Errorf("the child's turn was in %q", got)
	}
	if k := f.get(assignments.EntityAssignment, "kept-k1"); k["workspace"] != novel {
		t.Errorf("the child keeps %v", k["workspace"])
	}

	// Given in none, it works in none
	f.chat.route("## Assignment: Plain job", toolCall("assignments.finish", `{"result":"Plain"}`), say("Done."))
	f.must(user(ana), "assignments.create", "plain", map[string]any{"title": "Plain job", "goal": "look into it", "agentEntity": "bot", "agent": agent})
	f.statusIs("plain", "done")
	if got := f.heardIn("Plain job"); len(got) != 1 || got[0] != "" {
		t.Errorf("it worked in %q", got)
	}
}

// What an agent answers in a channel, and what it takes on there, is asked
// for in the workspace of the person who mentioned it.
func TestAMentionKeepsItsWorkspace(t *testing.T) {
	f := setup(t)
	f.chat.hold(false)
	agent := f.nexusHome()
	f.chat.route("## Assignment: find five podcasts", toolCall("assignments.finish", `{"result":"Five"}`), say("Done."))
	f.must(in(user(bo), "novel"), "nexus.message.post", "m1", map[string]any{"channel": "work", "text": "@Scout take this on: find five podcasts", "mentions": []string{agent}})
	id := "tk-m1-" + agent
	f.eventually("the assignment", func() bool { return f.get(assignments.EntityAssignment, id) != nil })
	f.statusIs(id, "done")
	novel := fmt.Sprintf("%d/novel", bo)
	if a := f.get(assignments.EntityAssignment, id); a["workspace"] != novel {
		t.Errorf("it keeps %v", a["workspace"])
	}
	f.must(in(user(bo), "novel"), "nexus.message.post", "m5", map[string]any{"channel": "work", "text": "@Scout what is the red door?", "mentions": []string{agent}})
	f.must(user(bo), "nexus.message.post", "m6", map[string]any{"channel": "work", "text": "@Scout what is the blue door?", "mentions": []string{agent}})
	f.eventually("both answers", func() bool {
		return byID(f.thread("m5"), "reply-m5-"+agent) != nil && byID(f.thread("m6"), "reply-m6-"+agent) != nil
	})
	f.chat.mu.Lock()
	defer f.chat.mu.Unlock()
	found := 0
	for i, p := range f.chat.prompts {
		for ask, want := range map[string]string{"red door": novel, "blue door": ""} {
			if strings.Contains(p, ask) && !(ask == "red door" && strings.Contains(p, "blue door")) {
				found++
				if got := f.chat.places[i].String(); got != want {
					t.Errorf("the %s was answered in %q", ask, got)
				}
			}
		}
	}
	if found < 2 {
		t.Errorf("%d answers seen in %q", found, f.chat.prompts)
	}
}
