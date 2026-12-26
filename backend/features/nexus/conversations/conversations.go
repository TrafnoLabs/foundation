// Package conversations holds what the Nexus app's blueprints need for
// private conversations of several people (forge 26m-3) and cannot read or
// write as the person asking: who has blocked whom, which stretches of a
// conversation somebody cannot read, and a copy of an earlier conversation
// with its files.
package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// The nodes' ids.
const (
	// PeopleID is Conversation people.
	PeopleID = "nexus.conversationPeople"
	// CopyID is Copy conversation.
	CopyID = "nexus.copyConversation"
)

// RoleLatecomer is the app role that hides one stretch of a conversation
// from a person added later: granted on PartID, never on the conversation.
const RoleLatecomer = "latecomer"

const (
	entityMessage = "nexusMessage"
	entityBlock   = "nexusUserBlock"
	page          = 200
)

// Deps are what the nodes need.
type Deps struct {
	Records data.Deps
	// CopyFile keeps a message's file again for a message of another
	// channel; without it, copies carry no files.
	CopyFile func(ctx context.Context, tenant uint64, file, channel string) (records.FileRef, bool, error)
}

// PartID names stretch n of a conversation: its messages carry it as part,
// and whoever may not read them holds RoleLatecomer on it.
func PartID(channel string, n int) string { return channel + "-p" + strconv.Itoa(n) }

// Hidden are the stretches 1 to parts of a conversation p cannot read.
func Hidden(ctx context.Context, p features.Principal, channel string, parts int) []int {
	out := []int{}
	for n := 1; n <= parts; n++ {
		if authz.HasRole(ctx, p, RoleLatecomer, PartID(channel, n)) {
			out = append(out, n)
		}
	}
	return out
}

func service(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenant, "nexus")}
}

func text(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.RawMessage:
		var s string
		if json.Unmarshal(x, &s) == nil {
			return s
		}
		if s = strings.Trim(string(x), `"`); s != "null" {
			return s
		}
	case nil:
	default:
		return fmt.Sprint(x)
	}
	return ""
}

func number(v any) int {
	n, _ := strconv.ParseFloat(text(v), 64)
	return int(n)
}

func list(v any) []any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out []any
	_ = json.Unmarshal(raw, &out)
	return out
}

func object(v any) map[string]any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

// Block is one person's block of another.
type Block struct{ By, User string }

// Blocks are the blocks between any two of people.
func (d Deps) Blocks(ctx context.Context, tenant uint64, people []string) ([]Block, error) {
	if len(people) < 2 {
		return nil, nil
	}
	ids, _ := json.Marshal(people)
	res, err := data.Find(service(ctx, tenant), d.Records, data.Query{Entity: entityBlock, Filter: &data.Filter{Field: "by", Op: "in", Value: ids}, Limit: 1000})
	if err != nil {
		return nil, err
	}
	var out []Block
	for _, r := range res.Records {
		if b := (Block{text(r["by"]), text(r["user"])}); slices.Contains(people, b.User) {
			out = append(out, b)
		}
	}
	return out, nil
}

// Copy writes every message of one conversation into another, oldest
// first, as the tenant's Nexus service: each under its author with the
// time it was written, its thread and its files, marked copied, so nobody is
// told of it again. A deleted message leaves only its place. Copying again
// adds only what is missing. It gives how many top-level messages the
// conversation has from it.
func (d Deps) Copy(ctx context.Context, tenant uint64, from, to, part string) (int, error) {
	args := service(ctx, tenant)
	where := map[string]json.RawMessage{}
	where["channel"], _ = json.Marshal(from)
	top, cursor := 0, ""
	for {
		res, err := data.Find(args, d.Records, data.Query{Entity: entityMessage, Where: where, Sort: []data.Sort{{Field: "createdAt"}}, Limit: page, Cursor: cursor})
		if err != nil {
			return top, err
		}
		for _, r := range res.Records {
			if text(r["parent"]) == "" {
				top++
			}
			if err := d.copyOne(args, r, to, part); err != nil {
				return top, err
			}
		}
		if cursor = res.Next; cursor == "" || len(res.Records) == 0 {
			return top, nil
		}
	}
}

// kept are the fields a copy has as they were. Reactions stay where they
// were given: here they would be counted from nothing.
var kept = []string{"author", "authorName", "agent", "text", "mentions", "docQuote", "edited", "editedAt", "deleted", "removedReason", "standing",
	"linkedUser", "authorAvatar", "outsideAuthor", "startsDay", "continues", "replies"}

func (d Deps) copyOne(args features.ServiceArgs, r data.Record, to, part string) error {
	id := to + "-" + text(r["_id"])
	had, _, err := data.Get(args, d.Records, entityMessage, id)
	if err != nil || had != nil {
		return err
	}
	values := map[string]any{"channel": to, "private": true, "copied": true, "part": part, "parent": ""}
	for _, f := range kept {
		if v := r[f]; len(v) > 0 && string(v) != "null" {
			values[f] = v
		}
	}
	if values["outsideAt"] = text(r["outsideAt"]); values["outsideAt"] == "" {
		values["outsideAt"] = text(r["createdAt"])
	}
	if p := text(r["parent"]); p != "" {
		values["parent"] = to + "-" + p
	}
	files, err := d.files(args, r, to)
	if err != nil {
		return err
	}
	values["files"] = files
	raw, err := json.Marshal(map[string]any{"entity": entityMessage, "values": values})
	if err != nil {
		return err
	}
	res := d.Records.Bus.Execute(bus.Request{ServiceArgs: args, ID: "copy-" + id, Type: "record.create", Target: id, Args: raw})
	if res.Common.Code >= 300 {
		msg := res.Common.Message
		for _, p := range res.Problems {
			msg += ": " + p.Message
		}
		return errors.New(msg)
	}
	return nil
}

func (d Deps) files(args features.ServiceArgs, r data.Record, to string) ([]records.FileRef, error) {
	out := []records.FileRef{}
	var refs []records.FileRef
	if d.CopyFile == nil || len(r["files"]) == 0 || json.Unmarshal(r["files"], &refs) != nil {
		return out, nil
	}
	for _, f := range refs {
		ref, ok, err := d.CopyFile(args.Context(), args.Principal.TenantID, f.ID, to)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, ref)
		}
	}
	return out, nil
}

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PeopleID, Source: "nexus", Order: 999}, Title: "Conversation people", Category: "Access",
		Description: "What a private conversation needs to know of the people in it, or about to be (forge 26m-3): who has blocked whom among them, which are guests of the tenant, which are not in it at all, their names, and which stretches of an existing conversation the run's principal cannot read. A person added to a conversation is shown only new messages by hiding the stretches before them, so whoever adds somebody to the whole conversation passes on no more than they see themselves. Only the app's own graphs pass User, to ask for another person.",
		Example:     "Conversation people of the members and those being added, then refuse when blocks names one of the new ones",
		Tags:        []string{"nexus", "conversation", "people", "block", "guest"},
		Kinds:       []string{livenodes.KindCommand, livenodes.KindQuery, livenodes.KindAction, livenodes.KindTrigger},
		Sample:      cognition.Values{"blocks": []any{}, "guests": []any{}, "strangers": []any{}, "names": map[string]any{"7": "Ana"}, "hidden": []any{}},
		Pins: cognition.Pins{In: []cognition.Pin{
			{ID: "people", Name: "People", Type: "json", Optional: true, Description: "Their user ids"},
			{ID: "channel", Name: "Conversation", Type: "json", Optional: true, Description: "The conversation's record (nexusChannel), for hidden"},
			{ID: "user", Name: "User", Type: "string", Optional: true, Description: "Whose view hidden is, for the app's own triggers; the run's principal when empty"},
		}, Out: []cognition.Pin{
			cognition.DataPin("blocks", "Blocks", "json", "[{by, user}] between any two of them"),
			cognition.DataPin("guests", "Guests", "json", "The user ids of those who are guests of the tenant"),
			cognition.DataPin("strangers", "Strangers", "json", "The user ids of those who are not in the tenant"),
			cognition.DataPin("names", "Names", "json", "Each one's name by user id"),
			cognition.DataPin("hidden", "Hidden", "json", "The numbers of the conversation's stretches the principal, or User, cannot read"),
		}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			return deps().people(x, in)
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CopyID, Source: "nexus", Order: 1000}, Title: "Copy conversation", Category: "Live", Effects: true,
		Description: "Copies every message of one conversation into another, oldest first, each under its author with the time it was written, its thread and its files, marked copied so nobody is told of it again (forge 26m-3: a conversation of two carried into one of several, whole). Running again adds only what is missing. For the app's own triggers, after the command that asked has checked that whoever asked is in the first conversation. In a test run it copies nothing.",
		Example:     "Copy conversation from the direct one into the one just made, before anybody is let into it",
		Tags:        []string{"nexus", "conversation", "copy", "history"},
		Kinds:       []string{livenodes.KindTrigger},
		Sample:      cognition.Values{"count": 12.0},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("from", "From", "string", "The id of the conversation to copy"),
			cognition.DataPin("to", "To", "string", "The id of the conversation to copy into"),
			cognition.DataPin("part", "Stretch", "string", "The stretch of the new conversation the copies belong to"),
		}, Out: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			cognition.DataPin("count", "Count", "number", "How many messages were copied, leaving out replies in threads")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			if x.Principal.Kind != features.PrincipalApp && x.Principal.Kind != features.PrincipalService {
				return nil, "", errors.New("only the app copies a conversation")
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"count": 0.0}, cognition.Then, nil
			}
			from, to, part := text(in["from"]), text(in["to"]), text(in["part"])
			if from == "" || to == "" || from == to {
				return nil, "", errors.New("name both conversations")
			}
			n, err := deps().Copy(x.Context(), x.Principal.TenantID, from, to, part)
			if err != nil {
				return nil, "", fmt.Errorf("copying the conversation: %w", err)
			}
			return cognition.Values{"count": float64(n)}, cognition.Then, nil
		},
	})
}

func (d Deps) people(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
	ctx, tenant := x.Context(), x.Principal.TenantID
	var ids []string
	for _, v := range list(in["people"]) {
		if id := text(v); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	found, err := d.Blocks(ctx, tenant, ids)
	if err != nil {
		return nil, "", err
	}
	blocks, guests, strangers, names := []any{}, []any{}, []any{}, map[string]any{}
	for _, b := range found {
		blocks = append(blocks, map[string]any{"by": b.By, "user": b.User})
	}
	known := map[string]data.Member{}
	if d.Records.Members != nil {
		for _, m := range d.Records.Members(tenant) {
			known[strconv.FormatUint(m.ID, 10)] = m
		}
	}
	// Who runs a global space need not be a member there (forge 099-064)
	var others []uint64
	for _, id := range ids {
		if n, err := strconv.ParseUint(id, 10, 64); err == nil && known[id].ID == 0 {
			others = append(others, n)
		}
	}
	var named map[uint64]data.User
	if d.Records.Users != nil && len(others) > 0 {
		named = d.Records.Users(tenant, others)
	}
	for _, id := range ids {
		m, ok := known[id]
		if n, err := strconv.ParseUint(id, 10, 64); !ok && err == nil {
			m.User = named[n]
		}
		switch {
		case !ok && d.Records.Members != nil:
			strangers = append(strangers, id)
		case m.Guest:
			guests = append(guests, id)
		}
		if names[id] = m.DisplayName; m.DisplayName == "" {
			names[id] = m.Username
		}
	}
	hidden := []any{}
	if ch := object(in["channel"]); ch != nil {
		who := x.Principal
		if u := text(in["user"]); u != "" && (who.Kind == features.PrincipalApp || who.Kind == features.PrincipalService) {
			id, err := strconv.ParseUint(u, 10, 64)
			if err != nil {
				return nil, "", fmt.Errorf("%q is no user id", u)
			}
			who = authz.MarkGuest(ctx, features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: tenant})
		}
		for _, n := range Hidden(ctx, who, text(ch["_id"]), number(ch["part"])) {
			hidden = append(hidden, float64(n))
		}
	}
	return cognition.Values{"blocks": blocks, "guests": guests, "strangers": strangers, "names": names, "hidden": hidden}, "", nil
}
