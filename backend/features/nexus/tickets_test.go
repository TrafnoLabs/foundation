package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	"github.com/SgtFlame/foundation/backend/features/authz"
	crmapp "github.com/SgtFlame/foundation/backend/features/crm/app"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/nexus/feedback"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	supportapp "github.com/SgtFlame/foundation/backend/features/support/app"
	"github.com/SgtFlame/foundation/backend/features/tasks"
)

// ticketStack is the CRM stack with the Support desk in tenant 1 (its types,
// commands and roles; its triggers need features this stack has not): Ana is
// its lead and Cy an agent. Dan has no part in it.
type ticketStack struct{ *crmStack }

func newTicketStack(t *testing.T) *ticketStack {
	f := &ticketStack{newCRMStack(t)}
	d, err := supportapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	m := d.Manifest
	keep := []string{}
	for _, c := range m.Commands {
		keep = append(keep, c.Graph)
	}
	own := slices.DeleteFunc(slices.Clone(m.Entities), func(e string) bool { return strings.HasPrefix(e, "forms") || strings.HasPrefix(e, "people") || e == "supSurvey" })
	// what customers are asked once a ticket is solved names a form, and Forms is not here
	d.Parts.Entities = slices.DeleteFunc(d.Parts.Entities, func(e apps.EntityPart) bool { return e.Entity.ID == "supSurvey" })
	for i := range m.Roles {
		m.Roles[i].Actions = slices.DeleteFunc(slices.Clone(m.Roles[i].Actions), func(a string) bool {
			return strings.HasPrefix(a, "entity:forms") || strings.HasPrefix(a, "entity:people") || strings.HasPrefix(a, "entity:supSurvey")
		})
	}
	needs := m.Requires
	needs.OptionalApps = []string{tasks.AppID}
	d.Manifest = apps.Manifest{Requires: needs, ID: m.ID, Name: m.Name, Description: m.Description, Entities: own, Roles: m.Roles, Commands: m.Commands}
	d.Parts.Graphs = slices.DeleteFunc(d.Parts.Graphs, func(g apps.GraphPart) bool { return !slices.Contains(keep, g.ID) })
	crm, err := crmapp.Document()
	if err != nil {
		t.Fatal(err)
	}
	tasker, err := tasks.Document()
	if err != nil {
		t.Fatal(err)
	}
	d.AppParts.Entities = slices.Concat(crm.Parts.Entities, tasker.Parts.Entities)
	d.Primitives = apps.Used(d, apps.DocumentEnvOf(f.reg))
	svc := appimpl.New(appimpl.WithDeps(func() appimpl.Deps {
		return appimpl.Deps{Projections: f.p, DB: f.install.DB, Bus: f.bus, Subscriptions: f.subs, Registry: f.reg}
	}))
	as := features.ServiceArgs{Ctx: t.Context(), Principal: features.ServicePrincipal(1)}
	if resp := svc.Import(appservice.ImportArgs{ServiceArgs: as, Document: d}); resp.Common.Code >= 300 {
		t.Fatalf("importing Support: %+v", resp)
	}
	if res := f.bus.Execute(bus.Request{ServiceArgs: as, ID: "support-install", Type: "app.install", Target: supportapp.AppID, Args: json.RawMessage(`{"version":1}`)}); res.Common.Code >= 300 {
		t.Fatalf("installing Support: %+v", res)
	}
	until(t, "Support running", func() bool {
		_, ok := installs.Running(t.Context(), f.p, 1, supportapp.AppID)
		return ok
	})
	f.role(supportapp.AppID, "supLead", ana)
	f.role(supportapp.AppID, "supAgent", cy)
	return f
}

// role gives a person a role an app of tenant 1 defines.
func (f *ticketStack) role(app, role string, u uint64) {
	f.t.Helper()
	until(f.t, "the role "+role, func() bool {
		roles, _ := f.pol.Roles()
		for id, r := range roles {
			if r.App == app && r.AppRole == role && r.TenantID == 1 {
				_, err := f.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: u, RoleID: id, Resource: "tenant:1"})
				return err == nil
			}
		}
		return false
	})
}

// lines are a ticket's entries as "<kind> <who>: <text>", in order.
func (f *ticketStack) lines(ticket string) []string {
	f.settle()
	var out []string
	for i := 1; i < 50; i++ {
		e := f.service(supportapp.EntityEntry, fmt.Sprintf("%s-m%d", ticket, i))
		if e == nil {
			break
		}
		who := str(e, "author")
		if who == "" || who == "<nil>" {
			who = "u" + str(e, "user")
		}
		out = append(out, str(e, "kind")+" "+who+": "+str(e, "body"))
	}
	return out
}

func (f *ticketStack) conversation(ticket string, want ...string) {
	f.t.Helper()
	defer func() {
		if f.t.Failed() {
			f.t.Logf("the ticket: %q", f.lines(ticket))
		}
	}()
	until(f.t, fmt.Sprintf("the conversation %q", want), func() bool { return slices.Equal(f.lines(ticket), want) })
}

// answers are the messages of a thread in the global space.
func (f *ticketStack) answers(root string) []string {
	_ = f.p.Settle(context.Background(), features.GlobalTenantID, data.Projector)
	res, _ := data.Find(features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipal(features.GlobalTenantID)}, f.data,
		data.Query{Entity: nexus.EntityMessage, Where: map[string]json.RawMessage{"parent": json.RawMessage(`"` + root + `"`)}, Limit: 100})
	var out []string
	for _, r := range res.Records {
		out = append(out, "u"+str(r, "author")+": "+str(r, "text"))
	}
	slices.Sort(out)
	return out
}

func (f *ticketStack) reply(as uint64, ticket, text string) {
	f.t.Helper()
	f.tasks(as, "support.ticket.reply", ticket, map[string]any{"body": text})
}

func (f *ticketStack) delivery(entry string) string {
	d := f.service("supDelivery", "out-"+entry)
	why := str(d, "error")
	if why == "<nil>" {
		why = ""
	}
	return strings.TrimSpace(str(d, "status") + " " + why)
}

// Forge 60d-2: a post in a global space is a ticket of its reader's own
// desk; what the team replies there is posted in its thread, and what is
// said in the thread comes to the ticket, each once, with two processes
// following.
func TestTicketConversation(t *testing.T) {
	f := newTicketStack(t)
	g := func(as uint64, guest bool, id, parent, text string) {
		t.Helper()
		f.there(inGlobal(as, guest), "message.post", id, map[string]any{"channel": "town-general", "parent": parent, "text": text})
	}
	f.post("p1", "I cannot sign in\n\nIt says no.")
	g(bo, true, "p1-more", "p1", "Since this morning.")

	v, fail := f.fb.TicketLook(user(ana), "2", "p1")
	if fail != nil || !v.Support || !v.MayOpen || v.Ticket != nil || v.Title != "I cannot sign in" || v.Poster.Name != "Bo Berg" || v.Poster.Email != "bo@outside.example" || v.SpaceName != "Town square" || !v.Member {
		t.Fatalf("the look: %+v %+v", v, fail)
	}
	made, fail := f.fb.MakeTicket(user(ana), "2", "p1", feedback.OpenTicket{Priority: "high", Mine: true})
	if fail != nil || made.ID != "fb2-p1" || made.Status != "open" {
		t.Fatalf("the ticket: %+v %+v", made, fail)
	}
	r := f.service(supportapp.EntityTicket, made.ID)
	if str(r, "channel") != "chat" || str(r, "priority") != "high" || str(r, "assignee") != fmt.Sprint(ana) || str(r, "requesterName") != "Bo Berg" || !strings.Contains(string(r["source"]), "tenant=2") {
		t.Fatalf("its record: %s", r)
	}
	f.conversation(made.ID, "message Bo Berg: I cannot sign in\n\nIt says no.", "message Bo Berg: Since this morning.")
	until(t, "the chip", func() bool { return f.chip("p1") == "open" })

	// Pressed again it is the same ticket
	if again, fail := f.fb.MakeTicket(user(ana), "2", "p1", feedback.OpenTicket{}); fail != nil || again.ID != made.ID {
		t.Fatalf("again: %+v %+v", again, fail)
	}

	// The desk answers in the thread as the person, once
	f.reply(ana, made.ID, "Try **now**.")
	until(t, "the answer in the thread", func() bool {
		return slices.Equal(f.answers("p1"), []string{"u7: Try **now**.", fmt.Sprintf("u%d: Since this morning.", bo)})
	})
	until(t, "the reply sent", func() bool { return f.delivery(made.ID+"-m3") == "sent" })
	until(t, "the chip in progress", func() bool { return f.chip("p1") == "doing" })

	// The thread comes to the ticket: the one who asked, someone else there
	g(bo, true, "p1-thanks", "p1", "Works, thank you!")
	g(gina, true, "p1-me", "p1", "Same for me.")
	g(ana, false, "p1-ana", "p1", "Good to hear.")
	g(bo, true, "p2-other", "", "Something else")
	want := []string{"message Bo Berg: I cannot sign in\n\nIt says no.", "message Bo Berg: Since this morning.", "reply u7: Try **now**."}
	until(t, "three more on the ticket", func() bool { return len(f.lines(made.ID)) == 6 })
	rest := f.lines(made.ID)
	if !slices.Equal(rest[:3], want) {
		t.Fatalf("the ticket: %q", rest)
	}
	slices.Sort(rest[3:])
	if !slices.Equal(rest[3:], []string{"message Bo Berg: Works, thank you!", "message Someone in chat: Same for me.", "reply u7: Good to hear."}) {
		t.Fatalf("the rest: %q", rest[3:])
	}
	if n := len(f.answers("p1")); n != 5 {
		t.Fatalf("%d messages in the thread", n)
	}

	f.tasks(ana, "support.ticket.update", made.ID, map[string]any{"status": "solved"})
	until(t, "the chip done", func() bool { return f.chip("p1") == "done" })

	// Unlinked, a reply says that it did not go
	if fail := f.fb.Unlink(user(ana), "2", "p1", made.ID); fail != nil {
		t.Fatal(fail.Message)
	}
	until(t, "no chip", func() bool { return f.chip("p1") == "" })
	f.reply(ana, made.ID, "Anything else?")
	until(t, "the reply not sent", func() bool {
		return strings.HasPrefix(f.delivery(made.ID+"-m7"), "failed This ticket is no longer linked")
	})
	if again, fail := f.fb.MakeTicket(user(ana), "2", "p1", feedback.OpenTicket{}); fail != nil || again.ID != made.ID {
		t.Fatalf("linked again: %+v %+v", again, fail)
	}
	f.tasks(ana, "support.delivery.retry", "out-"+made.ID+"-m7", map[string]any{})
	until(t, "the reply sent after all", func() bool { return f.delivery(made.ID+"-m7") == "sent" && len(f.answers("p1")) == 6 })
	if n := len(f.lines(made.ID)); n != 7 {
		t.Fatalf("%d entries: %q", n, f.lines(made.ID))
	}
}

// In a channel of one's own tenant without a space, whoever reads it and
// opens tickets may; an agent who is not in the channel is told to join, and
// a closed ticket is followed by another.
func TestTicketFromChannel(t *testing.T) {
	f := newTicketStack(t)
	f.role(nexus.AppID, "user", dan)
	f.ok(ana, "channel.create", "help", map[string]any{"name": "help"})
	f.ok(dan, "channel.join", "help", map[string]any{})
	f.ok(dan, "message.post", "h1", map[string]any{"channel": "help", "text": "My laptop is broken"})
	f.ok(dan, "message.post", "h2", map[string]any{"channel": "help", "text": "And the screen", "parent": "h1"})
	f.settle()
	if _, fail := f.fb.MakeTicket(user(dan), "", "h1", feedback.OpenTicket{}); fail == nil {
		t.Fatal("Dan opened a ticket")
	} else {
		refusedWith(t, "Dan", fail, "access_denied")
	}
	v, fail := f.fb.TicketLook(user(cy), "", "h1")
	if fail != nil || v.Member || !v.MayOpen || v.Channel != "help" {
		t.Fatalf("Cy's look: %+v %+v", v, fail)
	}
	made, fail := f.fb.MakeTicket(user(cy), "", "h1", feedback.OpenTicket{Subject: "Broken laptop"})
	if fail != nil {
		t.Fatal(fail.Message)
	}
	f.conversation(made.ID, "message User 12: My laptop is broken", "message User 12: And the screen")

	// Cy is not in the channel
	f.reply(cy, made.ID, "On my way.")
	until(t, "the reply refused", func() bool { return f.delivery(made.ID+"-m3") == "failed Join the channel before posting in it" })
	f.ok(cy, "channel.join", "help", map[string]any{})
	f.settle()
	f.tasks(cy, "support.delivery.retry", "out-"+made.ID+"-m3", map[string]any{})
	until(t, "the reply sent", func() bool { return f.delivery(made.ID+"-m3") == "sent" })
	posted := f.find(ana, nexus.EntityMessage, map[string]any{"parent": "h1", "author": fmt.Sprint(cy)})
	if len(posted) != 1 || str(posted[0], "text") != "On my way." || strings.Contains(str(posted[0], "_id"), "fb1") {
		t.Fatalf("Cy's answer: %s", posted)
	}

	// Closed, and written on again
	f.tasks(ana, "support.ticket.update", made.ID, map[string]any{"status": "solved"})
	if res := f.bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: t.Context(), Principal: features.AppPrincipal(1, supportapp.AppID)}, ID: "close", Type: "support.ticket.update", Target: made.ID, Args: json.RawMessage(`{"status":"closed"}`)}); res.Common.Code >= 300 {
		t.Fatalf("closing: %+v", res)
	}
	f.settle()
	f.ok(dan, "message.post", "h3", map[string]any{"channel": "help", "text": "It broke again", "parent": "h1"})
	f.conversation(made.ID+"-2", "message User 12: It broke again")
	next := f.service(supportapp.EntityTicket, made.ID+"-2")
	if str(next, "follows") != made.ID || str(next, "subject") != "Broken laptop" {
		t.Fatalf("the ticket after it: %s", next)
	}
	f.reply(cy, made.ID+"-2", "Again?")
	until(t, "the second answer", func() bool { return f.delivery(made.ID+"-2-m2") == "sent" })
	f.ok(dan, "message.post", "h4", map[string]any{"channel": "help", "text": "Yes", "parent": "h1"})
	f.conversation(made.ID+"-2", "message User 12: It broke again", "reply u"+fmt.Sprint(cy)+": Again?", "message User 12: Yes")

}

// Forge 60e-4: a reply's files are posted with it, in the tenant of the
// conversation, and a reply one of whose files a message cannot take is not
// posted without it. A note's files stay on the ticket.
func TestTicketReplyFiles(t *testing.T) {
	f := newTicketStack(t)
	f.post("p1", "How do I set it up?")
	made, fail := f.fb.MakeTicket(user(ana), "2", "p1", feedback.OpenTicket{Mine: true})
	if fail != nil {
		t.Fatalf("the ticket: %+v", fail)
	}
	up := func(name, content string) records.FileRef {
		t.Helper()
		ref, err := data.Upload(user(ana), f.data, supportapp.EntityEntry, name, "application/octet-stream", strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	guide := up("Guide.pdf", "%PDF-1.4\nthe guide\n%%EOF\n")
	f.tasks(ana, "support.ticket.reply", made.ID, map[string]any{"body": "The guide says how.", "files": []any{guide}})
	until(t, "the reply sent", func() bool { return f.delivery(made.ID+"-m2") == "sent" })
	res, _ := data.Find(features.ServiceArgs{Ctx: t.Context(), Principal: features.ServicePrincipal(features.GlobalTenantID)}, f.data,
		data.Query{Entity: nexus.EntityMessage, Where: map[string]json.RawMessage{"parent": json.RawMessage(`"p1"`)}, Limit: 10})
	var posted []records.FileRef
	if len(res.Records) == 1 {
		_ = json.Unmarshal(res.Records[0]["files"], &posted)
	}
	if len(posted) != 1 || posted[0].ID == guide.ID || posted[0].Name != "Guide.pdf" || posted[0].ContentType != "application/pdf" {
		t.Fatalf("the message: %v", res.Records)
	}
	content, _, ok, err := recordsfiles.New(f.srv.JS()).Open(t.Context(), features.GlobalTenantID, posted[0].ID)
	if err != nil || !ok {
		t.Fatalf("its file: %v %v", ok, err)
	}
	content.Close()

	f.tasks(ana, "support.ticket.reply", made.ID, map[string]any{"body": "And the tool.", "files": []any{up("tool.exe", "MZ\x00\x01")}})
	until(t, "the reply not sent", func() bool {
		return strings.HasPrefix(f.delivery(made.ID+"-m3"), "failed tool.exe cannot be attached")
	})
	f.tasks(ana, "support.ticket.note", made.ID, map[string]any{"body": "Their contract.", "files": []any{up("Contract.pdf", "%PDF-1.4\n%%EOF\n")}})
	if n := len(f.answers("p1")); n != 1 {
		t.Fatalf("%d messages in the thread", n)
	}
	many := make([]any, 11)
	for i := range many {
		many[i] = guide
	}
	if res := f.bus.Execute(bus.Request{ServiceArgs: user(ana), ID: "many", Type: "support.ticket.note", Target: made.ID, Args: mustJSON(map[string]any{"body": "x", "files": many})}); len(res.Problems) == 0 || !strings.Contains(res.Problems[0].Message, "at most 10 files") {
		t.Fatalf("eleven files: %+v", res)
	}
}
