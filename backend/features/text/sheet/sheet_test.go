package sheet

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The file is one the browser wrote (frontend/common/src/sheets, the test
// "the file the server reads"), so the two read one shape.
func TestReadsWhatTheBrowserWrites(t *testing.T) {
	raw, err := os.ReadFile("testdata/budget.sheet.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	text, places := f.Markdown()
	want := `## Costs

|  | A | B | C |
|---|---|---|---|
| 1 | What | June | Share |
| 2 | Rent | 1200 | 60% |
| 3 | A trip \| Rome | 800 | 40% |
| 5 | Together | 2000 | #DIV/0! |
| 6 | On | 2027-06-05 | TRUE |

## Notes
`
	if text != want {
		t.Fatalf("got\n%s\nwant\n%s", text, want)
	}
	if got := strings.Count(text, "\n"); got != len(places) {
		t.Fatalf("%d lines, %d places", got, len(places))
	}
	if p := places[7]; p.Name != "Costs" || p.Row != 5 {
		t.Fatalf("the total's line is %+v", p)
	}
	again, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Parse(again)
	if err != nil {
		t.Fatal(err)
	}
	if other, _ := g.Markdown(); other != text {
		t.Fatal("writing it and reading it again changed it")
	}
}

func TestRefuses(t *testing.T) {
	rows, _ := json.Marshal(func() []int { return make([]int, MaxRows+1) }())
	for name, raw := range map[string]string{
		"not json":       `{`,
		"a document":     `{"format":1,"doc":{}}`,
		"no rows":        `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":[],"cells":{}}]}`,
		"all rows gone":  `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":["1"],"gone":{"rows":["1"]},"cells":{}}]}`,
		"a row twice":    `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":["1","1"],"cells":{}}]}`,
		"an id's shape":  `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":["../1"],"cells":{}}]}`,
		"a list in one":  `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":["1"],"cells":{"1":{"1":[1]}}}]}`,
		"an empty cell":  `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":["1"],"cells":{"1":{"1":{"v":1}}}}]}`,
		"a million rows": `{"format":1,"sheets":[{"id":"a","name":"A","cols":["1"],"rows":` + strings.ReplaceAll(string(rows), "0", `"0"`) + `,"cells":{}}]}`,
	} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := Parse(Empty("s")); err != nil {
		t.Error(err)
	}
}
