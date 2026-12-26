// Package anthropictest is a stand-in for Anthropic's Messages API (forge
// 64f-1), written from its reference: scripted by contracttest.Script, it
// answers /v1/messages whole or streamed and refuses what the API refuses
// (no key, a tool result answering no call).
package anthropictest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/ai/providers/contracttest"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
)

// Server is the stand-in; URL is its base URL.
type Server struct {
	contracttest.Script
	*httptest.Server
	// Thinks makes replies carry thinking blocks, around their text, which
	// are refused, as the newest models do, once anything before them changed
	Thinks bool

	mu   sync.Mutex
	last []byte
	all  [][]byte
}

// Bodies are the raw bodies of every request, in order.
func (s *Server) Bodies() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.all)
}

// Last is the raw body of the last request.
func (s *Server) Last() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// New starts a stand-in; Close it when done.
func New() *Server {
	s := &Server{}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

type request struct {
	Model    string          `json:"model"`
	System   json.RawMessage `json:"system"`
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	Tools      []tool `json:"tools"`
	ToolChoice *struct {
		Type string `json:"type"`
	} `json:"tool_choice"`
	OutputConfig *struct {
		Format json.RawMessage `json:"format"`
	} `json:"output_config"`
	Stream    bool `json:"stream"`
	MaxTokens int  `json:"max_tokens"`
}

type tool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	InputSchema  json.RawMessage `json:"input_schema"`
	DeferLoading bool            `json:"defer_loading"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	Signature string          `json:"signature"`
	ToolName  string          `json:"tool_name"` // tool_reference
	Source    *struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      []byte `json:"data"`
	} `json:"source"` // image
}

// bound is the signature of a thinking block that follows before, in the
// message after the first n: what the block is bound to.
func bound(req request, n int, before []json.RawMessage) string {
	tools := slices.DeleteFunc(slices.Clone(req.Tools), func(t tool) bool { return t.DeferLoading })
	slices.SortFunc(tools, func(a, b tool) int { return strings.Compare(a.Name, b.Name) })
	h := sha256.New()
	if before == nil {
		before = []json.RawMessage{}
	}
	_ = json.NewEncoder(h).Encode([]any{req.System, tools, req.Messages[:n], before})
	return hex.EncodeToString(h.Sum(nil))
}

// checkThinking refuses a thinking block that is bound to something else
// than what comes before it.
func checkThinking(req request) error {
	for i, m := range req.Messages {
		var blocks []json.RawMessage
		if m.Role != "assistant" || json.Unmarshal(m.Content, &blocks) != nil {
			continue
		}
		for j, raw := range blocks {
			var b block
			_ = json.Unmarshal(raw, &b)
			if b.Type == "thinking" && b.Signature != bound(req, i, blocks[:j]) {
				return fmt.Errorf("messages.%d.content.%d: Invalid `signature` in `thinking` block. The block is bound to a different conversation. Remove the block, or set `thinking.block_binding.prefix_mismatch_behavior` to \"drop_block\".", i, j)
			}
		}
	}
	return nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/messages" || r.Method != http.MethodPost {
		fail(w, http.StatusNotFound, "not_found_error", "no such endpoint")
		return
	}
	if r.Header.Get("x-api-key") == "" {
		fail(w, http.StatusUnauthorized, "authentication_error", "x-api-key header is required")
		return
	}
	if r.Header.Get("anthropic-version") == "" {
		fail(w, http.StatusBadRequest, "invalid_request_error", "anthropic-version header is required")
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		fail(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	s.mu.Lock()
	s.last = raw
	s.all = append(s.all, raw)
	s.mu.Unlock()
	if req.MaxTokens <= 0 {
		fail(w, http.StatusBadRequest, "invalid_request_error", "max_tokens: field required")
		return
	}
	if err := checkThinking(req); err != nil {
		fail(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	seen, err := understand(req)
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	reply, status, msg, n := s.Take(seen)
	if status != 0 {
		kind := "api_error"
		switch status {
		case 529:
			kind = "overloaded_error"
		case http.StatusTooManyRequests:
			kind = "rate_limit_error"
		case http.StatusBadRequest:
			kind = "invalid_request_error"
		case http.StatusUnauthorized:
			kind = "authentication_error"
		}
		fail(w, status, kind, msg)
		return
	}
	stop := "end_turn"
	switch {
	case reply.Finish == "length":
		stop = "max_tokens"
	case reply.Finish == "safety":
		stop = "refusal"
	case len(reply.Calls) > 0:
		stop = "tool_use"
	}
	var content []map[string]any
	think := func() {
		if !s.Thinks {
			return
		}
		var before []json.RawMessage
		for _, b := range content {
			raw, _ := json.Marshal(b)
			before = append(before, raw)
		}
		content = append(content, map[string]any{"type": "thinking", "thinking": "", "signature": bound(req, len(req.Messages), before)})
	}
	think()
	if reply.Text != "" {
		content = append(content, map[string]any{"type": "text", "text": reply.Text})
		think()
	}
	for i, c := range reply.Calls {
		id := c.ID
		if id == "" {
			id = fmt.Sprintf("toolu_%d_%d", n, i)
		}
		content = append(content, map[string]any{"type": "tool_use", "id": id, "name": c.Name, "input": c.Args})
	}
	usage := map[string]any{"input_tokens": reply.Input - reply.Cached, "cache_read_input_tokens": reply.Cached, "cache_creation_input_tokens": 0, "output_tokens": reply.Output}
	if !req.Stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("msg_%d", n), "type": "message", "role": "assistant", "model": req.Model,
			"content": content, "stop_reason": stop, "usage": usage})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(event string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
	}
	send("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg_%d", n), "type": "message", "role": "assistant",
		"content": []any{}, "model": req.Model, "usage": map[string]any{"input_tokens": reply.Input - reply.Cached, "cache_read_input_tokens": reply.Cached, "output_tokens": 1}}})
	send("ping", map[string]any{"type": "ping"})
	for i, b := range content {
		switch b["type"] {
		case "text":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]any{"type": "text", "text": ""}})
			for _, piece := range contracttest.Pieces(reply.Text) {
				send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "text_delta", "text": piece}})
			}
		case "thinking":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}})
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "signature_delta", "signature": b["signature"]}})
		case "tool_use":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": i, "content_block": map[string]any{"type": "tool_use", "id": b["id"], "name": b["name"], "input": map[string]any{}}})
			args := string(b["input"].(json.RawMessage))
			half := len(args) / 2
			for _, part := range []string{args[:half], args[half:]} {
				send("content_block_delta", map[string]any{"type": "content_block_delta", "index": i, "delta": map[string]any{"type": "input_json_delta", "partial_json": part}})
			}
		}
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": i})
	}
	send("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": reply.Output}})
	send("message_stop", map[string]any{"type": "message_stop"})
}

// understand reads a request as the chat service's terms, refusing a
// tool result that answers no tool_use of the message before it.
func understand(req request) (contracttest.Seen, error) {
	seen := contracttest.Seen{Model: req.Model, Stream: req.Stream, ToolChoice: chatservice.ToolChoiceAuto}
	if len(req.System) > 0 {
		if json.Unmarshal(req.System, &seen.System) != nil {
			var blocks []block
			_ = json.Unmarshal(req.System, &blocks)
			for _, b := range blocks {
				seen.System += b.Text
			}
		}
	}
	offered, whole := map[string]bool{}, 0
	for _, t := range req.Tools {
		seen.Tools = append(seen.Tools, t.Name)
		offered[t.Name] = true
		if !t.DeferLoading {
			whole++
		}
	}
	if len(req.Tools) > 0 && whole == 0 {
		return seen, errors.New("tools: at least one tool must have defer_loading=false")
	}
	if req.ToolChoice != nil {
		switch req.ToolChoice.Type {
		case "any", "tool":
			seen.ToolChoice = chatservice.ToolChoiceRequired
		case "none":
			seen.ToolChoice = chatservice.ToolChoiceNone
		}
	}
	if strings.Contains(seen.System, contracttest.RequiredHint) {
		seen.ToolChoice = chatservice.ToolChoiceRequired
		seen.System = strings.TrimSpace(strings.ReplaceAll(seen.System, contracttest.RequiredHint, ""))
	}
	seen.JSONSchema = req.OutputConfig != nil && len(req.OutputConfig.Format) > 0
	var lastCalls map[string]bool
	for i, m := range req.Messages {
		var blocks []block
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			blocks = []block{{Type: "text", Text: text}}
		} else if err := json.Unmarshal(m.Content, &blocks); err != nil {
			return seen, fmt.Errorf("messages.%d.content: %s", i, err)
		}
		msg := chatservice.Message{Role: chatservice.RoleUser}
		if m.Role == "assistant" {
			msg.Role = chatservice.RoleAssistant
		}
		calls := map[string]bool{}
		for j, b := range blocks {
			switch b.Type {
			case "text":
				if b.Text == "" {
					return seen, fmt.Errorf("messages.%d.content.%d: text content blocks must be non-empty", i, j)
				}
				msg.Content += b.Text
			case "image":
				if b.Source == nil || b.Source.Type != "base64" || m.Role != "user" {
					return seen, fmt.Errorf("messages.%d.content.%d.image.source: field required", i, j)
				}
				msg.Images = append(msg.Images, chatservice.Image{MIME: b.Source.MediaType, Data: b.Source.Data})
			case "tool_use":
				if b.ID == "" {
					return seen, fmt.Errorf("messages.%d.content.%d.id: field required", i, j)
				}
				calls[b.ID] = true
				msg.ToolCalls = append(msg.ToolCalls, chatservice.ToolCall{ID: b.ID, Name: b.Name, Args: b.Input})
			case "tool_result":
				if !lastCalls[b.ToolUseID] {
					return seen, fmt.Errorf("messages.%d.content.%d: unexpected tool_use_id %q in tool_result blocks", i, j, b.ToolUseID)
				}
				var result string
				res := b.Content
				if json.Unmarshal(b.Content, &result) == nil {
					res = json.RawMessage(result)
				}
				var refs []block
				var found []string
				if json.Unmarshal(b.Content, &refs) == nil {
					for _, r := range refs {
						if r.Type != "tool_reference" {
							continue
						}
						if !offered[r.ToolName] {
							return seen, fmt.Errorf("messages.%d.content.%d: tool reference %q not found in available tools", i, j, r.ToolName)
						}
						found = append(found, r.ToolName)
					}
				}
				msg.Role = chatservice.RoleTool
				msg.Results = append(msg.Results, chatservice.ToolResult{CallID: b.ToolUseID, Result: res, Found: found})
			case "thinking", "redacted_thinking":
			}
		}
		lastCalls = calls
		seen.Messages = append(seen.Messages, msg)
	}
	return seen, nil
}

func fail(w http.ResponseWriter, status int, kind, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": msg}})
}
