package voice

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/records"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
)

// MaxRecordingBytes is the largest recording kept: over three hours of a
// phone line's sound as MP3, about 100 minutes as WAV.
const MaxRecordingBytes = 100 << 20

// Recording is recording.get's result.
type Recording struct {
	File    records.FileRef `json:"file"`
	Seconds int             `json:"seconds"`
}

// StoreRecording keeps a recording as a file the caller uploaded and gives
// recording.get's result, for every type.
func StoreRecording(ctx adapter.Context, files recordsfiles.Files, name, contentType string, sound io.Reader, seconds int) (json.RawMessage, error) {
	if files == nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "there is no file store to keep recordings in")
	}
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 {
			return '-'
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	ending := ".mp3"
	if contentType == "audio/wav" {
		ending = ".wav"
	}
	ref, err := files.Put(ctx, ctx.Tenant(), ctx.Args.Principal.UserID, name+ending, contentType, sound, MaxRecordingBytes)
	if err != nil {
		return nil, connectors.Errorf(connectors.CodeUnavailable, "the recording cannot be stored: %v", err)
	}
	return json.Marshal(Recording{File: ref, Seconds: seconds})
}
