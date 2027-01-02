// Package azure is speech.azure (forge 170k-4): speech.synthesize@1 on
// Azure AI Speech's REST text to speech, with neural voices and their
// speaking styles, the region and key in a connection of the tenant's.
// Its SSML is ssml.Render's in Azure's dialect (mstts:express-as). Tests
// run it against a stand-in for Azure's two endpoints (azure_test.go);
// Azure itself is reached only by a person with a key.
package azure

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/speech"
	"github.com/SgtFlame/foundation/backend/features/text/ssml"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// TypeID is the connector type.
const TypeID = "speech.azure"

// MicrosPerChar is Azure's neural voices' list price, $15 per million
// characters (checked 2026-12-19).
const MicrosPerChar = 15

func init() {
	speech.RegisterProfile(TypeID, speech.Profile{MicrosPerChar: MicrosPerChar, Currency: "USD"})
}

// SettingsSchema is speech.azure's settings.
const SettingsSchema = `{"type":"object","properties":{
  "region":{"type":"string","title":"Region","description":"The Speech resource's region, e.g. eastus or westeurope (Azure portal › the Speech resource › Keys and Endpoint)"},
  "key":{"type":"secret","title":"Key","description":"One of the Speech resource's two keys"},
  "endpoint":{"type":"string","title":"Endpoint","description":"Another address for the service, e.g. a private endpoint, which the server's operator has to allow; https://<region>.tts.speech.microsoft.com when left empty"}},
  "required":["region","key"]}`

// Type is speech.azure.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{speech.ContractRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(SettingsSchema),
		Meta: connectors.Meta{Title: "Azure AI Speech", Description: "Text to speech through the tenant's own Azure AI Speech resource: implements speech.synthesize@1 with Azure's neural voices in many languages and their speaking styles (cheerful, calm, excited…), speaking each narration segment as MP3 (the default), Ogg Opus or WAV at 24 kHz. Billed by Azure per character.", Tags: []string{"speech", "tts", "voice", "azure", "microsoft"}},
	}
}

// Settings are what a connection resolves to.
type Settings struct {
	Region   string `json:"region"`
	Key      string `json:"key"`
	Endpoint string `json:"endpoint"`
}

// Options are for serve and tests: HTTP the client, Files the file store.
type Options struct {
	HTTP  *http.Client
	Files func() recordsfiles.Files
}

// Impl is the adapter implementation.
func Impl(o Options) adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		return Open(conn, o)
	}}
}

var regionRe = regexp.MustCompile(`^[a-z0-9]{2,30}$`)

// Open opens a connection's session.
func Open(conn adapter.Connection, o Options) (*Session, error) {
	var st Settings
	if len(conn.Settings) > 0 {
		if err := json.Unmarshal(conn.Settings, &st); err != nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the connection's settings are not valid: %v", err)
		}
	}
	if st.Key == "" {
		return nil, connectors.Errorf(connectors.CodeAuth, "the connection needs an Azure Speech key").NotRetryable()
	}
	base := strings.TrimRight(st.Endpoint, "/")
	if base == "" {
		if !regionRe.MatchString(st.Region) {
			return nil, connectors.Errorf(connectors.CodeInvalid, "%q is not an Azure region like eastus", st.Region).NotRetryable()
		}
		base = "https://" + st.Region + ".tts.speech.microsoft.com"
	} else if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://127.0.0.1") && !strings.HasPrefix(base, "http://localhost") {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the endpoint is an https address").NotRetryable()
	}
	hc := o.HTTP
	switch {
	case hc != nil:
	case st.Endpoint != "":
		hc = web.ConnectionClient(60 * time.Second)
	default:
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	return &Session{o: o, key: st.Key, base: base, hc: hc}, nil
}

// Session is one connection's Speech resource.
type Session struct {
	o    Options
	key  string
	base string
	hc   *http.Client

	mu     sync.Mutex
	voices []speech.Voice
	at     time.Time
}

func (x *Session) Close() error { return nil }

// formats are Azure's output formats for the contract's.
var formats = map[string]string{
	speech.FormatMP3:  "audio-24khz-48kbitrate-mono-mp3",
	speech.FormatOpus: "ogg-24khz-16bit-mono-opus",
	speech.FormatWAV:  "riff-24khz-16bit-mono-pcm",
}

func (x *Session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "check":
		vs, err := x.list(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"ok": true, "voices": len(vs)})
	case "voices":
		var a speech.VoicesArgs
		_ = json.Unmarshal(args, &a)
		vs, err := x.list(ctx)
		if err != nil {
			return nil, err
		}
		out := []speech.Voice{}
		for _, v := range vs {
			if speech.InLanguage(v, a.Language) {
				out = append(out, v)
			}
		}
		return json.Marshal(speech.Voices{Voices: out, Provider: TypeID})
	case "synthesize":
		vs, err := x.list(ctx)
		if err != nil {
			return nil, err
		}
		p, err := speech.Prepare(args, TypeID, ssml.DialectAzure, vs, []string{speech.FormatMP3, speech.FormatOpus, speech.FormatWAV})
		if err != nil {
			return nil, err
		}
		audio, err := x.speak(ctx, p.SSML, formats[p.Args.Format])
		if err != nil {
			return nil, err
		}
		if x.o.Files == nil {
			return nil, connectors.Errorf(connectors.CodeUnavailable, "there is no file store to keep audio in")
		}
		return speech.Store(ctx, x.o.Files(), p, TypeID, audio, Duration(p.Args.Format, audio))
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "speech.azure has no operation %q", op)
}

// azureVoice is a voice as Azure's voices list gives it.
type azureVoice struct {
	ShortName   string   `json:"ShortName"`
	DisplayName string   `json:"DisplayName"`
	Locale      string   `json:"Locale"`
	Gender      string   `json:"Gender"`
	StyleList   []string `json:"StyleList"`
	VoiceType   string   `json:"VoiceType"`
}

// list is the resource's voices, read at most once an hour per session.
func (x *Session) list(ctx adapter.Context) ([]speech.Voice, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.voices != nil && time.Since(x.at) < time.Hour {
		return x.voices, nil
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, x.base+"/cognitiveservices/voices/list", nil)
	req.Header.Set("Ocp-Apim-Subscription-Key", x.key)
	body, err := x.do(req)
	if err != nil {
		return nil, err
	}
	var in []azureVoice
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "Azure's voices list is not what was expected: %v", err)
	}
	out := make([]speech.Voice, 0, len(in))
	for _, v := range in {
		if v.ShortName == "" {
			continue
		}
		out = append(out, speech.Voice{ID: v.ShortName, Name: v.DisplayName, Language: v.Locale, Gender: strings.ToLower(v.Gender), Styles: v.StyleList})
	}
	speech.SortVoices(out)
	x.voices, x.at = out, time.Now()
	return out, nil
}

func (x *Session) speak(ctx adapter.Context, text, format string) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, x.base+"/cognitiveservices/v1", strings.NewReader(text))
	req.Header.Set("Ocp-Apim-Subscription-Key", x.key)
	req.Header.Set("Content-Type", "application/ssml+xml")
	req.Header.Set("X-Microsoft-OutputFormat", format)
	req.Header.Set("User-Agent", "axiom-speech")
	return x.do(req)
}

func (x *Session) do(req *http.Request) ([]byte, error) {
	res, err := x.hc.Do(req)
	if ce := web.RefusedError("Azure Speech", err); ce != nil {
		return nil, ce
	}
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "Azure Speech cannot be reached: %v", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, speech.MaxAudioBytes+1))
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "Azure Speech's answer was cut off: %v", err)
	}
	switch {
	case res.StatusCode == http.StatusOK:
		return body, nil
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, connectors.Errorf(connectors.CodeAuth, "Azure Speech refused the key (%d)", res.StatusCode).NotRetryable()
	case res.StatusCode == http.StatusTooManyRequests:
		return nil, connectors.Errorf(connectors.CodeRateLimited, "Azure Speech is busy: too many requests")
	case res.StatusCode == http.StatusBadRequest:
		return nil, connectors.Errorf(connectors.CodeInvalid, "Azure Speech refused the narration: %s", strings.TrimSpace(string(body[:min(len(body), 300)])))
	}
	return nil, connectors.Errorf(connectors.CodeUnavailable, "Azure Speech answered %d", res.StatusCode)
}

// Duration is how long a clip of Azure's formats plays, in milliseconds:
// MP3 at 48 kbit/s by its size, WAV (24 kHz 16-bit mono) by its data,
// Ogg Opus by its last page's granule position (48 kHz).
func Duration(format string, audio []byte) int {
	switch format {
	case speech.FormatWAV:
		return max(len(audio)-44, 0) / 48
	case speech.FormatOpus:
		i := bytes.LastIndex(audio, []byte("OggS"))
		if i < 0 || len(audio) < i+14 {
			return 0
		}
		g := binary.LittleEndian.Uint64(audio[i+6 : i+14])
		return int(g / 48)
	}
	return len(audio) * 8 / 48
}

// String names the session for logs, never its key.
func (x *Session) String() string { return fmt.Sprintf("speech.azure %s", x.base) }
