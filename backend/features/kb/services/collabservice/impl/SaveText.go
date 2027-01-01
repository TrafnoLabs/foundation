package impl

import (
	"net/http"
	"os"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
)

// maxText is the most a markdown file is given at once.
const maxText = 1 << 20

// SaveText replaces a markdown file's text when it is as the caller last saw
// it. An open file is replaced in its room, as one edit of the whole text, so
// that what somebody typed meanwhile is never written over: the edit then
// finds nothing and is refused.
func (s *service) SaveText(args collabservice.SaveTextArgs) collabservice.SaveTextResponse {
	sa := args.ServiceArgs
	if len(args.Text) > maxText {
		return collabservice.SaveTextResponse{Common: *sa.Fail(http.StatusRequestEntityTooLarge, log.Code("text_too_large").Errorf("a text is at most %d KB", maxText>>10))}
	}
	now := ""
	changed := false
	look := func(content []byte) bool {
		now = string(content)
		changed = collabservice.TextVersion(now) != args.Was
		return !changed
	}
	common, live := s.changeFile(sa, args.Path, "markdown",
		func(r *room, id string) (<-chan control, bool) {
			content, err := os.ReadFile(r.doc.key())
			if err != nil || !look(content) || now == "" {
				return nil, false
			}
			return r.sendEdit(id, []collabservice.Edit{{Find: now, Replace: args.Text}})
		},
		func(content []byte) ([]byte, error) {
			if !look(content) {
				return nil, log.Code("text_changed").New("the file was changed since it was last read")
			}
			return []byte(args.Text), nil
		})
	switch {
	case common.Code < 300:
		return collabservice.SaveTextResponse{Common: common, Saved: true, Version: collabservice.TextVersion(args.Text), Live: live}
	case changed:
		return collabservice.SaveTextResponse{Common: features.OK(), Version: collabservice.TextVersion(now)}
	}
	return collabservice.SaveTextResponse{Common: common}
}
