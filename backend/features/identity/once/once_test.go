package once_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/identity/once"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// A key says what it is for as often as it is asked, and is taken once.
func TestKeyIsTakenOnce(t *testing.T) {
	srv := natsd.StartTest(t)
	keys := once.Keys{JetStream: srv.JS}
	key, err := keys.Make(t.Context(), map[string]string{"for": "a picture"})
	if err != nil {
		t.Fatal(err)
	}
	var one, two map[string]string
	first, err := keys.Look(t.Context(), key, &one)
	if err != nil || one["for"] != "a picture" {
		t.Fatal(one, err)
	}
	second, err := keys.Look(t.Context(), key, &two)
	if err != nil {
		t.Fatal(err)
	}
	if err := first(); err != nil {
		t.Fatal(err)
	}
	if err := second(); !errors.Is(err, once.ErrGone) {
		t.Errorf("taken twice: %v", err)
	}
	for _, k := range []string{key, strings.Repeat("0", 64), "x.>"} {
		if _, err := keys.Look(t.Context(), k, &one); !errors.Is(err, once.ErrGone) {
			t.Errorf("%s: %v", k, err)
		}
	}
}
