package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

type onceChat struct {
	chatservice.Service
	calls []chatservice.ToolCall
}

func (c *onceChat) Complete(chatservice.CompleteArgs) chatservice.CompleteResponse {
	m := chatservice.Message{Role: chatservice.RoleAssistant, ToolCalls: c.calls}
	c.calls = nil
	return chatservice.CompleteResponse{Common: features.OK(), Message: m}
}

// A run with nobody to ask makes the calls its tool was approved for, and no
// other that asks (forge 67e).
func TestGranted(t *testing.T) {
	made := []string{}
	tool := func(id string) Tool {
		return Tool{Descriptor: extensions.Descriptor{ID: id}, Effect: EffectExternal, Run: func(Call) (Result, error) { made = append(made, id); return Result{}, nil }}
	}
	chat := &onceChat{calls: []chatservice.ToolCall{{ID: "1", Name: "web_look", Args: json.RawMessage(`{}`)}, {ID: "2", Name: "mail_send", Args: json.RawMessage(`{}`)}}}
	allowed := map[string]bool{}
	sa := features.ServiceArgs{Ctx: WithGranted(context.Background(), "web.look"), Principal: features.LocalPrincipal()}
	out := Loop{Chat: chat}.Run(RunArgs{CompleteArgs: chatservice.CompleteArgs{ServiceArgs: sa}, Tools: []Tool{tool("web.look"), tool("mail.send")}, Allowed: allowed})
	if len(made) != 1 || made[0] != "web.look" || len(out.Calls) != 2 || out.Calls[1].Status != StatusDenied || len(allowed) != 0 {
		t.Fatalf("made %v, calls %+v, allowed %v", made, out.Calls, allowed)
	}
}
