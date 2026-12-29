package retrieval

import (
	"context"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/fiction"
)

// MarkFiction marks a passage read directly rather than searched for (forge
// 77g-8), when it is from an invented work: a page's by its file, an
// entry's by its scope.
func MarkFiction(ctx context.Context, tenant uint64, s *Scored, scope string) {
	w, ok := fiction.Work{}, false
	if scope != "" {
		works, err := fiction.Works(ctx, tenant)
		if err != nil {
			return
		}
		w, ok = fiction.OfScope(works, scope)
	} else if s.Location.Path != "" {
		w, ok = fiction.OfFile(ctx, tenant, s.Location.VolumeID, s.Location.Path)
	}
	if ok && w.Fiction && s.Fiction == "" {
		s.Fiction, s.Title = w.Title, fiction.Mark(s.Title, w)
	}
}

// NoteOf is what a search tool tells the model beside its passages: the
// retrieval's notes, and what fiction among them is good for. Empty when
// there is nothing to tell.
func NoteOf(notes []string, segments []Scored) string {
	notes = slices.Clone(notes)
	if slices.ContainsFunc(segments, func(s Scored) bool { return s.Fiction != "" }) {
		notes = append(notes, fiction.Told)
	}
	return strings.Join(notes, " ")
}
