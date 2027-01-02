package https_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	githttps "github.com/SgtFlame/foundation/backend/features/connectors/git/https"
	"github.com/SgtFlame/foundation/backend/features/web"
	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

func init() { connecttest.Local() }

func TestWhereItConnects(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		s, err := githttps.New(githttps.Settings{URL: "http://" + address + "/site.git", Token: "tok"}, githttps.Options{AllowHTTP: true})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Call(ctxFor(git.RepoRef, "check"), "check", json.RawMessage(`{}`))
		return err
	})
}

// The large files of a repository come over the same client.
func TestWhereLargeFilesConnect(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		_, err := git.NewLFS("http://"+address+"/site.git", "git", "tok", web.ConnectionClient(0)).Download(context.Background(), git.Pointer{SHA256: "a", Size: 1}, "a.bin")
		return err
	})
}
