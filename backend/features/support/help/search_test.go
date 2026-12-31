package supporthelp

import (
	"slices"
	"strings"
	"testing"
)

func TestAsked(t *testing.T) {
	for q, want := range map[string]string{
		"How do I get a refund?": "refund",
		"Café, CAFE café":        "cafe",
		"how do I":               "how do i",
		"  ":                     "",
		"Größe 42":               "große 42",
	} {
		if got := strings.Join(asked(q), " "); got != want {
			t.Errorf("%q asks for %q, not %q", q, got, want)
		}
	}
	if n := len(asked("one two three four five six seven eight nine ten eleven twelve thirteen fourteen")); n != 12 {
		t.Errorf("%d words of a long search", n)
	}
}

func TestFits(t *testing.T) {
	for _, c := range []struct {
		q, word string
		fits    bool
	}{{"refund", "refunds", true}, {"refunds", "refund", true}, {"cups", "cup", true}, {"cards", "car", false}, {"re", "refund", false}, {"cup", "occupied", false}} {
		if got := fits(c.q, c.word) > 0; got != c.fits {
			t.Errorf("%s and %s: %v", c.q, c.word, got)
		}
	}
}

func TestAround(t *testing.T) {
	text := strings.Repeat("word ", 40) + "the\nreturn address " + strings.Repeat("more ", 40)
	ps := around(text, []string{"return"})
	var all string
	for _, p := range ps {
		all += p.Text
		if p.Hit != (p.Text == "return") {
			t.Errorf("%q is a hit: %v", p.Text, p.Hit)
		}
	}
	if !strings.HasPrefix(all, "… word") || !strings.Contains(all, "the return address more") || !strings.HasSuffix(all, "…") || len(all) > 200 {
		t.Errorf("around it: %q", all)
	}
	if around("", []string{"x"}) != nil {
		t.Error("words around nothing")
	}
}

func TestMissed(t *testing.T) {
	a, ida := missed("Gift  wrapping")
	_, idb := missed("gift wrapping?")
	if a != "Gift wrapping" || ida == "" || ida != idb {
		t.Errorf("%q %s %s", a, ida, idb)
	}
	for _, q := range []string{"ab", "mia@corner.example", "call 555 0199 22", strings.Repeat("long ", 20)} {
		if w, id := missed(q); w != "" || id != "" {
			t.Errorf("%q is kept", q)
		}
	}
	if slices.Contains([]string{"", "miss-"}, ida) {
		t.Error("no id")
	}
}

func TestFitness(t *testing.T) {
	count := map[string]int{"send": 1, "picture": 2, "money": 1, "days": 1}
	for q, fit := range map[string]bool{
		"my cup is broken":       true,
		"broken":                 true,
		"picture":                false, // only in the text
		"a picture of the money": false,
		"a picture of my cup":    true,
		"a cup of coffee":        false, // one word of two
		"replaced":               false, // a single word, only in the line under the title
		"replaced for money":     true,
	} {
		if got := fitness(wanted(q, offerWords), "When a cup arrives broken", "How it is replaced", count) > 0; got != fit {
			t.Errorf("%q: fits is %v", q, got)
		}
	}
}
