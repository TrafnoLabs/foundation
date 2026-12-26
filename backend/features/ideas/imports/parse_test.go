package imports

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/services/parseservice"
)

func shown(l []Idea) string {
	out := []string{}
	for _, i := range l {
		s := i.Title
		if i.Kind != "" {
			s += " (" + i.Kind + ")"
		}
		for _, t := range i.Tags {
			s += " #" + t
		}
		for _, l := range i.Links {
			s += " <" + l.URL + ">"
		}
		if i.Body != "" {
			s += " = " + strings.ReplaceAll(i.Body, "\n", "/")
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func TestList(t *testing.T) {
	long := strings.Repeat("a tea house where nobody talks ", 6)
	for name, c := range map[string]struct{ list, want string }{
		"lines":         {"Candles that smell like libraries\r\n\r\nA bench that remembers\n", "Candles that smell like libraries\nA bench that remembers"},
		"nested":        {"- Candles\n  - old paper\n    - beeswax\n  dust\n* [ ] Bench\n1. Clock\n2) Lamp\n---\n• Rug", "Candles = - old paper/  - beeswax/dust\nBench\nClock\nLamp\nRug"},
		"tabs":          {"-\tCandles\n\t-\told paper\n-\tBench", "Candles = -\told paper\nBench"},
		"all set in":    {"   - Candles\n   - Bench\n       oak", "Candles\nBench = oak"},
		"headings":      {"# Ideas\n\n## Shop\n- Candles\n- Bench\n\n## Stories\nThe lamp\n- The owl", "Candles #Ideas #Shop\nBench #Ideas #Shop\nThe lamp #Ideas #Stories\nThe owl #Ideas #Stories"},
		"notes":         {"before\n# Candles\nOld paper.\n\nBeeswax.\n# Bench\n", "before\nCandles = Old paper.//Beeswax.\nBench"},
		"long":          {long, strings.TrimSpace(long[:80])},
		"links":         {"- Read https://example.com/a_(b).\n- [Owls](https://example.com/owls)\n- https://example.com/x", "Read https://example.com/a_(b). <https://example.com/a_(b)>\nOwls <https://example.com/owls>\nhttps://example.com/x <https://example.com/x>"},
		"said twice":    {"- Candles\n  paper\n- candles \n  wax\n- CANDLES", "Candles = paper//wax"},
		"nothing":       {"\n  \n---\n", ""},
		"only a marker": {"- \n-\n- Lamp", "Lamp"},
	} {
		got := shown(Gather("s", List(c.list)))
		if name == "long" {
			if !strings.HasPrefix(got, c.want[:60]) || !strings.HasSuffix(got, " = "+strings.TrimSpace(long)) {
				t.Errorf("long: %s", got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

func TestFile(t *testing.T) {
	for _, c := range [][3]string{
		{"Shop/Candles.md", "Old paper.\n", "Candles = Old paper."},
		{"Candles 0123456789abcdef0123456789abcdef.md", "# Smelly candles\n\nOld paper", "Smelly candles = Old paper"},
		{"Candles 0123456789abcdef0123456789abcdef.md", "", "Candles"},
		{"x.md", "---\ntitle: \"Candles\"\ntags: [shop, 'wax']\ntype: product\nurl: https://example.com\nmeta:\n  deep: x\n---\n\n## Why\nPaper", "Candles (product) #shop #wax <https://example.com> = ## Why/Paper"},
		{"x.md", "---\r\ntags:\r\n  - shop\r\n  - wax\r\n---\r\nPaper", "x #shop #wax = Paper"},
		{"x.md", "---\nnever closed", "x = ---/never closed"},
	} {
		if got := shown(Gather("s", []Idea{File(c[0], c[1])})); got != c[2] {
			t.Errorf("%s: %s, want %s", c[0], got, c[2])
		}
	}
}

func TestSheet(t *testing.T) {
	cols := func(n ...string) (out []parseservice.Column) {
		for _, c := range n {
			out = append(out, parseservice.Column{Name: c})
		}
		return
	}
	got := shown(Gather("s", Sheet(cols("Price", "Name", "Notes", "Tags", "Link"), []map[string]any{
		{"Price": 12.5, "Name": "Candles", "Notes": "Old paper", "Tags": "shop; #wax", "Link": "https://example.com"},
		{"Name": "Bench", "Link": "ask Ada"}, {"Notes": "Only words"}, {},
	}, true)))
	if want := "Candles #shop #wax <https://example.com> = Old paper//Price: 12.5\nBench = Link: ask Ada\nOnly words = Only words"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := shown(Gather("s", Sheet(cols("A", "B"), []map[string]any{{"A": "Candles", "B": "paper"}}, false))); got != "Candles = paper" {
		t.Error(got)
	}
}

func TestLook(t *testing.T) {
	list := []string{}
	for i := range MaxNew + 5 {
		list = append(list, fmt.Sprintf("- Idea %d", i))
	}
	read := List(strings.Join(list, "\n"))
	p := Look("s", read, nil, []string{"idea  3"}, []string{ID("s", "Idea 4")})
	if len(p.New) != MaxNew-1 || p.More != 4 || len(p.There) != 1 {
		t.Fatalf("%d new, %d more, %d there", len(p.New), p.More, len(p.There))
	}
	n := 0
	for _, b := range p.Batches() {
		if len(b) > batchIdeas {
			t.Fatal("a batch is too large")
		}
		n += len(b)
	}
	if n != len(p.New) {
		t.Fatalf("%d in batches", n)
	}
	if ID("s", "Idea 1") != ID("s", " idea   1") || ID("s", "Idea 1") == ID("t", "Idea 1") {
		t.Error("an id is its person's and its title's")
	}
}
