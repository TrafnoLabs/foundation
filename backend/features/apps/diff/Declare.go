package diff

import (
	"strings"
	"sync"
)

// Kind is how a part type of a feature's own is diffed and merged (forge
// 98m-5): a type whose state is the definition itself, as a game's is,
// beside what is only kept about it.
type Kind struct {
	// Kept are the fields of its state that are no part of the
	// definition, beside version, createdAt, updatedAt and deleted: a
	// diff leaves them out and a merge keeps them as they are where it
	// lands.
	Kept []string
	// Keys are its lists of objects and the field each is keyed by, by
	// the list's own field name: {"files": "path"}. A list not named is
	// keyed by id or key, as everywhere.
	Keys map[string]string
	// Strip, when set, takes out of a definition what is kept inside it
	// (a list item's own counter): it is given the state without Kept.
	Strip func(def map[string]any)
	// Landed, when set, puts right what is kept inside a state a merge,
	// a discard or taking a commit back is about to write: state as it
	// will be, with its rev set, and now as the part is where it goes
	// (nil for none).
	Landed func(state, now map[string]any)
	// Name is what a part of the type is called before its own name, as
	// Blueprint is for a graph; none when left out.
	Name string
	// Say, when set, says one change of a part in words, "" to leave the
	// words to the path: a kind knows what its own text means.
	Say func(id string, c Change) string
}

var (
	declaredMu sync.RWMutex
	declared   = map[string]Kind{}
)

// Declare says how a part type of a feature's own is diffed and merged.
// A feature calls it from its own wiring, before anything reads a part.
func Declare(typ string, k Kind) {
	declaredMu.Lock()
	defer declaredMu.Unlock()
	declared[typ] = k
}

// Declared reports whether a type was declared.
func Declared(typ string) bool {
	_, ok := declaredKind(typ)
	return ok
}

func declaredKind(typ string) (Kind, bool) {
	declaredMu.RLock()
	defer declaredMu.RUnlock()
	k, ok := declared[typ]
	return k, ok
}

// isBare reports whether a type's state is its definition, and gives the
// fields that are only kept about it.
func isBare(typ string) ([]string, bool) {
	if bare[typ] {
		return kept, true
	}
	if k, ok := declaredKind(typ); ok {
		return append(append([]string{}, kept...), k.Kept...), true
	}
	return nil, false
}

// declaredKeys keys a declared type's lists.
func declaredKeys(k Kind) keyOf {
	return func(path string) func(any) string {
		if f, ok := k.Keys[path[strings.LastIndex(path, ".")+1:]]; ok {
			return by(f)
		}
		return genericKeys(path)
	}
}

// KeptOf are the fields a declared type says are kept about a part, none
// for another type.
func KeptOf(typ string) []string {
	k, _ := declaredKind(typ)
	return k.Kept
}

// Landed lets a declared type put right what it keeps inside a state that
// is about to be written over now.
func Landed(typ string, state, now map[string]any) {
	if k, ok := declaredKind(typ); ok && k.Landed != nil {
		k.Landed(state, now)
	}
}
