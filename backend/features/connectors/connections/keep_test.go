package connections_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/keeptest"
)

// A person gives a connection a password only with a second step of their
// own (forge 88l-4), and a refusal stores nothing.
func TestSecretsNeedASecondStep(t *testing.T) {
	f := setup(t)
	give := keeptest.Install(t, 1, nil)
	refused := func(as features.ServiceArgs, typ, target string, a map[string]any) {
		t.Helper()
		had := f.secrets.count()
		if res := f.doAs(as, typ, target, a); res.Common.ErrorCode != identity.NeedsSecondStep {
			t.Fatalf("%s %v: %+v", typ, a, res)
		}
		if f.secrets.count() != had {
			t.Fatalf("a refused %s stored a secret", typ)
		}
	}
	made := map[string]any{"type": "test.secure", "name": "Work", "settings": map[string]any{"user": "lee"}, "secrets": map[string]any{"password": "pw-1"}}
	refused(args(), "connection.create", "", made)
	give()
	c := f.create(made)
	if c.KeptBy() != 1 {
		t.Fatalf("whose secret it is: %d", c.KeptBy())
	}

	// Without it again: neither the password nor where it is sent changes
	give = keeptest.Install(t, 1, nil)
	refused(args(), "connection.update", c.ID, map[string]any{"secrets": map[string]any{"password": "pw-2"}})
	refused(args(), "connection.update", c.ID, map[string]any{"settings": map[string]any{"user": "mallory"}})
	f.ok("connection.rename", c.ID, map[string]any{"name": "Work mail"})
	f.ok("connection.update", c.ID, map[string]any{"options": map[string]any{"paused": true}})
	f.ok("connection.disable", c.ID, map[string]any{})
	give()
	f.ok("connection.update", c.ID, map[string]any{"secrets": map[string]any{"password": "pw-2"}})
	keeptest.Install(t, 1, nil)
	f.ok("connection.delete", c.ID, map[string]any{})
}

// Signing a connection in with a provider is asked before the browser
// leaves; keeping a renewed token and a client's hand-off are not.
func TestSignInNeedsASecondStep(t *testing.T) {
	f, prov, od := oauthSetup(t)
	give := keeptest.Install(t, 1, nil)
	c := f.create(map[string]any{"type": "test.oauth", "name": "Lee's", "settings": map[string]any{"label": "a"}})
	if _, err := oauth.Start(args(), od, c.ID, ""); codeOf(err) != identity.NeedsSecondStep {
		t.Fatalf("a sign-in with no second step: %v", err)
	}
	shared := f.create(map[string]any{"type": "test.oauth", "name": "A client's", "owner": connections.OwnerTenant, "settings": map[string]any{"label": "b"}})
	if _, err := oauth.StartHandoff(t.Context(), od, 1, shared.ID, "/r/x", "nonce-0123456789abcdef"); err != nil {
		t.Fatalf("a client's hand-off: %v", err)
	}
	give()
	signIn(t, prov, od, c.ID)
	now, _, err := connections.Get(t.Context(), f.p, 1, c.ID)
	if err != nil || now.KeptBy() != 1 {
		t.Fatalf("whose sign-in it is: %d %v", now.KeptBy(), err)
	}
}
