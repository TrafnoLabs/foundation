package chatservice

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Image is a picture a user message shows the model (forge 55f-2). What a
// stranger sent is made smaller and written again by a child process before
// it becomes one, so a provider only ever gets a plain picture.
type Image struct {
	MIME string // image/png, image/jpeg or image/webp
	Data []byte
}

// A call's pictures travel inside its message on NATS, so they are few and
// small: together under what goes through the object store instead.
const (
	MaxImages     = 4
	MaxImageBytes = 380 << 10 // of all a call's pictures together
)

// HasImages is whether any message shows a picture.
func HasImages(messages []Message) bool {
	for _, m := range messages {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

// CheckImages refuses pictures no provider would take: too many, too large,
// not a user's, or not what they say they are.
func CheckImages(messages []Message) error {
	count, size := 0, 0
	for _, m := range messages {
		if len(m.Images) > 0 && m.Role != RoleUser {
			return fmt.Errorf("only a user's message may show a picture")
		}
		for _, img := range m.Images {
			if !isA(img.MIME, img.Data) {
				return fmt.Errorf("a picture must be a PNG, JPEG or WebP image")
			}
			count++
			size += len(img.Data)
		}
	}
	switch {
	case count > MaxImages:
		return fmt.Errorf("a call shows at most %d pictures", MaxImages)
	case size > MaxImageBytes:
		return fmt.Errorf("a call's pictures are at most %d KB together", MaxImageBytes>>10)
	}
	return nil
}

// isA is whether data begins as an image of the type does.
func isA(mime string, data []byte) bool {
	switch mime {
	case "image/png":
		return bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg":
		return bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff})
	case "image/webp":
		return len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	}
	return false
}

// Pictures are images as a graph's nodes hand them on: a run's trace, and
// anything else that writes them as JSON, gets what they are, never the
// pictures.
type Pictures []Image

func (p Pictures) MarshalJSON() ([]byte, error) {
	out := make([]map[string]any, len(p))
	for i, img := range p {
		out[i] = map[string]any{"mime": img.MIME, "bytes": len(img.Data)}
	}
	return json.Marshal(out)
}
