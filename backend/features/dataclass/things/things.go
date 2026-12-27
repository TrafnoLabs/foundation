// Package things tells whether something a person has open, or did something
// to, is closed to AI (forge 81c-1), so that a chat is not told its name.
package things

import (
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
)

// Thing is something a person has open or did something to, by type and id,
// as the browser or their activity names it: a record, a Volume, a file, a
// memory entry. Path is where a file is, "/Books/The Salt Road/notes.md".
type Thing struct {
	Type string
	ID   string
	Path string
}

var closed atomic.Pointer[func(args features.ServiceArgs, all []Thing) []bool]

// SetClosed says how to find which things are closed to
// AI (forge 81c-1); nil takes it back.
func SetClosed(fn func(args features.ServiceArgs, all []Thing) []bool) {
	if fn == nil {
		closed.Store(nil)
		return
	}
	closed.Store(&fn)
}

// Closed tells of each thing whether it is closed to AI, so that not
// even its name is told to a model.
func Closed(args features.ServiceArgs, all []Thing) []bool {
	if fn := closed.Load(); fn != nil && len(all) > 0 {
		if out := (*fn)(args, all); len(out) == len(all) {
			return out
		}
	}
	return make([]bool, len(all))
}

// Of is a thing with what its details say it shows (a tab's, by an app's
// editor kind): a page, a page picked in a book, a book, or an entry of a
// story bible. What any of them is closed to closes it.
func Of(t Thing, details map[string]string) []Thing {
	out := []Thing{t}
	for _, d := range []struct{ name, is string }{{"page", "docsPage"}, {"section", "docsPage"}, {"book", "docsPage"}, {"entry", "chronicle"}} {
		if id := details[d.name]; id != "" {
			out = append(out, Thing{Type: d.is, ID: id})
		}
	}
	return out
}
