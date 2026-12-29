package conversation

import (
	"slices"

	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// NoteInside notes the fiction a run is about, for every search it makes from
// here on (forge 77g-8): as the provider tells, when the graph named it.
func NoteInside(p ContextProvider, named []string, args GatherArgs) {
	inside := retrieval.ScopeFrom(args.Context()).Inside
	if p.Inside == nil || inside == nil || !slices.Contains(named, p.ID) {
		return
	}
	for _, scope := range p.Inside(args) {
		inside.Add(scope)
	}
}
