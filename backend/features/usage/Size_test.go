package usage

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
)

// What a call's input was made of is counted apart (forge 15l).
func TestSizeInput(t *testing.T) {
	var rec Record
	sizeInput(&rec, chatservice.ChatInput{
		System: "1234",
		Messages: []chatservice.Message{
			{Role: chatservice.RoleUser, Content: "12"},
			{Role: chatservice.RoleAssistant, ToolCalls: []chatservice.ToolCall{{Name: "f", Args: json.RawMessage(`{}`)}}},
			{Role: chatservice.RoleTool, Results: []chatservice.ToolResult{{Name: "f", Result: json.RawMessage(`"abc"`)}}},
		},
		Tools: []chatservice.ToolSpec{{Name: "f", Description: "12345", Parameters: json.RawMessage(`{}`)}},
	})
	if rec.SystemBytes != 4 || rec.MessageBytes != 5 || rec.ResultBytes != 6 || rec.ToolBytes != 8 || rec.ToolCount != 1 {
		t.Fatalf("sizes %+v", rec)
	}
	// A picture is held for at more than any model bills (forge 55f-2)
	seen := chatservice.ChatInput{Messages: []chatservice.Message{{Role: chatservice.RoleUser, Content: "12"}}}
	without := most(seen)
	seen.Messages[0].Images = []chatservice.Image{{MIME: "image/png", Data: []byte("x")}, {MIME: "image/png", Data: []byte("y")}}
	if got := most(seen) - without; got != 2*aPicture {
		t.Fatalf("two pictures are held at %d tokens", got)
	}
}
