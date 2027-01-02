package web_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/web"
	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

// What a connection's client and dialer reach: public addresses and the
// operator's list, a redirect's target too.
func TestConnections(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		c, err := web.ConnectionDial(context.Background(), time.Second, "tcp", address)
		if err == nil {
			_ = c.Close()
		}
		if ce := web.RefusedError("the server", err); ce != nil {
			return ce
		}
		return err
	})
	arrived := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { arrived++ }))
	defer other.Close()
	from := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer from.Close()
	t.Setenv(web.ConnectionsAllowEnv, strings.TrimPrefix(from.URL, "http://"))
	_, err := web.ConnectionClient(time.Second).Get(from.URL)
	if web.RefusedError("", err) == nil || arrived != 0 {
		t.Fatalf("a redirect to an unlisted address: %v, %d arrived", err, arrived)
	}
	if web.RefusedError("", nil) != nil || web.RefusedError("", errors.New("gone")) != nil {
		t.Fatal("another failure is no refusal")
	}
}
