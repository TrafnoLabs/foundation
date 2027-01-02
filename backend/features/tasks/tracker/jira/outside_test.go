package jira_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/tasks/tracker/jira"
	"github.com/SgtFlame/foundation/backend/features/web/connecttest"
)

func init() { connecttest.Local() }

func TestWhereItConnects(t *testing.T) {
	connecttest.Connects(t, func(address string) error {
		s, err := jira.New(jira.Settings{Site: "http://" + address, Email: "ana@example.org", APIToken: "tok"}, jira.Options{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Call(adapter.Context{Context: context.Background(), Operation: "check"}, "check", json.RawMessage(`{}`))
		return err
	})
}
