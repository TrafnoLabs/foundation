// Package geminitest is a stand-in for the Gemini API's generateContent
// (forge 64f-1), scripted by contracttest.Script, so the Gemini provider
// passes the same contract as the others.
package geminitest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/ai/providers/contracttest"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
)

// Server is the stand-in; URL is its base URL.
type Server struct {
	contracttest.Script
	*httptest.Server
}

// New starts a stand-in; Close it when done.
func New() *Server {
	s := &Server{}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

type part struct {
	Text       string `json:"text,omitempty"`
	InlineData *struct {
		MIMEType string `json:"mimeType"`
		Data     []byte `json:"data"`
	} `json:"inlineData,omitempty"`
	FunctionCall *struct {
		ID   string          `json:"id,omitempty"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args,omitempty"`
	} `json:"functionCall,omitempty"`
	FunctionResponse *struct {
		ID       string          `json:"id,omitempty"`
		Name     string          `json:"name"`
		Response json.RawMessage `json:"response"`
	} `json:"functionResponse,omitempty"`
}

type content struct {
	Role  string `json:"role"`
	Parts []part `json:"parts"`
}

type request struct {
	Contents          []content `json:"contents"`
	SystemInstruction *content  `json:"systemInstruction"`
	Tools             []struct {
		FunctionDeclarations []struct {
			Name string `json:"name"`
		} `json:"functionDeclarations"`
	} `json:"tools"`
	ToolConfig *struct {
		FunctionCallingConfig struct {
			Mode string `json:"mode"`
		} `json:"functionCallingConfig"`
	} `json:"toolConfig"`
	GenerationConfig *struct {
		ResponseMimeType   string          `json:"responseMimeType"`
		ResponseJsonSchema json.RawMessage `json:"responseJsonSchema"`
	} `json:"generationConfig"`
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	stream := strings.HasSuffix(path, ":streamGenerateContent")
	if !stream && !strings.HasSuffix(path, ":generateContent") {
		fail(w, http.StatusNotFound, "no such method")
		return
	}
	if r.Header.Get("x-goog-api-key") == "" && r.URL.Query().Get("key") == "" {
		fail(w, http.StatusUnauthorized, "API key not valid")
		return
	}
	model := path[strings.LastIndex(path, "/")+1 : strings.LastIndex(path, ":")]
	raw, _ := io.ReadAll(r.Body)
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	seen := contracttest.Seen{Model: model, Stream: stream, ToolChoice: chatservice.ToolChoiceAuto}
	if req.SystemInstruction != nil {
		for _, p := range req.SystemInstruction.Parts {
			seen.System += p.Text
		}
	}
	for _, t := range req.Tools {
		for _, d := range t.FunctionDeclarations {
			seen.Tools = append(seen.Tools, d.Name)
		}
	}
	if req.ToolConfig != nil {
		switch req.ToolConfig.FunctionCallingConfig.Mode {
		case "ANY":
			seen.ToolChoice = chatservice.ToolChoiceRequired
		case "NONE":
			seen.ToolChoice = chatservice.ToolChoiceNone
		}
	}
	seen.JSONSchema = req.GenerationConfig != nil && req.GenerationConfig.ResponseMimeType == "application/json" && len(req.GenerationConfig.ResponseJsonSchema) > 0
	for _, c := range req.Contents {
		msg := chatservice.Message{Role: chatservice.RoleUser}
		if c.Role == "model" {
			msg.Role = chatservice.RoleAssistant
		}
		for _, p := range c.Parts {
			switch {
			case p.FunctionCall != nil:
				msg.ToolCalls = append(msg.ToolCalls, chatservice.ToolCall{ID: p.FunctionCall.ID, Name: p.FunctionCall.Name, Args: p.FunctionCall.Args})
			case p.FunctionResponse != nil:
				msg.Role = chatservice.RoleTool
				msg.Results = append(msg.Results, chatservice.ToolResult{CallID: p.FunctionResponse.ID, Name: p.FunctionResponse.Name, Result: p.FunctionResponse.Response})
			case p.InlineData != nil:
				msg.Images = append(msg.Images, chatservice.Image{MIME: p.InlineData.MIMEType, Data: p.InlineData.Data})
			default:
				msg.Content += p.Text
			}
		}
		seen.Messages = append(seen.Messages, msg)
	}
	reply, status, msg, n := s.Take(seen)
	if status != 0 {
		fail(w, status, msg)
		return
	}
	finish := "STOP"
	switch reply.Finish {
	case "length":
		finish = "MAX_TOKENS"
	case "safety":
		finish = "SAFETY"
	}
	usage := map[string]any{"promptTokenCount": reply.Input, "cachedContentTokenCount": reply.Cached, "candidatesTokenCount": reply.Output, "thoughtsTokenCount": reply.Thinking}
	var calls []map[string]any
	for i, c := range reply.Calls {
		id := c.ID
		if id == "" {
			id = fmt.Sprintf("fc_%d_%d", n, i)
		}
		calls = append(calls, map[string]any{"functionCall": map[string]any{"id": id, "name": c.Name, "args": c.Args}})
	}
	chunk := func(parts []map[string]any, last bool) map[string]any {
		cand := map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "index": 0}
		out := map[string]any{"candidates": []any{cand}, "modelVersion": model}
		if last {
			cand["finishReason"] = finish
			out["usageMetadata"] = usage
		}
		return out
	}
	if !stream {
		var parts []map[string]any
		if reply.Text != "" {
			parts = append(parts, map[string]any{"text": reply.Text})
		}
		parts = append(parts, calls...)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chunk(parts, true))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	var chunks []map[string]any
	for _, piece := range contracttest.Pieces(reply.Text) {
		chunks = append(chunks, chunk([]map[string]any{{"text": piece}}, false))
	}
	if len(calls) > 0 {
		chunks = append(chunks, chunk(calls, false))
	}
	if len(chunks) == 0 {
		chunks = append(chunks, chunk([]map[string]any{{"text": ""}}, false))
	}
	last := chunks[len(chunks)-1]
	last["candidates"].([]any)[0].(map[string]any)["finishReason"] = finish
	last["usageMetadata"] = usage
	for _, c := range chunks {
		b, _ := json.Marshal(c)
		fmt.Fprintf(w, "data: %s\r\n\r\n", b)
	}
}

func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": msg, "status": http.StatusText(status)}})
}
