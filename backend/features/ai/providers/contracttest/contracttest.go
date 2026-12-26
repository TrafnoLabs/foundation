// Package contracttest is the contract every chat provider passes (forge
// 64f-1): a stub server speaking the provider's own API is scripted with
// replies and failures, and Run checks that the provider sends what the
// chat service asked for and brings back what the stub answered, so the
// mode graphs see Gemini, Anthropic and Chat Completions servers alike.
package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
)

// Reply is what a stub answers next: text, tool calls (their IDs the
// stub's own when empty) and usage.
type Reply struct {
	Text          string
	Calls         []chatservice.ToolCall
	Input, Cached int // input includes cached
	Output        int
	Thinking      int
	Finish        string // stop (default), length or safety
}

// Seen is a request as the stub understood it, in the chat service's terms.
type Seen struct {
	Model      string
	System     string
	Messages   []chatservice.Message
	Tools      []string
	ToolChoice string // auto, none, required (or required asked in the system text)
	JSONSchema bool
	Stream     bool
}

// Stub is a provider's stand-in server.
type Stub interface {
	// Reply sets the next answer; Fail makes the next answer an error
	Reply(Reply)
	Fail(status int, message string)
	// Seen is the last request
	Seen() Seen
}

// Case is the provider under test: P talks to Stub; Unconfigured is the
// same provider without a key.
type Case struct {
	P            chatservice.Provider
	Stub         Stub
	Model        string
	Unconfigured chatservice.Provider
	// Busy lists the statuses the provider's API answers when busy
	Busy []int
	// ByName: the API pairs a result with its call by name and place,
	// not by ID (Gemini)
	ByName bool
}

// Run runs the contract.
func Run(t *testing.T, c Case) {
	ctx := context.Background()
	user := func(text string) chatservice.Message {
		return chatservice.Message{Role: chatservice.RoleUser, Content: text}
	}

	t.Run("text", func(t *testing.T) {
		c.Stub.Reply(Reply{Text: "Paris.", Input: 120, Cached: 20, Output: 3})
		out, err := c.P.Complete(ctx, chatservice.ChatInput{Model: c.Model, System: "Answer briefly.", Messages: []chatservice.Message{user("Capital of France?")}})
		if err != nil {
			t.Fatal(err)
		}
		if out.Content != "Paris." || out.FinishReason != "stop" {
			t.Fatalf("got %+v", out)
		}
		if out.Usage.InputTokens != 120 || out.Usage.CachedTokens != 20 || out.Usage.OutputTokens != 3 {
			t.Fatalf("usage %+v", out.Usage)
		}
		seen := c.Stub.Seen()
		if seen.Model != c.Model || seen.System != "Answer briefly." || seen.Stream || len(seen.Messages) != 1 || seen.Messages[0].Content != "Capital of France?" {
			t.Fatalf("seen %+v", seen)
		}
	})

	t.Run("pictures", func(t *testing.T) {
		// Forge 55f-2: the pictures reach the model whole, with the text
		png, jpg := []byte("\x89PNG\r\n\x1a\n one"), []byte("\xff\xd8\xff two")
		c.Stub.Reply(Reply{Text: "Two pictures."})
		in := chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{{Role: chatservice.RoleUser, Content: "What are these?",
			Images: []chatservice.Image{{MIME: "image/png", Data: png}, {MIME: "image/jpeg", Data: jpg}}}}}
		if _, err := c.P.Complete(ctx, in); err != nil {
			t.Fatal(err)
		}
		seen := c.Stub.Seen()
		if len(seen.Messages) != 1 || seen.Messages[0].Content != "What are these?" || !reflect.DeepEqual(seen.Messages[0].Images, in.Messages[0].Images) {
			t.Fatalf("seen %+v", seen.Messages)
		}
		// A picture alone needs no words
		c.Stub.Reply(Reply{Text: "One."})
		in.Messages[0].Content, in.Messages[0].Images = "", in.Messages[0].Images[:1]
		if _, err := c.P.Complete(ctx, in); err != nil {
			t.Fatal(err)
		}
		if seen := c.Stub.Seen(); len(seen.Messages) != 1 || len(seen.Messages[0].Images) != 1 {
			t.Fatalf("seen %+v", seen.Messages)
		}
	})

	t.Run("stream", func(t *testing.T) {
		c.Stub.Reply(Reply{Text: "One, two, three.", Input: 10, Output: 5})
		var got strings.Builder
		deltas := 0
		out, err := c.P.Stream(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("Count to three")}}, func(d chatservice.Delta) error {
			got.WriteString(d.Text)
			deltas++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != "One, two, three." || out.Content != got.String() || deltas < 2 {
			t.Fatalf("streamed %q in %d deltas, reply %q", got.String(), deltas, out.Content)
		}
		if out.Usage.InputTokens != 10 || out.Usage.OutputTokens != 5 || !c.Stub.Seen().Stream {
			t.Fatalf("usage %+v, seen %+v", out.Usage, c.Stub.Seen())
		}
	})

	t.Run("stop", func(t *testing.T) {
		c.Stub.Reply(Reply{Text: "a b c d e f"})
		stop := errors.New("stopped")
		_, err := c.P.Stream(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("go")}}, func(chatservice.Delta) error { return stop })
		if !errors.Is(err, stop) {
			t.Fatalf("got %v, want the delta's own error", err)
		}
	})

	tools := []chatservice.ToolSpec{{Name: "weather_now", Description: "The weather in a city", Parameters: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`)}}
	for _, stream := range []bool{false, true} {
		name := "tools"
		if stream {
			name = "tools streamed"
		}
		t.Run(name, func(t *testing.T) {
			c.Stub.Reply(Reply{Calls: []chatservice.ToolCall{{Name: "weather_now", Args: json.RawMessage(`{"city":"Oslo"}`)}}, Input: 50, Output: 8})
			in := chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("Weather in Oslo?")}, Tools: tools, ToolChoice: chatservice.ToolChoiceRequired}
			var out chatservice.ChatOutput
			var err error
			if stream {
				out, err = c.P.Stream(ctx, in, func(chatservice.Delta) error { return nil })
			} else {
				out, err = c.P.Complete(ctx, in)
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "weather_now" {
				t.Fatalf("calls %+v", out.ToolCalls)
			}
			var args map[string]any
			if json.Unmarshal(out.ToolCalls[0].Args, &args) != nil || args["city"] != "Oslo" {
				t.Fatalf("args %s", out.ToolCalls[0].Args)
			}
			seen := c.Stub.Seen()
			if len(seen.Tools) != 1 || seen.Tools[0] != "weather_now" || seen.ToolChoice != chatservice.ToolChoiceRequired {
				t.Fatalf("seen tools %v, choice %q", seen.Tools, seen.ToolChoice)
			}

			// The result goes back paired with its call
			c.Stub.Reply(Reply{Text: "It is 4°C in Oslo."})
			call := out.ToolCalls[0]
			in.Messages = append(in.Messages,
				chatservice.Message{Role: chatservice.RoleAssistant, ToolCalls: []chatservice.ToolCall{call}},
				chatservice.Message{Role: chatservice.RoleTool, Results: []chatservice.ToolResult{{CallID: call.ID, Name: call.Name, Result: json.RawMessage(`{"celsius":4}`)}}})
			in.ToolChoice = ""
			final, err := c.P.Complete(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			if final.Content != "It is 4°C in Oslo." {
				t.Fatalf("final %+v", final)
			}
			checkPaired(t, c.Stub.Seen(), `{"celsius":4}`, c.ByName)
		})
	}

	t.Run("calls without ids", func(t *testing.T) {
		// A history from a provider that gives no call IDs still pairs
		c.Stub.Reply(Reply{Text: "ok"})
		_, err := c.P.Complete(ctx, chatservice.ChatInput{Model: c.Model, Tools: tools, Messages: []chatservice.Message{
			user("Weather?"),
			{Role: chatservice.RoleAssistant, ToolCalls: []chatservice.ToolCall{{Name: "weather_now", Args: json.RawMessage(`{"city":"Rome"}`), Signature: []byte("not-ours")}}},
			{Role: chatservice.RoleTool, Results: []chatservice.ToolResult{{Name: "weather_now", Result: json.RawMessage(`{"celsius":19}`)}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		checkPaired(t, c.Stub.Seen(), `{"celsius":19}`, c.ByName)
	})

	t.Run("json schema", func(t *testing.T) {
		c.Stub.Reply(Reply{Text: `{"answer":"yes"}`})
		out, err := c.P.Complete(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("Yes or no?")},
			JSONSchema: json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"]}`)})
		if err != nil {
			t.Fatal(err)
		}
		if !c.Stub.Seen().JSONSchema || !json.Valid([]byte(out.Content)) {
			t.Fatalf("seen %+v, reply %q", c.Stub.Seen(), out.Content)
		}
	})

	t.Run("finish reasons", func(t *testing.T) {
		for _, want := range []string{"length", "safety"} {
			c.Stub.Reply(Reply{Text: "cut", Finish: want})
			out, err := c.P.Complete(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("x")}})
			if err != nil || out.FinishReason != want {
				t.Fatalf("%s: got %q, %v", want, out.FinishReason, err)
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		for _, status := range c.Busy {
			c.Stub.Fail(status, "overloaded")
			_, err := c.P.Complete(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("x")}})
			if e, ok := errors.AsType[*providers.Error](err); !ok || !e.Busy {
				t.Fatalf("%d: got %v, want busy", status, err)
			}
		}
		for status, want := range map[int]uint16{http.StatusBadRequest: 400, http.StatusUnauthorized: 503, http.StatusInternalServerError: 502} {
			c.Stub.Fail(status, "nope")
			_, err := c.P.Complete(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("x")}})
			if providers.Code(err) != want || !strings.Contains(err.Error(), "nope") {
				t.Fatalf("%d: got %d %v, want %d", status, providers.Code(err), err, want)
			}
		}
		if c.Unconfigured != nil {
			_, err := c.Unconfigured.Complete(ctx, chatservice.ChatInput{Model: c.Model, Messages: []chatservice.Message{user("x")}})
			if !errors.Is(err, providers.ErrNotConfigured) {
				t.Fatalf("without a key: %v", err)
			}
		}
	})
}

// checkPaired checks that the last request's tool result answers the call
// before it, by ID, and carries the result.
func checkPaired(t *testing.T, seen Seen, result string, byName bool) {
	t.Helper()
	n := len(seen.Messages)
	if n < 3 || seen.Messages[n-2].Role != chatservice.RoleAssistant || seen.Messages[n-1].Role != chatservice.RoleTool {
		t.Fatalf("seen messages %+v", seen.Messages)
	}
	call, res := seen.Messages[n-2].ToolCalls, seen.Messages[n-1].Results
	if len(call) != 1 || len(res) != 1 || (!byName && (call[0].ID == "" || res[0].CallID != call[0].ID)) || (byName && res[0].Name != call[0].Name) {
		t.Fatalf("call %+v, result %+v", call, res)
	}
	var a, b any
	_ = json.Unmarshal(res[0].Result, &a)
	_ = json.Unmarshal([]byte(result), &b)
	ra, _ := json.Marshal(a)
	rb, _ := json.Marshal(b)
	if string(ra) != string(rb) {
		t.Fatalf("result %s, want %s", res[0].Result, result)
	}
}
