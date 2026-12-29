package story

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/manuscript/worldmap"
)

// ReaderMap is a map of a story as its readers get it, for a game to take
// (forge 394g-1): nothing in it tells of what the author hides.
type ReaderMap struct {
	Entry  string                    // its entry in the story bible, by id
	Title  string                    // the author's, or what it is of
	Of     string                    // the place it is a map of, by its entry; "" for the world
	Mark   string                    // another one once anything of the rest is
	Places map[string]worldmap.Point // those readers see, by their entries
	Sheet  worldmap.Sheet
}

// ReaderMaps are a project's maps as its readers get them, for somebody who
// may read its story bible, the world's first. One whose entry is not
// written yet, or no longer, is left out.
func ReaderMaps(args features.ServiceArgs, d Deps, project string) ([]ReaderMap, error) {
	s, err := bibleOnly(args, d, project)
	if s == nil || err != nil {
		return nil, err
	}
	maps, err := readMaps(args, d, s)
	if err != nil {
		return nil, err
	}
	out := []ReaderMap{}
	for _, m := range maps {
		if s.mapEntry[m.ID] == "" || m.World == nil {
			continue
		}
		of := m.Place
		if _, is := s.entry[of]; !is {
			of = ""
		}
		r := ReaderMap{Entry: s.mapEntry[m.ID], Of: of, Title: cmp.Or(strings.TrimSpace(m.Title), s.ref(of).Title, s.Title), Places: map[string]worldmap.Point{}, Sheet: m.World.Sheet()}
		for id, at := range m.World.Places {
			if _, is := s.entry[id]; is && m.World.Reader[id] {
				r.Places[id] = at
			}
		}
		raw, _ := json.Marshal([]any{r.Title, r.Places, r.Sheet})
		sum := sha256.Sum256(raw)
		r.Mark = hex.EncodeToString(sum[:])[:16]
		out = append(out, r)
	}
	return out, nil
}
