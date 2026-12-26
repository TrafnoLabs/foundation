package openaicompat

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
)

type chatMessage struct {
	Role string `json:"role"`
	// Content is a *string, or a list of contentPart when it shows pictures:
	// many servers a firm runs itself take a list only for those
	Content    any        `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

// userContent is a user message's content: its text, or a list with its
// pictures as data URLs before the text.
func userContent(m chatservice.Message) any {
	if len(m.Images) == 0 {
		return ptr(m.Content)
	}
	parts := make([]contentPart, 0, len(m.Images)+1)
	for _, img := range m.Images {
		parts = append(parts, contentPart{Type: "image_url", ImageURL: &imageURL{URL: "data:" + img.MIME + ";base64," + base64.StdEncoding.EncodeToString(img.Data)}})
	}
	if m.Content != "" {
		parts = append(parts, contentPart{Type: "text", Text: m.Content})
	}
	return parts
}

type toolCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (t toolCall) call() chatservice.ToolCall {
	args := json.RawMessage(t.Function.Arguments)
	if len(args) == 0 || !json.Valid(args) {
		args = json.RawMessage(`{}`)
	}
	return chatservice.ToolCall{ID: t.ID, Name: t.Function.Name, Args: args}
}

// reasoning is whether an OpenAI model reasons, so takes reasoning_effort
// and refuses a temperature.
func reasoning(model string) bool {
	for _, p := range []string{"o1", "o3", "o4", "gpt-5"} {
		if strings.HasPrefix(model, p) {
			return true
		}
	}
	return false
}

// chatRequest is the Chat Completions body for in.
func (p *Provider) chatRequest(in chatservice.ChatInput, stream bool) ([]byte, error) {
	b := map[string]any{"model": in.Model}
	hosted := p.flavor == OpenAI || p.flavor == Azure
	thinks := hosted && reasoning(in.Model)
	if in.Temperature != nil && !thinks {
		b["temperature"] = *in.Temperature
	}
	if in.MaxTokens != nil && *in.MaxTokens > 0 {
		if hosted {
			b["max_completion_tokens"] = *in.MaxTokens
		} else {
			b["max_tokens"] = *in.MaxTokens
		}
	}
	if thinks && in.ThinkingBudget != nil && *in.ThinkingBudget >= 0 {
		b["reasoning_effort"] = effort(*in.ThinkingBudget)
	}
	if stream {
		b["stream"] = true
		b["stream_options"] = map[string]any{"include_usage": true}
	}
	if len(in.JSONSchema) > 0 {
		var schema any
		if err := json.Unmarshal(in.JSONSchema, &schema); err != nil {
			return nil, providers.Errorf(http.StatusBadRequest, "jsonSchema: %s", err)
		}
		b["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "reply", "schema": schema}}
	}
	if len(in.Tools) > 0 {
		tools := make([]map[string]any, len(in.Tools))
		for i, t := range in.Tools {
			params := t.Parameters
			if len(params) == 0 {
				params = json.RawMessage(`{"type": "object", "properties": {}}`)
			}
			tools[i] = map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.Description, "parameters": params}}
		}
		b["tools"] = tools
		switch in.ToolChoice {
		case chatservice.ToolChoiceNone:
			b["tool_choice"] = "none"
		case chatservice.ToolChoiceRequired:
			b["tool_choice"] = "required"
		}
	}
	var msgs []chatMessage
	if in.System != "" {
		role := "system"
		if thinks {
			role = "developer"
		}
		msgs = append(msgs, chatMessage{Role: role, Content: ptr(in.System)})
	}
	for _, m := range providers.WithCallIDs(in.Messages) {
		switch m.Role {
		case chatservice.RoleAssistant:
			cm := chatMessage{Role: "assistant"}
			if m.Content != "" || len(m.ToolCalls) == 0 {
				cm.Content = ptr(m.Content)
			}
			for _, c := range m.ToolCalls {
				tc := toolCall{ID: c.ID, Type: "function"}
				tc.Function.Name = c.Name
				tc.Function.Arguments = string(c.Args)
				if tc.Function.Arguments == "" {
					tc.Function.Arguments = "{}"
				}
				cm.ToolCalls = append(cm.ToolCalls, tc)
			}
			msgs = append(msgs, cm)
		case chatservice.RoleTool:
			for _, r := range m.Results {
				content := string(r.Result)
				if content == "" {
					content = "{}"
				}
				msgs = append(msgs, chatMessage{Role: "tool", ToolCallID: r.CallID, Content: ptr(content)})
			}
		default:
			msgs = append(msgs, chatMessage{Role: "user", Content: userContent(m)})
		}
	}
	b["messages"] = msgs
	return json.Marshal(b)
}

func ptr(s string) *string { return &s }

// effort is a thinking budget as reasoning_effort.
func effort(budget int) string {
	switch {
	case budget <= 2048:
		return "low"
	case budget <= 16384:
		return "medium"
	}
	return "high"
}

type completion struct {
	Choices []struct {
		Message struct {
			Content   string     `json:"content"`
			ToolCalls []toolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage usage `json:"usage"`
}

type usage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// chat is the usage as the chat service counts it: output without the
// reasoning tokens, which are thinking.
func (u usage) chat() chatservice.Usage {
	r := u.CompletionTokensDetails.ReasoningTokens
	return chatservice.Usage{
		InputTokens:    u.PromptTokens,
		CachedTokens:   u.PromptTokensDetails.CachedTokens,
		OutputTokens:   max(u.CompletionTokens-r, 0),
		ThinkingTokens: r,
	}
}

func finishReason(r string) string {
	switch r {
	case "stop", "tool_calls", "function_call", "":
		return "stop"
	case "length":
		return "length"
	case "content_filter":
		return "safety"
	}
	return strings.ToLower(r)
}

// errDone ends a stream at its [DONE] line.
var errDone = errors.New("done")

// streamed builds a reply from a stream's chunks.
type streamed struct {
	text     strings.Builder
	calls    map[int]*toolCall
	finish   string
	usage    usage
	deltaErr error
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content   string     `json:"content"`
			ToolCalls []toolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usage          `json:"usage"`
	Error json.RawMessage `json:"error"`
}

func (s *streamed) chunk(name, data string, onDelta func(chatservice.Delta) error) error {
	if strings.TrimSpace(data) == "[DONE]" {
		return errDone
	}
	var c chunk
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		return nil
	}
	if len(c.Error) > 0 {
		msg := errorMessage([]byte(data))
		if msg == "" {
			msg = "stream failed"
		}
		return providers.FromStatus(name, http.StatusBadGateway, msg)
	}
	if c.Usage != nil {
		s.usage = *c.Usage
	}
	for _, ch := range c.Choices {
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			s.finish = *ch.FinishReason
		}
		if t := ch.Delta.Content; t != "" {
			s.text.WriteString(t)
			if err := onDelta(chatservice.Delta{Text: t}); err != nil {
				s.deltaErr = err
				return err
			}
		}
		for i, tc := range ch.Delta.ToolCalls {
			at := i
			if tc.Index != nil {
				at = *tc.Index
			}
			if s.calls == nil {
				s.calls = map[int]*toolCall{}
			}
			cur, ok := s.calls[at]
			if !ok {
				cur = &toolCall{}
				s.calls[at] = cur
			}
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Function.Name != "" {
				cur.Function.Name = tc.Function.Name
			}
			cur.Function.Arguments += tc.Function.Arguments
		}
	}
	return nil
}

func (s *streamed) output() chatservice.ChatOutput {
	out := chatservice.ChatOutput{Content: s.text.String(), FinishReason: finishReason(s.finish), Usage: s.usage.chat()}
	at := make([]int, 0, len(s.calls))
	for i := range s.calls {
		at = append(at, i)
	}
	sort.Ints(at)
	for _, i := range at {
		out.ToolCalls = append(out.ToolCalls, s.calls[i].call())
	}
	return out
}
