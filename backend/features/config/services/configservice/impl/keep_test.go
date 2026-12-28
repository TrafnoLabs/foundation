package impl

import (
	"net/http"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config/services/configservice"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/keeptest"
)

// A key is given only by somebody with a second step (forge 88l-4); other
// settings, and taking a key out, are free. Keepers says who gave it.
func TestKeysNeedASecondStep(t *testing.T) {
	s, _ := newTestService(t)
	give := keeptest.Install(t, local.Principal.UserID, nil)
	keepers := func() []configservice.Keeper {
		t.Helper()
		resp := s.Keepers(configservice.KeepersArgs{ServiceArgs: features.ServiceArgs{Principal: features.ServicePrincipal(3)}})
		if resp.Common.Code != http.StatusOK {
			t.Fatal(resp.Common.Message)
		}
		return resp.Keepers
	}
	resp := set(t, s, aisettings.ProvidersID, `{"gemini":{"apiKey":"AIza-lees-key"}}`, 0)
	if resp.Common.Code != http.StatusForbidden || resp.Common.ErrorCode != identity.NeedsSecondStep || len(keepers()) != 0 {
		t.Fatalf("a key with no second step: %+v", resp.Common)
	}
	give()
	if resp = set(t, s, aisettings.ProvidersID, `{"gemini":{"apiKey":"AIza-lees-key"}}`, 0); resp.Common.Code != http.StatusOK {
		t.Fatal(resp.Common.Message)
	}
	if k := keepers(); len(k) != 1 || k[0].UserID != local.Principal.UserID || k[0].Path != "gemini.apiKey" {
		t.Fatalf("who keeps it: %+v", k)
	}
	if code := s.Keepers(configservice.KeepersArgs{ServiceArgs: local}).Common.Code; code != http.StatusForbidden {
		t.Fatalf("a person listed who keeps keys: %d", code)
	}
	keeptest.Install(t, local.Principal.UserID, nil)
	if resp = set(t, s, aisettings.ProvidersID, `{"gemini":{"apiKey":null}}`, 1); resp.Common.Code != http.StatusOK || len(keepers()) != 0 {
		t.Fatalf("taking a key out: %+v", resp.Common)
	}
}
