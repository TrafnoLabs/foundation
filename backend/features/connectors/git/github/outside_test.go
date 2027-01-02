package github_test

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/github"
	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

func init() { connecttest.Local() }

func TestWhereItConnects(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		s, err := github.New(github.Settings{Owner: "acme", Repo: "site", Token: "tok", BaseURL: "http://" + address + "/api/v3"}, github.Options{})
		if err != nil {
			t.Fatal(err)
		}
		_, _, ctxFor := open(t, "tok")
		_, err = s.Call(ctxFor(git.RepoRef, "check"), "check", json.RawMessage(`{}`))
		return err
	})
}
