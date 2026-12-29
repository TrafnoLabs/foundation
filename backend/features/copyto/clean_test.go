package copyto

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/SgtFlame/foundation/backend/features/text/sheet"
)

func ours() *cleaner { return &cleaner{host: "axiom.example"} }

func lacks(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(text, w) {
			t.Errorf("%q came along: %s", w, text)
		}
	}
}

func holds(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(text, w) {
			t.Errorf("%q was lost: %s", w, text)
		}
	}
}

func TestInside(t *testing.T) {
	for href, want := range map[string]bool{
		"workbench:docsPage/12": true, "WORKBENCH:docsPage/12": true, " workbench:idea/1": true,
		"/workbench?app=docs": true, "/api/v1/records/files/a/b/c/d": true,
		"https://axiom.example/workbench?x=1": true, "https://AXIOM.example/api/v1/x": true,
		"https://axiom.example/pricing": false, "https://elsewhere.example/workbench": false,
		"mailto:ana@example.com": false, "data:image/png;base64,AAAA": false, "#heading": false, "https://example.com/a": false,
	} {
		if got := ours().inside(href); got != want {
			t.Errorf("%s: %v", href, got)
		}
	}
}

func TestDocument(t *testing.T) {
	const raw = `{"type":"doc","attrs":{"page":{"size":"a4","header":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Kept head"},{"type":"mention","attrs":{"id":"771","label":"Bob"}}]}]}}},"content":[
	{"type":"heading","attrs":{"level":2,"id":"block-771"},"content":[{"type":"text","text":"Title kept"}]},
	{"type":"paragraph","content":[
		{"type":"text","text":"noted","marks":[{"type":"comment","attrs":{"id":"771","thread":"771"}},{"type":"bold"}]},
		{"type":"text","text":" added771","marks":[{"type":"insertion","attrs":{"id":"771","user":"771"}}]},
		{"type":"text","text":" struck","marks":[{"type":"deletion","attrs":{"id":"771","user":"771"}}]},
		{"type":"text","text":" inner","marks":[{"type":"link","attrs":{"href":"https://axiom.example/workbench?app=771"}}]},
		{"type":"text","text":" outer","marks":[{"type":"link","attrs":{"href":"https://example.com/a"}}]},
		{"type":"chip","attrs":{"kind":"record","entity":"taskItem","id":"771","label":"Paint it"}},
		{"type":"chip","attrs":{"kind":"date","date":"2027-01-02","label":"Jan 2","id":"771"}}]},
	{"type":"pageLink","attrs":{"page":"771","title":"Other page"}},
	{"type":"image","attrs":{"src":"/api/v1/records/files/x/771/c/d","caption":"A caption"}},
	{"type":"image","attrs":{"src":"data:image/png;base64,AAAA","alt":"Drawn"}},
	{"type":"fileBlock","attrs":{"url":"/api/v1/records/files/x/771/c/e","name":"plan.pdf"}},
	{"type":"embed","attrs":{"href":"https://example.com/video","title":"Outside"}},
	{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"chip","attrs":{"kind":"record","id":"771"}}]}]}]}`
	c := ours()
	doc, err := c.rich([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(doc)
	lacks(t, string(out), "771", "workbench", "/api/", `"comment"`, "insertion", "deletion", "axiom.example", "pageLink")
	holds(t, string(out), "Kept head", "@Bob", "Title kept", "noted", `"bold"`, "struck", "inner", "https://example.com/a", "Paint it", "2027-01-02", "Other page", "A caption", "base64,AAAA", "plan.pdf", "https://example.com/video", `"size":"a4"`, `"level":2`)
	if c.pictures != 1 || c.files != 1 || c.links != 5 {
		t.Errorf("counted %+v", *c)
	}
	if len(c.stays()) != 3 {
		t.Errorf("told %v", c.stays())
	}
	// A list's item keeps something to stand in it, and the file is one again
	if last := doc.Content[len(doc.Content)-1]; len(last.Content) != 1 || len(last.Content[0].Content) != 1 {
		t.Errorf("an empty list item: %+v", last)
	}
	file, err := envelope(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prosemirror.Parse(file); err != nil {
		t.Error(err)
	}
}

func TestMarkdown(t *testing.T) {
	c := ours()
	got := c.markdown(`See [the plan](workbench:docsPage/771) and [a site](https://example.com/x "Site").
![drawn](/api/v1/records/files/a/771/c/d) ![far](https://example.com/p.png)
[![thumb](/api/v1/x/771)](https://example.com/y) <workbench:idea/771> https://axiom.example/workbench?t=771
Go to /workbench?id=771 or /workbenches.
[ref]: workbench:docsPage/771
[far]: https://example.com/z
`)
	lacks(t, got, "771", "workbench:", "/api/", "axiom.example")
	holds(t, got, "See the plan and", `[a site](https://example.com/x "Site")`, "drawn", "![far](https://example.com/p.png)", "thumb", "https://example.com/y", "/workbenches", "[far]: https://example.com/z")
	const plain = "Nothing *here* to clean, 3 < 4 [x] and a_b.\n"
	if c := ours(); c.markdown(plain) != plain || len(c.stays()) != 0 {
		t.Errorf("a plain text changed: %q", c.markdown(plain))
	}
}

func TestSheet(t *testing.T) {
	const raw = `{"format":1,"sheets":[{"id":"s1","name":"Money","cols":["a","b"],"rows":["r1","r2","t1-_head","t1-771","t1-7710"],"cells":{
		"r1":{"a":"Mine","b":{"f":"=SUM(1)","v":1}},"r2":{"a":{"f":"=1+1","lent":true},"b":"Beside"},"t1-771":{"a":"Lent words","b":"My note"}},
		"extras":{"t1":{"table":"budget.lines","name":"Plan","params":{"plan":"771"},"cols":{"name":"a"}},"t1/cols":{"more":"c771"},"~p1":{"by":"771"},"c1":{"chart":"bar"}}}]}`
	c := ours()
	out, err := c.sheet([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	lacks(t, string(out), "771", "~p1", "Lent words", "budget.lines", "lent")
	holds(t, string(out), "Mine", "SUM(1)", "Beside", "My note", `"chart":"bar"`)
	f, err := sheet.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Sheets[0].Rows) != 5 || c.linked != 1 || c.formulas != 1 {
		t.Errorf("%d rows, counted %+v", len(f.Sheets[0].Rows), *c)
	}
}
