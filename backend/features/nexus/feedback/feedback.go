// Package feedback turns a message of a Nexus space into work (forge
// 68n-1): the member-only nexus.feedback.* live calls make a Tasks task
// from a post, or link it to one, and a follower keeps what the post's
// readers see in step with it. The space may be in another tenant than the
// task: a global space's posts are in the global tenant and its moderators'
// tasks in their own, and an app acts in one tenant only, so this service
// crosses between them with two checks, each in its own tenant. In the
// space's, the caller must hold space.manageFeedback; in their own, the
// task is made and changed by what Tasks lets them do.
package feedback

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/nexus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	supportapp "github.com/SgtFlame/foundation/backend/features/support/app"
	"github.com/SgtFlame/foundation/backend/features/tasks"
	"github.com/SgtFlame/foundation/backend/features/text"
)

var log = logging.In("nexus").Tags("feedback")

// Permission is what a person needs in the space.
const Permission = "space.manageFeedback"

// Deps are what the calls and the follower need.
type Deps struct {
	Records data.Deps
	// Member is what a member's request naming a tenant runs as there
	// (liveservice.MemberArgs): refused in a global tenant they do not
	// reach.
	Member func(args features.ServiceArgs, tenant string) (features.ServiceArgs, *features.ServiceResponse)
	// Wait is how long making a board waits for the Tasks app to set the
	// project up; 20 s when zero.
	Wait time.Duration
	// Person is a user's email address and name (identity.UserEmail), read
	// only for those who may add a post's author to their CRM (forge 68n-2).
	Person func(ctx context.Context, user uint64) (email, name string)
	// Attach keeps a file somebody attaches in a channel of the tenant they
	// run in there (nexus/files), for a ticket's reply posted with its files
	// (forge 60e-4).
	Attach func(ctx context.Context, p features.Principal, channel, name string, size int64, r io.Reader) (records.FileRef, error)
}

// Post is a message as the caller may turn it into work.
type Post struct {
	Tenant  uint64
	ID      string
	Channel string
	Space   string
	Title   string
	Kind    string

	in     features.ServiceArgs // the caller, in the post's tenant
	record data.Record
}

// Link is the post's workbench link, naming its tenant for a global
// space's.
func (p Post) Link() string {
	l := "workbench:nexusChannel/" + p.Channel + "?message=" + p.ID
	if p.Tenant == features.GlobalTenantID {
		l += "&tenant=" + id(p.Tenant)
	}
	return l
}

// Task is a task as the panel shows it.
type Task struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Ref     string `json:"ref"`
	Kind    string `json:"kind"`
	Status  string `json:"status"` // open, doing, done or closed
	Project string `json:"project"`
	Reports int    `json:"reports"`

	rev  uint64
	gone bool
}

// Project is a Tasks project the caller may add tasks to.
type Project struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
}

// Board is a space's feedback board in the caller's tenant.
type Board struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	// MayAdd is false for one who may not add tasks to its project
	MayAdd bool `json:"mayAdd"`
	// MayChange tells whether they may choose another project
	MayChange bool `json:"mayChange"`
}

// Linked is a piece of work the post became.
type Linked struct {
	Item   string `json:"item"`
	Entity string `json:"entity"`
	Title  string `json:"title"`
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	// Mine is false for work in another member's tenant, which the caller
	// can neither open nor unlink
	Mine bool `json:"mine"`
}

// View is what the panel shows.
type View struct {
	// Tasks is false when the caller's tenant does not have the Tasks app
	Tasks     bool      `json:"tasks"`
	Space     string    `json:"space"`
	SpaceName string    `json:"spaceName"`
	Title     string    `json:"title"`
	Kind      string    `json:"kind"`
	Board     *Board    `json:"board"`
	Projects  []Project `json:"projects"`
	Links     []Linked  `json:"links"`
	Similar   []Task    `json:"similar"`
	// Triage is the space's triage agent and Proposal what it proposes for
	// the post, if anything (forge 68n-3)
	Triage   Triage    `json:"triage"`
	Proposal *Proposal `json:"proposal"`
}

var okID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,120}$`)

func id(n uint64) string { return strconv.FormatUint(n, 10) }

func str(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return strings.Trim(string(raw), `"`)
}

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func flag(r json.RawMessage) bool { var b bool; _ = json.Unmarshal(r, &b); return b }

func as(args features.ServiceArgs, p features.Principal) features.ServiceArgs {
	args.Principal = p
	return args
}

func refuse(args features.ServiceArgs, status uint16, code, format string, a ...any) *features.ServiceResponse {
	msg := fmt.Sprintf(format, a...)
	return args.Fail(status, log.Code(code).Public(msg).New(msg))
}

// read is one record the principal may read, or nil.
func (d Deps) read(args features.ServiceArgs, entity, key string) data.Record {
	if !okID.MatchString(key) || !authz.Check(args.Context(), args.Principal, "record.read", records.Resource(args.Principal, entity)).Allowed {
		return nil
	}
	r, _, err := data.Get(args, d.Records, entity, key)
	if err != nil || len(r) == 0 {
		return nil
	}
	return r
}

// may tells whether the principal may do action to a record of the type
// with these values, changing the fields named, by their grants and the row
// rules those carry.
func (d Deps) may(args features.ServiceArgs, action, entity string, r data.Record, changed ...string) bool {
	ctx, p := args.Context(), args.Principal
	if !authz.Check(ctx, p, "record."+action, records.Resource(p, entity)).Allowed {
		return false
	}
	e, problems := data.Entity(args, d.Records.Projections, entity)
	if problems != nil {
		return false
	}
	rule, _ := e.RuleFor(ctx, p, action)
	return records.Allows(rule, r, p, changed...)
}

func (d Deps) mayAdd(args features.ServiceArgs, project string) bool {
	return d.may(args, "create", tasks.EntityTask, data.Record{"project": raw(project)})
}

func (d Deps) find(args features.ServiceArgs, entity string, where map[string]any) []data.Record {
	w := map[string]json.RawMessage{}
	for k, v := range where {
		w[k] = raw(v)
	}
	res, err := data.Find(args, d.Records, data.Query{Entity: entity, Where: w, Limit: 1000})
	if err != nil {
		return nil // the app is not installed there, or not yet
	}
	return res.Records
}

// send sends a command as args' principal, giving its refusal as people
// should read it.
func (d Deps) send(args features.ServiceArgs, command, target string, a any) *features.ServiceResponse {
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: args, ID: "feedback-" + id(features.NewTSID()), Type: command, Target: target, Args: raw(a)})
	if res.Common.Code < 300 {
		return nil
	}
	fail := res.Common
	if len(res.Problems) > 0 {
		fail.Message = res.Problems[0].Message
	}
	return &fail
}

func (d Deps) settle(ctx context.Context, tenant uint64) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = d.Records.Projections.Settle(ctx, tenant, data.Projector)
}

// Post is the message of a tenant (the caller's own when empty) the caller
// may turn into work: one they read, in a channel of a space where their
// role holds space.manageFeedback.
func (d Deps) Post(args features.ServiceArgs, tenant, message string) (Post, *features.ServiceResponse) {
	return d.post(args, tenant, message, false)
}

// ticketPost is Post for a support ticket (forge 60d-2), which a message of
// a channel without a space may become too, by whoever reads it; not one of
// a direct conversation.
func (d Deps) ticketPost(args features.ServiceArgs, tenant, message string) (Post, *features.ServiceResponse) {
	return d.post(args, tenant, message, true)
}

func (d Deps) post(args features.ServiceArgs, tenant, message string, spaceless bool) (Post, *features.ServiceResponse) {
	p := args.Principal
	if d.Records.Bus == nil || d.Records.Projections == nil || d.Member == nil {
		return Post{}, refuse(args, http.StatusServiceUnavailable, "unavailable", "try again in a minute")
	}
	if p.Kind != features.PrincipalUser || p.Guest || p.UserID == 0 || p.TenantID == 0 || p.TenantID == features.GlobalTenantID {
		return Post{}, refuse(args, http.StatusForbidden, "members_only", "only a member of a tenant turns posts into work")
	}
	in, fail := d.Member(args, tenant)
	if fail != nil {
		return Post{}, fail
	}
	missing := func() (Post, *features.ServiceResponse) {
		return Post{}, refuse(args, http.StatusNotFound, "no_post", "there is no such message")
	}
	if tenant != "" && tenant != id(in.Principal.TenantID) {
		return missing()
	}
	r := d.read(in, nexus.EntityMessage, message)
	if r == nil || flag(r["deleted"]) || flag(r["draft"]) || flag(r["proposed"]) {
		return missing()
	}
	ch := d.read(in, nexus.EntityChannel, str(r["channel"]))
	if ch == nil {
		return missing()
	}
	out := Post{Tenant: in.Principal.TenantID, ID: message, Channel: str(r["channel"]), Space: str(ch["space"]), in: in, record: r}
	if spaceless && str(ch["kind"]) == "direct" {
		return Post{}, refuse(args, http.StatusConflict, "direct_message", "what is said in a direct conversation does not become a ticket")
	}
	if out.Space == "" && !spaceless {
		return Post{}, refuse(args, http.StatusConflict, "no_space", "only messages in a space become feedback")
	}
	if out.Space != "" && !authz.May(in.Context(), in.Principal, Permission, out.Space) {
		return Post{}, refuse(args, http.StatusForbidden, "access_denied", "your role in this space does not turn posts into work")
	}
	body := str(r["text"])
	if body == "" {
		body = str(r["bodyText"])
	}
	out.Title = titleOf(str(r["subject"]), body)
	var tags []string
	_ = json.Unmarshal(r["tags"], &tags)
	out.Kind = kindOf(tags)
	return out, nil
}

// titleOf is a task's title for a post: its subject, else its first line.
func titleOf(subject, body string) string {
	if s := strings.TrimSpace(subject); s != "" {
		return s
	}
	for line := range strings.Lines(body) {
		if s := strings.TrimSpace(text.Plain(line, 120)); s != "" {
			return s
		}
	}
	return "From a message"
}

// kindOf reads what a post is from its tags; empty when they do not say.
func kindOf(tags []string) string {
	for _, k := range []struct {
		kind  string
		words []string
	}{
		{"bug", []string{"bug", "defect", "error", "crash"}},
		{"idea", []string{"idea", "feature", "request", "suggestion", "wish"}},
		{"question", []string{"question", "help", "support"}},
	} {
		for _, t := range tags {
			for _, w := range k.words {
				if strings.Contains(strings.ToLower(t), w) {
					return k.kind
				}
			}
		}
	}
	return ""
}

// task reads a task as it stands, as the tenant's service: gone when it is
// deleted.
func (d Deps) task(ctx context.Context, tenant uint64, item string) (Task, data.Record, error) {
	svc := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipal(tenant)}
	r, _, err := data.Get(svc, d.Records, tasks.EntityTask, item)
	if err != nil {
		return Task{}, nil, err
	}
	if len(r) == 0 {
		return Task{ID: item, Status: "closed", gone: true}, nil, nil
	}
	return d.shape(svc, r), r, nil
}

func (d Deps) shape(svc features.ServiceArgs, r data.Record) Task {
	svc.Principal = features.ServicePrincipal(svc.Principal.TenantID)
	t := Task{ID: str(r[data.MetaID]), Title: str(r["title"]), Kind: str(r["kind"]), Project: str(r["project"]), Status: "open", rev: r.Seq()}
	_ = json.Unmarshal(r["reports"], &t.Reports)
	if pr, _, _ := data.Get(svc, d.Records, tasks.EntityProject, t.Project); len(pr) > 0 && str(pr["key"]) != "" {
		t.Ref = str(pr["key"]) + "-"
	} else {
		t.Ref = "#"
	}
	t.Ref += str(r["number"])
	if st, _, _ := data.Get(svc, d.Records, tasks.EntityStatus, str(r["status"])); len(st) > 0 {
		switch str(st["category"]) {
		case "doing":
			t.Status = "doing"
		case "done":
			t.Status = "done"
		}
	}
	if str(r["state"]) == "archived" {
		t.Status = "closed"
	}
	return t
}

// board is the space's feedback board in the caller's tenant, or nil.
func (d Deps) board(args features.ServiceArgs, post Post) *Board {
	svc := as(post.in, features.ServicePrincipal(post.Tenant))
	r, _, err := data.Get(svc, d.Records, nexus.EntityFeedbackBoard, boardID(post, args.Principal.TenantID))
	if err != nil || len(r) == 0 {
		return nil
	}
	b := &Board{Project: str(r["project"]), Name: str(r["name"])}
	pr, _, _ := data.Get(as(args, features.ServicePrincipal(args.Principal.TenantID)), d.Records, tasks.EntityProject, b.Project)
	if len(pr) == 0 {
		return nil // its project was deleted: the space needs another board
	}
	b.Name = str(pr["name"])
	b.MayAdd = !flag(pr["archived"]) && d.mayAdd(args, b.Project)
	b.MayChange = str(r["by"]) == id(args.Principal.UserID) || authz.May(post.in.Context(), post.in.Principal, "space.manageRoles", post.Space)
	return b
}

func boardID(post Post, tenant uint64) string { return post.Space + "-" + id(tenant) }

func (d Deps) hasTasks(args features.ServiceArgs) bool {
	_, ok := installs.Running(args.Context(), d.Records.Projections, args.Principal.TenantID, tasks.AppID)
	return ok
}

// Look is what the panel shows for a post: what it became, the space's
// board, the projects the caller may add to, and the tasks that look like
// words (the post's title when empty).
func (d Deps) Look(args features.ServiceArgs, tenant, message, words string) (View, *features.ServiceResponse) {
	post, fail := d.Post(args, tenant, message)
	if fail != nil {
		return View{}, fail
	}
	v := View{Space: post.Space, Title: post.Title, Kind: post.Kind, Projects: []Project{}, Links: []Linked{}, Similar: []Task{}}
	svc := as(post.in, features.ServicePrincipal(post.Tenant))
	if sp, _, _ := data.Get(svc, d.Records, nexus.EntitySpace, post.Space); len(sp) > 0 {
		v.SpaceName = str(sp["name"])
	}
	own := id(args.Principal.TenantID)
	mine := map[string]bool{}
	for _, r := range d.find(svc, nexus.EntityFeedback, map[string]any{"message": message}) {
		l := Linked{Item: str(r["item"]), Entity: str(r["itemEntity"]), Title: str(r["title"]), Ref: str(r["ref"]), Kind: str(r["kind"]), Status: str(r["status"]), Mine: str(r["itemTenant"]) == own}
		mine[l.Item] = l.Mine
		v.Links = append(v.Links, l)
	}
	v.Triage, v.Proposal = d.triage(post), d.proposal(args, post)
	if v.Tasks = d.hasTasks(args); !v.Tasks {
		return v, nil
	}
	v.Board = d.board(args, post)
	if authz.Check(args.Context(), args.Principal, "record.read", records.Resource(args.Principal, tasks.EntityProject)).Allowed {
		for _, r := range d.find(args, tasks.EntityProject, map[string]any{}) {
			if p := str(r[data.MetaID]); !flag(r["archived"]) && d.mayAdd(args, p) {
				v.Projects = append(v.Projects, Project{ID: p, Name: str(r["name"]), Purpose: str(r["purpose"])})
			}
		}
		slices.SortFunc(v.Projects, func(a, b Project) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	if words = strings.TrimSpace(words); words == "" {
		words = post.Title
	}
	if authz.Check(args.Context(), args.Principal, "record.read", records.Resource(args.Principal, tasks.EntityTask)).Allowed {
		found, err := data.SearchRecords(args, d.Records, data.SearchQuery{Entity: tasks.EntityTask, Text: words, Limit: 12})
		if err != nil {
			log.Warn(args.Context(), "cannot look for tasks like a post: %v", err)
		}
		for _, r := range found.Records {
			if t := d.shape(args, r); !mine[t.ID] && t.Status != "closed" && len(v.Similar) < 6 {
				v.Similar = append(v.Similar, t)
			}
		}
	}
	return v, nil
}

// Make is what MakeTask makes.
type Make struct {
	Project  string `json:"project"` // the space's board when empty
	Title    string `json:"title"`   // the post's when empty
	Kind     string `json:"kind"`
	Priority string `json:"priority"`
	// Summary is the task's description
	Summary string `json:"summary"`
	// Also are other posts about the same, linked to the task with this one
	Also []string `json:"also"`
}

// taskID is the id of the nth task a post becomes in the caller's tenant,
// made from the post so a retry finds the task made before it.
func taskID(post Post, n int) string {
	s := "fb" + id(post.Tenant) + "-" + post.ID
	if n > 0 {
		s += "-" + strconv.Itoa(n+1)
	}
	return s
}

// MakeTask makes the post a task of the caller's tenant, as the caller,
// and links the two. It is taken up where it stopped: a task made for the
// post and not linked is linked rather than made again. A post that is a
// task of the tenant already is refused; link it instead.
func (d Deps) MakeTask(args features.ServiceArgs, tenant, message string, m Make) (Task, *features.ServiceResponse) {
	post, fail := d.Post(args, tenant, message)
	if fail != nil {
		return Task{}, fail
	}
	if !d.hasTasks(args) {
		return Task{}, refuse(args, http.StatusConflict, "no_tasks", "install Tasks first")
	}
	own := args.Principal.TenantID
	d.settle(args.Context(), post.Tenant)
	for _, r := range d.find(as(post.in, features.ServicePrincipal(post.Tenant)), nexus.EntityFeedback, map[string]any{"message": message, "itemTenant": id(own), "itemEntity": tasks.EntityTask}) {
		return Task{}, refuse(args, http.StatusConflict, "already_linked", "this post is %s already", str(r["ref"]))
	}
	if m.Project == "" {
		if b := d.board(args, post); b != nil {
			m.Project = b.Project
		} else {
			return Task{}, refuse(args, http.StatusBadRequest, "no_project", "choose a project, or make the space's feedback board")
		}
	}
	if !d.mayAdd(args, m.Project) {
		return Task{}, refuse(args, http.StatusForbidden, "access_denied", "you may not add tasks to that project")
	}
	also, fail := d.others(args, post, m.Also)
	if fail != nil {
		return Task{}, fail
	}
	if m.Title = strings.TrimSpace(m.Title); m.Title == "" {
		m.Title = post.Title
	}
	d.settle(args.Context(), own)
	item := ""
	for n := range 50 {
		_, r, err := d.task(args.Context(), own, taskID(post, n))
		if err != nil {
			return Task{}, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		if len(r) > 0 && str(r["sourceLink"]) != post.Link() {
			continue // this one was unlinked from the post, and is its own task now
		}
		item = taskID(post, n)
		if len(r) > 0 {
			break // made before, and not linked
		}
		a := map[string]any{"title": m.Title, "project": m.Project, "source": map[string]any{"link": post.Link(), "title": post.Title, "kind": "nexus"}}
		if m.Kind != "" {
			a["kind"] = m.Kind
		}
		if m.Priority != "" {
			a["priority"] = m.Priority
		}
		if m.Summary = strings.TrimSpace(m.Summary); m.Summary != "" {
			a["description"] = m.Summary
		}
		if fail := d.send(args, "tasks.task.create", item, a); fail != nil {
			d.settle(args.Context(), own)
			if _, r, _ := d.task(args.Context(), own, item); len(r) == 0 || str(r["sourceLink"]) != post.Link() {
				return Task{}, fail
			} // else someone else pressed at the same moment: it is one task
		}
		break
	}
	if item == "" {
		return Task{}, refuse(args, http.StatusConflict, "too_many", "this post became too many tasks")
	}
	t, fail := d.link(args, post, item)
	for _, o := range also {
		if fail != nil {
			break
		}
		t, fail = d.link(args, o, item)
	}
	return t, fail
}

// LinkTask links the post to a task the caller may change.
func (d Deps) LinkTask(args features.ServiceArgs, tenant, message, item string) (Task, *features.ServiceResponse) {
	post, fail := d.Post(args, tenant, message)
	if fail != nil {
		return Task{}, fail
	}
	r := d.read(args, tasks.EntityTask, item)
	if r == nil {
		return Task{}, refuse(args, http.StatusNotFound, "no_task", "there is no such task")
	}
	if !d.may(args, "update", tasks.EntityTask, r, "posts") {
		return Task{}, refuse(args, http.StatusForbidden, "access_denied", "you may not change that task")
	}
	return d.link(args, post, item)
}

// link writes both sides: the task's, then the post's, which people see,
// so one that stopped between them shows nothing and is finished by a
// retry. The task is read again after, so a change made meanwhile is not
// lost.
func (d Deps) link(args features.ServiceArgs, post Post, item string) (Task, *features.ServiceResponse) {
	own := args.Principal.TenantID
	if fail := d.send(as(args, features.AppPrincipal(own, tasks.AppID)), "tasks.task.linkPost", item, map[string]any{"link": post.Link(), "title": post.Title}); fail != nil {
		return Task{}, fail
	}
	d.settle(args.Context(), own)
	t, _, err := d.task(args.Context(), own, item)
	if err != nil {
		return Task{}, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if fail := d.send(as(args, features.AppPrincipal(post.Tenant, nexus.AppID)), "nexus.feedback.link", post.ID, map[string]any{
		"itemTenant": id(own), "itemEntity": tasks.EntityTask, "item": item, "title": t.Title, "ref": t.Ref, "kind": t.Kind, "status": t.Status, "rev": t.rev,
		"channel": post.Channel, "space": post.Space, "by": id(args.Principal.UserID),
	}); fail != nil {
		return Task{}, fail
	}
	if fail := d.settleProposal(args, post, "accepted"); fail != nil {
		log.Warn(args.Context(), "cannot settle a triage proposal: %s", fail.Message) // the post is a task; the card only stays
	}
	d.settle(args.Context(), post.Tenant)
	if err := d.Sync(args.Context(), own, item, 0); err != nil {
		log.Warn(args.Context(), "cannot read a task again after linking it: %v", err) // the follower does too
	}
	return t, nil
}

// Unlink takes a task or a ticket of the caller's tenant off the post. The
// caller must be able to change it, unless it is gone.
func (d Deps) Unlink(args features.ServiceArgs, tenant, message, item string) *features.ServiceResponse {
	post, fail := d.ticketPost(args, tenant, message)
	if fail != nil {
		return fail
	}
	own := args.Principal.TenantID
	if !okID.MatchString(item) {
		return refuse(args, http.StatusNotFound, "no_task", "there is no such task")
	}
	for _, l := range d.find(as(post.in, features.ServicePrincipal(post.Tenant)), nexus.EntityFeedback, map[string]any{"message": message, "itemTenant": id(own), "item": item}) {
		if str(l["itemEntity"]) == supportapp.EntityTicket {
			return d.unlinkTicket(args, post, item)
		}
	}
	_, r, err := d.task(args.Context(), own, item)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if len(r) > 0 {
		if !d.may(args, "update", tasks.EntityTask, r, "posts") {
			return refuse(args, http.StatusForbidden, "access_denied", "you may not change that task")
		}
		if fail := d.send(as(args, features.AppPrincipal(own, tasks.AppID)), "tasks.task.unlinkPost", item, map[string]any{"link": post.Link()}); fail != nil {
			return fail
		}
	}
	return d.send(as(args, features.AppPrincipal(post.Tenant, nexus.AppID)), "nexus.feedback.unlink", post.ID, map[string]any{"itemTenant": id(own), "item": item})
}

// SetBoard makes the space's feedback board in the caller's tenant, a
// Tasks project with the caller as its admin, or takes an existing project
// the caller may change as it. Whoever chose the board, and who may manage
// the space's roles, may choose another.
func (d Deps) SetBoard(args features.ServiceArgs, tenant, message, project string) (Board, *features.ServiceResponse) {
	post, fail := d.Post(args, tenant, message)
	if fail != nil {
		return Board{}, fail
	}
	if !d.hasTasks(args) {
		return Board{}, refuse(args, http.StatusConflict, "no_tasks", "install Tasks first")
	}
	own := args.Principal.TenantID
	svc := as(args, features.ServicePrincipal(own))
	d.settle(args.Context(), post.Tenant)
	d.settle(args.Context(), own)
	now := d.board(args, post)
	if now != nil && (project == "" || project == now.Project) {
		return *now, nil
	}
	if now != nil && !now.MayChange {
		return Board{}, refuse(args, http.StatusForbidden, "access_denied", "only whoever chose this board, or the space's owner, may choose another")
	}
	if project == "" {
		project = "fb-" + id(post.Tenant) + "-" + post.Space
		if fail := d.makeProject(args, post, project); fail != nil {
			return Board{}, fail
		}
	} else {
		r := d.read(args, tasks.EntityProject, project)
		if r == nil {
			return Board{}, refuse(args, http.StatusNotFound, "no_project", "there is no such project")
		}
		if !d.may(args, "update", tasks.EntityProject, r, "purpose") {
			return Board{}, refuse(args, http.StatusForbidden, "access_denied", "only a project's admin may make it a feedback board")
		}
		if str(r["purpose"]) != "feedback" {
			if fail := d.send(args, "record.update", project, map[string]any{"entity": tasks.EntityProject, "set": map[string]any{"purpose": "feedback"}}); fail != nil {
				return Board{}, fail
			}
		}
	}
	pr, _, err := data.Get(svc, d.Records, tasks.EntityProject, project)
	if err != nil || len(pr) == 0 {
		return Board{}, refuse(args, http.StatusServiceUnavailable, "not_ready", "the board is still being made; try again in a moment")
	}
	if fail := d.send(as(args, features.AppPrincipal(post.Tenant, nexus.AppID)), "nexus.feedback.setBoard", boardID(post, own), map[string]any{
		"space": post.Space, "tenant": id(own), "project": project, "name": str(pr["name"]), "by": id(args.Principal.UserID)}); fail != nil {
		return Board{}, fail
	}
	d.settle(args.Context(), post.Tenant)
	if err := d.fill(args.Context(), post, own, project); err != nil {
		log.Warn(args.Context(), "cannot keep a feedback board's tasks: %v", err)
	}
	return Board{Project: project, Name: str(pr["name"]), MayAdd: d.mayAdd(args, project), MayChange: true}, nil
}

// makeProject makes the board's project as the caller and waits until the
// Tasks app gave it its statuses and the caller their role. One made
// before, by a press that stopped or by someone else at the same moment,
// is taken as it is.
func (d Deps) makeProject(args features.ServiceArgs, post Post, project string) *features.ServiceResponse {
	own := args.Principal.TenantID
	svc := as(args, features.ServicePrincipal(own))
	name := "Feedback"
	if sp, _, _ := data.Get(as(post.in, features.ServicePrincipal(post.Tenant)), d.Records, nexus.EntitySpace, post.Space); len(sp) > 0 && str(sp["name"]) != "" {
		name = str(sp["name"]) + " feedback"
	}
	there := func() bool {
		r, _, _ := data.Get(svc, d.Records, tasks.EntityProject, project)
		return len(r) > 0
	}
	theirs := there()
	if !theirs {
		if fail := d.send(args, "tasks.project.create", project, map[string]any{"name": name, "purpose": "feedback", "description": "What people report in " + strings.TrimSuffix(name, " feedback") + "."}); fail != nil {
			d.settle(args.Context(), own)
			if !there() {
				return fail
			}
			theirs = true
		}
	}
	wait := d.Wait
	if wait <= 0 {
		wait = 20 * time.Second
	}
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); {
		d.settle(args.Context(), own)
		if len(d.find(svc, tasks.EntityStatus, map[string]any{"project": project})) > 0 && (theirs || d.mayAdd(args, project)) {
			return nil
		}
		select {
		case <-args.Context().Done():
			return refuse(args, 499, "cancelled", "stopped")
		case <-time.After(100 * time.Millisecond):
		}
	}
	return refuse(args, http.StatusServiceUnavailable, "not_ready", "the board is still being made; try again in a moment")
}
