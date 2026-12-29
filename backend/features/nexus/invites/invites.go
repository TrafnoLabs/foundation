// Package invites holds what the Nexus app's invitations need beyond its
// blueprints (forge 68c-1, documentation/Nexus.md › Changed in forge
// 68c-1): open invites' short codes, unique in the whole deployment, and
// the mail a personal invite sends, through the tenant's own sender or the
// deployment's. Both are nodes only the Nexus app's graphs may use.
package invites

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/nats-io/nats.go/jetstream"
)

// The nodes' ids.
const (
	CodeID = "nexus.inviteCode"
	MailID = "nexus.inviteMail"
	// LeaveID is Leave tenant (forge 68c-2).
	LeaveID = "nexus.leaveTenant"
	// JoinURLID is Join link address (forge 66g-1).
	JoinURLID = "nexus.joinUrl"
	// AppID is the only app whose graphs may use them.
	AppID = "nexus"
)

// codesBucket maps each open invite's code to its tenant and invite, in
// the services account, since a code is typed on the guest host before
// anyone knows the tenant.
const codesBucket = "nexus_invite_codes"

// Alphabet is the codes' 31 letters and digits, without look-alikes (no
// 0, O, 1, I, L).
const Alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// CodeLength is an open invite's code's length.
const CodeLength = 8

// Mail is a mail the deployment or the tenant sends.
type Mail struct {
	To, Subject, Body string
}

// Deps are the nodes' dependencies.
type Deps struct {
	// JetStream is the services account's.
	JetStream jetstream.JetStream
	// Member is the member (not a guest) of the tenant with this email.
	Member func(ctx context.Context, tenant uint64, email string) (uint64, bool)
	// TenantName is the tenant's name, for the mail.
	TenantName func(ctx context.Context, tenant uint64) string
	// UserName is how the inviter is named, for the mail.
	UserName func(ctx context.Context, user uint64) string
	// Hosts are the guest hosts; the first is where links point.
	Hosts func(ctx context.Context) []string
	// Send mails through the tenant's connection, or through the
	// deployment's sender when connection is empty.
	Send func(ctx context.Context, tenant uint64, connection string, m Mail) error
	// LeaveTenant takes away the user's guest membership of the tenant
	// when they are a guest who only joined spaces (forge 68c-2); a member,
	// or a guest holding other roles, is left as they are.
	LeaveTenant func(ctx context.Context, tenant, user uint64) (bool, error)
}

// Target is an invite's code entry.
type Target struct {
	Tenant uint64 `json:"tenant"`
	Invite string `json:"invite"`
}

func kv(ctx context.Context, js jetstream.JetStream) (jetstream.KeyValue, error) {
	if js == nil {
		return nil, errors.New("invites: no JetStream")
	}
	b, err := js.KeyValue(ctx, codesBucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		b, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: codesBucket, History: 1, Description: "Nexus open invites' codes"}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			b, err = js.KeyValue(ctx, codesBucket)
		}
	}
	return b, err
}

func newCode() (string, error) {
	b := make([]byte, CodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, CodeLength)
	for i, v := range b {
		out[i] = Alphabet[int(v)%len(Alphabet)]
	}
	return string(out), nil
}

// Normalize is a code as typed: upper case, without spaces or dashes.
func Normalize(code string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code)))
}

// Reserve gives the invite its code, the same each time for one invite,
// unique in the deployment.
func Reserve(ctx context.Context, js jetstream.JetStream, tenant uint64, invite string) (string, error) {
	b, err := kv(ctx, js)
	if err != nil {
		return "", err
	}
	back := fmt.Sprintf("invite.%d.%s", tenant, invite)
	if e, err := b.Get(ctx, back); err == nil {
		return string(e.Value()), nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return "", err
	}
	raw, _ := json.Marshal(Target{Tenant: tenant, Invite: invite})
	for try := 0; try < 10; try++ {
		code, err := newCode()
		if err != nil {
			return "", err
		}
		if _, err := b.Create(ctx, "code."+code, raw); errors.Is(err, jetstream.ErrKeyExists) {
			continue
		} else if err != nil {
			return "", err
		}
		if _, err := b.Create(ctx, back, []byte(code)); errors.Is(err, jetstream.ErrKeyExists) {
			// another decision of the same command got there first
			_ = b.Delete(ctx, "code."+code)
			e, err := b.Get(ctx, back)
			if err != nil {
				return "", err
			}
			return string(e.Value()), nil
		} else if err != nil {
			return "", err
		}
		return code, nil
	}
	return "", errors.New("invites: no free code")
}

// Lookup finds an open invite by its code.
func Lookup(ctx context.Context, js jetstream.JetStream, code string) (Target, bool, error) {
	b, err := kv(ctx, js)
	if err != nil {
		return Target{}, false, err
	}
	e, err := b.Get(ctx, "code."+Normalize(code))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return Target{}, false, nil
	}
	if err != nil {
		return Target{}, false, err
	}
	var t Target
	if err := json.Unmarshal(e.Value(), &t); err != nil {
		return Target{}, false, err
	}
	return t, true, nil
}

// JoinURL is the link a personal invite mails: the first guest host's
// /join/<token>.
func JoinURL(hosts []string, token string) string {
	if len(hosts) == 0 {
		return "/join/" + token
	}
	return "https://" + hosts[0] + "/join/" + token
}

func nexusOnly(p features.Principal) bool {
	return p.Kind == features.PrincipalService || (p.Kind == features.PrincipalApp && p.App == AppID)
}

// Contribute registers the nodes.
func Contribute(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CodeID, Source: "nexus", Order: 990}, Title: "Invite code", Category: "Messaging",
		Description: "The short code of an open Nexus invite: eight letters and digits without look-alikes, unique in the whole deployment so the guest host finds the invite by it alone, and the same each time for one invite (a command decided again gets the same code). Only the Nexus app's graphs use it.",
		Example:     "Invite code of the new invite's id, stored as its code",
		Tags:        []string{"invite", "code", "nexus", "guest"},
		Kinds:       []string{livenodes.KindCommand},
		Sample:      cognition.Values{"code": "K7RM4QXP"},
		Pins: cognition.Pins{
			In:  []cognition.Pin{cognition.DataPin("invite", "Invite", "string", "The invite's id")},
			Out: []cognition.Pin{cognition.DataPin("code", "Code", "string", "The code")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			invite, _ := cognition.Get[string](in, "invite")
			p := x.Principal
			if strings.TrimSpace(invite) == "" {
				return cognition.Values{"code": ""}, "", nil
			}
			if x.Owner != "app:"+AppID {
				return nil, "", errors.New("only the Nexus app's graphs make invite codes")
			}
			code, err := Reserve(x.Context(), deps().JetStream, p.TenantID, invite)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"code": code}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: MailID, Source: "nexus", Order: 991}, Title: "Mail an invite", Category: "Messaging",
		Description: "Sends a personal Nexus invite, as the Nexus app only: when the address is a member's of the tenant it sends nothing and gives the member, whom the app adds at once; otherwise it mails the join link on the guest host, naming the space, the tenant and who invited, through the tenant's invite connection when one is set, else the deployment's sender. Its text is fixed, so no graph sends other mail through it.",
		Example:     "Mail an invite for a new personal invite, then add the member it names",
		Tags:        []string{"invite", "mail", "nexus", "guest"},
		Kinds:       []string{livenodes.KindTrigger},
		Effects:     true, External: true,
		Sample: cognition.Values{"member": "", "sent": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("email", "Email", "string", "The invited address"),
				cognition.DataPin("token", "Token", "string", "The invite's token, for the link"),
				cognition.DataPin("space", "Space", "string", "The space's name"),
				cognition.DataPin("by", "By", "string", "Who invited: their user id"),
				{ID: "connection", Name: "Connection", Type: "string", Optional: true, Description: "The tenant's mail.transport@1 connection for invites; the deployment's sender when empty"},
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""), cognition.ExecPin("failed", "Failed"),
				cognition.DataPin("member", "Member", "string", "The member's user id when the address is a member's of the tenant; else empty"),
				cognition.DataPin("sent", "Sent", "bool", "Whether the mail was sent"),
				cognition.DataPin("error", "Error", "string", "Why it could not be sent"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			p := x.Principal
			if !nexusOnly(p) {
				return cognition.Values{"error": "only the Nexus app mails invites"}, "failed", nil
			}
			d := deps()
			email, _ := cognition.Get[string](in, "email")
			token, _ := cognition.Get[string](in, "token")
			space, _ := cognition.Get[string](in, "space")
			by, _ := cognition.Get[string](in, "by")
			connection, _ := cognition.Get[string](in, "connection")
			email = strings.TrimSpace(email)
			if !strings.Contains(email, "@") || token == "" {
				return cognition.Values{"error": "an invite needs an email address and a token"}, "failed", nil
			}
			ctx := x.Context()
			if d.Member != nil {
				if id, ok := d.Member(ctx, p.TenantID, email); ok {
					return cognition.Values{"member": strconv.FormatUint(id, 10), "sent": false}, cognition.Then, nil
				}
			}
			if d.Send == nil {
				return cognition.Values{"error": "no mail sender is set"}, "failed", nil
			}
			tenant := ""
			if d.TenantName != nil {
				tenant = d.TenantName(ctx, p.TenantID)
			}
			var hosts []string
			if d.Hosts != nil {
				hosts = d.Hosts(ctx)
			}
			where := space
			if tenant != "" {
				where = space + " (" + tenant + ")"
			}
			who := "You are invited"
			if id, err := strconv.ParseUint(by, 10, 64); err == nil && d.UserName != nil {
				if name := d.UserName(ctx, id); name != "" {
					who = name + " invited you"
				}
			}
			m := Mail{To: email, Subject: "Join " + where,
				Body: who + " to join " + where + ".\n\nOpen this link to join; we will email you a code to confirm it is you:\n" + JoinURL(hosts, token) + "\n\nIf you did not expect this, you can ignore this email."}
			if err := d.Send(ctx, p.TenantID, connection, m); err != nil {
				return cognition.Values{"error": err.Error(), "sent": false}, "failed", nil
			}
			return cognition.Values{"member": "", "sent": true}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: LeaveID, Source: "nexus", Order: 992}, Title: "Leave tenant", Category: "Messaging",
		Description: "Takes away a space guest's membership of the run's tenant, as the Nexus app only, once they are in none of its spaces: a guest who only joined spaces leaves the tenant, losing its grants and sessions; a member of the tenant, or a guest the tenant added for other work, is left as they are.",
		Example:     "Leave tenant for a person whose last space membership went",
		Tags:        []string{"guest", "space", "nexus", "leave"},
		Kinds:       []string{livenodes.KindTrigger},
		Effects:     true,
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("user", "User", "string", "The person's user id"),
			},
			Out: []cognition.Pin{
				cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("left", "Left", "bool", "Whether a guest membership was taken away"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			p := x.Principal
			if !nexusOnly(p) {
				return nil, "", errors.New("only the Nexus app takes guests out of a tenant")
			}
			s, _ := cognition.Get[string](in, "user")
			id, err := strconv.ParseUint(s, 10, 64)
			d := deps()
			if err != nil || d.LeaveTenant == nil {
				return cognition.Values{"left": false}, cognition.Then, nil
			}
			left, err := d.LeaveTenant(x.Context(), p.TenantID, id)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"left": left}, cognition.Then, nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: JoinURLID, Source: "nexus", Order: 995}, Title: "Join link address", Category: "Messaging",
		Description: "The address a personal invite's link opens: the first guest host followed by /join/<token>, for an inviter who mails a quiet invite's link from their own mailbox. Gives problem, and an empty url, when the token is empty or no guest host is set.",
		Example:     "Join link address of the quiet invite's token, then put url in the email",
		Tags:        []string{"invite", "join", "link", "url", "guest"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.DataPin("token", "Token", "string", "The invite's token")},
			Out: []cognition.Pin{
				cognition.DataPin("url", "Address", "string", "The join page's full address, or empty"),
				cognition.DataPin("problem", "Problem", "string", "Why there is no address, or empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			token, _ := cognition.Get[string](in, "token")
			token = strings.TrimSpace(token)
			if token == "" {
				return cognition.Values{"url": "", "problem": "the invite has no token"}, "", nil
			}
			hosts := identity.GuestHosts(x.Context())
			if len(hosts) == 0 {
				return cognition.Values{"url": "", "problem": "no guest host is set, so invites have no address"}, "", nil
			}
			return cognition.Values{"url": JoinURL(hosts, token), "problem": ""}, "", nil
		},
	})
}
