package guides

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/speech"
	"github.com/SgtFlame/foundation/backend/features/text/ssml"
)

var log = logging.In("guides")

// Narration clips (forge 170k-5): each narrated segment of a step gets a
// clip, an audio file in the tenant's file store, made by the keyed
// guides-narrate job (never by the browser calling a provider) or recorded
// by the author. A clip holds the key of what it says (ClipKey: the
// segment's marks and the guide's voice), so a segment whose words or
// voice changed is spoken again and an unchanged one never is; a recorded
// clip is never replaced by the job. Clips live on the step, so a
// published version pins the ones it was published with.

// Clip is a segment's audio.
type Clip struct {
	// Key is ClipKey of what it says; a recorded clip keeps the key of
	// the words it was recorded for, and is played whatever they become.
	Key        string          `json:"key"`
	File       records.FileRef `json:"file"`
	DurationMs int             `json:"durationMs"`
	Voice      string          `json:"voice,omitempty"`
	Provider   string          `json:"provider,omitempty"`
	Recorded   bool            `json:"recorded,omitempty"`
	MadeAt     time.Time       `json:"madeAt"`
}

// MaxRecordedBytes is the largest recorded clip: ten minutes of Opus.
const MaxRecordedBytes = 10 << 20

// NarrateGraph is the job that speaks one segment.
const NarrateGraph = "guides-narrate"

// NarrateQueue is the queue narration jobs run on.
const NarrateQueue = "guides"

// ClipKey names what a segment says in a voice: its style and spans, and
// the voice. Its id is left out, so a moved segment keeps its clip.
func ClipKey(s ssml.Segment, voice string) string {
	raw, _ := json.Marshal(struct {
		Style string      `json:"style,omitempty"`
		Spans []ssml.Span `json:"spans"`
		Voice string      `json:"voice"`
	}{s.Style, s.Spans, voice})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

// Current reports whether a step's clip for segment still says it: a
// recorded clip always does, a spoken one while its key is the segment's.
func Current(s Step, segment, voice string) (Clip, bool) {
	c, ok := s.Clips[segment]
	if !ok || s.Narration == nil {
		return c, false
	}
	i := slices.IndexFunc(s.Narration.Segments, func(x ssml.Segment) bool { return x.ID == segment })
	if i < 0 {
		return c, false
	}
	return c, c.Recorded || c.Key == ClipKey(s.Narration.Segments[i], voice)
}

// Narrate is one segment to speak, the inputs of a guides-narrate job.
type Narrate struct {
	Guide   string `json:"guide"`
	Step    string `json:"step"`
	Segment string `json:"segment"`
	Key     string `json:"key"`
	// Again speaks it again although its clip is current (Regenerate),
	// under a new ledger key.
	Again string `json:"again,omitempty"`
	// Ask names the command that asked, so a segment asked for again
	// after a job died is tried again; the job finds a segment already
	// spoken current, and the ledger key pays for the same words once.
	Ask string `json:"ask,omitempty"`
}

// JobID is the job's id: one per guide, key and asking command.
func (n Narrate) JobID() string {
	id := "narrate-" + n.Guide + "-" + n.Key
	if n.Again != "" {
		id += "-" + n.Again
	} else if n.Ask != "" {
		id += "-" + n.Ask
	}
	return id
}

// Narrations are the segments of steps (every step when none are named)
// that have no current clip and are not recorded, or with again every
// segment but recorded ones; none while the guide has no voice.
func Narrations(g Guide, steps []string, again string) []Narrate {
	if g.Voice == "" {
		return nil
	}
	var out []Narrate
	for _, s := range g.Steps {
		if s.Narration == nil || (len(steps) > 0 && !slices.Contains(steps, s.ID)) {
			continue
		}
		for _, seg := range s.Narration.Segments {
			key := ClipKey(seg, g.Voice)
			c, current := Current(s, seg.ID, g.Voice)
			if c.Recorded && current {
				continue
			}
			if current && again == "" {
				continue
			}
			out = append(out, Narrate{Guide: g.ID, Step: s.ID, Segment: seg.ID, Key: key, Again: again})
		}
	}
	return out
}

// enqueueNarrations adds a job per segment the guide g (as the command
// leaves it) needs spoken.
func enqueueNarrations(d live.Decision, deps Deps, g Guide, steps []string, again string) int {
	ns := Narrations(g, steps, again)
	if len(ns) > 0 && deps.Outbox != nil {
		if err := deps.Outbox(d.ServiceArgs, live.AreaDefinitions); err != nil {
			log.Error(d.Context(), err, "guides: the def area's outbox is not followed; narration waits for guide.narrate")
			return 0
		}
	}
	ask := strconv.FormatUint(features.NewTSID(), 36)
	for _, n := range ns {
		if n.Again == "" {
			n.Ask = ask
		}
		in, _ := json.Marshal(n)
		d.Enqueue(live.Job{ID: n.JobID(), Graph: NarrateGraph, Inputs: in, Queue: NarrateQueue, Key: "narrate-" + g.ID, As: d.Principal.Ref()})
	}
	return len(ns)
}

// pruneClips drops a step's clips for segments it no longer has.
func pruneClips(s *Step) {
	if len(s.Clips) == 0 {
		s.Clips = nil
		return
	}
	out := map[string]Clip{}
	for id, c := range s.Clips {
		if s.Narration != nil && slices.ContainsFunc(s.Narration.Segments, func(x ssml.Segment) bool { return x.ID == id }) {
			out[id] = c
		}
	}
	if len(out) == 0 {
		out = nil
	}
	s.Clips = out
}

// carryClips gives the new segments of a step whose words a spoken clip
// already says (by its key) that clip, before pruneClips drops the clips of
// segments that are gone: text split into sentences again makes new
// segment ids, and an unchanged sentence keeps its audio.
func carryClips(s *Step, voice string) {
	if s.Narration == nil || len(s.Clips) == 0 {
		return
	}
	byKey := map[string]Clip{}
	for _, c := range s.Clips {
		if !c.Recorded {
			byKey[c.Key] = c
		}
	}
	for _, seg := range s.Narration.Segments {
		if _, has := s.Clips[seg.ID]; has {
			continue
		}
		if c, ok := byKey[ClipKey(seg, voice)]; ok {
			s.Clips = cloneClips(s.Clips)
			s.Clips[seg.ID] = c
		}
	}
}

// ownClips keeps, of the clips a step brings with it (guide.import,
// guide.addStep), those for segments it has whose files the sender
// uploaded (or the narrate job running as them made): a clip never names
// someone else's file.
func ownClips(d live.Decision, deps Deps, s *Step) {
	pruneClips(s)
	for id, c := range s.Clips {
		if !uploadedBy(d.ServiceArgs, deps, c.File.ID) {
			delete(s.Clips, id)
		}
	}
	if len(s.Clips) == 0 {
		s.Clips = nil
	}
}

// keepClips gives an imported step the audio its guide's draft already has
// for it (forge 77b-3), whoever's it is, so that a guide loaded again from
// its file is spoken again only where its words or voice changed: a spoken
// clip for a segment that says the same in the same voice, and a recording
// while the segment says what it was recorded for.
func keepClips(s *Step, had []Step, voice string) {
	i := slices.IndexFunc(had, func(h Step) bool { return h.ID == s.ID })
	if i < 0 || s.Narration == nil {
		return
	}
	was := had[i]
	for _, seg := range s.Narration.Segments {
		if _, has := s.Clips[seg.ID]; has {
			continue
		}
		c, ok := was.Clips[seg.ID]
		if !ok {
			for _, x := range was.Clips {
				if !x.Recorded && x.Key == ClipKey(seg, voice) {
					c, ok = x, true
				}
			}
		}
		if !ok || !c.saysStill(seg, was, voice) {
			continue
		}
		s.Clips = cloneClips(s.Clips)
		s.Clips[seg.ID] = c
	}
}

func (c Clip) saysStill(seg ssml.Segment, was Step, voice string) bool {
	if !c.Recorded {
		return c.Key == ClipKey(seg, voice)
	}
	if was.Narration == nil {
		return false
	}
	i := slices.IndexFunc(was.Narration.Segments, func(x ssml.Segment) bool { return x.ID == seg.ID })
	return i >= 0 && ClipKey(was.Narration.Segments[i], "") == ClipKey(seg, "")
}

func uploadedBy(args features.ServiceArgs, deps Deps, file string) bool {
	if deps.Files == nil {
		return true // a test stack without files
	}
	if args.Principal.Kind == features.PrincipalService {
		return true
	}
	u, ok, err := deps.Files.Uploader(args.Context(), args.Principal.TenantID, file)
	return err == nil && ok && u == args.Principal.UserID
}

// contributeNarration registers guide.narrate, guide.setClip,
// guide.removeClip, the Narrate segment node with its job graph, and the
// guide.clip and guide.record calls.
func contributeNarration(reg *extensions.Registry, deps func() Deps, register func(c live.Command, decide func(d live.Decision, g Guide, exists bool) ([]live.NewEvent, []live.Problem)), live_ func(live.Decision, Guide, bool) []live.Problem, stepOf func(live.Decision, Guide, string, string) (int, []live.Problem)) {
	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "guide.narrate"}, Title: "Speak a guide's narration",
		Description: "Asks for the narration of a guide's steps (step, else every step) to be spoken in the guide's voice: a guides-narrate job per segment without a current clip; with again, every segment but recorded ones is spoken again (Regenerate). Speaking happens on the tenant's text to speech connection, in the background.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "step":{"type":"string","description":"The step whose narration to speak; left out, every step"},
  "again":{"type":"boolean","description":"Speak segments again even when their clips are current"}}}`),
		Examples: []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"step":"s2","again":true}`)},
		Events:   []string{EventNarrationAsked},
	}, func(d live.Decision, g Guide, exists bool) ([]live.NewEvent, []live.Problem) {
		if ps := live_(d, g, exists); ps != nil {
			return nil, ps
		}
		var a struct {
			Step  string
			Again bool
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		var steps []string
		if a.Step != "" {
			if _, ps := stepOf(d, g, a.Step, "args.step"); ps != nil {
				return nil, ps
			}
			steps = []string{a.Step}
		}
		if g.Voice == "" {
			return nil, problem("no_voice", "args", "the guide has no voice", "choose one with guide.setInfo {voice}")
		}
		again := ""
		if a.Again {
			again = strconv.FormatUint(features.NewTSID(), 36)
		}
		if enqueueNarrations(d, deps(), g, steps, again) == 0 {
			d.Undo("")
			return nil, nil
		}
		d.NoUndo("", "speaking cannot be taken back; the clips it makes replace the earlier ones")
		return []live.NewEvent{{Type: EventNarrationAsked, Data: change{}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "guide.setClip"}, Title: "Set a narration clip",
		Description: "Keeps a segment's clip: sent by the guides-narrate job with what it spoke, or by guide.record with the author's recording. A spoken clip for words the segment no longer says is dropped, and never replaces a recorded one.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "step":{"type":"string","description":"The step's id"},
  "segment":{"type":"string","description":"The narration segment's id"},
  "clip":{"type":"object","description":"{key, file, durationMs, voice?, provider?, recorded?}"}},"required":["step","segment","clip"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"step":"s1","segment":"s1","clip":{"key":"0f3a","file":{"id":"f1","name":"s1.mp3","size":14400,"contentType":"audio/mpeg"},"durationMs":2400}}`)},
		Events:   []string{EventStepSet},
		Internal: true,
	}, func(d live.Decision, g Guide, exists bool) ([]live.NewEvent, []live.Problem) {
		if ps := live_(d, g, exists); ps != nil {
			return nil, ps
		}
		var a struct {
			Step, Segment string
			Clip          Clip
		}
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		i, ps := stepOf(d, g, a.Step, "args.step")
		if ps != nil {
			return nil, ps
		}
		s := g.Steps[i]
		seg := -1
		if s.Narration != nil {
			seg = slices.IndexFunc(s.Narration.Segments, func(x ssml.Segment) bool { return x.ID == a.Segment })
		}
		if seg < 0 {
			return nil, problem("segment_not_found", "args.segment", fmt.Sprintf("the step has no narration segment %q", a.Segment), "")
		}
		if a.Clip.File.ID == "" {
			return nil, problem("", "args.clip.file", "a clip names its file", "")
		}
		if !uploadedBy(d.ServiceArgs, deps(), a.Clip.File.ID) {
			return nil, problem("file_not_yours", "args.clip.file", "a clip's file is one its sender uploaded", "")
		}
		was, had := s.Clips[a.Segment]
		if !a.Clip.Recorded {
			// spoken: only for what the segment says now, never over a recording
			if a.Clip.Key != ClipKey(s.Narration.Segments[seg], g.Voice) || (had && was.Recorded) {
				d.Undo("")
				return nil, nil
			}
		} else if a.Clip.Key == "" {
			a.Clip.Key = ClipKey(s.Narration.Segments[seg], g.Voice)
		}
		if a.Clip.MadeAt.IsZero() {
			a.Clip.MadeAt = time.Now().UTC()
		}
		if had && same(was, a.Clip) {
			d.Undo("")
			return nil, nil
		}
		s.Clips = cloneClips(s.Clips)
		s.Clips[a.Segment] = a.Clip
		if had {
			d.Undo("", live.OpOf("guide.setClip", d.Target.ID, map[string]any{"step": a.Step, "segment": a.Segment, "clip": was}))
		} else {
			d.Undo("", live.OpOf("guide.removeClip", d.Target.ID, map[string]any{"step": a.Step, "segment": a.Segment}))
		}
		return []live.NewEvent{{Type: EventStepSet, Data: change{Step: &s}}}, nil
	})

	register(live.Command{
		Descriptor: extensions.Descriptor{ID: "guide.removeClip"}, Title: "Remove a narration clip",
		Description: "Removes a segment's clip, such as a recording to go back to the voice; guide.narrate then speaks the segment again.",
		Args: json.RawMessage(`{"type":"object","properties":{
  "step":{"type":"string","description":"The step's id"},
  "segment":{"type":"string","description":"The narration segment's id"}},"required":["step","segment"]}`),
		Examples: []json.RawMessage{json.RawMessage(`{"step":"s1","segment":"s2"}`)},
		Events:   []string{EventStepSet},
	}, func(d live.Decision, g Guide, exists bool) ([]live.NewEvent, []live.Problem) {
		if ps := live_(d, g, exists); ps != nil {
			return nil, ps
		}
		var a struct{ Step, Segment string }
		if err := json.Unmarshal(d.Args, &a); err != nil {
			return nil, problem("", "args", err.Error(), "")
		}
		i, ps := stepOf(d, g, a.Step, "args.step")
		if ps != nil {
			return nil, ps
		}
		s := g.Steps[i]
		was, had := s.Clips[a.Segment]
		if !had {
			d.Undo("")
			return nil, nil
		}
		s.Clips = cloneClips(s.Clips)
		delete(s.Clips, a.Segment)
		if len(s.Clips) == 0 {
			s.Clips = nil
		}
		d.Undo("", live.OpOf("guide.setClip", d.Target.ID, map[string]any{"step": a.Step, "segment": a.Segment, "clip": was}))
		return []live.NewEvent{{Type: EventStepSet, Data: change{Step: &s}}}, nil
	})

	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: NarrateNode, Source: source, Order: 1100}, Title: "Narrate segment", Category: "Guides",
		Description: "Speaks one narration segment of a guide step in the guide's voice through speech.synthesize@1 (keyed, so a retry pays once) and keeps the clip on the step with guide.setClip: the guides-narrate job's work. A segment that changed since the job was asked for, or that holds a recording, is left alone (status stale or recorded).",
		Example:     "Narrate segment with the guide, step, segment and key the job was given",
		Tags:        []string{"guides", "speech", "narration", "jobs"},
		Kinds:       []string{livenodes.KindAction}, External: true, Effects: true,
		Sample: cognition.Values{"status": "spoken", "durationMs": 2400},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
				cognition.DataPin("guide", "Guide", "string", "The guide's id"),
				cognition.DataPin("step", "Step", "string", "The step's id"),
				cognition.DataPin("segment", "Segment", "string", "The narration segment's id"),
				cognition.DataPin("key", "Key", "string", "ClipKey of the words the job was asked to speak"),
				cognition.DataPin("again", "Again", "string", "Set to speak again under a new ledger key")},
			Out: []cognition.Pin{cognition.ExecPin(cognition.Then, "Then"),
				cognition.DataPin("status", "Status", "string", "spoken, current, stale or recorded"),
				cognition.DataPin("durationMs", "Duration", "int", "The clip's length in milliseconds, 0 when nothing was spoken")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var n Narrate
			n.Guide, _ = cognition.Get[string](in, "guide")
			n.Step, _ = cognition.Get[string](in, "step")
			n.Segment, _ = cognition.Get[string](in, "segment")
			n.Key, _ = cognition.Get[string](in, "key")
			n.Again, _ = cognition.Get[string](in, "again")
			status, ms, err := RunNarrate(x.ServiceArgs, deps(), n)
			if err != nil {
				return nil, "", err
			}
			return cognition.Values{"status": status, "durationMs": ms}, cognition.Then, nil
		},
	})
	contributeNarrateGraph(reg)

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: ClipCall, Source: source}, Title: "A narration clip",
		Description: "Gives a guide step's narration clip for one segment: {id, global?, published?, step, segment} ends with one result event {found, contentType, durationMs, recorded, data (base64)}; found is false when the segment has no current clip (the player then shows captions alone). With lesson (a guided lesson's id) in place of id, the published version of the guide that lesson names, for whoever may read the lesson, guests too (forge 170k-7).",
		Guests:      true,
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct {
				ID, Step, Segment, Lesson string
				Global, Published         bool
			}
			if err := json.Unmarshal(c.Args, &a); err != nil || (a.ID == "" && a.Lesson == "") || a.Step == "" || a.Segment == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("guide.clip needs a guide id (or a lesson), a step and a segment"))
			}
			d := deps()
			tenant := tenantOf(c.Principal, a.Global)
			if a.Lesson != "" {
				id, ok := lessonGuide(c.ServiceArgs, d, a.Lesson)
				if !ok {
					return c.Fail(http.StatusNotFound, log.Code("lesson_not_found").Errorf("there is no guided lesson %q you may read", a.Lesson))
				}
				a.ID, a.Published, tenant = id, true, c.Principal.TenantID
			} else if c.Principal.Guest {
				return live.NotForGuests(c.ServiceArgs, "a guide's clip outside a lesson")
			} else if err := authz.Check(c.Context(), c.Principal, "guide.read", Resource(c.Principal)).Err("guide.read", Resource(c.Principal)); err != nil {
				return c.Fail(authz.Status, err)
			}
			g, ok := readGuide(c.ServiceArgs, d, tenant, a.ID)
			if !ok {
				return c.Fail(http.StatusNotFound, log.Code("guide_not_found").Errorf("there is no guide %q", a.ID))
			}
			content := g.ContentOf()
			if a.Published {
				if g.Published == nil {
					return c.Fail(http.StatusNotFound, log.Code("guide_unpublished").Errorf("the guide %q is not published", a.ID))
				}
				content = g.Published.Content
			}
			i := slices.IndexFunc(content.Steps, func(s Step) bool { return s.ID == a.Step })
			if i < 0 {
				c.Emit("result", map[string]any{"found": false})
				return nil
			}
			clip, current := Current(content.Steps[i], a.Segment, content.Voice)
			if !current || d.Files == nil {
				c.Emit("result", map[string]any{"found": false})
				return nil
			}
			r, ref, ok, err := d.Files.Open(c.Context(), tenant, clip.File.ID)
			if err != nil || !ok {
				c.Emit("result", map[string]any{"found": false})
				return nil
			}
			defer r.Close()
			raw, err := io.ReadAll(io.LimitReader(r, MaxRecordedBytes+1))
			if err != nil {
				return c.Fail(http.StatusBadGateway, log.Wrap(err))
			}
			ct := ref.ContentType
			if ct == "" {
				ct = clip.File.ContentType
			}
			c.Emit("result", map[string]any{"found": true, "contentType": ct, "durationMs": clip.DurationMs, "recorded": clip.Recorded, "data": base64.StdEncoding.EncodeToString(raw)})
			return nil
		},
	})

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: VoicesCall, Source: source}, Title: "Narration voices", Model: live.ModelMay,
		Description: "The voices a guide may be narrated in, from the tenant's text to speech connection (forge 170k-6): {language?} ends with one result event {voices: [{id, name, language, gender, styles}], provider}, or {voices: [], off: true, message} when text to speech is off.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct{ Language string }
			_ = json.Unmarshal(c.Args, &a)
			if err := authz.Check(c.Context(), c.Principal, "guide.write", Resource(c.Principal)).Err("guide.write", Resource(c.Principal)); err != nil {
				return c.Fail(authz.Status, err)
			}
			d := deps()
			if d.Voices == nil {
				c.Emit("result", map[string]any{"voices": []speech.Voice{}, "off": true, "message": "text to speech is not set up here"})
				return nil
			}
			v, e := d.Voices(c.ServiceArgs, a.Language)
			if e != nil {
				if e.Code == connectors.CodeRefused {
					c.Emit("result", map[string]any{"voices": []speech.Voice{}, "off": true, "message": e.Message})
					return nil
				}
				return c.Fail(http.StatusBadGateway, log.Code("voices_failed").Errorf("%s", e.Message))
			}
			if v.Voices == nil {
				v.Voices = []speech.Voice{}
			}
			c.Emit("result", v)
			return nil
		},
	})

	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: RecordCall, Source: source}, Title: "Record a narration clip",
		Description: "Keeps the author's own recording of a segment (the browser's microphone): {id, step, segment, contentType, durationMs, data (base64, at most 10 MB)}; it is stored in the file store and set with guide.setClip as recorded, so the guides-narrate job never replaces it. Ends with one result event {file}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a struct {
				ID, Step, Segment, ContentType, Data string
				DurationMs                           int
			}
			if err := json.Unmarshal(c.Args, &a); err != nil || a.ID == "" || a.Step == "" || a.Segment == "" || a.Data == "" {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("guide.record needs a guide id, a step, a segment and the audio"))
			}
			if !strings.HasPrefix(a.ContentType, "audio/") {
				return c.Fail(http.StatusBadRequest, log.Code("not_audio").Errorf("a recording is audio"))
			}
			if err := authz.Check(c.Context(), c.Principal, "guide.write", Resource(c.Principal)).Err("guide.write", Resource(c.Principal)); err != nil {
				return c.Fail(authz.Status, err)
			}
			audio, err := base64.StdEncoding.DecodeString(a.Data)
			if err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Errorf("the audio is not base64"))
			}
			if len(audio) > MaxRecordedBytes {
				return c.Fail(http.StatusRequestEntityTooLarge, log.Code("too_large").Errorf("a recording is at most %d MB", MaxRecordedBytes>>20))
			}
			d := deps()
			if d.Files == nil || d.Send == nil {
				return c.Fail(http.StatusServiceUnavailable, log.Code("unavailable").Errorf("recordings cannot be kept here"))
			}
			ext := ".webm"
			if strings.Contains(a.ContentType, "ogg") {
				ext = ".ogg"
			}
			ref, err := d.Files.Put(c.Context(), c.Principal.TenantID, c.Principal.UserID, a.ID+"-"+a.Step+"-"+a.Segment+ext, a.ContentType, bytes.NewReader(audio), MaxRecordedBytes)
			if err != nil {
				return c.Fail(http.StatusBadGateway, log.Wrap(err))
			}
			clip := Clip{File: ref, DurationMs: a.DurationMs, Recorded: true}
			if err := d.Send(c.ServiceArgs, "guide.setClip", a.ID, map[string]any{"step": a.Step, "segment": a.Segment, "clip": clip}); err != nil {
				return c.Fail(http.StatusConflict, err)
			}
			c.Emit("result", map[string]any{"file": ref})
			return nil
		},
	})
}

// Calls and the node of narration.
const (
	ClipCall    = "guide.clip"
	RecordCall  = "guide.record"
	VoicesCall  = "guide.voices"
	NarrateNode = "guides.narrate"
)

func cloneClips(m map[string]Clip) map[string]Clip {
	out := make(map[string]Clip, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// lessonGuide is the guide a guided lesson names, when the principal may
// read the lesson.
func lessonGuide(args features.ServiceArgs, d Deps, lesson string) (string, bool) {
	if d.LessonGuide == nil || !live.ValidToken(lesson) {
		return "", false
	}
	id, ok := d.LessonGuide(args, lesson)
	return id, ok && live.ValidToken(id)
}

func readGuide(args features.ServiceArgs, d Deps, tenant uint64, id string) (Guide, bool) {
	if d.Store == nil {
		return Guide{}, false
	}
	v, ok, err := d.Store.Get(args.Context(), tenant, Projector, TargetType+"."+id)
	if err != nil || !ok {
		return Guide{}, false
	}
	var g Guide
	if json.Unmarshal(v.Value, &g) != nil || g.Deleted {
		return Guide{}, false
	}
	return g, true
}

// RunNarrate speaks one segment as args' principal and keeps its clip: the
// Narrate segment node's work. A provider error that may pass fails the run,
// so the job tries again.
func RunNarrate(args features.ServiceArgs, d Deps, n Narrate) (string, int, error) {
	g, ok := readGuide(args, d, args.Principal.TenantID, n.Guide)
	if !ok {
		return "stale", 0, nil
	}
	i := g.index(n.Step)
	if i < 0 || g.Steps[i].Narration == nil || g.Voice == "" {
		return "stale", 0, nil
	}
	s := g.Steps[i]
	j := slices.IndexFunc(s.Narration.Segments, func(x ssml.Segment) bool { return x.ID == n.Segment })
	if j < 0 {
		return "stale", 0, nil
	}
	seg := s.Narration.Segments[j]
	key := ClipKey(seg, g.Voice)
	if key != n.Key {
		return "stale", 0, nil
	}
	if c, current := Current(s, n.Segment, g.Voice); c.Recorded {
		return "recorded", 0, nil
	} else if current && n.Again == "" {
		return "current", c.DurationMs, nil
	}
	if d.Speak == nil || d.Send == nil {
		return "", 0, connectors.Errorf(connectors.CodeRefused, "text to speech is not wired here")
	}
	ledger := "narrate-" + g.ID + "-" + key
	if n.Again != "" {
		ledger += "-" + n.Again
	}
	r, e := d.Speak(args, speech.SynthesizeArgs{Segment: seg, Voice: g.Voice, Key: ledger, Name: g.ID + "-" + s.ID + "-" + seg.ID})
	if e != nil {
		return "", 0, e
	}
	clip := Clip{Key: key, File: r.File, DurationMs: r.DurationMs, Voice: r.Voice, Provider: r.Provider}
	// kept as the tenant's service, not the author the job speaks for: a
	// spoken clip is no gesture of theirs, so it stays off their undo stack
	// (forge 170k-6, the Lesson editor)
	keep := args
	keep.Principal = features.ServicePrincipal(args.Principal.TenantID)
	if err := d.Send(keep, "guide.setClip", g.ID, map[string]any{"step": s.ID, "segment": seg.ID, "clip": clip}); err != nil {
		return "", 0, err
	}
	return "spoken", r.DurationMs, nil
}

func contributeNarrateGraph(reg *extensions.Registry) {
	g := cognition.Graph{}
	pin := func(id string) string {
		return `{"from":{"node":"event","pin":"` + id + `"},"to":{"node":"run","pin":"` + id + `"}}`
	}
	raw := `{"id":"` + NarrateGraph + `","name":"Narrate a guide segment","kind":"` + livenodes.KindAction + `",
"description":"Speaks one narration segment of a guide step and keeps its clip: the job guide.setNarration, guide.setInfo's voice and guide.narrate enqueue per segment.",
"nodes":[
 {"id":"event","type":"` + cognition.EventCall + `","position":{"x":0,"y":0},"config":{"outputs":[{"id":"guide","type":"string"},{"id":"step","type":"string"},{"id":"segment","type":"string"},{"id":"key","type":"string"},{"id":"again","type":"string"}]}},
 {"id":"run","type":"` + NarrateNode + `","position":{"x":300,"y":0}}],
"edges":[
 {"from":{"node":"event","pin":"then"},"to":{"node":"run","pin":"then"}},` +
		pin("guide") + `,` + pin("step") + `,` + pin("segment") + `,` + pin("key") + `,` + pin("again") + `]}`
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		panic(err)
	}
	cognition.Graphs.Register(reg, cognition.BuiltIn{Descriptor: extensions.Descriptor{ID: NarrateGraph, Order: 710, Source: source}, Graph: g, Editable: true})
}
