package providers

import (
	"context"
	"io"
)

// Listener is a provider whose models listen to sound (forge 63c-5b): the
// gemini provider's, wrapped by usage.Listener so every call is recorded and
// priced like a chat call.
type Listener interface {
	Listen(ctx context.Context, in AudioInput) (AudioOutput, error)
}

// AudioInput asks a model about a sound: Prompt says what for, and the answer
// follows JSONSchema.
type AudioInput struct {
	Model       string // the provider's model id; its default when empty
	Prompt      string
	Sound       io.Reader
	Size        int64 // Sound's bytes
	Seconds     int   // how long it plays, 0 when not known
	ContentType string
	JSONSchema  []byte
	// MaxOutput is the most tokens it may answer; the provider's own limit
	// when 0
	MaxOutput int
}

// AudioOutput is the model's answer. Cut is set when it ran out of room and
// Text ends midway; Refused, with Reason, when the model declined on its
// safety policy.
type AudioOutput struct {
	Model   string
	Text    string
	Cut     bool
	Refused bool
	Reason  string
	Usage   AudioUsage
}

// AudioUsage is the tokens a call used; thinking bills as output.
type AudioUsage struct {
	InputTokens, OutputTokens, ThinkingTokens int
}
