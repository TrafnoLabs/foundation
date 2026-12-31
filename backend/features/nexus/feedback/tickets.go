package feedback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	crmapp "github.com/SgtFlame/foundation/backend/features/crm/app"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	nexusfiles "github.com/SgtFlame/foundation/backend/features/nexus/files"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	supportapp "github.com/SgtFlame/foundation/backend/features/support/app"
)

// A message that is a support ticket (forge 60d-2, documentation/Nexus.md):
// one of a channel, in any tenant its maker reads it in, becomes a ticket of
// their own tenant's support desk, made as them, and its thread is the
// ticket's conversation from then on. What the team replies on the ticket is
// posted there as whoever wrote it, by what they may do in that channel, and
// what is said there comes to the ticket: a reply when its author may change
// the ticket, else the customer's words. A message is one ticket of a
// tenant.

const (
	entityDelivery = "supDelivery"
	// sourceKind is the source of a ticket whose conversation is a thread
	sourceKind = "nexus"
	channelOf  = "chat"
)

// Ticket is a support ticket as the panel shows it.
type Ticket struct {
	ID     string `json:"id"`
	Ref    string `json:"ref"`
	Title  string `json:"title"`
	Status string `json:"status"` // open, doing, done or closed

	rev uint64
}

// TicketView is what the ticket panel shows.
type TicketView struct {
	// Support is false when the caller's tenant does not have Support
	Support bool `json:"support"`
	MayOpen bool `json:"mayOpen"`
	// Member is false for one who is not in the channel, who would have to
	// join it before a reply of theirs can be posted there
	Member    bool    `json:"member"`
	SpaceName string  `json:"spaceName"`
	Channel   string  `json:"channel"`
	Title     string  `json:"title"`
	Excerpt   string  `json:"excerpt"`
	Poster    Poster  `json:"poster"`
	Teams     []Ref   `json:"teams"`
	Ticket    *Ticket `json:"ticket"`
}

// OpenTicket is what MakeTicket opens.
type OpenTicket struct {
	Subject  string `json:"subject"` // the post's title when empty
	Team     string `json:"team"`
	Priority string `json:"priority"`
	// Mine gives it to the caller
	Mine bool `json:"mine"`
}

func (d Deps) hasSupport(args features.ServiceArgs) bool {
	_, ok := installs.Running(args.Context(), d.Records.Projections, args.Principal.TenantID, supportapp.AppID)
	return ok
}

func service(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
}

func app(ctx context.Context, tenant uint64, id string) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, id)}
}

// thread is the message whose thread the post's conversation is in.
func (p Post) thread() string {
	if parent := str(p.record["parent"]); parent != "" {
		return parent
	}
	return p.ID
}

// ticketOf shapes a ticket's record, its status as the post's readers see
// it.
func ticketOf(r data.Record) Ticket {
	t := Ticket{ID: str(r[data.MetaID]), Ref: "#" + str(r["number"]), Title: str(r["subject"]), Status: "open", rev: r.Seq()}
	switch str(r["status"]) {
	case "pending", "hold":
		t.Status = "doing"
	case "solved", "closed":
		t.Status = "done"
	}
	return t
}

// links are the tickets of a tenant a post is linked to, the newest first.
func (d Deps) ticketLinks(args features.ServiceArgs, where map[string]any) []data.Record {
	where["itemEntity"] = supportapp.EntityTicket
	found := d.find(args, nexus.EntityFeedback, where)
	slices.SortFunc(found, func(a, b data.Record) int { return strings.Compare(str(b["at"]), str(a["at"])) })
	return found
}

// asker is the post's author as the ticket names them. Their address is
// read only for one who may add people to the CRM (forge 68n-2).
func (d Deps) asker(args features.ServiceArgs, post Post) Poster {
	who, _ := d.poster(args, post)
	for _, action := range []string{"read", "create"} {
		if !authz.Check(args.Context(), args.Principal, "record."+action, records.Resource(args.Principal, crmapp.EntityContact)).Allowed {
			who.Email = ""
		}
	}
	return who
}

// TicketLook is what the ticket panel shows for a post.
func (d Deps) TicketLook(args features.ServiceArgs, tenant, message string) (TicketView, *features.ServiceResponse) {
	post, fail := d.ticketPost(args, tenant, message)
	if fail != nil {
		return TicketView{}, fail
	}
	there := as(post.in, features.ServicePrincipal(post.Tenant))
	v := TicketView{Title: post.Title, Excerpt: excerpt(post), Teams: []Ref{}}
	if ch, _, _ := data.Get(there, d.Records, nexus.EntityChannel, post.Channel); len(ch) > 0 {
		v.Channel = str(ch["name"])
	}
	if post.Space != "" {
		v.SpaceName = d.spaceName(post)
	}
	m, _, _ := data.Get(there, d.Records, nexus.EntityMember, post.Channel+"-"+id(args.Principal.UserID))
	v.Member = len(m) > 0
	if v.Support = d.hasSupport(args); !v.Support {
		return v, nil
	}
	if v.MayOpen = d.may(args, "create", supportapp.EntityTicket, data.Record{}); v.MayOpen {
		v.Poster = d.asker(args, post)
	}
	if authz.Check(args.Context(), args.Principal, "record.read", records.Resource(args.Principal, supportapp.EntityTeam)).Allowed {
		for _, r := range d.find(args, supportapp.EntityTeam, map[string]any{}) {
			v.Teams = append(v.Teams, Ref{ID: str(r[data.MetaID]), Name: str(r["name"])})
		}
		slices.SortFunc(v.Teams, func(a, b Ref) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	for _, l := range d.ticketLinks(there, map[string]any{"message": message, "itemTenant": id(args.Principal.TenantID)}) {
		t := Ticket{ID: str(l["item"]), Ref: str(l["ref"]), Title: post.Title, Status: str(l["status"])}
		if r := d.read(args, supportapp.EntityTicket, t.ID); r != nil {
			t = ticketOf(r)
		}
		v.Ticket = &t
		break
	}
	return v, nil
}

// ticketID is the id of the nth ticket a message becomes in a tenant, made
// from the message so a retry finds the one made before it.
func ticketID(tenant uint64, message string, n int) string {
	return taskID(Post{Tenant: tenant, ID: message}, n)
}

// free is the id the message's next ticket takes: the last one it became
// when that is not closed, given with its record, else a new one following
// it.
func (d Deps) free(ctx context.Context, own, tenant uint64, message string) (item string, there data.Record, follows string, err error) {
	for n := range 50 {
		item = ticketID(tenant, message, n)
		r, _, err := data.Get(service(ctx, own), d.Records, supportapp.EntityTicket, item)
		if err != nil {
			return "", nil, "", err
		}
		if len(r) == 0 {
			return item, nil, follows, nil
		}
		if str(r["status"]) != "closed" {
			return item, r, "", nil
		}
		follows = item
	}
	return "", nil, "", log.Code("too_many").Errorf("message %s became too many tickets", message)
}

// MakeTicket opens a ticket for the post as the caller, and makes the
// post's thread its conversation, with what was said there since. One made
// before and not linked, or unlinked since, is linked again.
func (d Deps) MakeTicket(args features.ServiceArgs, tenant, message string, o OpenTicket) (Ticket, *features.ServiceResponse) {
	post, fail := d.ticketPost(args, tenant, message)
	if fail != nil {
		return Ticket{}, fail
	}
	if !d.hasSupport(args) {
		return Ticket{}, refuse(args, http.StatusConflict, "no_support", "install Support first")
	}
	if !d.may(args, "create", supportapp.EntityTicket, data.Record{}) {
		return Ticket{}, refuse(args, http.StatusForbidden, "access_denied", "your role in Support does not open tickets")
	}
	ctx, own := args.Context(), args.Principal.TenantID
	d.settle(ctx, own)
	item, made, follows, err := d.free(ctx, own, post.Tenant, post.ID)
	if err != nil {
		return Ticket{}, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if made == nil {
		if o.Subject = strings.TrimSpace(o.Subject); o.Subject == "" {
			o.Subject = post.Title
		}
		who := d.asker(args, post)
		a := map[string]any{"subject": o.Subject, "body": said(post.record), "name": nameOf(who), "email": who.Email, "channel": channelOf,
			"priority": o.Priority, "team": o.Team, "follows": follows, "source": source(post.Tenant, post.Channel, post.ID, post.Title)}
		if o.Priority == "" {
			delete(a, "priority")
		}
		if o.Mine {
			a["assignee"] = id(args.Principal.UserID)
		}
		fail := d.send(args, "support.ticket.open", item, a)
		d.settle(ctx, own)
		if made, _, err = data.Get(service(ctx, own), d.Records, supportapp.EntityTicket, item); err != nil {
			return Ticket{}, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		if len(made) == 0 { // else someone else pressed at the same moment: it is one ticket
			if fail == nil {
				fail = refuse(args, http.StatusServiceUnavailable, "not_ready", "the ticket is still being made; look again in a moment")
			}
			return Ticket{}, fail
		}
	}
	t := ticketOf(made)
	if fail := d.linkTicket(ctx, own, post.Tenant, post.Channel, post.Space, post.ID, post.thread(), post.Title, id(args.Principal.UserID), t); fail != nil {
		return Ticket{}, fail
	}
	if err := d.SyncTicket(ctx, own, t.ID, 0); err != nil {
		log.Warn(ctx, "cannot read a ticket again after linking it: %v", err) // the follower does too
	}
	// What was said before it was a ticket, and while it was being made
	for _, r := range d.thread(ctx, post.Tenant, post.thread()) {
		if err := d.heard(ctx, post.Tenant, r, own); err != nil {
			log.Warn(ctx, "cannot take what was said before a ticket: %v", err)
			break
		}
	}
	return t, nil
}

func source(tenant uint64, channel, message, title string) map[string]any {
	return map[string]any{"link": Post{Tenant: tenant, Channel: channel, ID: message}.Link(), "title": title, "kind": sourceKind}
}

func nameOf(who Poster) string {
	if who.Name != "" {
		return who.Name
	}
	return "Someone in chat"
}

func (d Deps) linkTicket(ctx context.Context, own, tenant uint64, channel, space, message, thread, title, by string, t Ticket) *features.ServiceResponse {
	if fail := d.send(app(ctx, tenant, nexus.AppID), "nexus.feedback.link", message, map[string]any{
		"itemTenant": id(own), "itemEntity": supportapp.EntityTicket, "item": t.ID, "title": title, "ref": t.Ref, "status": t.Status, "rev": t.rev,
		"channel": channel, "space": space, "thread": thread, "by": by}); fail != nil {
		return fail
	}
	d.settle(ctx, tenant)
	return nil
}

// thread are the messages of a thread, the oldest first.
func (d Deps) thread(ctx context.Context, tenant uint64, root string) []data.Record {
	found := d.find(service(ctx, tenant), nexus.EntityMessage, map[string]any{"parent": root})
	slices.SortStableFunc(found, func(a, b data.Record) int { return when(a).Compare(when(b)) })
	return found
}

func when(r data.Record) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, str(r[data.MetaCreatedAt]))
	return t
}

// said is a message's words for a ticket, its files by name: they stay in
// the conversation.
func said(r data.Record) string {
	out := strings.TrimSpace(str(r["text"]))
	if body := strings.TrimSpace(str(r["bodyText"])); body != "" {
		out = body
	}
	for _, field := range []string{"files", "outsideFiles"} {
		var files []struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(r[field], &files)
		for _, f := range files {
			out += "\n\n📎 " + markdownMarks.ReplaceAllString(f.Name, `\$0`)
		}
	}
	if out = strings.TrimSpace(out); out == "" {
		return "(a message without words)"
	}
	return out
}

// writer is the account a message was written by: its author's, or the one
// an outside author's is linked to; 0 for none.
func writer(r data.Record) uint64 {
	u, _ := strconv.ParseUint(str(r["author"]), 10, 64)
	if u == 0 {
		u, _ = strconv.ParseUint(str(r["linkedUser"]), 10, 64)
	}
	return u
}

// deliveryKey names a message to the desk, so it is taken in once.
func deliveryKey(tenant uint64, message string) string { return "nx" + id(tenant) + "-" + message }

// postedID is the id of the message a reply on a ticket is posted as, made
// from the reply so a retry posts nothing twice. It tells the thread's
// readers neither the tenant nor the ticket.
func postedID(own uint64, entry string) string {
	h := sha256.Sum256([]byte(id(own) + "/" + entry))
	return "tk" + hex.EncodeToString(h[:12])
}

// Heard takes what was said in a thread to the tickets whose conversation
// it is.
func (d Deps) Heard(ctx context.Context, tenant uint64, message string) error {
	d.settle(ctx, tenant)
	r, _, err := data.Get(service(ctx, tenant), d.Records, nexus.EntityMessage, message)
	if err != nil {
		return err
	}
	return d.heard(ctx, tenant, r, 0)
}

// heard is Heard for a message read, for the tickets of one tenant when only
// is given.
func (d Deps) heard(ctx context.Context, tenant uint64, r data.Record, only uint64) error {
	root := str(r["parent"])
	if len(r) == 0 || root == "" || str(r["agent"]) != "" || flag(r["deleted"]) || flag(r["draft"]) || flag(r["proposed"]) || flag(r["copied"]) || (len(r["notice"]) > 0 && string(r["notice"]) != "null") {
		return nil
	}
	if writer(r) == 0 && str(r["outsideAuthor"]) == "" {
		return nil // an app's own words, such as a lesson's
	}
	done := map[string]bool{}
	for _, l := range d.ticketLinks(service(ctx, tenant), map[string]any{"thread": root}) {
		own, _ := strconv.ParseUint(str(l["itemTenant"]), 10, 64)
		if own == 0 || done[str(l["itemTenant"])] || only != 0 && own != only {
			continue // the newest ticket of each tenant has the conversation
		}
		done[str(l["itemTenant"])] = true
		first, _, err := data.Get(service(ctx, tenant), d.Records, nexus.EntityMessage, str(l["message"]))
		if err != nil {
			return err
		}
		if str(r[data.MetaID]) == str(l["message"]) || len(first) > 0 && str(first["parent"]) != "" && !when(r).After(when(first)) {
			continue // the ticket's own message, or one before it in the thread
		}
		if err := d.take(ctx, own, tenant, l, first, r); err != nil {
			return err
		}
	}
	return nil
}

// take puts one message of a ticket's conversation on it.
func (d Deps) take(ctx context.Context, own, tenant uint64, link, first, r data.Record) error {
	message := str(r[data.MetaID])
	d.settle(ctx, own)
	for _, out := range d.find(service(ctx, own), entityDelivery, map[string]any{"ref": message}) {
		if str(out["direction"]) == "out" {
			return nil // a reply written on a ticket, which is where it came from
		}
	}
	item := str(link["item"])
	ticket, _, err := data.Get(service(ctx, own), d.Records, supportapp.EntityTicket, item)
	if err != nil {
		return err
	}
	if len(ticket) == 0 {
		return nil
	}
	support := app(ctx, own, supportapp.AppID)
	who := writer(r)
	asked := who != 0 && who == writer(first) || who == 0 && str(r["outsideAuthor"]) == str(first["outsideAuthor"])
	carried := map[string]any{"key": deliveryKey(tenant, message), "channel": channelOf, "ref": message}
	a := map[string]any{"body": said(r), "delivery": carried}
	command := "support.ticket.receive"
	if member := (features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: who, TenantID: own}}); !asked && who != 0 &&
		d.may(member, "update", supportapp.EntityTicket, ticket) {
		command, a["by"] = "support.ticket.reply", id(who)
	} else if !asked {
		name := str(r["authorName"])
		if name == "" && d.Person != nil {
			_, name = d.Person(ctx, who)
		}
		a["name"] = nameOf(Poster{Name: name})
	}
	code, err := d.tellDesk(support, command, item, a)
	if err != nil || code != "ticket_closed" {
		return err
	}
	return d.follow(ctx, own, tenant, link, ticket, r, a, carried)
}

// follow opens the ticket that follows a closed one whose conversation goes
// on, with what was said, and gives it the conversation.
func (d Deps) follow(ctx context.Context, own, tenant uint64, link, closed, r data.Record, a, carried map[string]any) error {
	if a["by"] != nil {
		return nil // the team's last word on what is finished needs no new ticket
	}
	message := str(link["message"])
	item, made, follows, err := d.free(ctx, own, tenant, message)
	if err != nil {
		return err
	}
	if made == nil {
		values := map[string]any{"subject": str(closed["subject"]), "body": a["body"], "name": str(closed["requesterName"]), "email": str(closed["requesterEmail"]),
			"channel": channelOf, "team": str(closed["team"]), "follows": follows, "delivery": carried,
			"source": source(tenant, str(link["channel"]), message, str(link["title"]))}
		if _, err := d.tellDesk(app(ctx, own, supportapp.AppID), "support.ticket.open", item, values); err != nil {
			return err
		}
		d.settle(ctx, own)
		if made, _, err = data.Get(service(ctx, own), d.Records, supportapp.EntityTicket, item); err != nil {
			return err
		}
		if len(made) == 0 {
			return nil // refused, and said so in the log
		}
	}
	if fail := d.linkTicket(ctx, own, tenant, str(link["channel"]), str(link["space"]), message, str(link["thread"]), str(link["title"]), str(link["by"]), ticketOf(made)); fail != nil {
		return log.Code("feedback_not_kept").Errorf("cannot link a ticket that follows another: %s", fail.Message)
	}
	return nil
}

// tellDesk sends one of the desk's commands: the code of a refusal that is
// final, or the error of anything to try again.
func (d Deps) tellDesk(args features.ServiceArgs, command, target string, a any) (string, error) {
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: args, ID: "feedback-" + id(features.NewTSID()), Type: command, Target: target, Args: raw(a)})
	if res.Common.Code < 300 {
		return "", nil
	}
	code, why := string(res.Common.ErrorCode), res.Common.Message
	if len(res.Problems) > 0 {
		why = res.Problems[0].Message
		if res.Problems[0].Code != "" {
			code = res.Problems[0].Code
		}
	}
	if code == "already_received" || code == "ticket_closed" {
		return code, nil
	}
	if res.Common.Code >= 500 || res.Common.Code == http.StatusConflict || res.Common.Code == http.StatusTooManyRequests {
		return "", log.Code("ticket_not_told").Errorf("%s %s: %s", command, target, why)
	}
	log.Warn(args.Context(), "%s %s was refused: %s", command, target, why)
	return code, nil
}

// Replied puts a reply the team wrote on a ticket of a conversation on its
// way there.
func (d Deps) Replied(ctx context.Context, own uint64, entry string) error {
	d.settle(ctx, own)
	e, _, err := data.Get(service(ctx, own), d.Records, supportapp.EntityEntry, entry)
	if err != nil || str(e["kind"]) != "reply" {
		return err
	}
	ticket, err := d.conversation(ctx, own, str(e["ticket"]))
	if err != nil || ticket == nil {
		return err
	}
	if len(d.find(service(ctx, own), entityDelivery, map[string]any{"entry": entry})) > 0 {
		return nil // it came from the conversation, or is on its way there
	}
	_, err = d.tellDesk(app(ctx, own, supportapp.AppID), "support.delivery.set", "out-"+entry, map[string]any{
		"ticket": str(e["ticket"]), "status": "sending", "channel": channelOf, "ref": postedID(own, entry)})
	return err
}

// conversation is a ticket whose conversation is a thread, or nil.
func (d Deps) conversation(ctx context.Context, own uint64, item string) (data.Record, error) {
	r, _, err := data.Get(service(ctx, own), d.Records, supportapp.EntityTicket, item)
	if err != nil || len(r) == 0 {
		return nil, err
	}
	var s struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(r["source"], &s)
	if str(r["channel"]) != channelOf || s.Kind != sourceKind {
		return nil, nil
	}
	return r, nil
}

// Carry posts a reply that is on its way in its ticket's conversation, as
// the person who wrote it, and keeps on the ticket that it was, or why not.
func (d Deps) Carry(ctx context.Context, own uint64, delivery string) error {
	d.settle(ctx, own)
	svc := service(ctx, own)
	r, _, err := data.Get(svc, d.Records, entityDelivery, delivery)
	if err != nil || str(r["direction"]) != "out" || str(r["status"]) != "sending" || str(r["channel"]) != channelOf {
		return err
	}
	ticket, err := d.conversation(ctx, own, str(r["ticket"]))
	if err != nil || ticket == nil {
		return err
	}
	e, _, err := data.Get(svc, d.Records, supportapp.EntityEntry, str(r["entry"]))
	if err != nil || len(e) == 0 {
		return err
	}
	why, err := d.say(ctx, own, ticket, e)
	if err != nil {
		return err
	}
	a := map[string]any{"status": "sent", "ref": postedID(own, str(r["entry"]))}
	if why != "" {
		a["status"], a["error"] = "failed", why
	}
	_, err = d.tellDesk(app(ctx, own, supportapp.AppID), "support.delivery.set", delivery, a)
	return err
}

// say posts a reply in the conversation: why it cannot be, or an error to
// try again.
func (d Deps) say(ctx context.Context, own uint64, ticket, e data.Record) (string, error) {
	user, _ := strconv.ParseUint(str(e["user"]), 10, 64)
	if user == 0 {
		return "Only a person's reply is posted in a conversation", nil
	}
	for _, in := range []uint64{own, features.GlobalTenantID} {
		for _, l := range d.ticketLinks(service(ctx, in), map[string]any{"item": str(ticket[data.MetaID])}) {
			if str(l["itemTenant"]) != id(own) {
				continue
			}
			args := features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: own}}
			name := ""
			if in != own {
				name = id(in)
			}
			there, fail := d.Member(args, name)
			if fail != nil {
				return "Join the channel this was asked in, then try again", nil
			}
			files, why, err := d.attach(there, own, str(l["channel"]), e)
			if err != nil || why != "" {
				return why, err
			}
			post := map[string]any{"channel": str(l["channel"]), "parent": str(l["thread"]), "text": str(e["body"])}
			if len(files) > 0 {
				post["files"] = files
			}
			res := d.Records.Bus.Execute(bus.Request{ServiceArgs: there, ID: "ticket-" + id(features.NewTSID()), Type: "nexus.message.post",
				Target: postedID(own, str(e[data.MetaID])), Args: raw(post)})
			why = res.Common.Message
			if len(res.Problems) > 0 {
				why = res.Problems[0].Message
			}
			switch {
			case res.Common.Code < 300:
				return "", nil
			case res.Common.Code >= 500 || res.Common.Code == http.StatusTooManyRequests:
				return "", log.Code("reply_not_posted").Errorf("cannot post a ticket's reply: %s", why)
			}
			return sentence(why), nil
		}
	}
	return "This ticket is no longer linked to its conversation: make the message a ticket again to link them", nil
}

// attach copies a reply's files into the channel its message is posted in,
// as the person who wrote it: why one cannot be, or an error to try again.
// Files no message comes to hold are swept with the channel's others.
func (d Deps) attach(there features.ServiceArgs, own uint64, channel string, e data.Record) ([]records.FileRef, string, error) {
	var refs, out []records.FileRef
	_ = json.Unmarshal(e["files"], &refs)
	if len(refs) == 0 {
		return nil, "", nil
	}
	store, ok := d.Records.Files.(data.FileOpener)
	if !ok || d.Attach == nil {
		return nil, "Files cannot be posted here", nil
	}
	for _, ref := range refs {
		content, _, found, err := store.Open(there.Context(), own, ref.ID)
		if err != nil {
			return nil, "", log.Wrap(err)
		}
		if !found {
			return nil, ref.Name + " is gone, so the reply was not posted", nil
		}
		kept, err := d.Attach(there.Context(), there.Principal, channel, ref.Name, ref.Size, content)
		content.Close()
		if why, no := nexusfiles.Refused(err); no {
			return nil, why, nil
		}
		if err != nil {
			return nil, "", log.Wrap(err)
		}
		out = append(out, kept)
	}
	return out, "", nil
}

// sentence is a refusal's words as a sentence begins.
func sentence(s string) string {
	if s == "" {
		return "It was refused."
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// SyncTicket tells the posts a ticket was made from how it stands now. at is
// the event that asks, the version of a ticket that is gone.
func (d Deps) SyncTicket(ctx context.Context, own uint64, item string, at uint64) error {
	d.settle(ctx, own)
	r, _, err := data.Get(service(ctx, own), d.Records, supportapp.EntityTicket, item)
	if err != nil {
		return err
	}
	t := ticketOf(r)
	if len(r) == 0 {
		if t.Status, t.rev = "closed", at; at == 0 {
			return nil
		}
	}
	for _, in := range []uint64{own, features.GlobalTenantID} {
		for _, l := range d.ticketLinks(service(ctx, in), map[string]any{"item": item}) {
			if str(l["itemTenant"]) != id(own) || str(l["status"]) == t.Status {
				continue
			}
			if err := d.tell(ctx, in, "nexus.feedback.setStatus", str(l["message"]), map[string]any{
				"itemTenant": id(own), "itemEntity": supportapp.EntityTicket, "item": item, "title": str(l["title"]), "ref": str(l["ref"]), "status": t.Status, "rev": t.rev}); err != nil {
				return err
			}
		}
	}
	return nil
}

// unlinkTicket takes a ticket off its message. The ticket stays; its
// replies no longer reach the conversation.
func (d Deps) unlinkTicket(args features.ServiceArgs, post Post, item string) *features.ServiceResponse {
	r, _, err := data.Get(service(args.Context(), args.Principal.TenantID), d.Records, supportapp.EntityTicket, item)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if len(r) > 0 && !d.may(args, "update", supportapp.EntityTicket, r) {
		return refuse(args, http.StatusForbidden, "access_denied", "you may not change that ticket")
	}
	return d.send(as(args, features.AppPrincipal(post.Tenant, nexus.AppID)), "nexus.feedback.unlink", post.ID, map[string]any{"itemTenant": id(args.Principal.TenantID), "item": item})
}
