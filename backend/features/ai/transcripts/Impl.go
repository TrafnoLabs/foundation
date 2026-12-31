package transcripts

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/records"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
)

// Limits on what is read and given.
const (
	// MaxSoundBytes is the largest sound sent, as large as a recording kept.
	MaxSoundBytes = 100 << 20
	maxLines      = 5000
	maxLineChars  = 2000
	maxChars      = 400_000
	maxSame       = 3 // a model that loses its way says one line again and again
	maxPrompt     = 8000
)

// Deps are what the Google type needs: the provider (usage-recorded, choosing
// each call's key from its principal), the file store and the settings the
// model catalog and policy are read from.
type Deps struct {
	Listener providers.Listener
	Files    recordsfiles.Files
	Config   config.Reader
}

// Speaker is somebody who may be heard.
type Speaker struct {
	ID    string `json:"id"`
	About string `json:"about"`
}

// File is a file reference, with the record that holds it when the caller did
// not upload it.
type File struct {
	records.FileRef
	HeldBy json.RawMessage `json:"heldBy,omitempty"`
}

// Args are transcribe's arguments.
type Args struct {
	File         File      `json:"file"`
	Seconds      int       `json:"seconds,omitempty"`
	Speakers     []Speaker `json:"speakers"`
	Instructions string    `json:"instructions,omitempty"`
	Model        string    `json:"model,omitempty"`
	Key          string    `json:"key"`
}

// Line is one thing somebody said, from the second it begins.
type Line struct {
	At   int    `json:"at"`
	Who  string `json:"who"`
	Text string `json:"text"`
}

// Transcript is transcribe's result.
type Transcript struct {
	Lines    []Line `json:"lines"`
	Language string `json:"language,omitempty"`
	Cut      bool   `json:"cut"`
	Model    string `json:"model"`
}

var speakerID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,31}$`)

func (a Args) check() error {
	bad := func(f string, args ...any) error { return connectors.Errorf(connectors.CodeInvalid, f, args...) }
	switch {
	case a.File.ID == "":
		return bad("there is no file to write down")
	case strings.TrimSpace(a.Key) == "":
		return bad("a transcribe has a key, so a retry pays once")
	case len(a.Speakers) == 0 || len(a.Speakers) > 10:
		return bad("name between 1 and 10 speakers")
	case len(a.Instructions) > maxPrompt:
		return bad("the instructions are over %d characters", maxPrompt)
	}
	seen := map[string]bool{}
	for _, s := range a.Speakers {
		if !speakerID.MatchString(s.ID) || seen[s.ID] || len(s.About) > 500 {
			return bad("the speaker %q needs an id of its own, letters and digits, and at most 500 characters about them", s.ID)
		}
		seen[s.ID] = true
	}
	return nil
}

// Impl is speech.gemini's implementation, its deps late-bound.
func Impl(deps func() Deps) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(adapter.Context, adapter.Connection) (adapter.Session, error) {
		return session{deps}, nil
	}}
}

type session struct{ deps func() Deps }

func (session) Close() error { return nil }

func (s session) Call(ctx adapter.Context, op string, raw json.RawMessage) (json.RawMessage, error) {
	d := s.deps()
	if op != "transcribe" {
		return nil, connectors.Errorf(connectors.CodeNotSupported, "%s has no operation %q", TypeID, op)
	}
	if d.Listener == nil || d.Files == nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "writing down recordings is not available on this server")
	}
	var a Args
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the arguments are not transcribe's: %v", err)
	}
	if err := a.check(); err != nil {
		return nil, err
	}
	model, err := allowed(ctx, d, a.Model)
	if err != nil {
		return nil, err
	}
	uploader, ok, err := d.Files.Uploader(ctx, ctx.Tenant(), a.File.ID)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "the recording cannot be read: %v", err)
	}
	if !ok || (uploader != ctx.Args.Principal.UserID && !ctx.Vouched(a.File.ID)) {
		return nil, connectors.Errorf(connectors.CodeNotFound, "there is no recording you may use with that id")
	}
	sound, ref, ok, err := d.Files.Open(ctx, ctx.Tenant(), a.File.ID)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "the recording cannot be read: %v", err)
	}
	if !ok {
		return nil, connectors.Errorf(connectors.CodeNotFound, "there is no recording with that id")
	}
	defer sound.Close()
	kind, _, _ := strings.Cut(ref.ContentType, ";")
	if !strings.HasPrefix(kind, "audio/") {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%s is not a sound", ref.Name)
	}
	if ref.Size > MaxSoundBytes {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the recording is over %d MB", MaxSoundBytes>>20)
	}
	call := ctx.Args
	call.Meta = call.Meta.WithFeature("transcribe")
	out, err := d.Listener.Listen(call.CallContext(), providers.AudioInput{Model: model, Prompt: prompt(a), Sound: sound, Size: ref.Size, Seconds: a.Seconds, ContentType: kind, JSONSchema: schema(a.Speakers)})
	if err != nil {
		return nil, failure(err)
	}
	if out.Refused {
		return nil, connectors.Errorf(connectors.CodeRefused, "the model declined to write this down (%s)", strings.ToLower(out.Reason))
	}
	t, err := read(out.Text, a)
	if err != nil && !out.Cut {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "the model's answer is not a transcript")
	}
	t.Cut, t.Model = t.Cut || out.Cut, out.Model
	return json.Marshal(t)
}

// allowed is the provider's model a call goes to, once the model policy has
// let it hear what the run holds. A policy's fallback is not taken: it may be
// a model that cannot listen.
func allowed(ctx adapter.Context, d Deps, id string) (string, error) {
	held := ctx.Args.Meta.Classes | dataclass.Held(ctx.Args.Context())
	name := id
	if name == "" {
		if m, ok := d.Listener.(interface{ AudioModel() string }); ok {
			name = m.AudioModel()
		}
	}
	model := aisettings.Model{Provider: aisettings.ProviderGemini, Model: name, Kind: "chat"}
	if d.Config != nil {
		policy, err := aisettings.ReadPolicy(d.Config, ctx.Args)
		if err != nil {
			return "", connectors.Errorf(connectors.CodeUnavailable, "the model policy cannot be read: %v", err)
		}
		models, err := config.Read[aisettings.Models](d.Config, ctx.Args, aisettings.ModelsID)
		if err != nil {
			return "", connectors.Errorf(connectors.CodeUnavailable, "the model catalog cannot be read: %v", err)
		}
		if m, ok := models.ByID(name); ok {
			model = m
		} else if m, ok := models.Find(aisettings.ProviderGemini, name); ok {
			model = m
		}
		if refused := policy.Check(model, held); refused != nil {
			return "", connectors.Errorf(connectors.CodeRefused, "%s", refused.Public())
		}
	}
	if model.Provider != aisettings.ProviderGemini || model.Kind != "chat" {
		return "", connectors.Errorf(connectors.CodeInvalid, "%s cannot listen: choose a Gemini chat model", name)
	}
	return model.Model, nil
}

// prompt is the caller's instructions, then who may be heard, quoted.
func prompt(a Args) string {
	var b strings.Builder
	if s := strings.TrimSpace(a.Instructions); s != "" {
		b.WriteString(s + "\n\n")
	}
	who, _ := json.Marshal(a.Speakers)
	b.WriteString("speakers = ")
	b.Write(who)
	if a.Seconds > 0 {
		b.WriteString("\nseconds = " + strconv.Itoa(a.Seconds))
	}
	return b.String()
}

// schema is the answer's: lines before the language, so one that is cut off
// still has its lines.
func schema(speakers []Speaker) []byte {
	ids := make([]string, len(speakers))
	for i, s := range speakers {
		ids[i] = s.ID
	}
	list, _ := json.Marshal(ids)
	return []byte(`{"type":"object","required":["lines","language"],"propertyOrdering":["lines","language"],"properties":{
"lines":{"type":"array","description":"What was said, in order; empty when nobody speaks","items":{"type":"object","required":["at","who","text"],"propertyOrdering":["at","who","text"],"properties":{
"at":{"type":"string","description":"When it begins, as MM:SS from the start of the recording, or H:MM:SS"},
"who":{"type":"string","enum":` + string(list) + `,"description":"The id of who said it"},
"text":{"type":"string","description":"The words"}}}},
"language":{"type":"string","description":"The language mostly spoken, as a code such as en or es"}}}`)
}

// read reads the model's answer, as far as it goes: every whole line of one
// that was cut off, with the error it broke off with.
func read(text string, a Args) (Transcript, error) {
	t := Transcript{Lines: []Line{}}
	d := json.NewDecoder(bytes.NewReader([]byte(text)))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return t, errors.New("it is not an object")
	}
	last, same, chars := "", 0, 0
	rest := a.Speakers[len(a.Speakers)-1].ID
	for d.More() {
		name, err := d.Token()
		if err != nil {
			return t, err
		}
		switch name {
		case "lines":
			if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
				return t, errors.New("its lines are no list")
			}
			for d.More() {
				var l struct{ At, Who, Text string }
				if err := d.Decode(&l); err != nil {
					return t, err
				}
				words := clean(l.Text)
				if words == "" {
					continue
				}
				if said := l.Who + "\x00" + words; said == last {
					same++
				} else {
					last, same = said, 1
				}
				if same > maxSame {
					continue
				}
				if len(t.Lines) >= maxLines || chars+len(words) > maxChars {
					t.Cut = true
					continue
				}
				chars += len(words)
				line := Line{At: seconds(l.At), Who: l.Who, Text: words}
				if !slices.ContainsFunc(a.Speakers, func(s Speaker) bool { return s.ID == l.Who }) {
					line.Who = rest
				}
				if a.Seconds > 0 {
					line.At = min(line.At, a.Seconds)
				}
				if n := len(t.Lines); n > 0 {
					line.At = max(line.At, t.Lines[n-1].At)
				}
				t.Lines = append(t.Lines, line)
			}
			if _, err := d.Token(); err != nil {
				return t, err
			}
		case "language":
			var s string
			if err := d.Decode(&s); err != nil {
				return t, err
			}
			if s = clean(s); len(s) <= 40 {
				t.Language = s
			}
		default:
			var skip json.RawMessage
			if err := d.Decode(&skip); err != nil {
				return t, err
			}
		}
	}
	_, err := d.Token()
	return t, err
}

// clean is text on one line, without control characters, clipped.
func clean(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > maxLineChars {
		s = string(r[:maxLineChars]) + "…"
	}
	return s
}

// seconds reads MM:SS or H:MM:SS; 0 for anything else.
func seconds(s string) int {
	n := 0
	for part := range strings.SplitSeq(strings.Trim(strings.TrimSpace(s), "[]"), ":") {
		part, _, _ = strings.Cut(part, ".")
		v, err := strconv.Atoi(part)
		if err != nil || v < 0 || v > 100_000 {
			return 0
		}
		n = n*60 + v
	}
	return n
}

// failure turns a provider's failure into a connector error.
func failure(err error) error {
	pe, ok := errors.AsType[*providers.Error](err)
	if !ok {
		return connectors.Errorf(connectors.CodeUnavailable, "%v", err)
	}
	switch {
	case errors.Is(err, providers.ErrNotConfigured):
		return connectors.Errorf(connectors.CodeAuth, "there is no AI key: an administrator sets one up in Settings")
	case pe.Reason != "":
		return connectors.Errorf(connectors.CodeRefused, "%s", pe.Message)
	case pe.Busy || pe.Code == http.StatusTooManyRequests:
		return connectors.Errorf(connectors.CodeRateLimited, "%s", pe.Message)
	case pe.Code == http.StatusBadRequest || pe.Code == http.StatusNotFound:
		return connectors.Errorf(connectors.CodeInvalid, "%s", pe.Message)
	}
	return connectors.Errorf(connectors.CodeUnavailable, "%s", pe.Message)
}
