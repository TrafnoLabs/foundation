package azure_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

func init() { connecttest.Local() }

func TestWhereItConnects(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		_, err := open(t, "http://"+address, "k3y", nil)("check", map[string]any{})
		return err
	})
}
