package ses_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/mailbulk"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses"
	"github.com/SgtFlame/foundation/backend/features/mailbulk/ses/sessim"
)

// One account sending for two businesses: each only from its own domain,
// each message's tags back with its events, and SES stopping one alone.
func TestTenants(t *testing.T) {
	sim := sessim.New()
	defer sim.Close()
	x, err := ses.Open(conn(sim.Settings()), sim.Options())
	if err != nil {
		t.Fatal(err)
	}
	id, err := x.AddIdentity(ctx(), "maya.test")
	if err != nil || id.Verified || len(id.Records) != 3 {
		t.Fatalf("%+v %v", id, err)
	}
	if again, err := x.AddIdentity(ctx(), "maya.test"); err != nil || len(again.Records) != 3 {
		t.Fatalf("%+v %v", again, err)
	}
	sim.Verify("maya.test")
	batch := mailbulk.Send{Key: "b", From: "news@maya.test", Subject: "Hi", Text: "Hi", Recipients: []mailbulk.Recipient{{Key: "r1", To: "success@simulator.amazonses.com"}}}
	as := ses.As{Tenant: "t5", Tags: map[string]string{"axiomTenant": "5"}}
	if err := x.Associate(ctx(), "t9", "other.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Send(ctx(), batch, ses.As{Tenant: "t9"}); err == nil {
		t.Fatal("sent from a domain that is another's")
	}
	for range 2 { // done again, it changes nothing
		if err := x.Associate(ctx(), "t5", "maya.test"); err != nil {
			t.Fatal(err)
		}
	}
	res, err := x.Send(ctx(), batch, as)
	if err != nil || len(res) != 1 || res[0].Status != mailbulk.Accepted {
		t.Fatalf("%+v %v", res, err)
	}
	var m ses.SNSMessage
	_ = json.Unmarshal(sim.Notifications(res[0].MessageID)[0].Body, &m)
	if tags := ses.TagsOf(m); tags["axiomTenant"] != "5" || tags["axiomKey"] != "r1" {
		t.Fatalf("tags %v", tags)
	}

	sim.Stop("t5")
	batch.Recipients[0].Key = "r2"
	if _, err := x.Send(ctx(), batch, as); !errors.Is(err, ses.ErrStopped) {
		t.Fatalf("a stopped tenant: %v", err)
	}
	if err := x.Reinstate(ctx(), "t5"); err != nil {
		t.Fatal(err)
	}
	if res, err := x.Send(ctx(), batch, as); err != nil || res[0].Status != mailbulk.Accepted {
		t.Fatalf("%+v %v", res, err)
	}
	if err := x.Dissociate(ctx(), "t5", "maya.test"); err != nil {
		t.Fatal(err)
	}
	if sent, _ := sim.Tenant("t5"); strings.Contains(strings.Join(sent.Resources, " "), "maya.test") {
		t.Fatalf("still %v", sent)
	}
}
