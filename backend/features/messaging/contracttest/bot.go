package contracttest

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/messaging"
)

var update = flag.Bool("golden", false, "rewrite the golden files")

// BotOptions say what the bot suite may use (forge 26j-3d).
type BotOptions struct {
	// Public is a public channel the bot may join; Private a private one
	// it is not in ("" skips that step).
	Public, Private string
	// Member is a member it may send a direct message to.
	Member string
	// Install is the kind bot.install gives.
	Install string
}

// RunBot runs the bot's part of the contract: bot.install gives its kind
// with instructions; channel.join joins a public channel (twice is fine)
// and refuses a private one as invalid; dm.send is keyed (a retry gives
// the same message); message.post with actions gives them back. It
// returns the install and the posted message, for the adapter's own
// checks (a golden file, a press).
func RunBot(t *testing.T, call Caller, o BotOptions) (messaging.Install, messaging.Message) {
	t.Helper()
	code := func(err error) string {
		var ce *connectors.Error
		if errors.As(err, &ce) {
			return ce.Code
		}
		return ""
	}
	raw, err := call("bot.install", map[string]any{})
	if err != nil {
		t.Fatalf("bot.install: %v", err)
	}
	var in messaging.Install
	if err := json.Unmarshal(raw, &in); err != nil || in.Kind != o.Install || in.Instructions == "" {
		t.Fatalf("bot.install: %s %v", raw, err)
	}
	for i := 0; i < 2; i++ {
		if _, err := call("channel.join", map[string]any{"channel": o.Public}); err != nil {
			t.Fatalf("channel.join %s (%d): %v", o.Public, i, err)
		}
	}
	if o.Private != "" {
		if _, err := call("channel.join", map[string]any{"channel": o.Private}); code(err) != connectors.CodeInvalid {
			t.Fatalf("channel.join of a private channel: %v", err)
		}
	}
	var dms []messaging.Message
	for i := 0; i < 2; i++ {
		raw, err := call("dm.send", map[string]any{"member": o.Member, "key": "dm-suite-1", "text": "Open this link to link your account"})
		if err != nil {
			t.Fatalf("dm.send (%d): %v", i, err)
		}
		var m messaging.Message
		if err := json.Unmarshal(raw, &m); err != nil || m.ID == "" {
			t.Fatalf("dm.send: %s %v", raw, err)
		}
		dms = append(dms, m)
	}
	if dms[0].ID != dms[1].ID {
		t.Fatalf("a retried dm.send sent again: %s and %s", dms[0].ID, dms[1].ID)
	}
	raw, err = call("message.post", map[string]any{"channel": o.Public, "key": "plan-suite-1", "text": "The plan: post one message in #notes.",
		"actions": []any{map[string]any{"id": "confirm", "label": "Confirm", "style": "primary"}, map[string]any{"id": "change", "label": "Change…"}}})
	if err != nil {
		t.Fatalf("message.post with actions: %v", err)
	}
	var m messaging.Message
	if err := json.Unmarshal(raw, &m); err != nil || len(m.Actions) != 2 || m.Actions[0].ID != "confirm" || m.Actions[1].Label != "Change…" {
		t.Fatalf("message.post with actions: %s %v", raw, err)
	}
	return in, m
}

// Golden compares got with testdata/<name>, rewriting it under -golden.
func Golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -golden to write it)", err)
	}
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(got)) {
		t.Fatalf("%s changed (run with -golden after a deliberate change):\n%s", path, got)
	}
}
