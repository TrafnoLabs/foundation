// Package contracttest is the suite every mail.bulk@1 type passes (forge
// 62c-1a): the Bulk mail test server here, Amazon SES against its
// simulator in 62c-1b.
package contracttest

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/mailbulk"
)

// Caller calls one mail.bulk operation of the type under test.
type Caller func(op string, args any) (json.RawMessage, error)

// Options say what the suite may use.
type Options struct {
	// Domain is a domain the account may send from; Verify, when set,
	// verifies it first (the test server's verify).
	Domain string
	Verify func(domain string) error
	// Unverified is a domain the account may not send from; "" skips the
	// step.
	Unverified string
	// To is an address that delivers (the suite adds +tags to it, so the
	// provider must take them); Bounce one that bounces permanently.
	To, Bounce string
	// Events gives the events a message has had so far, by name; nil
	// skips the bounce step.
	Events func(messageID string) ([]string, error)
	// Key is the prefix of the keys the suite sends under; "ct" when
	// empty. A real run passes a new one each time.
	Key string
}

// Code is the connector error code of err, "" for another error.
func Code(err error) string {
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

type results struct {
	Results []mailbulk.Result `json:"results"`
}

func plus(addr, tag string) string {
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == '@' {
			return addr[:i] + "+" + tag + addr[i:]
		}
	}
	return addr
}

// Run runs the suite: check signs in; identity.status gives the domain
// verified with its records and refuses a non-domain; a send is accepted
// per recipient, the same batch key gives the same results, a recipient
// key sent before is a duplicate with its first message's id; a bad
// address is rejected alone; an unverified from domain and too many
// recipients are invalid; a permanent bounce comes back as an event.
func Run(t *testing.T, call Caller, o Options) {
	t.Helper()
	if o.Key == "" {
		o.Key = "ct"
	}
	must := func(op string, args any, into any) {
		t.Helper()
		raw, err := call(op, args)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if into != nil {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatalf("%s gave %s: %v", op, raw, err)
			}
		}
	}
	refused := func(code, op string, args any) {
		t.Helper()
		if _, err := call(op, args); Code(err) != code {
			t.Fatalf("%s: want %s, got %v", op, code, err)
		}
	}
	must("check", map[string]any{}, nil)

	if o.Verify != nil {
		if err := o.Verify(o.Domain); err != nil {
			t.Fatal(err)
		}
	}
	var id mailbulk.Identity
	must("identity.status", map[string]any{"domain": o.Domain}, &id)
	if !id.Verified || id.Domain != o.Domain || len(id.Records) == 0 {
		t.Fatalf("identity.status gave %+v", id)
	}
	refused(connectors.CodeInvalid, "identity.status", map[string]any{"domain": "not a domain"})

	from := "news@" + o.Domain
	send := func(key string, recipients ...map[string]any) map[string]any {
		return map[string]any{"key": key, "from": from, "fromName": "Contract suite", "subject": "Hello {{name}}", "text": "Hi {{name}}, your plan is {{plan}}.", "html": "<p>Hi {{name}}</p>", "tags": []string{"contracttest"}, "recipients": recipients}
	}
	// A type may refuse marketing mail without a way to unsubscribe
	unsubscribe := map[string]string{"List-Unsubscribe": "<https://example.com/u/1>"}
	r1 := map[string]any{"key": o.Key + "-r1", "to": plus(o.To, o.Key+"r1"), "name": "Dana", "merge": map[string]string{"plan": "Team"}, "headers": unsubscribe}
	r2 := map[string]any{"key": o.Key + "-r2", "to": plus(o.To, o.Key+"r2"), "headers": unsubscribe}
	var first results
	must("send", send(o.Key+"-b1", r1, r2), &first)
	if len(first.Results) != 2 {
		t.Fatalf("send gave %+v", first)
	}
	for _, r := range first.Results {
		if r.Status != mailbulk.Accepted || r.MessageID == "" {
			t.Fatalf("send gave %+v", first)
		}
	}
	var again results
	must("send", send(o.Key+"-b1", r1, r2), &again)
	if fmt.Sprint(again) != fmt.Sprint(first) {
		t.Fatalf("the same batch key gave %+v, then %+v", first, again)
	}
	var dup results
	must("send", send(o.Key+"-b2", r1), &dup)
	if len(dup.Results) != 1 || dup.Results[0].Status != mailbulk.Duplicate || dup.Results[0].MessageID != first.Results[0].MessageID {
		t.Fatalf("a recipient key sent before gave %+v", dup)
	}

	var mixed results
	must("send", send(o.Key+"-b3", map[string]any{"key": o.Key + "-bad", "to": "not an address", "headers": unsubscribe}, map[string]any{"key": o.Key + "-r3", "to": plus(o.To, o.Key+"r3"), "headers": unsubscribe}), &mixed)
	if len(mixed.Results) != 2 || mixed.Results[0].Status != mailbulk.Rejected || mixed.Results[0].Reason == "" || mixed.Results[1].Status != mailbulk.Accepted {
		t.Fatalf("a bad address gave %+v", mixed)
	}

	if o.Unverified != "" {
		s := send(o.Key+"-b4", map[string]any{"key": o.Key + "-r4", "to": o.To})
		s["from"] = "news@" + o.Unverified
		refused(connectors.CodeInvalid, "send", s)
	}
	many := make([]map[string]any, mailbulk.MaxBatch+1)
	for i := range many {
		many[i] = map[string]any{"key": fmt.Sprintf("%s-m%d", o.Key, i), "to": o.To}
	}
	refused(connectors.CodeInvalid, "send", send(o.Key+"-b5", many...))
	refused(connectors.CodeInvalid, "send", map[string]any{"key": o.Key + "-b6", "from": from, "subject": "", "text": "x", "recipients": []map[string]any{r2}})

	if o.Events == nil || o.Bounce == "" {
		return
	}
	var b results
	must("send", send(o.Key+"-b7", map[string]any{"key": o.Key + "-bounce", "to": o.Bounce}), &b)
	if len(b.Results) != 1 || b.Results[0].Status != mailbulk.Accepted {
		t.Fatalf("send to %s gave %+v", o.Bounce, b)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		evs, err := o.Events(b.Results[0].MessageID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(evs, "bounced") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no bounce for %s: %v", o.Bounce, evs)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
