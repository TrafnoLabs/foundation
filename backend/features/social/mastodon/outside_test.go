package mastodon_test

import (
	"net/http/httptest"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

func init() { connecttest.Local() }

func TestWhereItConnects(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		_, err := caller(t, &httptest.Server{URL: "http://" + address}, "tok")("check", map[string]any{})
		return err
	})
}
