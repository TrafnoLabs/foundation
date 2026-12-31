package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"google.golang.org/genai"
)

// DefaultAudioModel is the model a call about a sound goes to when it names
// none: any Gemini chat model hears, and Flash does it cheaply.
const DefaultAudioModel = "gemini-3.8-flash"

// maxInline is the largest sound sent within the request, which may be 20 MB
// in all once the sound is written as base64. A larger one is uploaded to the
// Files API first, and deleted there as soon as the model has answered.
const maxInline = 12 << 20

// AudioModel is the model of a call that names none.
func (p *Provider) AudioModel() string { return DefaultAudioModel }

// Listen asks a model about a sound, in one generateContent call.
func (p *Provider) Listen(ctx context.Context, in providers.AudioInput) (out providers.AudioOutput, err error) {
	out.Model = in.Model
	if out.Model == "" {
		out.Model = DefaultAudioModel
	}
	client, err := p.getClient(ctx)
	if err != nil {
		return out, err
	}
	config := &genai.GenerateContentConfig{ThinkingConfig: thinking(out.Model, 0), MaxOutputTokens: int32(in.MaxOutput)}
	if len(in.JSONSchema) > 0 {
		var schema any
		if err := json.Unmarshal(in.JSONSchema, &schema); err != nil {
			return out, providers.Errorf(http.StatusBadRequest, "jsonSchema: %s", err)
		}
		config.ResponseMIMEType, config.ResponseJsonSchema = "application/json", schema
	}
	var sound *genai.Part
	if in.Size > maxInline {
		file, err := client.Files.Upload(ctx, in.Sound, &genai.UploadFileConfig{MIMEType: in.ContentType})
		if err != nil {
			return out, wrap(err)
		}
		defer func() {
			// Whatever became of the call; Google itself deletes it after 48 hours
			bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			if _, err := client.Files.Delete(bg, file.Name, nil); err != nil {
				log.Warn(ctx, "gemini: a sound uploaded for a call was not deleted, and stays there for at most 48 hours: %v", err)
			}
		}()
		if file, err = ready(ctx, client, file); err != nil {
			return out, err
		}
		sound = genai.NewPartFromURI(file.URI, in.ContentType)
	} else {
		data, err := io.ReadAll(io.LimitReader(in.Sound, maxInline+1))
		if err != nil {
			return out, fmt.Errorf("the sound cannot be read: %w", err)
		}
		sound = genai.NewPartFromBytes(data, in.ContentType)
	}
	resp, err := client.Models.GenerateContent(ctx, out.Model, []*genai.Content{genai.NewContentFromParts([]*genai.Part{sound, genai.NewPartFromText(in.Prompt)}, genai.RoleUser)}, config)
	if err != nil {
		return out, wrap(err)
	}
	if u := resp.UsageMetadata; u != nil {
		out.Usage = providers.AudioUsage{InputTokens: int(u.PromptTokenCount), OutputTokens: int(u.CandidatesTokenCount), ThinkingTokens: int(u.ThoughtsTokenCount)}
	}
	if f := resp.PromptFeedback; f != nil && f.BlockReason != "" {
		out.Refused, out.Reason = true, strings.TrimSpace(string(f.BlockReason)+" "+f.BlockReasonMessage)
		return out, nil
	}
	var text strings.Builder
	for _, c := range resp.Candidates {
		if c.Content != nil {
			for _, part := range c.Content.Parts {
				if !part.Thought {
					text.WriteString(part.Text)
				}
			}
		}
		out.Cut = c.FinishReason == genai.FinishReasonMaxTokens
		if refusedFinish(c.FinishReason) {
			out.Refused, out.Reason = true, string(c.FinishReason)
		}
		break
	}
	out.Text = text.String()
	return out, nil
}

// ready waits until an uploaded file can be used, which takes a moment.
func ready(ctx context.Context, client *genai.Client, file *genai.File) (*genai.File, error) {
	name, wait := file.Name, 500*time.Millisecond
	for file.State == genai.FileStateProcessing {
		select {
		case <-ctx.Done():
			return nil, wrap(ctx.Err())
		case <-time.After(wait):
		}
		wait = min(2*wait, 5*time.Second)
		var err error
		if file, err = client.Files.Get(ctx, name, nil); err != nil {
			return nil, wrap(err)
		}
	}
	if file.State == genai.FileStateFailed {
		return nil, providers.Errorf(http.StatusBadRequest, "gemini: it cannot read this sound")
	}
	return file, nil
}

var _ providers.Listener = (*Provider)(nil)
