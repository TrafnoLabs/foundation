package story_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/game/story"
)

// A kind's schema tells a form everything its files hold, and what a text
// names is a kind of part.
func TestSchema(t *testing.T) {
	for _, k := range story.Kinds {
		s := k.Schema()
		if s.Type != "object" || len(s.Order) != len(s.Properties) {
			t.Fatalf("%s: %+v", k.ID, s)
		}
		var names func(at string, s *story.Schema)
		names = func(at string, s *story.Schema) {
			if s == nil {
				return
			}
			if _, ok := story.KindOf(s.Of); s.Of != "" && s.Of != "condition" && s.Of != "goal" && !ok {
				t.Errorf("%s names a %q, which is no kind of part", at, s.Of)
			}
			for name, p := range s.Properties {
				names(at+"."+name, p)
			}
			names(at+"[]", s.Items)
			names(at+"{}", s.Values)
		}
		names(k.ID, s)
	}
	for _, of := range []string{"sample", "world"} {
		_, parts, err := story.Files(os.DirFS("../packages/" + of))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			k, _ := story.KindOf(p.Kind)
			var v any
			_ = json.Unmarshal(p.Value, &v)
			fits(t, of+" "+p.Kind+"/"+p.ID, v, k.Schema(), nil)
		}
	}
}

// fits checks a value against a schema; around are the objects it is in.
func fits(t *testing.T, at string, v any, s *story.Schema, around []*story.Schema) {
	t.Helper()
	if s == nil {
		t.Errorf("%s is told of nowhere", at)
		return
	}
	if s.Same > 0 {
		s = around[len(around)-s.Same]
	}
	ok := false
	switch v := v.(type) {
	case map[string]any:
		ok = s.Type == "object" || s.Type == "map"
		for name, x := range v {
			in := s.Values
			if s.Type == "object" {
				in = s.Properties[name]
				fits(t, at+"."+name, x, in, append(slices.Clone(around), s))
				continue
			}
			fits(t, at+"."+name, x, in, around)
		}
	case []any:
		ok = s.Type == "list" && (s.Length == 0 || s.Length == len(v))
		for _, x := range v {
			fits(t, at+"[]", x, s.Items, around)
		}
	case string:
		ok = s.Type == "text" && (len(s.In) == 0 || slices.Contains(s.In, v))
	case float64:
		ok = s.Type == "number" || s.Type == "integer"
	case bool:
		ok = s.Type == "bool"
	}
	if !ok {
		t.Errorf("%s: %v does not fit %s", at, v, s.Type)
	}
}
