package gamelore

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	chronicletools "github.com/SgtFlame/foundation/backend/features/chronicle/tools"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/game/story"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Brief is what a model is told to make something of a game's world look
// right (forge 394f-2).
type Brief struct {
	Part    story.Lore
	Kind    string // what the story says it is
	Summary string
	Look    []string     // line by line, as the story has it, but for the voice
	Unsaid  string       // what nobody says, so whoever makes it may choose
	Style   *story.Style // how everything in the game is to look
	Whole   *game.WholeGame
}

// ErrNoLook is that nobody has said yet how it looks.
var ErrNoLook = errors.New("nobody has said yet how it looks: say so first, line by line")

// BriefOf is the brief of one of a game's lore for a model whoever asks may
// have it read by: never of a story closed to AI, nor of an entry switched
// off in the workspace.
func BriefOf(args features.ServiceArgs, d Deps, id, branch, part string) (Brief, error) {
	var out Brief
	m, err := readFor(args, d, id, branch)
	if err != nil {
		return out, err
	}
	i := slices.IndexFunc(m.Lore, func(l Item) bool { return l.ID == part })
	switch {
	case m.off[part]:
		return out, chronicletools.ErrSwitchedOff
	case i < 0:
		return out, errors.New("the game does not have it in its lore any longer")
	case m.bible == bibleClosed:
		return out, errors.New("the story is closed to AI by its author, so no model is told how it looks")
	case m.bible == bibleHidden:
		return out, errors.New("the story it is from is one you may not read")
	}
	l := m.Lore[i]
	out.Part, out.Kind, out.Whole = l.Lore, l.Kind, m.inGame
	for _, e := range m.Entries {
		if e.ID == l.Entry {
			out.Summary = e.Summary
			out.Look, out.Unsaid = SeenLook(e.Look)
		}
	}
	if len(out.Look) == 0 {
		return out, ErrNoLook
	}
	raw, ok := out.Whole.Parts["style"]
	if ok {
		_ = json.Unmarshal(raw.Value, &out.Style)
	}
	return out, nil
}

// SeenLook are the lines of a look that can be seen on a picture or a model,
// and what nobody says.
func SeenLook(look []string) (lines []string, unsaid string) {
	for _, l := range look {
		if rest, ok := strings.CutPrefix(l, chronicle.LookUnsaid); ok {
			unsaid = rest
		} else if !strings.HasPrefix(l, chronicle.LookVoice+": ") {
			lines = append(lines, l)
		}
	}
	return lines, unsaid
}

// MayRead says which entries of the story a game is from whoever asks may
// read, by id; none when it is from none, or from one they may not read.
func MayRead(args features.ServiceArgs, d Deps, store live.Store, id string) (func(entry string) bool, error) {
	none := func(string) bool { return false }
	var link Link
	v, ok, err := store.Get(args.Context(), args.Principal.TenantID, Projector, Type+"."+id)
	if err != nil {
		return none, err
	}
	if ok {
		_ = json.Unmarshal(v.Value, &link)
	}
	if link.Project == "" {
		return none, nil
	}
	b := d.Bible(args, link.Project)
	if b.Common.Code >= http.StatusInternalServerError {
		return none, errors.New(b.Common.Message)
	}
	if b.Common.Code != http.StatusOK {
		return none, nil
	}
	return func(entry string) bool {
		n, _ := strconv.ParseUint(entry, 10, 64)
		return slices.ContainsFunc(b.Entries, func(e chronicle.Entry) bool { return e.ID == n && e.Status == chronicle.StatusActive })
	}, nil
}
