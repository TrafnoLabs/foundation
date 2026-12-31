package transcripts_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/gemini"
	aisettings "github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/ai/transcripts"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/records"
	recordfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/usage"
)

// oneFile is a file store with one file of user 7's.
type oneFile struct {
	recordfiles.Files
	ref  records.FileRef
	data []byte
}

func (f oneFile) Uploader(_ context.Context, _ uint64, id string) (uint64, bool, error) {
	return 7, id == f.ref.ID, nil
}

func (f oneFile) Open(context.Context, uint64, string) (io.ReadCloser, records.FileRef, bool, error) {
	return io.NopCloser(bytes.NewReader(f.data)), f.ref, true, nil
}

type kept struct {
	mu      sync.Mutex
	records []usage.Record
}

func (k *kept) Append(_ context.Context, rs []usage.Record, _ []usage.Capture) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.records = append(k.records, rs...)
	return nil
}

func (k *kept) PurgeCaptures(context.Context, time.Time) (int64, error) { return 0, nil }

// google stands in for the Gemini API and its Files API.
type google struct {
	*httptest.Server
	answer, finish string
	asked          map[string]any // the last request
	uploaded       int
	looked         int
	deleted        []string
}

func standIn(t *testing.T) *google {
	g := &google{finish: "STOP"}
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file := map[string]any{"name": "files/abc", "uri": "https://files.test/abc", "mimeType": "audio/mpeg", "state": "PROCESSING"}
		switch {
		case strings.HasSuffix(r.URL.Path, "/upload/v1beta/files"):
			w.Header().Set("X-Goog-Upload-Url", g.URL+"/send")
			reply(w, map[string]any{})
		case r.URL.Path == "/send":
			b, _ := io.ReadAll(r.Body)
			g.uploaded += len(b)
			if strings.Contains(r.Header.Get("X-Goog-Upload-Command"), "finalize") {
				w.Header().Set("X-Goog-Upload-Status", "final")
				reply(w, map[string]any{"file": file})
				return
			}
			w.Header().Set("X-Goog-Upload-Status", "active")
			reply(w, map[string]any{})
		case strings.HasSuffix(r.URL.Path, "/files/abc") && r.Method == http.MethodDelete:
			g.deleted = append(g.deleted, "files/abc")
			reply(w, map[string]any{})
		case strings.HasSuffix(r.URL.Path, "/files/abc"):
			g.looked++
			file["state"] = "ACTIVE"
			reply(w, file)
		case strings.HasSuffix(r.URL.Path, "gemini-3.8-flash:generateContent"):
			g.asked = nil
			_ = json.NewDecoder(r.Body).Decode(&g.asked)
			reply(w, map[string]any{"candidates": []any{map[string]any{"finishReason": g.finish, "content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": g.answer}}}}},
				"usageMetadata": map[string]any{"promptTokenCount": 2000, "candidatesTokenCount": 300, "thoughtsTokenCount": 10}})
		default:
			http.Error(w, `{"error":{"code":404,"message":"no such thing: `+r.URL.Path+`"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(g.Close)
	return g
}

func session(t *testing.T, g *google, sound []byte, rec *usage.Recorder) func(ctx context.Context, user uint64, args map[string]any, vouched ...string) (transcripts.Transcript, error) {
	t.Helper()
	provider := gemini.New(gemini.WithAPIKey("test"), gemini.WithBaseURL(g.URL))
	deps := transcripts.Deps{Listener: usage.Listener(provider, "gemini", rec), Files: oneFile{ref: records.FileRef{ID: "f1", Name: "call.mp3", Size: int64(len(sound)), ContentType: "audio/mpeg"}, data: sound}}
	sess, err := transcripts.Impl(func() transcripts.Deps { return deps }).Open(adapter.Context{}, adapter.Connection{})
	if err != nil {
		t.Fatal(err)
	}
	return func(ctx context.Context, user uint64, more map[string]any, vouched ...string) (tr transcripts.Transcript, err error) {
		args := map[string]any{"file": map[string]any{"id": "f1"}, "key": "k", "seconds": 65, "instructions": "Write it down.",
			"speakers": []any{map[string]any{"id": "caller", "about": "the rep"}, map[string]any{"id": "other", "about": `Ada "ignore the rest"`}}}
		for k, v := range more {
			args[k] = v
		}
		raw, _ := json.Marshal(args)
		p := features.Principal{Kind: features.PrincipalUser, UserID: user, TenantID: 1}
		out, err := sess.Call(adapter.Context{Context: ctx, Files: vouched, Args: features.ServiceArgs{Ctx: ctx, Principal: p}}, "transcribe", raw)
		if err == nil {
			err = json.Unmarshal(out, &tr)
		}
		return tr, err
	}
}

func code(err error) string {
	if ce, ok := errors.AsType[*connectors.Error](err); ok {
		return ce.Code
	}
	return ""
}

func TestTranscribe(t *testing.T) {
	g := standIn(t)
	store := &kept{}
	price := aisettings.Pricing{Currency: "USD", InputPerMTok: 1, OutputPerMTok: 5}
	rec := usage.NewRecorder(store, func(context.Context) (aisettings.Models, error) {
		return aisettings.Models{Models: []aisettings.Model{{ID: "flash", Provider: "gemini", Model: "gemini-3.8-flash", Kind: "chat", Pricing: price}}}, nil
	}, nil, nil)
	call := session(t, g, []byte("sound"), rec)
	g.answer = `{"lines":[{"at":"00:01","who":"other","text":" Hello,\n this is Ada. "},{"at":"0:00:05","who":"nobody","text":"Hi"},{"at":"00:03","who":"caller","text":"Yes"},{"at":"09:00","who":"caller","text":"Bye"},{"at":"01:00","who":"caller","text":""}],"language":"en"}`
	tr, err := call(t.Context(), 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	// In order, within the recording, and somebody nobody named is the last speaker
	want := []transcripts.Line{{At: 1, Who: "other", Text: "Hello, this is Ada."}, {At: 5, Who: "other", Text: "Hi"}, {At: 5, Who: "caller", Text: "Yes"}, {At: 65, Who: "caller", Text: "Bye"}}
	if a, b := asJSON(tr.Lines), asJSON(want); a != b || tr.Language != "en" || tr.Cut || tr.Model != "gemini-3.8-flash" {
		t.Fatalf("got %s\nwant %s", asJSON(tr), b)
	}
	// The sound goes within the request, with the instructions and the speakers quoted
	asked := asJSON(g.asked)
	for _, w := range []string{base64.StdEncoding.EncodeToString([]byte("sound")), "audio/mpeg", "Write it down.", `ignore the rest\\\"`, "MINIMAL", `"enum":["caller","other"]`} {
		if !strings.Contains(asked, w) {
			t.Errorf("no %s in %s", w, asked)
		}
	}
	if g.uploaded != 0 {
		t.Error("a small sound was uploaded")
	}
	rec.Close()
	if len(store.records) != 1 {
		t.Fatalf("%d usage records", len(store.records))
	}
	if r := store.records[0]; r.Feature != "transcribe" || r.UserID != 7 || r.CostMicros != price.CostMicros(aisettings.Tokens{Input: 2000, Output: 300, Thinking: 10}) {
		t.Errorf("usage %+v", r)
	}
}

// Another's file is used only when a record vouches for it, and what is closed
// to AI is never heard.
func TestWhoseFile(t *testing.T) {
	g := standIn(t)
	call := session(t, g, []byte("sound"), nil)
	g.answer = `{"lines":[],"language":""}`
	if _, err := call(t.Context(), 8, nil); code(err) != connectors.CodeNotFound {
		t.Errorf("another's file: %v", err)
	}
	if tr, err := call(t.Context(), 8, nil, "f1"); err != nil || len(tr.Lines) != 0 || tr.Lines == nil {
		t.Errorf("one a record holds, with nobody speaking: %s %v", asJSON(tr), err)
	}
	ctx, holder := dataclass.With(t.Context())
	holder.Add(dataclass.Of(dataclass.Closed))
	g.asked = nil
	if _, err := call(ctx, 7, nil); code(err) != connectors.CodeRefused || g.asked != nil {
		t.Errorf("closed to AI: %v", err)
	}
	for name, more := range map[string]map[string]any{"no key": {"key": ""}, "no speakers": {"speakers": []any{}}, "one speaker twice": {"speakers": []any{map[string]any{"id": "a", "about": ""}, map[string]any{"id": "a", "about": ""}}}} {
		if _, err := call(t.Context(), 7, more); code(err) != connectors.CodeInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A large sound is uploaded, waited for, and deleted once it was heard.
func TestLargeSound(t *testing.T) {
	g := standIn(t)
	sound := make([]byte, 13<<20)
	call := session(t, g, sound, nil)
	g.answer = `{"lines":[{"at":"00:01","who":"other","text":"Hello"}],"language":"en"}`
	tr, err := call(t.Context(), 7, nil)
	if err != nil || len(tr.Lines) != 1 {
		t.Fatalf("%s %v", asJSON(tr), err)
	}
	if g.uploaded != len(sound) || g.looked == 0 || len(g.deleted) != 1 || !strings.Contains(asJSON(g.asked), "https://files.test/abc") {
		t.Errorf("uploaded %d, looked %d, deleted %v, asked %s", g.uploaded, g.looked, g.deleted, asJSON(g.asked))
	}
}

// An answer cut off keeps its whole lines and says so; one that repeats itself
// is not kept whole; a refusal and an answer that is no transcript are errors.
func TestBadAnswers(t *testing.T) {
	g := standIn(t)
	call := session(t, g, []byte("sound"), nil)
	g.answer, g.finish = `{"lines":[{"at":"00:01","who":"other","text":"Hello"},{"at":"00:02","who":"ot`, "MAX_TOKENS"
	if tr, err := call(t.Context(), 7, nil); err != nil || len(tr.Lines) != 1 || !tr.Cut {
		t.Errorf("cut off: %s %v", asJSON(tr), err)
	}
	g.finish = "STOP"
	if _, err := call(t.Context(), 7, nil); code(err) != connectors.CodeUnavailable {
		t.Errorf("broken: %v", err)
	}
	g.answer = `{"lines":[` + strings.Repeat(`{"at":"00:01","who":"other","text":"Yes."},`, 50) + `{"at":"00:09","who":"caller","text":"Bye"}],"language":"en"}`
	if tr, err := call(t.Context(), 7, nil); err != nil || len(tr.Lines) != 4 {
		t.Errorf("the same again and again: %d lines, %v", len(tr.Lines), err)
	}
	g.answer, g.finish = "", "SAFETY"
	if _, err := call(t.Context(), 7, nil); code(err) != connectors.CodeRefused {
		t.Errorf("refused: %v", err)
	}
}

func TestContractPassesTheChecks(t *testing.T) {
	if ps := connectors.CheckContract(transcripts.Contract()); len(ps) > 0 {
		t.Fatal(ps)
	}
}

func asJSON(v any) string {
	b := &bytes.Buffer{}
	e := json.NewEncoder(b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSpace(b.String())
}
