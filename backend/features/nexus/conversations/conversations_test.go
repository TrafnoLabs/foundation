package conversations

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// Someone who runs a global space without being a member there is a
// stranger to the tenant, but still has a name.
func TestSomeoneWhoIsNoMemberIsNamed(t *testing.T) {
	d := Deps{Records: data.Deps{
		Members: func(uint64) []data.Member { return []data.Member{{ID: 8, User: data.User{DisplayName: "Nell"}}} },
		Users: func(_ uint64, ids []uint64) map[uint64]data.User {
			if len(ids) != 1 || ids[0] != 7 {
				t.Errorf("asked for the names of %v", ids)
			}
			return map[uint64]data.User{7: {DisplayName: "Maya"}}
		},
	}}
	x := &cognition.Exec{Principal: features.ServicePrincipalFor(features.GlobalTenantID, "nexus")}
	out, _, err := d.people(x, cognition.Values{"people": []any{"7"}})
	if err != nil {
		t.Fatal(err)
	}
	if names := out["names"].(map[string]any); names["7"] != "Maya" {
		t.Errorf("named %v", names)
	}
	if s := out["strangers"].([]any); len(s) != 1 || s[0] != "7" {
		t.Errorf("strangers %v", s)
	}
}
