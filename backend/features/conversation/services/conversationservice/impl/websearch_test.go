package impl

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// forge 67c: what a web search is checked against reaches a round's tools:
// the mode the round runs in, and what this round and the ones before it
// read, though a tool holds only its own classes.
func TestToolsKnowTheirModeAndWhatWasRead(t *testing.T) {
	chat := &scriptedChat{}
	s, _ := newTestService(t, &fakeChat{})
	s.chat = chat
	contributeModes(t, s.registry)
	reads := dataclass.Class("")
	conversation.ContextProviders.Register(s.registry, conversation.ContextProvider{
		Descriptor: extensions.Descriptor{ID: "reader"}, Defaults: json.RawMessage(`{"enabled": true}`),
		Gather: func(args conversation.GatherArgs) ([]conversation.ContextItem, error) {
			if reads != "" {
				dataclass.Note(args.Context(), reads)
			}
			return nil, nil
		},
	})
	var mode string
	var own, all dataclass.Set
	tools.Tools.Register(s.registry, tools.Tool{Descriptor: extensions.Descriptor{ID: "test.look"}, Title: "Look", Description: "Looks", Input: json.RawMessage(`{"type":"object","properties":{}}`),
		Effect: tools.EffectNone, Run: func(c tools.Call) (tools.Result, error) {
			mode, own, all = retrieval.ScopeFrom(c.Context()).Mode, dataclass.Held(c.Context()), dataclass.HeldAll(c.Context())
			return tools.Result{Content: map[string]any{}}, nil
		}})
	call := chatservice.Message{Role: chatservice.RoleAssistant, ToolCalls: []chatservice.ToolCall{{Name: "test_look", Args: json.RawMessage(`{}`)}}}
	var conversationID uint64
	send := func() {
		t.Helper()
		chat.mu.Lock()
		chat.script = []chatservice.Message{call, {Role: chatservice.RoleAssistant, Content: "done"}}
		chat.mu.Unlock()
		mode, own, all = "", 0, 0
		events := collect(s.Send(conversationservice.SendArgs{ServiceArgs: features.ServiceArgs{Principal: features.LocalPrincipal()}, Text: "look", ConversationID: conversationID}))
		if len(events[conversationservice.EventDone]) == 0 {
			t.Fatalf("%+v", events)
		}
		conversationID = events[conversationservice.EventStarted][0].Conversation.ID
	}
	reads = dataclass.MNPI
	send()
	if mode == "" || own != 0 || !all.Has(dataclass.MNPI) {
		t.Fatalf("mode %q, own %s, all %s", mode, own, all)
	}
	var r conversation.Round
	if err := s.db.First(&r).Error; err != nil || !dataclass.Set(r.Classes).Has(dataclass.MNPI) || r.Mode != mode {
		t.Fatalf("the round keeps %s in %q %v", dataclass.Set(r.Classes), r.Mode, err)
	}
	reads = ""
	send()
	if !all.Has(dataclass.MNPI) {
		t.Fatal("the next round forgot what its history came from")
	}
}
