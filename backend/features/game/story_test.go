package game_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game"
)

// A player's place in a story is saved step by step and comes back
func TestStorySaves(t *testing.T) {
	st := newStack(t)
	mill := st.ok("game.createArea", "", obj{"name": "The mill"}).Target
	spare := st.ok("game.createArea", "", obj{"name": "The spare room", "pieceSet": "kitchen", "width": 5, "depth": 4}).Target
	place := func(args obj) game.StoryPlace {
		t.Helper()
		if args["area"] == nil {
			args["area"], args["x"], args["z"] = mill, 3, 3
		}
		res := st.ok("game.reachStory", mill, args)
		var p game.StoryPlace
		if !st.read(game.StoriesProjector, game.PackKey(mill, 1), res.Seq, &p) {
			t.Fatalf("no place after %v", args)
		}
		return p
	}
	refused := func(why string, args obj) {
		t.Helper()
		if args["area"] == nil {
			args["area"], args["x"], args["z"] = mill, 3, 3
		}
		if r := st.refused("game.reachStory", mill, args); !strings.Contains(r.Common.Message, why) {
			t.Fatalf("%v: refused with %q", args, r.Common.Message)
		}
	}
	st.refused("game.reachStory", "nowhere", obj{"step": "arrive", "area": mill, "x": 5, "z": 5})
	refused("", obj{"step": "dance"})
	refused("", obj{"step": "arrive", "area": "gone", "x": 5, "z": 5})
	refused("", obj{"step": "arrive", "area": mill, "x": -4, "z": 5})
	place(obj{"step": "arrive", "area": mill, "x": 55.5, "z": 45})
	place(obj{"step": "miller", "area": mill, "x": 56, "z": 44})
	if p := place(obj{"step": "road", "area": spare, "x": 4.555, "z": 6}); !p.Done["miller"] || p.Last != "road" || p.Area != spare || p.At == nil || p.At[0] != 4.56 {
		t.Fatalf("place %+v", p)
	}
	// a place saved alone keeps the steps
	if p := place(obj{"area": spare, "x": 3, "z": 3}); p.Last != "road" || len(p.Done) != 3 || p.At[0] != 3 {
		t.Fatalf("place saved alone %+v", p)
	}

	// what is gathered counts once per spot; what the story does not have is refused
	refused("no herb", obj{"item": "mandrake", "spot": "s1"})
	place(obj{"item": "mint", "spot": "s1"})
	place(obj{"item": "mint", "spot": "s1"})
	if p := place(obj{"step": "forage", "item": "sorrel", "spot": "s2"}); p.Items["mint"] != 1 || p.Items["sorrel"] != 1 || !p.Done["forage"] {
		t.Fatalf("items %+v", p)
	}
	// cooking spends one held, never one not held; the body is saved, clamped
	refused("no pin", obj{"use": "pin"})
	p := place(obj{"step": "cook", "use": "mint", "body": obj{"hum": 2.4, "chill": 140, "hunger": 12}})
	if p.Items["mint"] != 0 || p.Body == nil || *p.Body != (game.StoryBody{Hum: 2, Chill: 100, Hunger: 12}) || !p.Done["cook"] {
		t.Fatalf("cooked %+v %+v", p, p.Body)
	}
	refused("no mint", obj{"use": "mint"})
	// the clock is saved, its hour kept within a day
	if p := place(obj{"clock": obj{"day": 2, "hour": 26.37}}); p.Clock == nil || *p.Clock != (game.StoryClock{Day: 2, Hour: 23.9}) {
		t.Fatalf("clock %+v", p.Clock)
	}
	// what was learned is never forgotten, and only what the game has is kept
	place(obj{"knows": obj{"lore": []string{"tamsin", "dragon"}, "areas": []string{"mill", "moon"}}})
	place(obj{"knows": obj{"lore": []string{"pin"}, "read": []string{"tamsin", "dragon"}}})
	if p := place(obj{"step": "rest"}); p.Knows == nil || len(p.Knows.Lore) != 2 || !p.Knows.Lore["tamsin"] || !p.Knows.Lore["pin"] || len(p.Knows.Read) != 1 || !p.Knows.Read["tamsin"] || len(p.Knows.Areas) != 1 || !p.Knows.Areas["mill"] {
		t.Fatalf("knows %+v", p.Knows)
	}
	// the way behind them, in order
	place(obj{"knows": obj{"way": []string{"mill", "moon", "spare"}}})
	if p := place(obj{"knows": obj{"way": []string{"mill"}}}); fmt.Sprint(p.Knows.Way) != "[mill spare mill]" || len(p.Knows.Lore) != 2 {
		t.Fatalf("way %+v", p.Knows)
	}
	// what a step gives is given once, and used up as anything is
	place(obj{"step": "fight"})
	if p := place(obj{"step": "fight"}); p.Items["scratch"] != 1 {
		t.Fatalf("fought %+v", p)
	}
	if p := place(obj{"use": "scratch"}); p.Items["scratch"] != 0 || !p.Done["fight"] {
		t.Fatalf("healed %+v", p)
	}
	refused("no scratch", obj{"use": "scratch"})
	// a reading's answer is kept, and what its step gives another spends
	refused("", obj{"step": "fortune", "told": "lies"})
	if p := place(obj{"step": "fortune", "told": "pin"}); p.Told != "pin" || p.Items["pin"] != 1 {
		t.Fatalf("read %+v", p)
	}
	if p := place(obj{"step": "wheel"}); p.Last != "wheel" || p.Items["pin"] != 0 || p.Told != "pin" {
		t.Fatalf("the end %+v", p)
	}
}

// What a step gives comes before anything is gathered as well as after, and
// a herb is picked once though none is left
func TestStoryGivenThenPicked(t *testing.T) {
	st := newStack(t)
	mill := st.ok("game.createArea", "", obj{"name": "The mill"}).Target
	at := func(args obj) obj {
		args["area"], args["x"], args["z"] = mill, 3, 3
		return args
	}
	st.ok("game.reachStory", mill, at(obj{"step": "fight"}))
	st.ok("game.reachStory", mill, at(obj{"item": "mint", "spot": "s1"}))
	res := st.ok("game.reachStory", mill, at(obj{"use": "mint"}))
	var p game.StoryPlace
	if !st.read(game.StoriesProjector, game.PackKey(mill, 1), res.Seq, &p) || p.Items["scratch"] != 1 || p.Items["mint"] != 0 {
		t.Fatalf("the place is %+v", p)
	}
	res = st.ok("game.reachStory", mill, at(obj{"item": "mint", "spot": "s1"}))
	if p = (game.StoryPlace{}); !st.read(game.StoriesProjector, game.PackKey(mill, 1), res.Seq, &p) || p.Items["mint"] != 0 {
		t.Fatalf("picked twice: %+v", p)
	}
}
