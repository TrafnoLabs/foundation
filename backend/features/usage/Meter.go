package usage

import (
	"context"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
)

// Whose key a call was made with, a Record's KeySource.
const (
	KeyOwn     = "own"     // the tenant's, or the person's
	KeyCredits = "credits" // the deployment's, paid with the tenant's credits
	KeyFree    = "free"    // the deployment's, by a tenant without a limit
)

// Meter decides, before a call goes to a provider, whether its tenant may
// make it, and counts it after (forge 250b-1: prepaid AI credits).
type Meter interface {
	// Reserve holds the most the call can cost, or refuses with a
	// *providers.Error. The call is then made with at most Hold.Output
	// output tokens, and Settle called once, however it ended.
	Reserve(ctx context.Context, c Call) (Hold, error)
}

// Call is what a call may use at most, in tokens.
type Call struct {
	Provider, Model string
	Input, Embed    int
	// Output is how much it asks for, thinking included, and Least the
	// least that is worth making it for.
	Output, Least int
	Searches      int // of its own (forge 67d)
}

// Hold is a call that may be made.
type Hold struct {
	Output    int
	KeySource string // empty where nothing is metered
	// Settle replaces the hold with what was used and gives what the tenant
	// was charged, in millionths of the currency it paid in; nil when there
	// is nothing to charge.
	Settle func(used aisettings.Tokens) (priceMicros int64)
}

func (h Hold) settle(rec *Record, used aisettings.Tokens) {
	rec.KeySource = h.KeySource
	if h.Settle != nil {
		rec.PriceMicros = h.Settle(used)
	}
}

// release gives a hold back, for a call that was not made.
func (h Hold) release() {
	if h.Settle != nil {
		h.Settle(aisettings.Tokens{})
	}
}

type meterOf struct{ Meter }

// SetMeter has every call asked of m first.
func (r *Recorder) SetMeter(m Meter) { r.meter.Store(&meterOf{m}) }

func (r *Recorder) reserve(ctx context.Context, c Call) (Hold, error) {
	if r == nil {
		return Hold{Output: c.Output}, nil
	}
	m := r.meter.Load()
	if m == nil {
		return Hold{Output: c.Output}, nil
	}
	return m.Reserve(ctx, c)
}

const (
	// defaultOutput is what a metered call that names no limit may answer:
	// without one, what it costs has no bound either.
	defaultOutput = 32000
	leastOutput   = 1024
	// around is a call's own words around the text, and around each part.
	around, aroundPart = 1000, 20
	// anImage is more than an image model bills for one image it made or is
	// shown, its thinking included.
	anImage = 8000
	// someSearches is more than a model usually makes for one reply; what it
	// makes beyond it is charged too
	someSearches = 10
	// aPicture is more than a chat model bills for one picture it is shown,
	// whatever its size (forge 55f-2).
	aPicture = 6000
)

// reserveChat holds a chat call, and gives it as it may be made: with no
// more output than the tenant can pay.
func (r *Recorder) reserveChat(ctx context.Context, provider string, in chatservice.ChatInput) (chatservice.ChatInput, Hold, error) {
	want := mostOutput(provider, in)
	h, err := r.reserve(ctx, Call{Provider: provider, Model: in.Model, Input: most(in), Output: want, Least: min(want, leastOutput)})
	if err != nil || h.KeySource != KeyCredits {
		return in, h, err
	}
	if h.Output < want {
		if b := in.ThinkingBudget; b != nil && (*b < 0 || *b+4096 > h.Output) {
			none := 0
			in.ThinkingBudget = &none
		}
	}
	in.MaxTokens = &h.Output
	return in, h, nil
}

// mostOutput is the most a call may answer, thinking included.
func mostOutput(provider string, in chatservice.ChatInput) int {
	want := defaultOutput
	if in.MaxTokens != nil && *in.MaxTokens > 0 {
		want = *in.MaxTokens
	}
	if b := in.ThinkingBudget; b != nil && provider == aisettings.ProviderAnthropic {
		// It is given room to think beyond a smaller limit
		if *b < 0 {
			want = max(want, 8192+4096)
		} else if *b > 0 {
			want = max(want, *b+4096)
		}
	}
	return want
}

// Most is the most tokens a call can use, as its credits are held, so that a
// person can be told what it may cost before it is made (forge 84c-2).
func Most(provider string, in chatservice.ChatInput) aisettings.Tokens {
	return aisettings.Tokens{Input: most(in), Output: mostOutput(provider, in)}
}

// most is more tokens than a call's input can be: no model makes more
// tokens of a text than it has bytes.
func most(in chatservice.ChatInput) int {
	var rec Record
	sizeInput(&rec, in)
	parts := len(in.Messages) + len(in.Tools)
	n := around + rec.SystemBytes + rec.MessageBytes + rec.ResultBytes + rec.ToolBytes + len(in.JSONSchema)
	for _, m := range in.Messages {
		parts += len(m.ToolCalls) + len(m.Results)
		n += len(m.Images) * aPicture
		for _, c := range m.ToolCalls {
			n += len(c.Signature)
		}
	}
	return n + parts*aroundPart
}

// chatTokens are what a call used. One that was cut off mid-way (stopped, or
// the connection lost) is billed by the provider though its counts never
// came, so they are estimated from the text on the high side.
func chatTokens(ctx context.Context, in chatservice.ChatInput, out chatservice.ChatOutput, received int, err error) (used aisettings.Tokens, estimated bool) {
	u := out.Usage
	used = aisettings.Tokens{Input: u.InputTokens, Cached: u.CachedTokens, Output: u.OutputTokens, Thinking: u.ThinkingTokens}
	if err == nil || used != (aisettings.Tokens{}) || (received == 0 && ctx.Err() == nil) {
		return used, false
	}
	used.Input, used.Output = (most(in)+2)/3, (received+2)/3
	if b := in.ThinkingBudget; b != nil && *b > 0 {
		used.Thinking = *b
	}
	return used, true
}

// reserveSearches holds what a call's own searches may cost.
func (r *Recorder) reserveSearches(ctx context.Context, provider string, in chatservice.ChatInput) (Hold, error) {
	if !in.GoogleSearch {
		return Hold{}, nil
	}
	return r.reserve(ctx, Call{Provider: provider, Model: in.Model, Searches: someSearches})
}

func (r *Recorder) reserveEmbed(ctx context.Context, provider string, in embedservice.EmbedInput) (Hold, error) {
	n := 0
	for _, t := range in.Texts {
		n += len(t) + len(in.Title) + aroundPart
	}
	return r.reserve(ctx, Call{Provider: provider, Model: in.Model, Embed: n})
}

// reserveImages holds an image call, which the provider makes once per image.
func (r *Recorder) reserveImages(ctx context.Context, provider, model string, in providers.ImageInput) (Hold, error) {
	n := max(1, in.Count)
	return r.reserve(ctx, Call{Provider: provider, Model: model, Input: n * (around + len(in.Prompt) + len(in.References)*anImage), Output: n * anImage, Least: n * anImage})
}

// soundTokens is more tokens than a second of sound is counted as (Gemini's
// 32), and spokenTokens more than a second of talk makes when written down.
const (
	soundTokens  = 40
	spokenTokens = 20
)

// reserveSound holds a call that listens to a sound. How long it plays is what
// it costs; where nobody said, it is taken from its size at 2 KB a second,
// less than any phone recording has.
func (r *Recorder) reserveSound(ctx context.Context, provider, model string, in providers.AudioInput) (Hold, error) {
	seconds := in.Seconds
	if seconds <= 0 {
		seconds = int(in.Size / 2048)
	}
	want := max(leastOutput, seconds*spokenTokens)
	if in.MaxOutput > 0 {
		want = min(want, in.MaxOutput)
	}
	return r.reserve(ctx, Call{Provider: provider, Model: model, Input: around + len(in.Prompt) + len(in.JSONSchema) + seconds*soundTokens, Output: want, Least: min(want, leastOutput)})
}
