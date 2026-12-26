// Package compattest is a stand-in for a Chat Completions server (forge
// 64f-1), written from OpenAI's API reference: scripted by
// contracttest.Script, it answers /chat/completions whole or streamed and
// /embeddings, and refuses what such servers refuse (a tool message
// answering no call). One stand-in serves OpenAI, Azure and local flavors:
// it accepts a bearer key or Azure's api-key header, under any path prefix.
package compattest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/ai/providers/contracttest"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
)

// Server is the stand-in; URL is its base URL.
type Server struct {
	contracttest.Script
	*httptest.Server
	// NoKey lets requests without a key through, as a local server does
	NoKey bool

	mu   sync.Mutex
	last *http.Request
	body []byte
}

// New starts a stand-in; Close it when done.
func New() *Server {
	s := &Server{}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Last is the last request and its body.
func (s *Server) Last() (*http.Request, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.body
}

type request struct {
	Model    string `json:"model"`
	Messages []struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"` // text, null or a list of parts
		ToolCalls  []toolCall      `json:"tool_calls"`
		ToolCallID string          `json:"tool_call_id"`
	} `json:"messages"`
	Tools []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
	ToolChoice     json.RawMessage `json:"tool_choice"`
	ResponseFormat *struct {
		Type string `json:"type"`
	} `json:"response_format"`
	Stream bool `json:"stream"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.last, s.body = r, raw
	s.mu.Unlock()
	if !s.NoKey && r.Header.Get("api-key") == "" && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		fail(w, http.StatusUnauthorized, "Incorrect API key provided")
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/embeddings"):
		s.embed(w, raw)
		return
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
	default:
		fail(w, http.StatusNotFound, "no such endpoint "+r.URL.Path)
		return
	}
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	seen, err := understand(req)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply, status, msg, n := s.Take(seen)
	if status != 0 {
		fail(w, status, msg)
		return
	}
	finish := "stop"
	switch {
	case reply.Finish == "length":
		finish = "length"
	case reply.Finish == "safety":
		finish = "content_filter"
	case len(reply.Calls) > 0:
		finish = "tool_calls"
	}
	var calls []map[string]any
	for i, c := range reply.Calls {
		id := c.ID
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", n, i)
		}
		calls = append(calls, map[string]any{"id": id, "type": "function", "function": map[string]any{"name": c.Name, "arguments": string(c.Args)}})
	}
	usage := map[string]any{"prompt_tokens": reply.Input, "completion_tokens": reply.Output + reply.Thinking, "total_tokens": reply.Input + reply.Output + reply.Thinking,
		"prompt_tokens_details": map[string]any{"cached_tokens": reply.Cached}, "completion_tokens_details": map[string]any{"reasoning_tokens": reply.Thinking}}
	if !req.Stream {
		message := map[string]any{"role": "assistant", "content": reply.Text}
		if len(calls) > 0 {
			message["tool_calls"] = calls
			if reply.Text == "" {
				message["content"] = nil
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("chatcmpl-%d", n), "object": "chat.completion", "model": req.Model,
			"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish}}, "usage": usage})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta map[string]any, finish any, usage any) {
		choices := []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}
		if delta == nil {
			choices = []any{}
		}
		b, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("chatcmpl-%d", n), "object": "chat.completion.chunk", "model": req.Model, "choices": choices, "usage": usage})
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	send(map[string]any{"role": "assistant", "content": ""}, nil, nil)
	for _, piece := range contracttest.Pieces(reply.Text) {
		send(map[string]any{"content": piece}, nil, nil)
	}
	for i, c := range calls {
		fn := c["function"].(map[string]any)
		args := fn["arguments"].(string)
		half := len(args) / 2
		send(map[string]any{"tool_calls": []any{map[string]any{"index": i, "id": c["id"], "type": "function", "function": map[string]any{"name": fn["name"], "arguments": args[:half]}}}}, nil, nil)
		send(map[string]any{"tool_calls": []any{map[string]any{"index": i, "function": map[string]any{"arguments": args[half:]}}}}, nil, nil)
	}
	send(map[string]any{}, finish, nil)
	send(nil, nil, usage)
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// contentOf is a message's text and pictures: its content is text, null or
// a list of parts, whose pictures must be data URLs here.
func contentOf(raw json.RawMessage) (string, []chatservice.Image, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil, nil
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", nil, err
	}
	var images []chatservice.Image
	for _, p := range parts {
		if p.Type != "image_url" {
			text += p.Text
			continue
		}
		head, data, ok := strings.Cut(strings.TrimPrefix(p.ImageURL.URL, "data:"), ";base64,")
		b, err := base64.StdEncoding.DecodeString(data)
		if !ok || err != nil {
			return "", nil, fmt.Errorf("image_url is not a data URL")
		}
		images = append(images, chatservice.Image{MIME: head, Data: b})
	}
	return text, images, nil
}

// understand reads a request as the chat service's terms, grouping a run
// of tool messages into one tool turn and refusing one that answers no
// call of the assistant message before it.
func understand(req request) (contracttest.Seen, error) {
	seen := contracttest.Seen{Model: req.Model, Stream: req.Stream, ToolChoice: chatservice.ToolChoiceAuto}
	for _, t := range req.Tools {
		seen.Tools = append(seen.Tools, t.Function.Name)
	}
	var choice string
	if json.Unmarshal(req.ToolChoice, &choice) == nil {
		switch choice {
		case "required":
			seen.ToolChoice = chatservice.ToolChoiceRequired
		case "none":
			seen.ToolChoice = chatservice.ToolChoiceNone
		}
	}
	seen.JSONSchema = req.ResponseFormat != nil && req.ResponseFormat.Type == "json_schema"
	calls := map[string]string{}
	for i, m := range req.Messages {
		text, images, err := contentOf(m.Content)
		if err != nil || (len(images) > 0 && m.Role != "user") {
			return seen, fmt.Errorf("Invalid value for 'messages[%d].content'", i)
		}
		switch m.Role {
		case "system", "developer":
			seen.System += text
		case "user":
			seen.Messages = append(seen.Messages, chatservice.Message{Role: chatservice.RoleUser, Content: text, Images: images})
		case "assistant":
			msg := chatservice.Message{Role: chatservice.RoleAssistant, Content: text}
			calls = map[string]string{}
			for _, c := range m.ToolCalls {
				if c.ID == "" || !json.Valid([]byte(c.Function.Arguments)) {
					return seen, fmt.Errorf("messages[%d].tool_calls: each call needs an id and JSON arguments", i)
				}
				calls[c.ID] = c.Function.Name
				msg.ToolCalls = append(msg.ToolCalls, chatservice.ToolCall{ID: c.ID, Name: c.Function.Name, Args: json.RawMessage(c.Function.Arguments)})
			}
			seen.Messages = append(seen.Messages, msg)
		case "tool":
			name, ok := calls[m.ToolCallID]
			if !ok {
				return seen, fmt.Errorf("messages[%d]: tool_call_id %q answers no tool call", i, m.ToolCallID)
			}
			res := chatservice.ToolResult{CallID: m.ToolCallID, Name: name, Result: json.RawMessage(text)}
			if n := len(seen.Messages); n > 0 && seen.Messages[n-1].Role == chatservice.RoleTool {
				seen.Messages[n-1].Results = append(seen.Messages[n-1].Results, res)
			} else {
				seen.Messages = append(seen.Messages, chatservice.Message{Role: chatservice.RoleTool, Results: []chatservice.ToolResult{res}})
			}
		default:
			return seen, fmt.Errorf("messages[%d].role: %q is not a role", i, m.Role)
		}
	}
	return seen, nil
}

// embed answers /embeddings with a vector per input made from its length.
func (s *Server) embed(w http.ResponseWriter, raw []byte) {
	var req struct {
		Model      string   `json:"model"`
		Input      []string `json:"input"`
		Dimensions int      `json:"dimensions"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	dims := req.Dimensions
	if dims == 0 {
		dims = 8
	}
	data := make([]map[string]any, len(req.Input))
	tokens := 0
	for i, text := range req.Input {
		v := make([]float32, dims)
		v[len(text)%dims] = 1
		// Answer out of order: a client must place vectors by index
		data[len(req.Input)-1-i] = map[string]any{"object": "embedding", "index": i, "embedding": v}
		tokens += len(strings.Fields(text))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data, "model": req.Model, "usage": map[string]any{"prompt_tokens": tokens, "total_tokens": tokens}})
}

func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": "invalid_request_error"}})
}
