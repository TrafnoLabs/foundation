package personal_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records/personal"
	"github.com/SgtFlame/foundation/backend/features/records/personal/personaltest"
)

// TestShippedTypes fails for a shipped entity type that points at a person
// and does not say whether its records go with them.
func TestShippedTypes(t *testing.T) {
	reg := extensions.NewRegistry()
	personal.ContributeShipped(reg)
	read := personaltest.Check(t, reg, "../..", "notifications/notification.json")
	if len(read) < 200 {
		t.Errorf("only %d types were read", len(read))
	}
	personaltest.None(t, reg, read)
}
