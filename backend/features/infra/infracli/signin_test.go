package infracli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
)

// A script gives a password. For an account with two-factor sign-in it goes
// on with the sign-in this machine keeps, and says how to make one when
// there is none; a wrong password never gets that far.
func TestSignsInWhereAPasswordIsNotEnough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"right-one"`) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"wrong","errorCode":"bad_credentials"}`))
			return
		}
		_, _ = w.Write([]byte(`{"step":{"id":"s","methods":["app"]}}`))
	}))
	defer srv.Close()
	defer func(was func(context.Context, string, string) (*liveclient.Client, error)) { KeptSignIn = was }(KeptSignIn)
	ctx := context.Background()

	kept := liveclient.New(srv.URL, "", "")
	asked := 0
	KeptSignIn = func(_ context.Context, server, username string) (*liveclient.Client, error) {
		if asked++; server != srv.URL || username != "ana" {
			t.Errorf("asked for %s at %s", username, server)
		}
		return kept, nil
	}
	if c, err := open(ctx, srv.URL+"/", "ana", "right-one"); err != nil || c != kept {
		t.Errorf("with a sign-in kept: %v", err)
	}
	if _, err := open(ctx, srv.URL, "ana", "wrong-one"); err == nil || asked != 1 {
		t.Errorf("a wrong password: %v, asked %d times", err, asked)
	}
	KeptSignIn = func(context.Context, string, string) (*liveclient.Client, error) { return nil, nil }
	if _, err := open(ctx, srv.URL, "ana", "right-one"); err == nil || !strings.Contains(err.Error(), "forge login production --server "+srv.URL+" --username ana") {
		t.Errorf("with none: %v", err)
	}
}
