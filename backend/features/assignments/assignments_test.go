package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/assignments"
	"github.com/SgtFlame/foundation/backend/features/authz"
)

func sid(u uint64) string { return fmt.Sprint(u) }

// The document holds the app's parts; seeding (in setup) imports it, which
// checks it whole.
func TestDocument(t *testing.T) {
	d, err := assignments.Document()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Parts.Entities) != 10 || len(d.Parts.Graphs) != 100 {
		t.Fatalf("%d entity types and %d graphs", len(d.Parts.Entities), len(d.Parts.Graphs))
	}
}

// give makes an assignment as Ana for the agent and gives its id.
func (f *fixture) give(agent string, extra map[string]any) string {
	f.t.Helper()
	id := fmt.Sprintf("asg%d", f.n.Add(1))
	args := map[string]any{"goal": "Find five podcasts that interview dev-tool founders\nand draft a pitch for each", "agentEntity": "bot", "agent": agent}
	for k, v := range extra {
		args[k] = v
	}
	f.okOn(ana, "assignments.create", assignments.EntityAssignment, id, args)
	f.chat.mu.Lock()
	held := f.chat.held
	f.chat.mu.Unlock()
	if held { // its first turn has started and stays running
		defer func() {
			if f.t.Failed() {
				v, _, _ := f.subs.Once(user(owner), "jobs.list", []byte(`{}`))
				b, _ := json.Marshal(v)
				f.t.Logf("jobs: %s", b)
			}
		}()
		eventually(f.t, "turn 1 started", 10*time.Second, func() bool {
			a := f.get(assignments.EntityAssignment, id)
			return a["turnOpen"] == true && fmt.Sprint(a["turn"]) == "1"
		})
	}
	return id
}

func (f *fixture) journal(id string) []map[string]any {
	f.t.Helper()
	return f.find(user(owner), assignments.EntityEntry, map[string]any{"assignment": id})
}

// Forge 49a-1: an assignment starts planning with the defaults, its first
// journal entry and the roles the app grants; only its askers, followers,
// agent and managers read it; bad budgets and unknown agents are refused.
func TestCreate(t *testing.T) {
	f := setup(t)
	scout := f.agent("Scout", "")
	id := f.give(scout, map[string]any{"followers": []string{sid(cy)}, "home": map[string]any{"kind": "record", "entity": "bot", "id": scout, "link": "workbench:bot/" + scout}})
	a := f.get(assignments.EntityAssignment, id)
	until, _ := time.Parse(time.RFC3339, fmt.Sprint(a["until"]))
	if a["status"] != "working" || a["title"] != "Find five podcasts that interview dev-tool founders" || fmt.Sprint(a["askedBy"]) != sid(ana) ||
		fmt.Sprint(a["budgetUsd"]) != "3" || fmt.Sprint(a["budgetTurns"]) != "50" || a["agentName"] != "Scout" || a["root"] != id || a["autonomy"] != "auto" ||
		time.Until(until) < 6*24*time.Hour || time.Until(until) > 8*24*time.Hour {
		t.Fatalf("the assignment: %v", a)
	}
	if j := byKind(f.journal(id), "system"); len(j) != 1 || !strings.HasPrefix(fmt.Sprint(j[0]["text"]), "Assigned to Scout") {
		t.Fatalf("the journal: %v", j)
	}
	eventually(t, "the roles", 5*time.Second, func() bool { return has(ana, "asker", id) && has(cy, "follower", id) })
	agentP := f.asAgent(scout).Principal
	eventually(t, "the agent's role", 5*time.Second, func() bool {
		return authz.HasRole(context.Background(), agentP, "assignee", id)
	})
	for who, want := range map[uint64]int{ana: 1, cy: 1, bo: 0, owner: 1} {
		if got := len(f.find(user(who), assignments.EntityAssignment, map[string]any{"_id": id})); got != want {
			t.Fatalf("%d reads %d assignments, want %d", who, got, want)
		}
	}
	if got := len(f.find(f.asAgent(scout), assignments.EntityAssignment, map[string]any{"_id": id})); got != 1 {
		t.Fatalf("the agent reads %d", got)
	}
	if got := len(f.find(user(cy), assignments.EntityEntry, map[string]any{"assignment": id})); got != 2 { // assigned, and turn 1
		t.Fatalf("the follower reads %d journal entries", got)
	}
	// a propose agent's assignment holds its writes
	careful := f.agent("Careful", "suggest")
	if a := f.get(assignments.EntityAssignment, f.give(careful, nil)); a["autonomy"] != "propose" {
		t.Fatalf("autonomy %v", a["autonomy"])
	}
	f.refused(user(ana), "assignments.create", "x1", map[string]any{"goal": " ", "agentEntity": "bot", "agent": scout}, "goal")
	f.refused(user(ana), "assignments.create", "x2", map[string]any{"goal": "g", "agentEntity": "bot", "agent": "999"}, "no agent 999")
	f.refused(user(ana), "assignments.create", "x3", map[string]any{"goal": "g", "agentEntity": "bot", "agent": scout, "budget": map[string]any{"costUsd": 51}}, "at most $50")
	f.refused(user(ana), "assignments.create", "x4", map[string]any{"goal": "g", "agentEntity": "bot", "agent": scout, "budget": map[string]any{"days": 91}}, "90 days")
	f.refused(user(ana), "assignments.create", id, map[string]any{"goal": "g", "agentEntity": "bot", "agent": scout}, "already an assignment")
	// people change it only through the app's commands
	f.refused(user(ana), "record.update", id, map[string]any{"entity": assignments.EntityAssignment, "id": id, "set": map[string]any{"status": "done"}}, "written_by")
}

// Steering, pausing, resuming and cancelling: only askers and managers,
// each with its journal entry; steer notes wait for the next turn; nothing
// changes an ended assignment.
func TestSteerPauseCancel(t *testing.T) {
	f := setup(t)
	id := f.give(f.agent("Scout", ""), map[string]any{"followers": []string{sid(cy)}})
	f.okOn(ana, "assignments.steer", assignments.EntityAssignment, id, map[string]any{"text": "Skip anything under 1k listeners"})
	if a := f.get(assignments.EntityAssignment, id); fmt.Sprint(a["pendingSteers"]) != "1" {
		t.Fatalf("pending steers: %v", a["pendingSteers"])
	}
	var steer map[string]any
	for _, e := range f.journal(id) {
		if e["kind"] == "steer" {
			steer = e
		}
	}
	if steer == nil || steer["text"] != "Skip anything under 1k listeners" || steer["read"] != false || fmt.Sprint(steer["turn"]) != "2" || fmt.Sprint(steer["byUser"]) != sid(ana) {
		t.Fatalf("the steer note: %v", steer)
	}
	f.refused(user(bo), "assignments.steer", id, map[string]any{"text": "do it my way"}, "only its askers")
	f.refused(user(cy), "assignments.steer", id, map[string]any{"text": "follower's idea"}, "only its askers")
	f.okOn(ana, "assignments.answer", assignments.EntityAssignment, id, map[string]any{"choice": "Send", "text": "from my mailbox"})
	f.okOn(ana, "assignments.pause", assignments.EntityAssignment, id, map[string]any{"reason": "waiting for the budget"})
	if a := f.get(assignments.EntityAssignment, id); a["status"] != "paused" || a["pausedFrom"] != "working" || a["pausedWhy"] != "person" {
		t.Fatalf("paused: %v", a)
	}
	f.refused(user(ana), "assignments.pause", id, map[string]any{}, "already paused")
	f.okOn(owner, "assignments.resume", assignments.EntityAssignment, id, map[string]any{})
	if a := f.get(assignments.EntityAssignment, id); a["status"] != "working" || a["pausedFrom"] != "" {
		t.Fatalf("resumed: %v", a)
	}
	f.refused(user(ana), "assignments.resume", id, map[string]any{}, "not paused")
	f.okOn(ana, "assignments.cancel", assignments.EntityAssignment, id, map[string]any{"reason": "plans changed"})
	if a := f.get(assignments.EntityAssignment, id); a["status"] != "cancelled" || a["error"] != "plans changed" || a["doneAt"] == "" {
		t.Fatalf("cancelled: %v", a)
	}
	f.refused(user(ana), "assignments.steer", id, map[string]any{"text": "one more thing"}, "already ended")
	if j := f.journal(id); len(j) != 7 { // with turn 1's
		t.Fatalf("%d journal entries: %v", len(j), j)
	}
}

// A budget stays within the app's ceilings and above what is spent.
func TestBudget(t *testing.T) {
	f := setup(t)
	id := f.give(f.agent("Scout", ""), nil)
	f.refused(user(ana), "assignments.setBudget", id, map[string]any{"costUsd": 60}, "at most $50")
	f.refused(user(ana), "assignments.setBudget", id, map[string]any{"turns": 600}, "at most 500")
	f.refused(user(ana), "assignments.setBudget", id, map[string]any{"until": time.Now().AddDate(0, 0, 100).UTC().Format(time.RFC3339)}, "90 days")
	f.refused(user(bo), "assignments.setBudget", id, map[string]any{"costUsd": 5}, "only its askers")
	f.okOn(ana, "assignments.setBudget", assignments.EntityAssignment, id, map[string]any{"costUsd": 10, "turns": 80})
	if a := f.get(assignments.EntityAssignment, id); fmt.Sprint(a["budgetUsd"]) != "10" || fmt.Sprint(a["budgetTurns"]) != "80" {
		t.Fatalf("budget: %v", a)
	}
	f.setting(`{"maxUsd": 100}`)
	f.okOn(ana, "assignments.setBudget", assignments.EntityAssignment, id, map[string]any{"costUsd": 60})
}

// Steps keep their order as they are added after others and moved; only
// askers and managers change the plan; followers read it.
func TestSteps(t *testing.T) {
	f := setup(t)
	id := f.give(f.agent("Scout", ""), map[string]any{"followers": []string{sid(cy)}})
	f.okOn(ana, "assignments.step.add", assignments.EntityStep, "s1", map[string]any{"assignment": id, "text": "List podcasts"})
	f.okOn(ana, "assignments.step.add", assignments.EntityStep, "s2", map[string]any{"assignment": id, "text": "Draft pitches"})
	f.okOn(ana, "assignments.step.add", assignments.EntityStep, "s3", map[string]any{"assignment": id, "text": "Check past guests", "after": "s1"})
	order := func(as features.ServiceArgs) string {
		rows := f.find(as, assignments.EntityStep, map[string]any{"assignment": id})
		byRank := map[string]string{}
		var ranks []string
		for _, r := range rows {
			k := fmt.Sprint(r["rank"])
			byRank[k] = fmt.Sprint(r["_id"])
			ranks = append(ranks, k)
		}
		sortStrings(ranks)
		var out []string
		for _, k := range ranks {
			out = append(out, byRank[k])
		}
		return strings.Join(out, ",")
	}
	if got := order(user(ana)); got != "s1,s3,s2" {
		t.Fatalf("order %s", got)
	}
	f.okOn(ana, "assignments.step.move", assignments.EntityStep, "s2", map[string]any{"before": "s1"})
	if got := order(user(cy)); got != "s2,s1,s3" {
		t.Fatalf("the follower sees %s", got)
	}
	f.okOn(ana, "assignments.step.update", assignments.EntityStep, "s1", map[string]any{"status": "done", "note": "found 12"})
	if s := f.get(assignments.EntityStep, "s1"); s["status"] != "done" || s["note"] != "found 12" || s["text"] != "List podcasts" {
		t.Fatalf("s1: %v", s)
	}
	f.refused(user(ana), "assignments.step.update", "s1", map[string]any{"status": "finished"}, "todo, doing, done or skipped")
	f.refused(user(cy), "assignments.step.add", "s4", map[string]any{"assignment": id, "text": "mine"}, "only its askers")
	f.refused(user(bo), "assignments.step.remove", "s3", map[string]any{}, "")
	f.okOn(ana, "assignments.step.remove", assignments.EntityStep, "s3", map[string]any{})
	if got := order(user(ana)); got != "s2,s1" {
		t.Fatalf("after remove %s", got)
	}
	if len(f.find(user(bo), assignments.EntityStep, map[string]any{"assignment": id})) != 0 {
		t.Fatal("a stranger reads the plan")
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func byKind(entries []map[string]any, kind string) []map[string]any {
	var out []map[string]any
	for _, e := range entries {
		if e["kind"] == kind {
			out = append(out, e)
		}
	}
	return out
}
