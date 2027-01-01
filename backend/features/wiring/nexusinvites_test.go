package wiring

import (
	"errors"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
)

// Forge 099-164: an invite through the tenant's own sender is from that
// connection's address, and a setting that names none says what to do.
func TestInviteFrom(t *testing.T) {
	box := func(id string) (string, error) {
		switch id {
		case "b1":
			return "hello@shop.example", nil
		case "down":
			return "", errors.New("no answer")
		}
		return "", nil
	}
	conn := func(owner string, settings map[string]any) connections.Connection {
		return connections.Connection{Name: "Shop mail", Owner: owner, Settings: settings}
	}
	smtp := map[string]any{"from": []any{"team@shop.example", "x@shop.example"}}
	for name, c := range map[string]struct {
		conn      connections.Connection
		found     bool
		from, err string
	}{
		"send as":          {conn("tenant", smtp), true, "team@shop.example", ""},
		"Axiom's mailbox":  {conn("tenant", map[string]any{"mailbox": "b1"}), true, "hello@shop.example", ""},
		"an address typed": {connections.Connection{}, false, "", "pick one there, or leave it empty"},
		"a person's own":   {conn("user:7", smtp), true, "", "not one of the tenant's own"},
		"no address":       {conn("tenant", nil), true, "", "Shop mail has no address to send from"},
		"a mailbox gone":   {conn("tenant", map[string]any{"mailbox": "b2"}), true, "", "has no address to send from"},
		"a failed lookup":  {conn("tenant", map[string]any{"mailbox": "down"}), true, "", "cannot be looked up now"},
	} {
		from, err := inviteFrom(c.conn, c.found, box)
		if from != c.from || (err == nil) != (c.err == "") || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %q, %v", name, from, err)
		}
	}
}
