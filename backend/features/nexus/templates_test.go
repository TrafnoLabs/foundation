package nexus_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Forge 68f-2: the support and training templates, audiences given up
// front, and a support space's triage channel kept to its moderators.
func TestSupportAndTrainingSpaces(t *testing.T) {
	s := newStack(t)
	s.refused(ana, "space.create", "bad", map[string]any{"name": "Bad", "template": "support", "audiences": []any{map[string]any{"who": "everyone", "role": "viewer"}}}, "an audience is {who, role}")
	s.ok(ana, "space.create", "sup", map[string]any{"name": "Support", "template": "support",
		"audiences": []any{map[string]any{"who": "members", "role": "viewer"}}})
	s.ok(ana, "space.create", "trn", map[string]any{"name": "Training", "template": "training"})

	sp := s.get(ana, nexus.EntitySpace, "sup")
	if str(sp, "audiences") != "[map[role:viewer who:members]]" {
		t.Fatalf("the support space's audiences: %v", sp["audiences"])
	}
	for id, style := range map[string]string{"sup-questions": "forum", "sup-announcements": "posts", "sup-triage": "chat", "trn-announcements": "posts", "trn-lessons": "posts", "trn-questions": "forum"} {
		c := s.get(ana, nexus.EntityChannel, id)
		if c == nil || str(c, "style") != style {
			t.Fatalf("channel %s: %v", id, c)
		}
	}
	tri := s.get(ana, nexus.EntityChannel, "sup-triage")
	if str(tri, "private") != "true" || str(tri, "moderators") != "true" {
		t.Fatalf("triage: %v", tri)
	}
	if str(s.get(ana, nexus.EntityChannel, "trn-lessons"), "announcements") != "true" {
		t.Fatal("lessons are posted by the trainers only")
	}
	if s.get(ana, nexus.EntityMember, "sup-triage-"+fmt.Sprint(ana)) == nil {
		t.Fatal("the owner is not in triage")
	}

	// A moderator joins triage; a writer leaves it
	s.ok(ana, "space.addMember", "sup", map[string]any{"user": fmt.Sprint(cy), "role": "moderator"})
	s.ok(ana, "space.addMember", "sup", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	until(t, "Cy in triage", func() bool {
		return s.get(ana, nexus.EntityMember, fmt.Sprintf("sup-triage-%d", cy)) != nil && authz.HasRole(t.Context(), user(cy).Principal, "member", "sup-triage")
	})
	if s.get(ana, nexus.EntityMember, fmt.Sprintf("sup-triage-%d", bo)) != nil {
		t.Fatal("a writer was put in triage")
	}
	s.ok(ana, "space.setRole", "sup", map[string]any{"user": fmt.Sprint(bo), "role": "moderator"})
	until(t, "Bo raised into triage", func() bool { return s.get(ana, nexus.EntityMember, fmt.Sprintf("sup-triage-%d", bo)) != nil })
	s.ok(ana, "space.setRole", "sup", map[string]any{"user": fmt.Sprint(cy), "role": "writer"})
	until(t, "Cy out of triage", func() bool {
		return s.get(ana, nexus.EntityMember, fmt.Sprintf("sup-triage-%d", cy)) == nil && !authz.HasRole(t.Context(), user(cy).Principal, "member", "sup-triage")
	})
	s.ok(ana, "space.removeMember", "sup", map[string]any{"user": fmt.Sprint(bo)})
	until(t, "Bo gone from triage", func() bool { return s.get(ana, nexus.EntityMember, fmt.Sprintf("sup-triage-%d", bo)) == nil })
}

// Forge 68f-2: New space reads the tenant's roles from nexus.access
// without a space.
func TestAccessWithoutASpace(t *testing.T) {
	s := newStack(t)
	until(t, "the roles", func() bool {
		a := s.query(ana, "access", map[string]any{})
		return a["found"] == false && fmt.Sprint(a["members"]) == "3" && a["roles"] != nil
	})
}

// Forge 68f-2: a channel without a document shows its space's with orSpace.
func TestChannelShowsItsSpacesDocument(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "space.create", "sd", map[string]any{"name": "Docs", "template": "support"})
	until(t, "the fallback", func() bool {
		d := s.query(ana, "doc", map[string]any{"channel": "sd-announcements", "orSpace": true})
		return d["kind"] == "space" && d["id"] == "sd" && d["empty"] == false
	})
	if d := s.query(ana, "doc", map[string]any{"channel": "sd-announcements"}); d["kind"] != "channel" || d["empty"] != true {
		t.Fatalf("without orSpace: %v", d)
	}
	if d := s.query(ana, "doc", map[string]any{"channel": "sd-questions", "orSpace": true}); d["kind"] != "channel" || d["forum"] != true {
		t.Fatalf("a forum keeps its blurb: %v", d)
	}
}

// Forge 170j-5: the academy template makes a lessons channel, a questions
// forum and a webinars channel, under a welcome document of its own.
func TestAcademySpace(t *testing.T) {
	s := newStack(t)
	s.ok(ana, "space.create", "acd", map[string]any{"name": "Learn", "template": "academy"})
	for id, style := range map[string]string{"acd-lessons": "lessons", "acd-questions": "forum", "acd-webinars": "posts"} {
		c := s.get(ana, nexus.EntityChannel, id)
		if c == nil || str(c, "style") != style {
			t.Fatalf("channel %s: %v", id, c)
		}
	}
	if str(s.get(ana, nexus.EntityChannel, "acd-webinars"), "announcements") != "true" {
		t.Fatal("webinars are posted by the moderators only")
	}
	if sp := s.get(ana, nexus.EntitySpace, "acd"); !strings.Contains(str(sp, "docText"), "Start with the first lesson") {
		t.Fatalf("the academy's document: %v", sp["docText"])
	}
	// a lesson goes straight into its lessons channel
	until(t, "Ana moderates the academy", func() bool {
		return authz.HasRole(t.Context(), user(ana).Principal, "spaceModerator", "acd")
	})
	s.ok(ana, "lessonSection.add", "acd-s1", map[string]any{"channel": "acd-lessons", "title": "Start here"})
	s.ok(ana, "lesson.add", "acd-l1", map[string]any{"channel": "acd-lessons", "section": "acd-s1", "title": "Create a lesson"})
	// an unknown template is still refused
	s.refused(ana, "space.create", "bad", map[string]any{"name": "Bad", "template": "nope"}, "there is no template nope")
}

// Forge 81n-3: a space for authors: its channels, who says what it is,
// what its people are offered, and a few words of one's own.
func TestAuthorsSpace(t *testing.T) {
	s := newStack(t)
	s.contributeMine(nil)
	one := s.fileServer(nexusfiles.Settings{}, time.Now)
	data.GuardFiles("nexus", nexusfiles.Guard{Deps: func() nexusfiles.Deps { return one.d }})
	t.Cleanup(func() { data.GuardFiles("nexus", nil) })
	const book = "PK\x03\x04\x14\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x14\x00\x00\x00\x14\x00\x00\x00\x08\x00\x00\x00mimetypeapplication/epub+zip"

	s.ok(ana, "space.create", "au", map[string]any{"name": "Authors", "template": "authors"})
	for id, style := range map[string]string{"au-new-chapters": "posts", "au-books": "posts", "au-ask-a-reader": "forum", "au-craft": "forum"} {
		if c := s.get(ana, nexus.EntityChannel, id); c == nil || str(c, "style") != style {
			t.Fatalf("channel %s: %v", id, c)
		}
	}
	sp := s.get(ana, nexus.EntitySpace, "au")
	if str(sp, "authors") != "true" || str(sp, "markAdult") != "true" || !strings.HasPrefix(str(sp, "writeLink"), "https://") || !strings.Contains(str(sp, "docText"), "Reading is free") {
		t.Fatalf("the space: %v", sp)
	}
	s.ok(ana, "space.addMember", "au", map[string]any{"user": fmt.Sprint(bo), "role": "writer"})
	until(t, "Bo in books", func() bool { return s.get(ana, nexus.EntityMember, fmt.Sprintf("au-books-%d", bo)) != nil })

	// both lists of spaces offer writing
	row := func(u uint64) string {
		for _, x := range s.query(u, "channels", map[string]any{})["spaces"].([]any) {
			if r := x.(map[string]any); r["id"] == "au" {
				return fmt.Sprint(r["authors"], " ", r["write"], " ", r["markAdult"])
			}
		}
		return ""
	}
	list := s.mine(bo)
	mine := func() string {
		for _, x := range list.get().Spaces {
			if x.ID == "au" {
				return fmt.Sprint(x.Authors, " ", x.Write, " ", x.MarkAdult)
			}
		}
		return ""
	}
	want := "true https://www.trafnoai.com/pricing/ true"
	until(t, "nexus.channels tells of it", func() bool { return row(bo) == want })
	until(t, "nexus.mine tells of it", func() bool { return mine() == want })

	// books come from the writing app: no file, by an upload or a message
	one.refused(bo, "au-books", "mine.epub", book, 403, "share them from the writing app")
	one.must(bo, "au-books", "cover.png", pngHead)
	s.ok(ana, "channel.create", "side", map[string]any{"name": "side"})
	s.ok(bo, "channel.join", "side", nil)
	s.settle()
	one.must(bo, "side", "mine.epub", book)
	s.ok(ana, "space.setAuthors", "au", map[string]any{"authors": false})
	s.settle()
	ref := one.must(bo, "au-books", "mine.epub", book)
	s.ok(ana, "space.setAuthors", "au", map[string]any{"authors": true})
	s.settle()
	s.refused(bo, "message.post", "e1", map[string]any{"channel": "au-books", "text": "x", "subject": "x", "files": []any{ref}}, "share them from the writing app")

	// what it is for authors is its owner's and moderators' to say
	s.refused(bo, "space.setAuthors", "au", map[string]any{"authors": false}, "does not let you")
	s.refused(ana, "space.setAuthors", "au", map[string]any{"writeLink": "javascript:alert(1)"}, "starts with https://")
	s.refused(ana, "space.setAuthors", "au", map[string]any{}, "say what changes")
	s.ok(ana, "space.setRole", "au", map[string]any{"user": fmt.Sprint(bo), "role": "moderator"})
	s.ok(bo, "space.setAuthors", "au", map[string]any{"writeLink": "", "markAdult": false})
	if sp := s.get(ana, nexus.EntitySpace, "au"); str(sp, "authors") != "true" || str(sp, "markAdult") != "false" || str(sp, "writeLink") != "" {
		t.Errorf("after Bo's change: %v", sp)
	}

	// a few words, on one's own page alone
	page := func() map[string]any {
		return s.query(ana, "author", map[string]any{"id": fmt.Sprintf("au-%d", bo)})
	}
	s.ok(bo, "author.setAbout", "au", map[string]any{"about": " I write about the sea. "})
	until(t, "Bo's page", func() bool { p := page(); return p["found"] == true && p["about"] == "I write about the sea." })
	if p := page(); p["me"] != false || p["user"] != fmt.Sprint(bo) || p["spaceName"] != "Authors" || len(p["books"].([]any)) != 0 {
		t.Errorf("Bo's page: %v", p)
	}
	s.refused(bo, "author.setAbout", "au", map[string]any{"about": strings.Repeat("x", 601)}, "at most 600")
	s.refused(cy, "author.setAbout", "au", map[string]any{"about": "hello"}, "")
	if p := s.query(ana, "author", map[string]any{"id": fmt.Sprintf("au-%d", cy)}); p["found"] != false {
		t.Errorf("a page of somebody not in the space: %v", p)
	}
}
