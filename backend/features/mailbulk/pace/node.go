package pace

import (
	"context"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/nats-io/nats.go/jetstream"
)

// NodeID is the Send allowance node's type.
const NodeID = "mail.bulkPace"

// JetStreamFor gives a tenant's JetStream.
type JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)

// Left says how many sends a connection has left whatever its tenant sets,
// and when it has more; limited is false for one without such a limit, as
// every connection to a provider account of the tenant's own is.
type Left func(ctx context.Context, tenant uint64, connection string) (left int, more time.Time, limited bool, err error)

// Contribute registers the Send allowance node; js and what else limits a
// connection are read late.
func Contribute(reg *extensions.Registry, js func() JetStreamFor, also ...Left) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NodeID, Source: "mailbulk", Order: 968}, Title: "Send allowance", Category: "Connectors",
		Description: "Takes up to count bulk sends from a connection's shared allowance (forge 62c-1c): its daily cap (sends a UTC day, 0 for none) and pace (sends a second, 0 for none), kept in the tenant's JetStream so every process sending through the connection shares them; a connection to Axiom's own bulk mail (forge 62c-3) is also held to what is left of its month. What is granted is reserved: send that many after waitMs. Granted 0 means the day's cap or the month's emails are spent, or the pace is more than four minutes behind: ask again at resumeAt.",
		Example:     "Send allowance for the batch's 50 recipients on the send's connection, then wait waitMs and send the first granted",
		Tags:        []string{"email", "bulk", "rate limit", "pace"},
		Kinds:       []string{livenodes.KindAction, cognition.KindFunction},
		External:    true,
		Sample:      cognition.Values{"granted": float64(1), "waitMs": float64(0), "usedToday": float64(1), "resumeAt": ""},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("connection", "Connection", "string", "The mail.bulk connection's id"),
				cognition.DataPin("count", "Count", "number", "How many sends are wanted"),
				{ID: "daily", Name: "Daily cap", Type: "number", Optional: true, Description: "Sends a UTC day through the connection; 0 or unset for none"},
				{ID: "perSecond", Name: "Per second", Type: "number", Optional: true, Description: "Sends a second through the connection; 0 or unset for no pace"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("granted", "Granted", "number", "How many may be sent now, after waitMs"),
				cognition.DataPin("waitMs", "Wait", "number", "Milliseconds to wait before sending"),
				cognition.DataPin("usedToday", "Used today", "number", "Sends counted today, this grant's included"),
				cognition.DataPin("resumeAt", "Resume at", "string", "When granted is 0: when to ask again, RFC 3339; else empty"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			conn, _ := cognition.Get[string](in, "connection")
			count, _ := cognition.Get[float64](in, "count")
			daily, _ := cognition.Get[float64](in, "daily")
			per, _ := cognition.Get[float64](in, "perSecond")
			conn = strings.TrimSpace(conn)
			if conn == "" || count <= 0 {
				return cognition.Values{"granted": float64(0), "waitMs": float64(0), "usedToday": float64(0), "resumeAt": ""}, "", nil
			}
			for _, l := range also {
				left, more, limited, err := l(x.Context(), x.Principal.TenantID, conn)
				if err != nil {
					return nil, "", err
				}
				if limited && left <= 0 {
					return cognition.Values{"granted": float64(0), "waitMs": float64(0), "usedToday": float64(0), "resumeAt": more.Format(time.RFC3339)}, "", nil
				}
				if limited {
					count = min(count, float64(left))
				}
			}
			var j JetStreamFor
			if js != nil {
				j = js()
			}
			if j == nil {
				return cognition.Values{"granted": count, "waitMs": float64(0), "usedToday": float64(0), "resumeAt": ""}, "", nil
			}
			s, err := j(x.Context(), x.Principal.TenantID)
			if err != nil {
				return nil, "", err
			}
			kv, err := Open(x.Context(), s, x.Principal.TenantID)
			if err != nil {
				return nil, "", err
			}
			g, err := Take(x.Context(), kv, conn, int(count), Limits{Daily: int(daily), PerSecond: per}, time.Now())
			if err != nil {
				return nil, "", err
			}
			resume := ""
			if g.Granted == 0 {
				resume = g.ResumeAt.Format(time.RFC3339)
			}
			return cognition.Values{"granted": float64(g.Granted), "waitMs": float64(g.Wait), "usedToday": float64(g.UsedToday), "resumeAt": resume}, "", nil
		},
	})
}
