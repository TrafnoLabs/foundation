package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// ChatProvider records every call p makes. name is the provider's ID in the
// model catalog, e.g. "gemini".
func ChatProvider(p chatservice.Provider, name string, r *Recorder) chatservice.Provider {
	return &chatProvider{Provider: p, name: name, recorder: r}
}

// EmbedProvider records every call p makes.
func EmbedProvider(p embedservice.Provider, name string, r *Recorder) embedservice.Provider {
	return &embedProvider{Provider: p, name: name, recorder: r}
}

type chatProvider struct {
	chatservice.Provider
	name     string
	recorder *Recorder
}

func (c *chatProvider) Complete(ctx context.Context, in chatservice.ChatInput) (chatservice.ChatOutput, error) {
	in, hold, err := c.recorder.reserveChat(ctx, c.name, in)
	if err != nil {
		return chatservice.ChatOutput{}, err
	}
	searches, err := c.recorder.reserveSearches(ctx, c.name, in)
	if err != nil {
		hold.release()
		return chatservice.ChatOutput{}, err
	}
	start := time.Now()
	out, err := c.Provider.Complete(ctx, in)
	c.record(ctx, in, &out, 0, hold, err, start)
	c.recordSearches(ctx, in, &out, searches, start)
	return out, err
}

func (c *chatProvider) Stream(ctx context.Context, in chatservice.ChatInput, onDelta func(chatservice.Delta) error) (chatservice.ChatOutput, error) {
	in, hold, err := c.recorder.reserveChat(ctx, c.name, in)
	if err != nil {
		return chatservice.ChatOutput{}, err
	}
	searches, err := c.recorder.reserveSearches(ctx, c.name, in)
	if err != nil {
		hold.release()
		return chatservice.ChatOutput{}, err
	}
	start := time.Now()
	first, received := true, 0
	out, err := c.Provider.Stream(ctx, in, func(d chatservice.Delta) error {
		received += len(d.Text)
		if first {
			first = false
			firstWord.Since(start, in.Model)
		}
		return onDelta(d)
	})
	c.record(ctx, in, &out, received, hold, err, start)
	c.recordSearches(ctx, in, &out, searches, start)
	return out, err
}

// GoogleFeature is what a model's own searches are counted under.
const GoogleFeature = "google-grounding"

// recordSearches counts the searches the model made of its own as a record
// beside the call's (forge 67d): Quantity says how many, priced by the
// catalog.
func (c *chatProvider) recordSearches(ctx context.Context, in chatservice.ChatInput, out *chatservice.ChatOutput, hold Hold, start time.Time) {
	if !in.GoogleSearch {
		return
	}
	n := 0
	if out.Grounding != nil {
		n = out.Grounding.Queries
	}
	out.Usage.Searches = n
	if n == 0 {
		hold.release()
		return
	}
	used := aisettings.Tokens{Searches: n}
	rec := newRecord(ctx, GoogleFeature, c.name, in.Model, nil, start)
	rec.Quantity = int64(n)
	hold.settle(&rec, used)
	if rec.Hidden() {
		out.Usage.ChargedMicros, out.Usage.Currency = out.Usage.ChargedMicros+rec.PriceMicros, Credits
	}
	c.recorder.Record(ctx, rec, used)
}

func (c *chatProvider) record(ctx context.Context, in chatservice.ChatInput, out *chatservice.ChatOutput, received int, hold Hold, err error, start time.Time) {
	tokens, estimated := chatTokens(ctx, in, *out, received, err)
	rec := newRecord(ctx, "chat", c.name, in.Model, err, start)
	rec.Temperature = in.Temperature
	rec.InputTokens, rec.CachedTokens, rec.OutputTokens, rec.ThinkingTokens = tokens.Input, tokens.Cached, tokens.Output, tokens.Thinking
	rec.Estimated = estimated
	hold.settle(&rec, tokens)
	if rec.Hidden() {
		out.Usage.ChargedMicros, out.Usage.Currency = rec.PriceMicros, Credits
	}
	sizeInput(&rec, in)
	// What rests on Google Search is shown to who asked and nobody else, so
	// it is never kept for debugging (forge 67d)
	if in.GoogleSearch || !c.recorder.Capturing(ctx) {
		c.recorder.Record(ctx, rec, tokens)
		return
	}
	messages := make([]capturedMessage, len(in.Messages))
	for i, m := range in.Messages {
		messages[i] = capturedMessage{Role: string(m.Role), Content: m.Content, ToolCalls: capturedCalls(m.ToolCalls)}
		for _, img := range m.Images {
			messages[i].Images = append(messages[i].Images, fmt.Sprintf("%s, %d KB", img.MIME, (len(img.Data)+1023)>>10))
		}
		for _, r := range m.Results {
			messages[i].Results = append(messages[i].Results, capturedResult{Name: r.Name, Result: r.Result})
		}
	}
	encoded, _ := json.Marshal(messages)
	reply := out.Content
	if calls := capturedCalls(out.ToolCalls); len(calls) > 0 {
		b, _ := json.Marshal(calls)
		reply += "\n\ntool calls: " + string(b)
	}
	offered := make([]capturedTool, len(in.Tools))
	for i, t := range in.Tools {
		offered[i] = capturedTool{Name: t.Name, Description: t.Description, Parameters: t.Parameters}
	}
	toolsJSON, _ := json.Marshal(offered)
	c.recorder.RecordCaptured(ctx, rec, tokens, Capture{System: in.System, Messages: string(encoded), Tools: string(toolsJSON), Reply: reply})
}

// sizeInput notes what the call's input was made of (forge 15l).
func sizeInput(rec *Record, in chatservice.ChatInput) {
	rec.SystemBytes, rec.ToolCount = len(in.System), len(in.Tools)
	for _, m := range in.Messages {
		rec.MessageBytes += len(m.Content)
		for _, c := range m.ToolCalls {
			rec.MessageBytes += len(c.Name) + len(c.Args)
		}
		for _, r := range m.Results {
			rec.ResultBytes += len(r.Name) + len(r.Result)
		}
	}
	for _, t := range in.Tools {
		rec.ToolBytes += len(t.Name) + len(t.Description) + len(t.Parameters)
	}
}

// capturedTool is one tool in Capture.Tools.
type capturedTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// capturedMessage is one message in Capture.Messages, with the tool calls
// an assistant message made and the results a tool message carries.
type capturedMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Images says what pictures it showed, never the pictures themselves
	Images    []string         `json:"images,omitempty"`
	ToolCalls []capturedCall   `json:"toolCalls,omitempty"`
	Results   []capturedResult `json:"results,omitempty"`
}

type capturedCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type capturedResult struct {
	Name   string          `json:"name"`
	Result json.RawMessage `json:"result"`
}

func capturedCalls(calls []chatservice.ToolCall) []capturedCall {
	var out []capturedCall
	for _, c := range calls {
		out = append(out, capturedCall{Name: c.Name, Args: c.Args})
	}
	return out
}

type embedProvider struct {
	embedservice.Provider
	name     string
	recorder *Recorder
}

func (e *embedProvider) Embed(ctx context.Context, in embedservice.EmbedInput) (embedservice.EmbedOutput, error) {
	hold, err := e.recorder.reserveEmbed(ctx, e.name, in)
	if err != nil {
		return embedservice.EmbedOutput{}, err
	}
	start := time.Now()
	out, err := e.Provider.Embed(ctx, in)
	feature := "embed"
	if in.Purpose == embedservice.PurposeQuery {
		feature = "embed-query"
	}
	rec := newRecord(ctx, feature, e.name, in.Model, err, start)
	rec.EmbedTokens = out.Usage.InputTokens
	if err == nil && rec.EmbedTokens == 0 {
		// The Gemini API reports no token count for embeddings; about four
		// characters a token is close enough to see what indexing costs
		for _, t := range in.Texts {
			rec.EmbedTokens += (len(t) + 3) / 4
		}
		rec.Estimated = true
	}
	used := aisettings.Tokens{Embed: rec.EmbedTokens}
	hold.settle(&rec, used)
	e.recorder.Record(ctx, rec, used)
	return out, err
}

// newRecord fills what every record has from the call context that
// ServiceArgs.CallContext made: the principal and the work's Meta.
func newRecord(ctx context.Context, feature, provider, model string, err error, start time.Time) Record {
	p, meta, ok := features.CallFrom(ctx)
	if !ok {
		p = features.ServicePrincipal(features.LocalTenantID)
	}
	meta = meta.WithFeature(feature)
	rec := Record{
		Feature: meta.Feature, Provider: provider, ModelName: model, Level: meta.Level,
		ConversationID: meta.ConversationID, RoundID: meta.RoundID, FileID: meta.FileID,
		RunID: meta.RunID, NodeID: meta.NodeID, Classes: meta.Classes.String(), Fallback: meta.Fallback,
		LatencyMs: time.Since(start).Milliseconds(), Status: http.StatusOK, UserID: p.UserID,
	}
	rec.TenantID = p.TenantID
	if err != nil {
		rec.Status = providers.Code(err)
	}
	return rec
}

// ImageProvider records every image call of p (forge 35f-7) as a usage
// record of feature "image", priced from ai.models by its tokens: an
// image bills as output tokens.
func ImageProvider(p providers.Images, name string, r *Recorder) providers.Images {
	return &imageProvider{Images: p, name: name, recorder: r}
}

type imageProvider struct {
	providers.Images
	name     string
	recorder *Recorder
}

// ImageModel is the model of a call that names none, for what it costs to be
// said before it is made; empty when the provider does not say.
func (i *imageProvider) ImageModel() string {
	if d, ok := i.Images.(interface{ ImageModel() string }); ok {
		return d.ImageModel()
	}
	return ""
}

func (i *imageProvider) GenerateImages(ctx context.Context, in providers.ImageInput) (providers.ImageOutput, error) {
	if dataclass.Held(ctx).Has(dataclass.Closed) {
		return providers.ImageOutput{}, &providers.Error{Code: http.StatusForbidden, Message: dataclass.ErrClosed.Error(), Reason: "model_not_allowed"}
	}
	asked := in.Model
	if asked == "" {
		asked = i.ImageModel()
	}
	hold, err := i.recorder.reserveImages(ctx, i.name, asked, in)
	if err != nil {
		return providers.ImageOutput{}, err
	}
	start := time.Now()
	out, err := i.Images.GenerateImages(ctx, in)
	model := out.Model
	if model == "" {
		model = in.Model
	}
	rec := newRecord(ctx, "image", i.name, model, err, start)
	rec.InputTokens, rec.OutputTokens = out.Usage.InputTokens, out.Usage.OutputTokens
	used := aisettings.Tokens{Input: out.Usage.InputTokens, Output: out.Usage.OutputTokens}
	hold.settle(&rec, used)
	i.recorder.Record(ctx, rec, used)
	return out, err
}

// Listener records every call of p that listens to a sound (forge 63c-5b) as a
// usage record of the feature its caller names, else "transcribe", priced from
// ai.models by its tokens: Gemini counts 32 a second of sound, at the price of
// text.
func Listener(p providers.Listener, name string, r *Recorder) providers.Listener {
	return &listener{Listener: p, name: name, recorder: r}
}

type listener struct {
	providers.Listener
	name     string
	recorder *Recorder
}

// AudioModel is the model of a call that names none; empty when the provider
// does not say.
func (l *listener) AudioModel() string {
	if d, ok := l.Listener.(interface{ AudioModel() string }); ok {
		return d.AudioModel()
	}
	return ""
}

func (l *listener) Listen(ctx context.Context, in providers.AudioInput) (providers.AudioOutput, error) {
	if dataclass.Held(ctx).Has(dataclass.Closed) {
		return providers.AudioOutput{}, &providers.Error{Code: http.StatusForbidden, Message: dataclass.ErrClosed.Error(), Reason: "model_not_allowed"}
	}
	asked := in.Model
	if asked == "" {
		asked = l.AudioModel()
	}
	hold, err := l.recorder.reserveSound(ctx, l.name, asked, in)
	if err != nil {
		return providers.AudioOutput{}, err
	}
	if hold.KeySource == KeyCredits {
		in.MaxOutput = hold.Output
	}
	start := time.Now()
	out, err := l.Listener.Listen(ctx, in)
	model := out.Model
	if model == "" {
		model = asked
	}
	rec := newRecord(ctx, "transcribe", l.name, model, err, start)
	rec.InputTokens, rec.OutputTokens, rec.ThinkingTokens = out.Usage.InputTokens, out.Usage.OutputTokens, out.Usage.ThinkingTokens
	used := aisettings.Tokens{Input: out.Usage.InputTokens, Output: out.Usage.OutputTokens, Thinking: out.Usage.ThinkingTokens}
	hold.settle(&rec, used)
	l.recorder.Record(ctx, rec, used)
	return out, err
}

// Lookup records one call to a paid data service that is not a model
// (forge 62k-2: an enrichment provider's lookups, feature "enrich"):
// provider and operation (as the model), the service's HTTP status, no
// tokens and no price, so Usage counts lookups by provider and status.
func (r *Recorder) Lookup(ctx context.Context, feature, provider, op string, status int, start time.Time) {
	if r == nil {
		return
	}
	rec := newRecord(ctx, feature, provider, op, nil, start)
	rec.Status = uint16(status)
	r.Record(ctx, rec, aisettings.Tokens{})
}

// Amount records how much of a service was used that is counted by neither
// tokens nor a price (forge 23k-3: a message sent through Axiom's mail
// servers, by its bytes, and a day's mailboxes, feature "mail"), so it can
// be billed later.
func (r *Recorder) Amount(ctx context.Context, feature, provider, op string, quantity int64) {
	if r == nil {
		return
	}
	rec := newRecord(ctx, feature, provider, op, nil, time.Now())
	rec.Quantity = quantity
	r.Record(ctx, rec, aisettings.Tokens{})
}

// Charge records one priced call to a paid service that is not a model
// (forge 67a: a web search, feature "web-search"): provider and operation
// (as the model), the service's HTTP status and what the provider's type
// says the call cost, in millionths of currency, so Usage sums searches'
// cost beside the models'.
func (r *Recorder) Charge(ctx context.Context, feature, provider, op string, status int, start time.Time, costMicros int64, currency string) {
	if r == nil {
		return
	}
	rec := newRecord(ctx, feature, provider, op, nil, start)
	rec.Status = uint16(status)
	if costMicros > 0 {
		if currency == "" {
			currency = "USD"
		}
		rec.CostMicros, rec.Currency = costMicros, currency
	}
	r.Record(ctx, rec, aisettings.Tokens{})
}
