package naming

import (
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text"
)

func TestSyllables(t *testing.T) {
	for word, want := range map[string]string{
		"Marrowmere": "mar row mere", "Tolland": "tol land", "Wickham": "wick ham", "Ashby": "ash by", "Stonebridge": "stone bridge",
		"Haverford": "ha ver ford", "Yarrow": "yar row", "Quillon": "quil lon", "Okafor": "o ka for", "Rudd": "rudd", "Ælfric": "æl fric", "Zoë": "zoë", "Brrn": "", "Llyr": "llyr",
	} {
		if got := strings.Join(Syllables(word), " "); got != want {
			t.Errorf("%s is %q, not %q", word, got, want)
		}
	}
}

var twenty = strings.Fields("Marrowmere Tolland Wickham Ashby Haverford Yarrow Stonebridge Dunmore Kestrel Fenwick Harrowgate Selby Thornbury Aldwick Brannock Corwen Lindale Orrin Pellmoor Redcliffe")

func TestMake(t *testing.T) {
	got := Make(Args{Like: twenty, Count: 12, Seed: 1})
	if len(got) != 12 {
		t.Fatalf("made %d: %v", len(got), got)
	}
	known := map[string]bool{}
	for _, n := range twenty {
		for _, s := range Syllables(n) {
			known[s] = true
		}
	}
	var names []string
	for _, m := range got {
		names = append(names, m.Name)
		if slices.Contains(twenty, m.Name) {
			t.Errorf("%s is one of those given", m.Name)
		}
		from := strings.ToLower(m.Name)
		for from != "" {
			at := len(from)
			for at > 0 && !known[from[:at]] {
				at--
			}
			if at == 0 {
				t.Errorf("%s is not made of their syllables", m.Name)
				break
			}
			from = from[at:]
		}
		if why := Hard(m.Name); why != "" {
			t.Errorf("%s is hard to say: %s", m.Name, why)
		}
		if m.Why == "" {
			t.Errorf("%s does not say why", m.Name)
		}
	}
	if p := text.SimilarNames(names); len(p) > 0 {
		t.Errorf("some are too like each other: %v", p)
	}
	if again := Make(Args{Like: twenty, Count: 12, Seed: 1}); !slices.Equal(got, again) {
		t.Error("the same seed made others")
	}
	if other := Make(Args{Like: twenty, Count: 12, Seed: 2}); slices.Equal(got, other) {
		t.Error("another seed made the same")
	}
	for _, m := range Make(Args{Like: twenty, Count: 12, Seed: 1, Avoid: names}) {
		if slices.Contains(names, m.Name) {
			t.Errorf("%s was to be avoided", m.Name)
		}
	}
}

func TestMakeFromFew(t *testing.T) {
	if got := Make(Args{Like: []string{"Marrowmere", "Tolland", "Wickham"}, Seed: 3}); len(got) < 4 {
		t.Errorf("three names gave only %v", got)
	}
	if got := Make(Args{Like: []string{"Rudd", "Bram", "Tam", "Kesh", "Finn"}, Seed: 3}); len(got) < 6 {
		t.Errorf("short names gave only %v", got)
	}
	for _, none := range [][]string{nil, {"Ada"}, {"江戸", "大阪"}, {"", "  "}} {
		if got := Make(Args{Like: none}); len(got) != 0 {
			t.Errorf("%q gave %v", none, got)
		}
	}
}

func TestHard(t *testing.T) {
	for _, n := range []string{"Marrowmere", "Ada Okafor", "Wrexham", "Kvothe", "The Salt Stair", "Knightsbridge", "江戸", "Schmidt"} {
		if why := Hard(n); why != "" {
			t.Errorf("%s is said to be hard: %s", n, why)
		}
	}
	for _, n := range []string{"Brrn", "Mkvtha", "Xqarl", "Hvergmstrald", "Anatolimarukana"} {
		if Hard(n) == "" {
			t.Errorf("%s is not said to be hard", n)
		}
	}
}
