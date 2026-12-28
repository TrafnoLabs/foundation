package impl

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// googleChat answers from Google when it is asked to.
type googleChat struct {
	scriptedChat
	grounding *chatservice.Grounding
}

func (c *googleChat) Stream(args chatservice.StreamArgs) *chatservice.StreamRequest {
	req := c.scriptedChat.Stream(args)
	if args.GoogleSearch {
		resp := <-req.Response
		resp.Grounding = c.grounding
		req.Response <- resp
	}
	return req
}

// forge 67d: a reply that rests on Google Search is the person's to read,
// with its sources and suggestions, and nothing else's to use.
func TestAnswersFromGoogleAreOnlyShown(t *testing.T) {
	chat := &googleChat{grounding: &chatservice.Grounding{Queries: 2, Suggestions: "<b>rain</b>",
		Sources: []chatservice.GroundingSource{{Title: "a.example", URL: "https://a.example/"}, {Title: "b.example", URL: "https://b.example/"}},
		Marks:   []chatservice.GroundingMark{{End: 8, Sources: []int{1, 0}}}}}
	s, _ := newTestService(t, &fakeChat{})
	s.chat = chat
	contributeModes(t, s.registry)
	on, gathered, settled := true, 0, []int{}
	var refusal error
	conversation.ContextProviders.Register(s.registry, conversation.ContextProvider{Descriptor: extensions.Descriptor{ID: "google"}, Defaults: json.RawMessage(`{"enabled": true}`),
		Answers: func(features.ServiceArgs) (func(int), error) {
			if !on || refusal != nil {
				return nil, refusal
			}
			return func(n int) { settled = append(settled, n) }, nil
		}})
	conversation.ContextProviders.Register(s.registry, conversation.ContextProvider{Descriptor: extensions.Descriptor{ID: "reader"}, Defaults: json.RawMessage(`{"enabled": true}`),
		Gather: func(conversation.GatherArgs) ([]conversation.ContextItem, error) { gathered++; return nil, nil }})
	tools.Tools.Register(s.registry, tools.Tool{Descriptor: extensions.Descriptor{ID: "test.look"}, Title: "Look", Description: "Looks", Input: json.RawMessage(`{"type":"object","properties":{}}`),
		Effect: tools.EffectNone, Run: func(tools.Call) (tools.Result, error) { return tools.Result{}, nil }})
	sa := features.ServiceArgs{Principal: features.LocalPrincipal()}
	var conversationID uint64
	send := func(says string) (chatservice.CompleteArgs, conversation.Round) {
		t.Helper()
		chat.mu.Lock()
		chat.script = []chatservice.Message{{Role: chatservice.RoleAssistant, Content: says}}
		before := len(chat.got)
		chat.mu.Unlock()
		events := collect(s.Send(conversationservice.SendArgs{ServiceArgs: sa, Text: "ask", ConversationID: conversationID}))
		if len(events[conversationservice.EventDone]) != 1 {
			t.Fatalf("%+v", events)
		}
		conversationID = events[conversationservice.EventStarted][0].Conversation.ID
		var asked chatservice.CompleteArgs
		if len(chat.got) > before {
			asked = chat.got[before]
		}
		return asked, *events[conversationservice.EventDone][0].Round
	}
	history := func(a chatservice.CompleteArgs) string {
		all, _ := json.Marshal(a.Messages)
		return string(all)
	}

	asked, r := send("It rains and pours.")
	if !asked.GoogleSearch || len(asked.Tools) > 0 || gathered != 0 {
		t.Fatalf("asked %+v after %d gathers", asked, gathered)
	}
	if r.Reply != "It rains[2][1] and pours." || r.Grounded != conversation.GroundedGoogle || r.Suggestions != "<b>rain</b>" || len(settled) != 1 || settled[0] != 2 {
		t.Fatalf("%+v, settled %v", r, settled)
	}
	var segments []retrieval.RoundSegment
	if err := s.db.Where("round_id = ?", r.ID).Order("number").Find(&segments).Error; err != nil || len(segments) != 2 || segments[1].SourceID != "google" {
		t.Fatalf("%+v %v", segments, err)
	}
	var votes int64
	if resp := s.Feedback(conversationservice.FeedbackArgs{ServiceArgs: sa, RoundID: r.ID, Feedback: retrieval.FeedbackCorrect}); resp.Common.Code != 200 {
		t.Fatalf("%+v", resp)
	}
	if s.db.Model(&retrieval.SegmentFeedback{}).Count(&votes); votes != 0 {
		t.Fatal("Google's results were weighed")
	}
	// What a run of the graph keeps does not hold the reply
	var kept, steps int64
	if s.db.Table("cognition_run_steps").Count(&steps); steps == 0 {
		t.Fatal("no step was traced")
	}
	if s.db.Table("cognition_run_steps").Where("outputs LIKE '%pours%' OR inputs LIKE '%pours%'").Count(&kept); kept != 0 {
		t.Fatalf("%d steps of the trace hold the reply", kept)
	}

	// Another answer from Google may go on from it; any other may not
	asked, _ = send("Still raining.")
	if !strings.Contains(history(asked), "pours") {
		t.Fatal("Google's next answer lost the first")
	}
	on = false
	asked, r = send("Take a coat.")
	if asked.GoogleSearch || strings.Contains(history(asked), "pours") || !strings.Contains(history(asked), "came from Google Search") || len(asked.Tools) == 0 || r.Grounded != "" || gathered == 0 {
		t.Fatalf("%+v %+v", asked, r)
	}
	refusal = errors.New("Google was not searched: too late.")
	if _, r = send("x"); r.Status != 403 || r.Error != refusal.Error() {
		t.Fatalf("%+v", r)
	}
}
