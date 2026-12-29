package notifications

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

const source = "notifications"

// Queries and the call.
const (
	MineQuery  = "notifications.mine"
	CountQuery = "notifications.count"
	ReadAll    = "notifications.readAll"
)

// ContributeAccess declares the notification resource type: apps send
// notifications in their tenant with no grant, people with create.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "notification", Source: source, Order: 96}, Title: "Notifications", Parent: "tenant",
		Actions: []authz.Action{
			{Name: "create", Title: "Send people notifications", Class: authz.ClassCreate, Apps: true},
		},
	})
}

// userOf is the principal's user id as notifications hold it.
func userOf(p features.Principal) string {
	if p.Kind != features.PrincipalUser || p.UserID == 0 {
		return ""
	}
	return strconv.FormatUint(p.UserID, 10)
}

// feed is another query's feed with the params replaced: notifications'
// queries are records.find and records.aggregate over the caller's own.
type feed struct {
	live.Feed
	params json.RawMessage
}

func (f feed) Params() json.RawMessage { return f.params }

// delegate runs a registered query with params made from the feed's.
func delegate(reg *extensions.Registry, deps func() Deps, query string, params func(user string, in json.RawMessage) (any, error)) func(live.Feed) error {
	return func(f live.Feed) error {
		args := f.Args()
		user := userOf(args.Principal)
		if user == "" {
			return log.Code("not_a_user").New("only people have notifications")
		}
		if err := Ensure(f.Context(), deps(), args.Principal.TenantID); err != nil {
			return err
		}
		var q live.Query
		for _, c := range live.Queries.All(reg) {
			if c.ID == query {
				q = c
			}
		}
		if q.Run == nil {
			return log.Errorf("there is no query %s", query)
		}
		p, err := params(user, f.Params())
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(p)
		return q.Run(feed{Feed: f, params: raw})
	}
}

// Contribute registers the Notify node, the queries and the call.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: MineQuery, Source: source}, Title: "My notifications",
		Description: "The caller's own notifications, newest first, as records.find gives them ({records, next, plan}, changing by insert, update, move and remove): each with recipient, app, kind, title, body, link (a workbench: link), key, read and created. unread keeps only those not read; limit is the page's size (50 when left out).",
		Params:      json.RawMessage(`{"type":"object","properties":{"unread":{"type":"boolean","description":"Only those not read yet"},"limit":{"type":"integer","description":"The page's size, 50 when left out"},"cursor":{"type":"string","description":"A previous result's next"}}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"unread":true,"limit":20}`)},
		Guests:      true, // a guest's own, in the tenant the frame names (forge 68d-1)
		Model:       live.ModelMay,
		Run: delegate(reg, deps, "records.find", func(user string, in json.RawMessage) (any, error) {
			var a struct {
				Unread bool
				Limit  int
				Cursor string
			}
			_ = json.Unmarshal(in, &a)
			if a.Limit <= 0 {
				a.Limit = 50
			}
			where := map[string]any{"recipient": user}
			if a.Unread {
				where["read"] = false
			}
			return map[string]any{"entity": Entity, "where": where, "sort": []any{map[string]any{"field": "created", "desc": true}}, "limit": a.Limit, "cursor": a.Cursor}, nil
		}),
	})
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: CountQuery, Source: source}, Title: "How many notifications I have not read",
		Description: "The number of the caller's unread notifications, as records.aggregate gives it: {groups: [{key: null, values: {count}}]} (no groups when there are none), kept current.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Guests:      true,
		Model:       live.ModelMay,
		Run: delegate(reg, deps, "records.aggregate", func(user string, _ json.RawMessage) (any, error) {
			return map[string]any{"entity": Entity, "where": map[string]any{"recipient": user, "read": false}, "aggregates": []any{map[string]any{"op": "count"}}}, nil
		}),
	})

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: ReadAll, Source: source}, Title: "Mark all my notifications read",
		Description: "Marks every unread notification of the caller read, as the caller; ends with a done event giving {count}.",
		Guests:      true,
		Run: func(c live.CallRun) *features.ServiceResponse {
			n, fail := MarkAllRead(c.ServiceArgs, deps())
			if fail != nil {
				return fail
			}
			c.Emit("done", map[string]any{"count": n})
			return nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "notify.send", Source: source, Order: 600}, Title: "Notify", Category: "Commands", Effects: true,
		Kinds:       []string{"server.action", "app.trigger", "ui.handler", "function"},
		Description: "Sends people a notification they see in the workbench's notification centre: one per recipient, made once per key, so a retried run notifies once. A recipient who turned off its kind (the notifications section's muted) is skipped, and so is one who may not read its subject record when one is given. Use a key naming the app, the subject and the kind (nexus:<message>:mention). An action is one button, a command of the graph's own app sent as the recipient (Done on a step given to them).",
		Example:     "Notify the mentioned users \"Ana mentioned you in #design\" with link workbench:app:nexus:channel/<id> and key nexus:<message>:mention",
		Examples:    cognition.ConfigExample("notify.send", `{"kind":"mention"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","title":"Kind","description":"What it is, such as mention, review or question"},"app":{"type":"string","title":"App","description":"The app it is from; the graph's own app when empty"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "recipients", Name: "Recipients", Type: cognition.Any, Description: "A user id, or a list of them"},
				cognition.DataPin("title", "Title", "string", "One line saying what happened"),
				{ID: "body", Name: "Body", Type: "string", Optional: true, Description: "A short excerpt, plain text"},
				{ID: "link", Name: "Link", Type: "string", Optional: true, Description: "A workbench: link to what it is about"},
				{ID: "key", Name: "Key", Type: "string", Optional: true, Description: "Makes it unique per recipient: the same key notifies once"},
				{ID: "subject", Name: "Subject", Type: "json", Optional: true, Description: "The record it is about, {entity, id}: a recipient who may not read it is not notified"},
				{ID: "action", Name: "Action", Type: "json", Optional: true, Description: "One button for its recipient, {title, command, target, args}: a command of this graph's app, sent as the recipient when pressed (forge 49c-2)"},
				{ID: "scope", Name: "Scope", Type: "string", Optional: true, Description: "What a person sets a push level for, such as nexusSpace:<id> (forge 68l-1); empty takes their default"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""), cognition.DataPin("ids", "Ids", "json", "The notifications' record ids, one per recipient")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Kind, App string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			n := Notification{Kind: c.Kind, App: c.App, Recipients: recipients(in["recipients"])}
			n.Title, _ = cognition.Get[string](in, "title")
			n.Body, _ = in["body"].(string)
			n.Link, _ = in["link"].(string)
			n.Key, _ = in["key"].(string)
			n.Scope, _ = in["scope"].(string)
			if raw, err := json.Marshal(in["subject"]); err == nil && in["subject"] != nil {
				var sub Subject
				if json.Unmarshal(raw, &sub) == nil && sub.Entity != "" {
					n.Subject = &sub
				}
			}
			if raw, err := json.Marshal(in["action"]); err == nil && in["action"] != nil {
				var a Button
				if json.Unmarshal(raw, &a) == nil && a.Command != "" {
					n.Action = &a
				}
			}
			if n.App == "" {
				if app, ok := cutApp(x.Owner); ok {
					n.App = app
				}
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"ids": []string{}}, cognition.Then, nil // a sandboxed run notifies no one
			}
			ids, fail := Notify(x.ServiceArgs, deps(), n)
			if fail != nil {
				return nil, "", fmt.Errorf("%s", fail.Message)
			}
			return cognition.Values{"ids": ids}, cognition.Then, nil
		},
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "notify.push", Source: source, Order: 601}, Title: "Push", Category: "Commands", Effects: true,
		Kinds:       []string{"server.action", "app.trigger", "ui.handler", "function"},
		Description: "Pushes a short line to people's subscribed browsers and phones without a notification in the bell (forge 68l-1), such as each message of a channel for those who set its space to All, or a direct message. Each recipient's level for the scope decides: kind message only at All, any other kind at Mentions and replies too; quiet hours hold it back. A key makes it unique per recipient, so a retried run pushes once. Use Notify for what must also stay in the bell: it pushes too.",
		Example:     "Push \"Ana in #design\" with the message's first line to the channel's members, kind message, scope nexusSpace:<id>, key nexus:<message>:push",
		Examples:    cognition.ConfigExample("notify.push", `{"kind":"message"}`),
		Config:      json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","title":"Kind","description":"What it is: message passes only the All level, anything else (dm, mention, reply) Mentions and replies too"},"app":{"type":"string","title":"App","description":"The app it is from; the graph's own app when empty"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				{ID: "recipients", Name: "Recipients", Type: cognition.Any, Description: "A user id, or a list of them"},
				cognition.DataPin("title", "Title", "string", "One short line, such as who wrote where"),
				{ID: "body", Name: "Body", Type: "string", Optional: true, Description: "A short excerpt, plain text; cut to 120 characters"},
				{ID: "link", Name: "Link", Type: "string", Optional: true, Description: "A workbench: link the push opens"},
				{ID: "key", Name: "Key", Type: "string", Optional: true, Description: "Makes it unique per recipient: the same key pushes once"},
				{ID: "scope", Name: "Scope", Type: "string", Optional: true, Description: "What a person sets a push level for, such as nexusSpace:<id>; empty takes their default"},
				{ID: "kind", Name: "Kind", Type: "string", Optional: true, Description: "In place of the configured kind, such as dm for a direct conversation's message"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Kind, App string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			p := Push{Kind: c.Kind, App: c.App}
			p.Title, _ = cognition.Get[string](in, "title")
			p.Body, _ = in["body"].(string)
			p.Link, _ = in["link"].(string)
			p.Key, _ = in["key"].(string)
			p.Scope, _ = in["scope"].(string)
			if k, _ := in["kind"].(string); k != "" {
				p.Kind = k
			}
			if p.App == "" {
				if app, ok := cutApp(x.Owner); ok {
					p.App = app
				}
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{}, cognition.Then, nil // a sandboxed run pushes to no one
			}
			if fail := SendPush(x.ServiceArgs, p, recipients(in["recipients"])); fail != nil {
				return nil, "", fmt.Errorf("%s", fail.Message)
			}
			return cognition.Values{}, cognition.Then, nil
		},
	})
}

func cutApp(owner string) (string, bool) {
	if len(owner) > 4 && owner[:4] == "app:" {
		return owner[4:], true
	}
	return "", false
}

// recipients reads a user id or a list of them.
func recipients(v any) []string {
	switch r := v.(type) {
	case string:
		return []string{r}
	case float64:
		return []string{strconv.FormatFloat(r, 'f', -1, 64)}
	case json.Number:
		return []string{r.String()}
	case []string:
		return r
	case []any:
		var out []string
		for _, x := range r {
			out = append(out, recipients(x)...)
		}
		return out
	}
	return nil
}

// MarkAllRead marks every unread notification of args' user read, as the
// user.
func MarkAllRead(args features.ServiceArgs, d Deps) (int, *features.ServiceResponse) {
	user := userOf(args.Principal)
	if user == "" {
		return 0, args.Fail(http.StatusForbidden, log.Code("not_a_user").New("only people have notifications"))
	}
	if d.Projections == nil || d.Bus == nil {
		return 0, args.Fail(http.StatusServiceUnavailable, log.New("there are no records"))
	}
	where, _ := json.Marshal(user)
	res, err := data.Find(args, d, data.Query{Entity: Entity, Where: map[string]json.RawMessage{"recipient": where, "read": json.RawMessage("false")}})
	if err != nil {
		return 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	n := 0
	// A guest holds no tenant role that writes records (forge 68g-2): their
	// own notifications, found above by their reading, are marked by the
	// tenant's service for them
	as := args
	if args.Principal.Guest {
		as.Principal = features.ServicePrincipal(args.Principal.TenantID)
	}
	for _, r := range res.Records {
		var id string
		_ = json.Unmarshal(r[data.MetaID], &id)
		raw, _ := json.Marshal(map[string]any{"entity": Entity, "set": map[string]any{"read": true}})
		out := d.Bus.Execute(bus.Request{ServiceArgs: as, ID: "notification-read-" + id + "-" + strconv.FormatUint(features.NewTSID(), 36), Type: "record.update", Target: id, Args: raw})
		if out.Common.Code < 300 {
			n++
		}
	}
	if n > 0 {
		// the caller's next read (the unread count) sees every mark
		if err := d.Projections.Settle(args.Context(), args.Principal.TenantID, data.Projector); err != nil {
			log.Warn(args.Context(), "settling the records after marking notifications read: %v", err)
		}
	}
	return n, nil
}
