package voicetest_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/voice"
	"github.com/SgtFlame/foundation/backend/features/voice/contracttest"
	"github.com/SgtFlame/foundation/backend/features/voice/voicetest"
)

func ctxFor(contract string) adapter.Context {
	return adapter.Context{Context: context.Background(), Contract: contract, Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{TenantID: 1, UserID: 7}}}
}

func open(t *testing.T, s *voicetest.Server, files recordsfiles.Files, settings string) adapter.Session {
	t.Helper()
	sess, err := s.Impl(func() recordsfiles.Files { return files }).Open(ctxFor(voice.ContractRef), adapter.Connection{ID: "c1", Type: voicetest.TypeID, Tenant: 1, Settings: json.RawMessage(settings)})
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func caller(sess adapter.Session, contract string) contracttest.Caller {
	return func(op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		c := ctxFor(contract)
		c.Operation = op
		return sess.Call(c, op, raw)
	}
}

type state struct {
	Calls []struct {
		Key, Client, Heard, Digits string
		Events                     []string
		Call                       voice.Call
	}
	Recordings []string
	Faults     []struct{ Operation string }
}

func read(t *testing.T, control contracttest.Caller) state {
	t.Helper()
	raw, err := control("state", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var st state
	_ = json.Unmarshal(raw, &st)
	return st
}

func TestMetadata(t *testing.T) {
	all := map[string]connectors.Contract{}
	for _, c := range []connectors.Contract{voice.Contract(), voicetest.ControlContract()} {
		all[c.Ref()] = c
		if p := connectors.CheckContract(c); len(p) > 0 {
			t.Fatal(c.ID, p)
		}
	}
	if p := connectors.CheckType(voicetest.Type(), func(ref string) (connectors.Contract, bool) { c, ok := all[ref]; return c, ok }); len(p) > 0 {
		t.Fatal(p)
	}
}

func TestContractSuite(t *testing.T) {
	files := recordsfiles.New(natsd.StartTest(t).JS())
	s, later := voicetest.New(), time.Duration(0)
	s.Now = func() time.Time { return time.Now().Add(later) }
	sess := open(t, s, files, `{}`)
	control := caller(sess, voicetest.ControlRef)
	far := func(op string) func(string) error {
		return func(id string) error { _, err := control(op, map[string]any{"call": id}); return err }
	}
	contracttest.Run(t, caller(sess, voice.ContractRef), contracttest.Options{
		To: "+15125550123", Other: "+15125550199", Answer: far("answer"), Busy: far("busy"), Hangup: far("hangup"),
		Heard: func(id string) (string, error) {
			for _, c := range read(t, control).Calls {
				if c.Call.ID == id {
					return c.Heard, nil
				}
			}
			return "", errors.New("no such call")
		},
		Recording: func(string) (string, error) {
			if rs := read(t, control).Recordings; len(rs) > 0 {
				return rs[len(rs)-1], nil
			}
			return "", nil
		},
		Calls: func(from string) (string, error) {
			if _, err := control("incoming", map[string]any{"from": from, "withheld": from == ""}); err != nil {
				return "", err
			}
			return read(t, control).Calls[0].Call.ID, nil
		},
		WaitOver: func(string) error { later += voice.DefaultRing * time.Second; return nil },
		Message:  far("message"),
	})
}

// The far end acts by itself when asked to, by the number's last digits;
// the time talked is counted from the answer; and a person has one call.
func TestByItself(t *testing.T) {
	now := time.Date(2026, 12, 31, 15, 0, 0, 0, time.UTC)
	s := voicetest.New()
	s.Now = func() time.Time { return now }
	call := caller(open(t, s, nil, `{"numbers":"(512) 555-0100, +1 512 555 0101","answerAfter":2}`), voice.ContractRef)
	start := func(key, client, to string) (voice.Call, error) {
		raw, err := call("call.start", map[string]any{"key": key, "from": "+15125550101", "to": to, "client": client})
		var c voice.Call
		_ = json.Unmarshal(raw, &c)
		return c, err
	}
	get := func(id string) voice.Call {
		raw, err := call("call.get", map[string]any{"call": id})
		if err != nil {
			t.Fatal(err)
		}
		var c voice.Call
		_ = json.Unmarshal(raw, &c)
		return c
	}
	ids := map[string]string{}
	for client, to := range map[string]string{"talks": "512-555-0123", "busy": "512-555-0191", "nobody": "512-555-0192", "broken": "512-555-0193"} {
		c, err := start(client, client, to)
		if err != nil {
			t.Fatal(err)
		}
		ids[client] = c.ID
	}
	if _, err := start("second", "talks", "512-555-0124"); contracttest.Code(err) != connectors.CodeConflict {
		t.Fatalf("a second call at once: %v", err)
	}
	now = now.Add(time.Second)
	if c := get(ids["talks"]); c.State != voice.Ringing {
		t.Fatalf("too early: %+v", c)
	}
	now = now.Add(2 * time.Second)
	if c := get(ids["talks"]); c.State != voice.Answered || c.AnsweredAt != "2026-12-31T15:00:02Z" {
		t.Fatalf("not answered: %+v", c)
	}
	if c := get(ids["busy"]); c.Outcome != voice.Busy {
		t.Fatalf("busy: %+v", c)
	}
	if c := get(ids["broken"]); c.Outcome != voice.Failed || c.Reason == "" {
		t.Fatalf("broken: %+v", c)
	}
	if c := get(ids["nobody"]); c.State != voice.Ringing {
		t.Fatalf("nobody: %+v", c)
	}
	now = now.Add(time.Minute)
	if c := get(ids["nobody"]); c.Outcome != voice.NoAnswer {
		t.Fatalf("nobody: %+v", c)
	}
	if _, err := call("call.hangup", map[string]any{"call": ids["talks"]}); err != nil {
		t.Fatal(err)
	}
	if c := get(ids["talks"]); c.Seconds != 61 {
		t.Fatalf("talked: %+v", c)
	}
}

// Watch raises each event once, in order, and goes on after its cursor;
// a fault fails as asked, once.
func TestEventsAndFaults(t *testing.T) {
	sess := open(t, voicetest.New(), nil, `{}`)
	call, control := caller(sess, voice.ContractRef), caller(sess, voicetest.ControlRef)
	args := map[string]any{"key": "k1", "from": voicetest.DefaultNumber, "to": "+15125550123", "client": "u7", "record": true, "announcement": "Recorded."}
	if _, err := control("fail", map[string]any{"operation": "call.start", "kind": "refused"}); err != nil {
		t.Fatal(err)
	}
	if _, err := call("call.start", args); contracttest.Code(err) != connectors.CodeRefused {
		t.Fatalf("the fault: %v", err)
	}
	if _, err := call("call.start", args); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"answer", "hangup"} { // the newest call
		if _, err := control(op, map[string]any{}); err != nil {
			t.Fatal(op, err)
		}
	}
	watch := func(cursor json.RawMessage, n int) (names []string, last json.RawMessage) {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		c := ctxFor(voice.ContractRef)
		c.Context = ctx
		_ = sess.(adapter.Watcher).Watch(c, cursor, func(e adapter.Event) error {
			def, ok := voice.Contract().Event(e.Name)
			if !ok || len(def.Payload) == 0 {
				t.Errorf("the contract has no event %s", e.Name)
			}
			names, last = append(names, e.Name), e.Cursor
			if len(names) == n {
				stop()
			}
			return nil
		})
		return names, last
	}
	first, cursor := watch(nil, 4)
	if !slices.Equal(first, []string{"ringing", "answered", "ended", "recordingReady"}) {
		t.Fatalf("events %v", first)
	}
	args["key"] = "k2"
	if _, err := call("call.start", args); err != nil {
		t.Fatal(err)
	}
	if more, _ := watch(cursor, 1); !slices.Equal(more, []string{"ringing"}) {
		t.Fatalf("after the cursor: %v", more)
	}
}
