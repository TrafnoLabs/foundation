package docs

import (
	"encoding/json"
	"testing"
)

// marked is a paragraph with a suggestion in it.
func marked(before, id, author, text string) string {
	mark := ""
	if id != "" {
		m, _ := json.Marshal([]any{map[string]any{"type": "insertion", "attrs": map[string]any{"id": id, "author": author}}})
		mark = `,"marks":` + string(m)
	}
	b, _ := json.Marshal(before)
	t, _ := json.Marshal(text)
	return `{"type":"paragraph","content":[{"type":"text","text":` + string(b) + `},{"type":"text","text":` + string(t) + mark + `}]}`
}

func document(blocks ...string) []byte {
	s := `{"format":1,"doc":{"type":"doc","content":[`
	for i, b := range blocks {
		if i > 0 {
			s += ","
		}
		s += b
	}
	return []byte(s + `]}}`)
}

// What a save did to a model's suggestion: accepted, turned down, made or
// back again; a person's own say nothing.
func TestChangedFromAI(t *testing.T) {
	const rain = "The rain had not let up since noon."
	plain := document(marked("It was late. ", "", "", "Nobody came."))
	waits := document(marked("It was late. ", "round-7.0", "3", rain))
	taken := document(marked("It was late. ", "", "", rain))
	for name, c := range map[string]struct {
		was, now []byte
		want     string
	}{
		"made":              {plain, waits, `{"at":0,"took":[],"back":["round-7.0"]}`},
		"accepted":          {waits, taken, `{"at":0,"took":[{"id":"round-7.0","words":8}],"back":[]}`},
		"undone":            {taken, waits, `{"at":0,"took":[],"back":["round-7.0"]}`},
		"turned down":       {waits, plain, `null`},
		"nothing about it":  {waits, waits, `null`},
		"typed":             {plain, taken, `null`},
		"a person's":        {document(marked("Late. ", "3-1", "3", rain)), taken, `null`},
		"an agent's":        {document(marked("Late. ", "x", "agent:9", rain)), taken, `{"at":0,"took":[{"id":"x","words":8}],"back":[]}`},
		"said there before": {document(marked(rain+" ", "round-7.0", "3", rain)), document(marked(rain+" ", "", "", "No.")), `null`},
		"no document":       {[]byte("x insertion"), waits, `null`},
	} {
		got, _ := json.Marshal(ChangedFromAI(c.was, c.now))
		if string(got) != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
