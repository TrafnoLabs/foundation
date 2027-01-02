package ssh_test

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	gitssh "github.com/SgtFlame/foundation/backend/features/connectors/git/ssh"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/ssh/sshtest"
	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

func init() { connecttest.Local() }

func TestWhereItConnects(t *testing.T) {
	key, pub := sshtest.Key(t, "")
	hosts := sshtest.Start(t, t.TempDir(), pub).KnownHosts
	connecttest.Connects(t, func(address string) error {
		s, err := gitssh.New(1, "c1", gitssh.Settings{URL: "ssh://git@" + address + "/site.git", PrivateKey: key, KnownHosts: hosts}, gitssh.Options{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Call(ctxFor(git.RepoRef, "check"), "check", json.RawMessage(`{}`))
		return err
	})
}
