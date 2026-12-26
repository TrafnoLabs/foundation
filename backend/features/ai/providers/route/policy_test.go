package route

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/anthropic/anthropictest"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/contracttest"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/gemini"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/gemini/geminitest"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/openaicompat/compattest"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	chatimpl "github.com/SgtFlame/foundation/backend/features/ai/services/chatservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

const termsCatalog = `{"models": [
	{"id": "sonnet", "provider": "anthropic", "model": "claude-sonnet-5-5", "kind": "chat", "terms": {"runsIn": "vendorCloud", "retains": true}},
	{"id": "llama", "provider": "local", "model": "llama3.3", "kind": "chat", "terms": {"runsIn": "firmNetwork"}},
	{"id": "tiny", "provider": "local", "model": "tiny", "kind": "chat", "terms": {"runsIn": "firmNetwork"}, "noTools": true, "noJSONSchema": true, "noImages": true}]}`

// A round whose segments include an mnpi Volume's is refused a model in a
// vendor's cloud and served by one in the firm's network (forge 64f-2),
// against the stand-ins: refused before anything is sent, moved to the
// rule's fallback when it has one, recorded as such.
func TestPolicyKeepsClassesFromModels(t *testing.T) {
	a, l := anthropictest.New(), compattest.New()
	defer a.Close()
	defer l.Close()
	l.NoKey = true
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "test.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, usage.Models()...); err != nil {
		t.Fatal(err)
	}
	rec := usage.NewRecorder(usage.StoreIn(gdb), func(context.Context) (aisettings.Models, error) {
		var m aisettings.Models
		return m, json.Unmarshal([]byte(termsCatalog), &m)
	}, nil, nil)
	settings := func(context.Context) aisettings.Providers {
		var p aisettings.Providers
		p.Anthropic = aisettings.Endpoint{APIKey: "a-key", BaseURL: a.URL}
		p.Local = aisettings.Endpoint{BaseURL: l.URL + "/v1"}
		return p
	}
	router := Providers(gemini.New(gemini.WithAPIKey("g-key"), gemini.WithBaseURL(geminitest.New().URL)), settings,
		func(p chatservice.Provider, name string) chatservice.Provider {
			return usage.ChatProvider(p, name, rec)
		})
	cfg := sections{
		aisettings.ModelsID: termsCatalog,
		aisettings.PolicyID: `{"rules": [{"class": "mnpi", "runsIn": "firmNetwork"}, {"class": "confidential", "noRetention": true, "fallback": "llama"}]}`,
	}
	s := chatimpl.New(chatimpl.WithProvider(router), chatimpl.WithConfig(cfg))
	msgs := []chatservice.Message{{Role: chatservice.RoleUser, Content: "Summarize the deal memo"}}

	// The round read an mnpi Volume's passage
	ctx := dataclass.Ensure(context.Background())
	retrieval.Hold(ctx, []retrieval.Scored{{Segment: retrieval.Segment{SourceID: "library", Text: "Deal terms", Class: dataclass.MNPI}}})
	args := features.ServiceArgs{Ctx: ctx, Principal: features.LocalPrincipal()}

	resp := s.Complete(chatservice.CompleteArgs{ServiceArgs: args, ModelRef: "sonnet", Messages: msgs})
	if resp.Common.Code != 403 || resp.Common.ErrorCode != "model_not_allowed" || a.Requests() != 0 {
		t.Fatalf("vendor cloud: %+v, %d requests sent", resp.Common, a.Requests())
	}
	l.Reply(contracttest.Reply{Text: "Summary.", Input: 10, Output: 2})
	resp = s.Complete(chatservice.CompleteArgs{ServiceArgs: args, ModelRef: "llama", Messages: msgs})
	if resp.Common.Code != 200 || resp.Message.Content != "Summary." || resp.Model != "llama3.3" {
		t.Fatalf("firm's network: %+v", resp)
	}

	// Without a held class the vendor's model is fine
	a.Reply(contracttest.Reply{Text: "Hello.", Input: 5, Output: 1})
	plain := features.ServiceArgs{Ctx: dataclass.Ensure(context.Background()), Principal: features.LocalPrincipal()}
	if resp := s.Complete(chatservice.CompleteArgs{ServiceArgs: plain, ModelRef: "sonnet", Messages: msgs}); resp.Common.Code != 200 {
		t.Fatalf("no class: %+v", resp.Common)
	}

	// A confidential call (here carried in Meta, as over NATS) goes to the
	// rule's fallback, and the usage record says so
	l.Reply(contracttest.Reply{Text: "Fell back.", Input: 10, Output: 2})
	conf := plain
	conf.Meta = features.Meta{Feature: "chat", Classes: dataclass.Of(dataclass.Confidential)}
	resp = s.Complete(chatservice.CompleteArgs{ServiceArgs: conf, ModelRef: "sonnet", Messages: msgs})
	if resp.Common.Code != 200 || resp.Model != "llama3.3" || resp.Message.Content != "Fell back." {
		t.Fatalf("fallback: %+v", resp)
	}
	rec.Close()
	var records []usage.Record
	gdb.Order("created_at").Find(&records)
	last := records[len(records)-1]
	if last.Provider != "local" || last.Classes != "confidential" || last.Fallback != "sonnet (confidential)" {
		t.Fatalf("usage %+v", last)
	}

	// A model that cannot call tools or follow a schema refuses a call needing them
	tools := []chatservice.ToolSpec{{Name: "weather_now", Parameters: json.RawMessage(`{"type":"object"}`)}}
	if resp := s.Complete(chatservice.CompleteArgs{ServiceArgs: plain, ModelRef: "tiny", Messages: msgs, Tools: tools}); resp.Common.ErrorCode != "model_lacks_tools" {
		t.Fatalf("tools: %+v", resp.Common)
	}
	if resp := s.Complete(chatservice.CompleteArgs{ServiceArgs: plain, ModelRef: "tiny", Messages: msgs, JSONSchema: json.RawMessage(`{"type":"object"}`)}); resp.Common.ErrorCode != "model_lacks_json" {
		t.Fatalf("json: %+v", resp.Common)
	}
	// And one that cannot see is sent no picture (forge 55f-2)
	sent := l.Requests()
	seen := []chatservice.Message{{Role: chatservice.RoleUser, Content: "What is this?", Images: []chatservice.Image{{MIME: "image/jpeg", Data: []byte{0xff, 0xd8, 0xff, 0}}}}}
	if resp := s.Complete(chatservice.CompleteArgs{ServiceArgs: plain, ModelRef: "tiny", Messages: seen}); resp.Common.ErrorCode != "model_lacks_images" || l.Requests() != sent {
		t.Fatalf("pictures: %+v", resp.Common)
	}
}
