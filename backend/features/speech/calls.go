package speech

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text/ssml"
)

// Feature is the usage records' feature for speech.
const Feature = "speech"

// Meter records one call a provider answered (usage.Recorder.Charge in a
// server): its type as the model, the operation, the HTTP status and its
// cost. ctx carries the call's principal and Meta.
type Meter func(ctx context.Context, provider, op string, status int, start time.Time, costMicros int64, currency string)

// Deps are what speaking needs: the connector bus, the usage meter, and
// the connection to use when none is given (the tenant's first
// speech.synthesize connection the caller may use).
type Deps struct {
	Connectors connectors.Deps
	Meter      Meter
	Default    func(args features.ServiceArgs) string
}

func asError(err error) *connectors.Error {
	var ce *connectors.Error
	if errors.As(err, &ce) {
		return ce
	}
	return connectors.Errorf(connectors.CodeInvalid, "%v", err)
}

func (d Deps) connection(args features.ServiceArgs, connection string) (string, *connectors.Error) {
	if connection == "" && d.Default != nil {
		connection = d.Default(args)
	}
	if connection == "" {
		return "", connectors.Errorf(connectors.CodeRefused, "text to speech is off: the tenant has no text to speech connection")
	}
	if d.Connectors.Dispatcher == nil {
		return "", connectors.Errorf(connectors.CodeUnavailable, "there is no connector bus here")
	}
	return connection, nil
}

// Synthesize speaks a segment through the connector bus as the call's
// principal on connection (Deps.Default when empty), charging usage by
// the characters billed.
func Synthesize(args features.ServiceArgs, d Deps, connection string, a SynthesizeArgs) (Synthesized, *connectors.Error) {
	if err := a.Check(); err != nil {
		return Synthesized{}, asError(err)
	}
	if dataclass.Held(args.Context()).Has(dataclass.Closed) {
		return Synthesized{}, connectors.Errorf(connectors.CodeRefused, "%v", dataclass.ErrClosed)
	}
	connection, e := d.connection(args, connection)
	if e != nil {
		return Synthesized{}, e
	}
	a.Request = strconv.FormatUint(features.NewTSID(), 10)
	raw, _ := json.Marshal(a)
	start := time.Now()
	out, e := d.Connectors.Dispatcher.Call(args, connectors.Call{Contract: ContractRef, Operation: "synthesize", Connection: connection, Args: raw})
	if e != nil {
		return Synthesized{}, e
	}
	var r Synthesized
	if err := json.Unmarshal(out, &r); err != nil {
		return Synthesized{}, connectors.Errorf(connectors.CodeUnavailable, "the reply is not synthesize's result: %v", err)
	}
	if d.Meter != nil && r.Request == a.Request {
		p := ProfileOf(r.Provider)
		sa := args
		sa.Meta = sa.Meta.WithFeature(Feature)
		d.Meter(sa.CallContext(), r.Provider, "synthesize", http.StatusOK, start, p.MicrosPerChar*int64(r.Characters), p.Currency)
	}
	return r, nil
}

// ListVoices lists a connection's voices through the bus.
func ListVoices(args features.ServiceArgs, d Deps, connection, language string) (Voices, *connectors.Error) {
	connection, e := d.connection(args, connection)
	if e != nil {
		return Voices{}, e
	}
	raw, _ := json.Marshal(VoicesArgs{Language: language})
	out, e := d.Connectors.Dispatcher.Call(args, connectors.Call{Contract: ContractRef, Operation: "voices", Connection: connection, Args: raw})
	if e != nil {
		return Voices{}, e
	}
	var v Voices
	if err := json.Unmarshal(out, &v); err != nil {
		return Voices{}, connectors.Errorf(connectors.CodeUnavailable, "the reply is not voices' result: %v", err)
	}
	return v, nil
}

// NodeID is the Synthesize speech node's id.
const NodeID = "speech.synthesize"

var sample = cognition.Values{
	"file":       map[string]any{"id": "f-1", "name": "narrate-dock-s1.mp3", "size": 14400, "contentType": "audio/mpeg"},
	"durationMs": 2400, "characters": 30, "hash": "9b2f6c1e0a7d4c3b8e5f1a2d3c4b5a69",
}

// ContributeNodes registers the Synthesize speech node.
func ContributeNodes(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NodeID, Source: source, Order: 961}, Title: "Synthesize speech", Category: "LLM",
		Effects: true, External: true, Sample: sample,
		Description: "Speaks one narration segment (Axiom's narration markup: text with emphasis, pauses, rate, pitch, volume, say-as and pronunciation, never SSML) with a voice, through speech.synthesize@1 on the connector bus (the tenant's text to speech connection unless one is given), and stores the audio as a file the run's principal uploaded. Keyed: the same key never pays twice. A refusal, a busy provider or a bad segment leaves by Error with its code. It costs money per character.",
		Example:     "Synthesize speech of a guide step's segment with the guide's voice, key its hash, then keep the file on the step's clip",
		Examples:    cognition.ConfigExample(NodeID, `{"voice":"en-US-JennyNeural"}`),
		Tags:        []string{"speech", "tts", "voice", "narration", "audio"},
		Config: json.RawMessage(`{"type":"object","properties":{
			"voice":{"type":"string","title":"Voice","description":"The voice's id when the Voice input is unconnected"},
			"format":{"type":"string","title":"Format","description":"mp3, opus or wav; the type's own when empty"}}}`),
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("segment", "Segment", "json", "The narration segment: {id, style?, spans: [{text, emphasis?, breakMs?…}]}, or a plain string said as it is"),
				{ID: "voice", Name: "Voice", Type: "string", Optional: true, Description: "The voice's id; the config's when unconnected"},
				cognition.DataPin("key", "Key", "string", "The idempotency key, such as the segment's hash"),
				{ID: "lexicon", Name: "Lexicon", Type: "json", Optional: true, Description: "[{word, say}]: words said as written here"},
				{ID: "connection", Name: "Connection", Type: "string", Optional: true, Description: "A text to speech connection; the tenant's first when unconnected"}},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Done"), cognition.ExecPin("error", "Error"),
				cognition.DataPin("file", "File", "json", "The clip: {id, name, size, contentType}"),
				cognition.DataPin("durationMs", "Duration", "integer", "How long it plays, in milliseconds"),
				cognition.DataPin("characters", "Characters", "integer", "How many characters were billed"),
				cognition.DataPin("hash", "Hash", "string", "The hash naming the clip"),
				cognition.DataPin("failure", "Failure", "json", "Why it failed: {code, message, retryable}")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Voice, Format string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			a := SynthesizeArgs{Voice: c.Voice, Format: c.Format}
			switch s := in["segment"].(type) {
			case string:
				a.Segment = ssml.Segment{ID: "s1", Spans: []ssml.Span{{Text: s}}}
			default:
				b, _ := json.Marshal(s)
				if err := json.Unmarshal(b, &a.Segment); err != nil {
					return nil, "", fmt.Errorf("segment is not a narration segment: %v", err)
				}
			}
			if v, _ := cognition.Get[string](in, "voice"); v != "" {
				a.Voice = v
			}
			a.Key, _ = cognition.Get[string](in, "key")
			if lx := in["lexicon"]; lx != nil {
				b, _ := json.Marshal(lx)
				_ = json.Unmarshal(b, &a.Lexicon)
			}
			conn, _ := cognition.Get[string](in, "connection")
			r, e := Synthesize(x.ServiceArgs, deps(), conn, a)
			if e != nil {
				return cognition.Values{"failure": map[string]any{"code": e.Code, "message": e.Message, "retryable": e.Retry}}, "error", nil
			}
			return cognition.Values{"file": r.File, "durationMs": r.DurationMs, "characters": r.Characters, "hash": r.Hash}, cognition.Then, nil
		},
	})
}
