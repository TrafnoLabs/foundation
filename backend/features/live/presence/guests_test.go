package presence

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
)

// A guest sees who is in the Nexus app's records, and in those of a type
// opened to guests that they may read (forge 83d-1); in nothing else.
func TestGuestObject(t *testing.T) {
	ForGuests("budgetPlan", func(a features.ServiceArgs, id string) bool { return id == "mine" && a.Principal.UserID == 9 })
	lee := features.ServiceArgs{Principal: features.Principal{Kind: features.PrincipalUser, UserID: 9, TenantID: 1, Guest: true}}
	for object, want := range map[string]bool{
		"record_nexusChannel.x": true, "record_budgetPlan.mine": true, "record_budgetPlan.other": false,
		"record_budgetPlan": false, "record_crmDeal.mine": false, "app.budget": false, "budgetPlan.mine": false,
	} {
		if got := GuestObject(lee, object); got != want {
			t.Errorf("%s: %v", object, got)
		}
	}
}
