package feedback

import (
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The calls' ids.
const (
	CallLook     = "nexus.feedback.look"
	CallMakeTask = "nexus.feedback.makeTask"
	CallLinkTask = "nexus.feedback.linkTask"
	CallUnlink   = "nexus.feedback.unlink"
	CallBoard    = "nexus.feedback.board"
	CallCRMLook  = "nexus.feedback.crmLook"
	CallAddToCRM = "nexus.feedback.addToCrm"
	CallCheck    = "nexus.feedback.check"
	CallDismiss  = "nexus.feedback.dismiss"
	CallTriage   = "nexus.feedback.setTriage"
)

// Contribute registers the calls. None is a guest's: they have no tenant
// of their own to put work in.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	type post struct {
		Tenant  string `json:"tenant"`
		Message string `json:"message"`
	}
	add := func(id, title, about string, run func(c live.CallRun, d Deps, p post) *features.ServiceResponse) {
		live.Calls.Register(reg, live.Call{
			Descriptor: extensions.Descriptor{ID: id, Source: "nexus"}, Title: title,
			Description: about + " The caller names a message and its tenant (their own when left out, or the global one), and needs space.manageFeedback in its space.",
			Run: func(c live.CallRun) *features.ServiceResponse {
				var p post
				if err := json.Unmarshal(c.Args, &p); err != nil || p.Message == "" {
					return refuse(c.ServiceArgs, http.StatusBadRequest, "bad_message", "name the message")
				}
				return run(c, deps(), p)
			},
		})
	}
	add(CallLook, "Look at a post as feedback",
		"What a post became, its space's feedback board, the Tasks projects the caller may add to and the tasks that look like it: {tenant?, message, words?}. Ends with one look event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			var req struct {
				Words string `json:"words"`
			}
			_ = json.Unmarshal(c.Args, &req)
			v, fail := d.Look(c.ServiceArgs, p.Tenant, p.Message, req.Words)
			if fail == nil {
				c.Emit("look", v)
			}
			return fail
		})
	add(CallMakeTask, "Make a post a task",
		"Makes a post a Tasks task as the caller, and links the two: {tenant?, message, project?, title?, kind?, priority?, summary?, also?}, also naming other posts of the space about the same, linked to the task too. Pressed again after it stopped, it finishes the same task. Ends with one task event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			var req Make
			_ = json.Unmarshal(c.Args, &req)
			t, fail := d.MakeTask(c.ServiceArgs, p.Tenant, p.Message, req)
			if fail == nil {
				c.Emit("task", t)
			}
			return fail
		})
	add(CallLinkTask, "Link a post to a task",
		"Links a post to a task the caller may change: {tenant?, message, item}. Ends with one task event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			t, fail := d.LinkTask(c.ServiceArgs, p.Tenant, p.Message, itemOf(c.Args))
			if fail == nil {
				c.Emit("task", t)
			}
			return fail
		})
	add(CallUnlink, "Unlink a post from a task",
		"Takes a task the caller may change off a post: {tenant?, message, item}. Ends with one unlinked event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			item := itemOf(c.Args)
			fail := d.Unlink(c.ServiceArgs, p.Tenant, p.Message, item)
			if fail == nil {
				c.Emit("unlinked", map[string]string{"item": item})
			}
			return fail
		})
	add(CallBoard, "Set a space's feedback board",
		"Makes the feedback board of a post's space, a Tasks project with the caller as its admin, or takes one of their projects as it: {tenant?, message, project?}. Ends with one board event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			var req struct {
				Project string `json:"project"`
			}
			_ = json.Unmarshal(c.Args, &req)
			b, fail := d.SetBoard(c.ServiceArgs, p.Tenant, p.Message, req.Project)
			if fail == nil {
				c.Emit("board", b)
			}
			return fail
		})
	add(CallCRMLook, "Look for a post's author in the CRM",
		"The post's author, the contacts of the caller's CRM with their email, each with its company and open deals, and the note the post became there: {tenant?, message}. The caller must also be able to add contacts and activities. Ends with one crm event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			v, fail := d.CRMLook(c.ServiceArgs, p.Tenant, p.Message)
			if fail == nil {
				c.Emit("crm", v)
			}
			return fail
		})
	add(CallAddToCRM, "Add a post to the CRM",
		"Logs a post as a note on its author's contact as the caller, once, and adds the contact when the CRM has none with their email: {tenant?, message, contact?, deal?, note?, name?}. Records no consent to marketing. Ends with one note event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			n, fail := d.AddToCRM(c.ServiceArgs, p.Tenant, p.Message, decode[AddCRM](c.Args))
			if fail == nil {
				c.Emit("note", n)
			}
			return fail
		})
	add(CallCheck, "Check a post for duplicates",
		"Has the space's triage agent read a post again, one older than the agent too, against the feedback board and the space's earlier posts: {tenant?, message}. Ends with one proposal event once the agent answered; when the caller stops waiting, the proposal still comes to the post.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			v, fail := d.Check(c.ServiceArgs, p.Tenant, p.Message)
			if fail == nil {
				c.Emit("proposal", v)
			}
			return fail
		})
	add(CallDismiss, "Dismiss a triage proposal",
		"Takes the triage agent's proposal off a post, which stays as it is: {tenant?, message}. Ends with one dismissed event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			fail := d.Dismiss(c.ServiceArgs, p.Tenant, p.Message)
			if fail == nil {
				c.Emit("dismissed", map[string]string{"message": p.Message})
			}
			return fail
		})
	add(CallTriage, "Set a space's triage agent",
		"Turns the agent that proposes tasks for a post's space on or off: {tenant?, message, on, tags?, instructions?}, the tags of the topics it reads and what else it should know. Needs space.manageRoles there too, since it costs model calls. Ends with one triage event.",
		func(c live.CallRun, d Deps, p post) *features.ServiceResponse {
			t, fail := d.SetTriage(c.ServiceArgs, p.Tenant, p.Message, decode[Triage](c.Args))
			if fail == nil {
				c.Emit("triage", t)
			}
			return fail
		})
}

func itemOf(args json.RawMessage) string {
	var req struct {
		Item string `json:"item"`
	}
	_ = json.Unmarshal(args, &req)
	return req.Item
}
