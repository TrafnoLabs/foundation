package story_test

import (
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// A game says once how everything in it is to look, and its player gets
// nothing of it (forge 394f-1).
func TestStyle(t *testing.T) {
	load := func(style string) (*story.Package, error) {
		return story.Load(files(map[string]string{"style.json": style}))
	}
	p, err := load(`{"summary":"Woodcuts by lamplight.","palette":[{"color":"#1f2a30","for":"night and tar"}],"words":["worn"],"never":["plastic"]}`)
	if err != nil || p.Style.Palette[0].For != "night and tar" || p.Played().Style != nil {
		t.Errorf("%+v, %v", p, err)
	}
	for bad, want := range map[string]string{`{"summary":""}`: "how the game looks", `{"summary":"x","palette":[{"color":"tar"}]}`: "is not a colour"} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
