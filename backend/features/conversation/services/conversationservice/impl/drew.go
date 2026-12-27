package impl

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/dataclass/things"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	workbenchcontext "github.com/SgtFlame/foundation/backend/features/workbench/context"
)

// maxDrew bounds the things a round names; a round that drew on more has
// its Volumes named first, which cover what is in them.
const maxDrew = 200

// drew is what a round's words may come from (forge 81c-1): the thing the
// person had open as they wrote, what its passages were read from, and what
// the rounds sent with it drew on. What was closed already gave it nothing.
func drew(args features.ServiceArgs, r *round) string {
	var all []things.Thing
	add := func(ts ...things.Thing) {
		for _, t := range ts {
			if t.ID != "" && !slices.Contains(all, t) {
				all = append(all, t)
			}
		}
	}
	for _, s := range r.segments {
		var at retrieval.Location
		if json.Unmarshal([]byte(s.Location), &at) != nil {
			continue
		}
		if at.VolumeID != 0 {
			add(things.Thing{Type: "volume", ID: strconv.FormatUint(at.VolumeID, 10)})
			continue
		}
		if at.EntryID != 0 {
			add(things.Thing{Type: "chronicle", ID: strconv.FormatUint(at.EntryID, 10)})
		}
		add(things.Thing{Type: at.Entity, ID: at.RecordID})
	}
	open := workbenchcontext.Focused(json.RawMessage(r.round.Workbench))
	if !slices.Contains(things.Closed(args, open), true) {
		add(open...)
	}
	for _, h := range r.history {
		add(drewOf(h)...)
	}
	if len(all) == 0 {
		return ""
	}
	slices.SortStableFunc(all, func(a, b things.Thing) int { return rankOf(a) - rankOf(b) })
	raw, _ := json.Marshal(all[:min(len(all), maxDrew)])
	return string(raw)
}

func rankOf(t things.Thing) int {
	if t.Type == "volume" {
		return 0
	}
	return 1
}

func drewOf(r conversation.Round) []things.Thing {
	var out []things.Thing
	_ = json.Unmarshal([]byte(r.Drew), &out)
	return out
}

// withoutClosed is rounds without those that drew on anything closed to AI
// since: what a reply said of a book is the book's words too.
func withoutClosed(args features.ServiceArgs, rounds []conversation.Round) []conversation.Round {
	var all []things.Thing
	var whose []int
	for i, r := range rounds {
		for _, t := range drewOf(r) {
			all, whose = append(all, t), append(whose, i)
		}
	}
	shut := map[int]bool{}
	for i, closed := range things.Closed(args, all) {
		if closed {
			shut[whose[i]] = true
		}
	}
	if len(shut) == 0 {
		return rounds
	}
	var out []conversation.Round
	for i, r := range rounds {
		if !shut[i] {
			out = append(out, r)
		}
	}
	return out
}
