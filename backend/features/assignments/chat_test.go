package assignments_test

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/tools"
)

// scriptedChat answers each model call as an agent's turn would: the next
// message of its script; with none left, a turn waits for a message (a call
// of assignments.wait, then a short report). While held, every call blocks
// until the test ends, so a turn stays running.
type scriptedChat struct {
	mu      sync.Mutex
	script  []chatservice.Message
	held    bool
	release chan struct{}
	prompts []string // each turn's first prompt
	systems []string
	places  []features.WorkspaceRef          // the workspace each of prompts was asked in (forge 16e-4)
	routes  map[string][]chatservice.Message // scripts by a text in the turn's prompt (49c-1: a parent's and its children's)
}

// route gives the turns whose prompt holds marker (such as
// "## Assignment: Child A") their own script, ahead of the shared one.
func (c *scriptedChat) route(marker string, msgs ...chatservice.Message) {
	c.mu.Lock()
	if c.routes == nil {
		c.routes = map[string][]chatservice.Message{}
	}
	c.routes[marker] = append(c.routes[marker], msgs...)
	c.mu.Unlock()
}

func toolCall(name, args string) chatservice.Message {
	return chatservice.Message{Role: chatservice.RoleAssistant, ToolCalls: []chatservice.ToolCall{{ID: name, Name: strings.ReplaceAll(name, ".", "_"), Args: json.RawMessage(args)}}}
}

func say(text string) chatservice.Message {
	return chatservice.Message{Role: chatservice.RoleAssistant, Content: text}
}

func (c *scriptedChat) hold(on bool) {
	c.mu.Lock()
	c.held = on
	c.mu.Unlock()
}

func (c *scriptedChat) push(msgs ...chatservice.Message) {
	c.mu.Lock()
	c.script = append(c.script, msgs...)
	c.mu.Unlock()
}

func (c *scriptedChat) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.prompts...)
}

func (c *scriptedChat) next(a chatservice.CompleteArgs) chatservice.Message {
	c.mu.Lock()
	if len(a.Messages) == 1 {
		c.prompts = append(c.prompts, a.Messages[0].Content)
		c.systems = append(c.systems, a.System)
		c.places = append(c.places, a.Meta.Workspace)
	}
	if c.held {
		c.mu.Unlock()
		<-c.release
		return say("released")
	}
	defer c.mu.Unlock()
	for marker, script := range c.routes {
		if len(script) > 0 && len(a.Messages) > 0 && strings.Contains(a.Messages[0].Content, marker) {
			c.routes[marker] = script[1:]
			return script[0]
		}
	}
	if len(c.script) > 0 {
		var msg chatservice.Message
		msg, c.script = c.script[0], c.script[1:]
		return msg
	}
	if last := a.Messages[len(a.Messages)-1]; last.Role == chatservice.RoleTool {
		return say("Waiting for a message.")
	}
	return toolCall("assignments.wait", `{"for":"message"}`)
}

func (c *scriptedChat) Complete(a chatservice.CompleteArgs) chatservice.CompleteResponse {
	return chatservice.CompleteResponse{Common: features.OK(), Message: c.next(a), Model: "m", FinishReason: "stop"}
}

func (c *scriptedChat) Stream(a chatservice.StreamArgs) *chatservice.StreamRequest {
	msg := c.next(a)
	deltas := make(chan chatservice.Delta, 1)
	if msg.Content != "" {
		deltas <- chatservice.Delta{Text: msg.Content}
	}
	close(deltas)
	resp := make(chan *chatservice.CompleteResponse, 1)
	resp <- &chatservice.CompleteResponse{Common: features.OK(), Message: msg, Model: "m", FinishReason: "stop"}
	return &chatservice.StreamRequest{Deltas: deltas, Response: resp}
}

type noCalls struct{}

func (noCalls) SaveCall(features.ServiceArgs, *tools.ToolCall) error { return nil }
