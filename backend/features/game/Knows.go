package game

// Knows is what a player has learned of a game's world (forge 394b-4), by
// id: kept, since what told it may pass (an hour, a moon) and a journal
// that forgets reads as a fault. The browser works out when each is learned
// (frontend/engine/src/story/Lore.ts).
type Knows struct {
	Lore  map[string]bool `json:"lore,omitempty"`  // the lore they may read of
	Read  map[string]bool `json:"read,omitempty"`  // what of it they have looked at
	Areas map[string]bool `json:"areas,omitempty"` // the story's areas they have been in
}

// Learned is what is new in one save, as an event has it.
type Learned struct {
	Lore  []string `json:"lore"`
	Read  []string `json:"read"`
	Areas []string `json:"areas"`
}

// with is what is known once that was learned too; nothing is ever forgotten.
func (k *Knows) with(l *Learned) *Knows {
	if l == nil || len(l.Lore)+len(l.Read)+len(l.Areas) == 0 {
		return k
	}
	out := &Knows{}
	if k != nil {
		*out = *k
	}
	out.Lore, out.Read, out.Areas = marked(out.Lore, l.Lore), marked(out.Read, l.Read), marked(out.Areas, l.Areas)
	return out
}

func marked(m map[string]bool, ids []string) map[string]bool {
	for _, id := range ids {
		if m == nil {
			m = map[string]bool{}
		}
		m[id] = true
	}
	return m
}
