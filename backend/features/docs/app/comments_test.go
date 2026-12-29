package docsapp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

const commenter = 5

// comments is a page's comments as someone, with their access.
func (s *stack) comments(who uint64, page string) (string, []map[string]any) {
	s.t.Helper()
	raw, _ := json.Marshal(map[string]any{"page": page})
	v, _, failed := s.subs.Once(person(who), "docs.comments", raw)
	if failed != nil {
		s.t.Fatalf("comments as %d: %s", who, failed.Message)
	}
	b, _ := json.Marshal(v)
	var out struct {
		Access   string           `json:"access"`
		Comments []map[string]any `json:"comments"`
		Result   *struct {
			Access   string           `json:"access"`
			Comments []map[string]any `json:"comments"`
		} `json:"result"`
	}
	_ = json.Unmarshal(b, &out)
	if out.Result != nil {
		return out.Result.Access, out.Result.Comments
	}
	return out.Access, out.Comments
}

func bodies(list []map[string]any) []string {
	out := []string{}
	for _, c := range list {
		out = append(out, fmt.Sprint(c["body"]))
	}
	return out
}

// notified is someone's notifications' titles.
func (s *stack) notified(who uint64) []string {
	raw, _ := json.Marshal(map[string]any{})
	v, _, failed := s.subs.Once(person(who), notifications.MineQuery, raw)
	if failed != nil {
		s.t.Fatalf("notifications of %d: %s", who, failed.Message)
	}
	b, _ := json.Marshal(v)
	var out struct {
		Records []map[string]any `json:"records"`
	}
	_ = json.Unmarshal(b, &out)
	titles := []string{}
	for _, r := range out.Records {
		titles = append(titles, fmt.Sprint(r["title"]))
	}
	return titles
}

// settleJobs gives the triggers the changes so far time to run.
func (s *stack) settleJobs() { time.Sleep(2 * time.Second) }

func (s *stack) comment(id string) map[string]any {
	_ = s.p.Settle(context.Background(), features.LocalTenantID, data.Projector)
	r, _, err := data.Get(s.args(), s.data, "docsComment", id)
	if err != nil || r == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range r {
		var x any
		_ = json.Unmarshal(v, &x)
		out[k] = x
	}
	return out
}

// Comments (forge 35b-3): a Commenter on a page comments on it and its
// subpages, a guest reads them only on pages they may read, the author
// alone edits a comment, mentions and assignment notify once, a move takes
// the comments along, and a thread is deleted with its replies.
func TestComments(t *testing.T) {
	s := newStack(t)
	s.runTriggers()
	a := s.create("", "A")
	b := s.create("", "B")
	a1 := s.create(a, "A1")
	s.share(commenter, docs.RoleCommenter, a)
	s.share(guest, docs.RoleGuest, b)
	s.share(member, docs.RoleMember, a)

	ok := func(as uint64, typ, target string, args any) string {
		t.Helper()
		res := s.tryAs(person(as), typ, target, args)
		if res.Common.Code >= 300 {
			t.Fatalf("%s as %d: %s %+v", typ, as, res.Common.Message, res.Problems)
		}
		return res.Target
	}
	refused := func(as uint64, typ, target string, args any, why string) {
		t.Helper()
		res := s.tryAs(person(as), typ, target, args)
		if res.Common.Code < 300 || !strings.Contains(res.Common.Message+fmt.Sprint(res.Problems), why) {
			t.Errorf("%s as %d: %d %s %+v, want refused with %q", typ, as, res.Common.Code, res.Common.Message, res.Problems, why)
		}
	}

	// The commenter reaches A1 through A, and assigns it to the member
	root := ok(commenter, "docs.comment.add", "cm1", map[string]any{"page": a1, "body": "Is **this** [right](https://example.com), @guest? [2]", "anchor": "AAA", "quote": "the fox",
		"mentions": []string{fmt.Sprint(guest)}, "assignee": fmt.Sprint(member)})
	reply := ok(owner, "docs.comment.add", "cm2", map[string]any{"page": a1, "body": "Yes", "thread": root})
	if c := s.comment(root); c == nil || fmt.Sprint(c["scope"]) != fmt.Sprint([]string{a1, a}) {
		t.Errorf("the comment's scope: %v", c)
	}
	refused(commenter, "docs.comment.add", "cm3", map[string]any{"page": b, "body": "not mine"}, "")
	refused(guest, "docs.comment.add", "cm4", map[string]any{"page": b, "body": "a guest"}, "")
	refused(owner, "docs.comment.add", "cm5", map[string]any{"page": b, "body": "elsewhere", "thread": root}, "no thread")

	access, list := s.comments(commenter, a1)
	if access != "comment" || !slices.Equal(bodies(list), []string{"Is **this** [right](https://example.com), @guest? [2]", "Yes"}) {
		t.Errorf("the commenter sees %q %v", access, bodies(list))
	}
	if access, list := s.comments(guest, a1); access != "" || len(list) != 0 {
		t.Errorf("a guest of B sees A1's comments: %q %v", access, bodies(list))
	}
	if access, list := s.comments(owner, a1); access != "write" || len(list) != 2 {
		t.Errorf("the owner sees %q %v", access, bodies(list))
	}

	// The member's My day has it until it is resolved, nobody else's (099-125)
	assigned := func(as uint64) string {
		t.Helper()
		v, _, failed := s.subs.Once(person(as), "docs.myDay", json.RawMessage(`{}`))
		if failed != nil {
			t.Fatalf("docs.myDay as %d: %s", as, failed.Message)
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	until(t, "the member's comment in My day", func() bool {
		got := assigned(member)
		return strings.Contains(got, `"title":"Is this right, @guest?"`) && strings.Contains(got, `"detail":"On A1"`) && strings.Contains(got, "workbench:docsPage/"+a1)
	})
	for _, who := range []uint64{owner, commenter, guest} {
		if got := assigned(who); strings.Contains(got, "title") {
			t.Errorf("My day of %d has %s", who, got)
		}
	}

	// Only the author edits; anyone who may comment resolves
	ok(commenter, "docs.comment.update", root, map[string]any{"body": "Is this right?"})
	refused(owner, "docs.comment.update", root, map[string]any{"body": "rewritten"}, "only its author")
	refused(owner, "docs.comment.update", reply, map[string]any{"resolved": true}, "first comment")
	ok(owner, "docs.comment.update", root, map[string]any{"resolved": true})
	until(t, "the resolved comment out of My day", func() bool { return !strings.Contains(assigned(member), "title") })

	// The member was told once, the guest mentioned once
	until(t, "the assignment", func() bool { return slices.Contains(s.notified(member), "A comment was assigned to you") })
	until(t, "the mention", func() bool { return slices.Contains(s.notified(guest), "You were mentioned in a comment") })
	raw, _ := json.Marshal(map[string]any{})
	v, _, _ := s.subs.Once(person(guest), notifications.MineQuery, raw)
	if b, _ := json.Marshal(v); !strings.Contains(string(b), `"body":"Is this right, @guest?"`) {
		t.Errorf("the mention's body, in plain text (forge 68w-1): %s", b)
	}
	ok(owner, "docs.comment.update", root, map[string]any{"assignee": fmt.Sprint(member)})
	ok(commenter, "docs.comment.update", root, map[string]any{"body": "Is this right? (edited)", "mentions": []string{fmt.Sprint(guest)}})
	_ = s.p.Settle(context.Background(), features.LocalTenantID, data.Projector)
	s.settleJobs()
	if got := s.notified(member); len(got) != 1 {
		t.Errorf("the member has %v, want one notification", got)
	}
	if got := s.notified(guest); len(got) != 1 {
		t.Errorf("the guest has %v, want one notification", got)
	}

	// Moved under B, A1's comments leave the commenter (shared on A) and
	// reach the guest (shared on B)
	s.do("docs.page.move", a1, map[string]any{"parent": b})
	until(t, "the comments rescoped", func() bool {
		c := s.comment(root)
		return c != nil && fmt.Sprint(c["scope"]) == fmt.Sprint([]string{a1, b})
	})
	until(t, "the replies rescoped", func() bool {
		c := s.comment(reply)
		return c != nil && fmt.Sprint(c["scope"]) == fmt.Sprint([]string{a1, b})
	})
	if access, list := s.comments(commenter, a1); access != "" || len(list) != 0 {
		t.Errorf("after the move the commenter sees %q %v", access, bodies(list))
	}
	if access, list := s.comments(guest, a1); access != "read" || len(list) != 2 {
		t.Errorf("after the move the guest sees %q %v", access, bodies(list))
	}

	// Assigned to me lists open threads only
	if list, failed := s.queryAs(person(member), "assigned", map[string]any{}); failed != "" || len(list) != 0 {
		t.Errorf("assigned to the member while resolved: %v %s", list, failed)
	}
	ok(owner, "docs.comment.update", root, map[string]any{"resolved": false})
	if list, failed := s.queryAs(person(member), "assigned", map[string]any{}); failed != "" || len(list) != 0 {
		t.Errorf("the member cannot read A1 now, yet sees %v %s", list, failed)
	}
	if list, failed := s.queryAs(s.args(), "assigned", map[string]any{}); failed != "" || len(list) != 0 {
		t.Errorf("assigned to the owner: %v %s", list, failed)
	}
	ok(owner, "docs.comment.update", root, map[string]any{"assignee": fmt.Sprint(owner)})
	if list, failed := s.queryAs(s.args(), "assigned", map[string]any{}); failed != "" || len(list) != 1 || list[0]["pageTitle"] != "A1" {
		t.Errorf("assigned to the owner: %v %s", list, failed)
	}

	// The thread goes with its replies; only the author or a writer deletes
	refused(guest, "docs.comment.delete", root, map[string]any{}, "")
	ok(owner, "docs.comment.delete", root, map[string]any{})
	if s.comment(root) != nil || s.comment(reply) != nil {
		t.Errorf("the thread was not deleted with its reply")
	}
}
