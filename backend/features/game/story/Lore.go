package story

import (
	"fmt"
	"maps"
)

// Lore is somebody, something or a truth of the game's world (forge
// 394b-1): the game's own side of an entry of a story bible, or all there
// is of it in a game without one. What a player may read of it is only what
// was written here for them (Text); the bible stays where it is.
type Lore struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind" in:"person creature place society object rule event other"`
	// Text is what the player may read of it, and Known when: from the
	// start when it is empty. In a world to build in, done.<goal> is the
	// goal reached there. Without a text nothing of it is shown.
	Text  string `json:"text,omitempty"`
	Known string `json:"known,omitempty" of:"condition"`
	// Differs is how it is otherwise in the game than in the books, for
	// who makes the game: a player never gets it.
	Differs string `json:"differs,omitempty"`

	// What it is in the game.
	Dialogues  []string `json:"dialogues,omitempty" of:"dialogue"`
	Companions []string `json:"companions,omitempty" of:"companion"`
	Creatures  []string `json:"creatures,omitempty" of:"creature"`
	Areas      []string `json:"areas,omitempty" of:"area"`
	Places     []string `json:"places,omitempty" of:"place"`
	Items      []string `json:"items,omitempty" of:"item"`
	Models     []string `json:"models,omitempty" of:"model"`

	// Entry is the entry of the story bible it is, by id, and Seen the mark
	// that entry had when somebody last held the two against each other
	// (features/game/lore). They say nothing of the entry itself, so a
	// game's files tell nothing of a book.
	Entry string `json:"entry,omitempty"`
	Seen  string `json:"seen,omitempty"`
}

// checkLore reports the first thing wrong with what is told of the world.
func (p *Package) checkLore() error {
	entries := map[string]string{}
	for _, id := range sorted(p.Lore) {
		l, file := p.Lore[id], "lore/"+id+".json"
		if k, _ := KindOf("lore"); l.Title == "" || !oneOfField(k, "kind", l.Kind) {
			return fmt.Errorf("%s: it needs a title and a kind: person, creature, place, society, object, rule, event or other", file)
		}
		if l.Known != "" && l.Text == "" {
			return fmt.Errorf("%s: known says when the player may read it, and it has no text", file)
		}
		if err := p.checkKnown(file, l.Known); err != nil {
			return err
		}
		if other := entries[l.Entry]; l.Entry != "" && other != "" {
			return fmt.Errorf("%s: %s is the same entry of the story bible", file, other)
		}
		entries[l.Entry] = "lore/" + id + ".json"
		for _, r := range []struct {
			kind string
			ids  []string
			has  func(string) bool
		}{
			{"dialogue", l.Dialogues, in(p.Dialogues)}, {"companion", l.Companions, in(p.Companions)}, {"creature", l.Creatures, in(p.Creatures)},
			{"area", l.Areas, in(p.Areas)}, {"place", l.Places, in(p.Places)}, {"item", l.Items, in(p.Items)}, {"model", l.Models, in(p.Models)},
		} {
			for _, of := range r.ids {
				if !r.has(of) {
					return fmt.Errorf("%s: there is no %s %q", file, r.kind, of)
				}
			}
		}
	}
	return nil
}

// checkKnown reports what is wrong with when lore is known. It may wait for a
// world's goals too, which are done there as a story's steps are.
func (p *Package) checkKnown(file, src string) error {
	if src == "" {
		return nil
	}
	c, err := Compile(src)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return p.reads(file, src, c, func(id string) bool { return p.Steps[id] != nil })
}

// ToldLore are the ids of the lore a player may come to read.
func (p *Package) ToldLore() []string {
	out := []string{}
	for _, id := range sorted(p.Lore) {
		if p.Lore[id].Text != "" {
			out = append(out, id)
		}
	}
	return out
}

// AreaIDs are the ids of the story's areas.
func (p *Package) AreaIDs() []string { return sorted(p.Areas) }

func in[T any](m map[string]*T) func(string) bool {
	return func(id string) bool { return m[id] != nil }
}

// oneOfField is whether a value is one of those a field of the kind may have.
func oneOfField(k Kind, field, value string) bool {
	for _, v := range k.Schema().Properties[field].In {
		if v == value {
			return true
		}
	}
	return false
}

// Played is the package as a player gets it: of its lore only what they may
// read, and nothing that is for who makes the game.
func (p *Package) Played() *Package {
	out := *p
	out.Maps, out.Style = p.playedMaps(), nil
	out.Lore = maps.Clone(p.Lore)
	for id, l := range out.Lore {
		if l.Text == "" {
			delete(out.Lore, id)
			continue
		}
		told := *l
		told.Differs, told.Entry, told.Seen = "", "", ""
		out.Lore[id] = &told
	}
	return &out
}
