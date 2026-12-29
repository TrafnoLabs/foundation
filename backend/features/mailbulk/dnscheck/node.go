package dnscheck

import (
	"context"
	"net"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// NodeID is the Check sending domain node's type.
const NodeID = "mail.domainCheck"

// Static is a Resolver over fixed records, for tests and fixtures: a name
// it does not hold is not found.
type Static struct {
	TXT   map[string][]string
	CNAME map[string]string
}

// LookupTXT gives the name's TXT values.
func (s Static) LookupTXT(_ context.Context, n string) ([]string, error) {
	if v, ok := s.TXT[norm(n)]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Name: n, IsNotFound: true}
}

// LookupCNAME gives the name's CNAME target.
func (s Static) LookupCNAME(_ context.Context, n string) (string, error) {
	if v, ok := s.CNAME[norm(n)]; ok {
		return v, nil
	}
	return "", &net.DNSError{Name: n, IsNotFound: true}
}

// Contribute registers the Check sending domain node; resolver is read
// late, net.DefaultResolver when it or what it gives is nil.
func Contribute(reg *extensions.Registry, resolver func() Resolver) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NodeID, Source: "mailbulk", Order: 969}, Title: "Check sending domain", Category: "Connectors",
		Description: "Checks a sending domain's DNS the way receiving mail servers will: the records the provider asked for (records from mail.bulk's identity.status: DKIM CNAMEs or TXTs), one SPF record and a DMARC policy, which Gmail and Yahoo require of bulk senders. Gives the report, each check with its host, what was found, ok, missing, wrong, warn or unknown, and in plain words what to fix at the DNS host; ready when nothing that blocks sending fails.",
		Example:     "Check sending domain ledgerly.test with the records identity.status gave, then show the report's checks",
		Tags:        []string{"email", "bulk", "dns", "spf", "dkim", "dmarc", "deliverability"},
		Kinds:       []string{livenodes.KindAction, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent},
		External:    true,
		Sample:      cognition.Values{"report": map[string]any{"domain": "ledgerly.test", "ready": true, "checks": []any{}}, "ready": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				cognition.DataPin("domain", "Domain", "string", "The sending domain, e.g. news.example.com"),
				{ID: "records", Name: "Records", Type: "json", Optional: true, Description: "The records the provider asks for (identity.status's records)"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("report", "Report", "json", "{domain, ready, checks: [{name, type, host, want, found, status, fix, blocker}]}"),
				cognition.DataPin("ready", "Ready", "bool", "Whether nothing that blocks sending fails"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			domain, _ := cognition.Get[string](in, "domain")
			records, _ := cognition.Get[[]mailbulk.Record](in, "records")
			domain = strings.TrimSpace(domain)
			if domain == "" || strings.ContainsAny(domain, " /@") {
				return cognition.Values{"report": map[string]any{"domain": domain, "ready": false, "checks": []any{}, "problem": "give a domain such as news.example.com"}, "ready": false}, "", nil
			}
			var r Resolver
			if resolver != nil {
				r = resolver()
			}
			if r == nil {
				r = net.DefaultResolver
			}
			rep := Run(x.Context(), r, domain, records)
			return cognition.Values{"report": rep, "ready": rep.Ready}, "", nil
		},
	})
}
