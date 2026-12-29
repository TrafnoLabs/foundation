package enrichment

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
)

// MXResolver reads a domain's mail servers; net.DefaultResolver is one.
type MXResolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
}

// StaticMX is an MXResolver over fixed records, for tests and fixtures:
// a domain it does not hold has no mail servers; one mapped to nil fails
// as DNS being unreachable.
type StaticMX map[string][]string

// LookupMX gives the domain's mail servers.
func (s StaticMX) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	hosts, ok := s[strings.ToLower(strings.TrimSuffix(name, "."))]
	if !ok {
		return nil, &net.DNSError{Name: name, IsNotFound: true, Err: "no such host"}
	}
	if hosts == nil {
		return nil, &net.DNSError{Name: name, IsTimeout: true, Err: "i/o timeout"}
	}
	out := make([]*net.MX, len(hosts))
	for i, h := range hosts {
		out[i] = &net.MX{Host: h, Pref: uint16(10 * (i + 1))}
	}
	return out, nil
}

// disposable are throwaway mail services; webmail free personal ones.
var disposable = set("mailinator.com", "guerrillamail.com", "guerrillamail.net", "10minutemail.com", "tempmail.com", "temp-mail.org", "trashmail.com",
	"yopmail.com", "sharklasers.com", "getnada.com", "dispostable.com", "maildrop.cc", "throwawaymail.com", "fakeinbox.com", "mailnesia.com",
	"mintemail.com", "mohmal.com", "emailondeck.com", "tempinbox.com", "spamgourmet.com", "burnermail.io", "33mail.com", "moakt.com", "tempr.email", "discard.email")

var webmail = set("gmail.com", "googlemail.com", "yahoo.com", "ymail.com", "outlook.com", "hotmail.com", "live.com", "msn.com", "icloud.com", "me.com",
	"mac.com", "aol.com", "proton.me", "protonmail.com", "gmx.com", "gmx.net", "web.de", "mail.com", "zoho.com", "yandex.com", "yandex.ru", "fastmail.com", "hey.com", "qq.com", "163.com")

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// IsWebmail says whether a domain is a free personal mail service.
func IsWebmail(domain string) bool { return webmail[strings.ToLower(domain)] }

// Syntax checks an address's form (RFC 5321's limits, a dotted domain);
// it gives the reason when it fails.
func Syntax(email string) (string, bool) {
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 || strings.Count(email, "@") != 1 {
		return "it has no single @ with a name and a domain", false
	}
	local, domain := email[:at], email[at+1:]
	switch {
	case len(email) > 254 || len(local) > 64:
		return "it is longer than an address may be", false
	case strings.ContainsAny(email, " \t\r\n<>(),;:\\\"[]"):
		return "it holds a character an address cannot", false
	case strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, ".."):
		return "its name has a misplaced dot", false
	case !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, ".."):
		return "its domain is not a domain", false
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "its domain is not a domain", false
		}
	}
	return "", true
}

// VerifyEmail tells, without a provider, whether an address can take
// mail: its form, whether its domain is a throwaway service, and whether
// the domain has mail servers (MX, or a null MX saying it takes none).
// valid here means only that the domain takes mail; whether the mailbox
// exists is a provider's email.verify. A DNS failure gives unknown.
func VerifyEmail(ctx context.Context, r MXResolver, email string) Verification {
	email = strings.ToLower(strings.TrimSpace(email))
	out := Verification{Email: email}
	if why, ok := Syntax(email); !ok {
		out.Status, out.Reason = Invalid, why
		return out
	}
	domain := email[strings.LastIndex(email, "@")+1:]
	if disposable[domain] {
		out.Status, out.Reason = Disposable, domain+" is a throwaway mail service"
		return out
	}
	mx, err := r.LookupMX(ctx, domain)
	var dnsErr *net.DNSError
	switch {
	case err != nil && errors.As(err, &dnsErr) && dnsErr.IsNotFound:
		out.Status, out.Reason = Invalid, domain+" has no mail servers"
		return out
	case err != nil:
		out.Status, out.Reason = Unknown, "the domain's mail servers could not be looked up just now"
		return out
	case len(mx) == 0 || (len(mx) == 1 && (mx[0].Host == "." || mx[0].Host == "")):
		out.Status, out.Reason = Invalid, domain+" takes no mail"
		return out
	}
	if webmail[domain] {
		out.Status, out.Reason = Webmail, domain+" is a free personal mail service"
		return out
	}
	out.Status, out.Reason = Valid, domain+" takes mail (the mailbox itself is not checked)"
	return out
}

// VerifyNodeID is the Verify email node's type.
const VerifyNodeID = "enrich.verifyEmail"

// MaxVerify is how many addresses one Verify email run takes.
const MaxVerify = 500

// ContributeVerify registers the Verify email node; resolver is read
// late, net.DefaultResolver when it or what it gives is nil.
func ContributeVerify(reg *extensions.Registry, resolver func() MXResolver) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: VerifyNodeID, Source: "enrichment", Order: 971}, Title: "Verify email", Category: "Connectors",
		Description: "Checks addresses without a provider and without sending mail: each address's form, whether its domain is a throwaway service, and whether the domain has mail servers. Gives each address's status: valid (the domain takes mail; the mailbox itself is a provider's email.verify), invalid (with why), disposable, webmail (a free personal service, kept but not a work address) or unknown (DNS could not be read). Up to 500 at once, for imports.",
		Example:     "Verify email for the imported rows' emails, then skip the rows whose status is invalid or disposable",
		Tags:        []string{"email", "verification", "import", "crm", "dns"},
		Kinds:       []string{livenodes.KindAction, uinodes.KindHandler, cognition.KindFunction, cognition.KindAgent, livenodes.KindTrigger},
		External:    true,
		Sample:      cognition.Values{"result": map[string]any{"email": "ada@northwind.test", "status": "valid", "cost": 0}, "results": []any{}, "valid": true},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "email", Name: "Email", Type: "string", Optional: true, Description: "One address"},
				{ID: "emails", Name: "Emails", Type: "json", Optional: true, Description: "Several addresses, a list of strings (at most 500)"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("result", "Result", "json", "The one address's {email, status, reason, cost}"),
				cognition.DataPin("results", "Results", "json", "Each of the addresses' {email, status, reason, cost}, in order"),
				cognition.DataPin("valid", "Valid", "bool", "Whether the one address, or every address, may take mail (valid or webmail)"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			one, _ := cognition.Get[string](in, "email")
			many, _ := cognition.Get[[]string](in, "emails")
			if len(many) > MaxVerify {
				return nil, "", errors.New("Verify email takes at most 500 addresses at once")
			}
			var r MXResolver
			if resolver != nil {
				r = resolver()
			}
			if r == nil {
				r = net.DefaultResolver
			}
			// A run with a deadline, such as a page's handler, keeps half of
			// what is left for its other steps: what is not looked up by then
			// is unknown, rather than the whole run failing
			wait := 30 * time.Second
			if end, ok := x.Context().Deadline(); ok {
				wait = min(wait, time.Until(end)/2)
			}
			ctx, cancel := context.WithTimeout(x.Context(), wait)
			defer cancel()
			r = &cached{r: r, seen: map[string]result{}}
			all := many
			if one != "" {
				all = append([]string{one}, many...)
			}
			results := make([]Verification, len(all))
			var wg sync.WaitGroup
			sem := make(chan struct{}, 32)
			for i, e := range all {
				wg.Add(1)
				sem <- struct{}{}
				go func() {
					defer wg.Done()
					defer func() { <-sem }()
					results[i] = VerifyEmail(ctx, r, e)
				}()
			}
			wg.Wait()
			valid := len(results) > 0
			for _, v := range results {
				if v.Status != Valid && v.Status != Webmail {
					valid = false
				}
			}
			out := cognition.Values{"results": results, "valid": valid}
			if one != "" {
				out["result"] = results[0]
				out["results"] = results[1:]
				out["valid"] = results[0].Status == Valid || results[0].Status == Webmail
			} else {
				out["result"] = nil
			}
			return out, "", nil
		},
	})
}

type result struct {
	mx  []*net.MX
	err error
}

// cached asks each domain once per run.
type cached struct {
	r    MXResolver
	mu   sync.Mutex
	seen map[string]result
}

func (c *cached) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	c.mu.Lock()
	v, ok := c.seen[name]
	c.mu.Unlock()
	if ok {
		return v.mx, v.err
	}
	mx, err := c.r.LookupMX(ctx, name)
	c.mu.Lock()
	c.seen[name] = result{mx, err}
	c.mu.Unlock()
	return mx, err
}
