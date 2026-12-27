package textnodes

import (
	"encoding/json"
	"fmt"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// FillID is the Fill fields node (forge 7r-1).
const FillID = "text.fillFields"

func contributeFill(reg *extensions.Registry) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: FillID, Source: source, Order: 493}, Title: "Fill fields", Category: "Text",
		Description: "A template's {{fields}} filled with a person's values: \"Hi {{firstName}}\" becomes \"Hi Ana\". A blank value uses the field's fallback. Values are data, never markup: one line each, with whatever Markdown or HTML would read as markup escaped, and fields written inside a value are not filled. Set plain for a text that is not Markdown, such as a subject. A field that is blank without a fallback (missing) or that nothing names (unknown) stays in the text: send nothing while there is one. Give people, a list of values, to fill it for each of several at once.",
		Example:     "\"Hi {{firstName}}\" with {firstName: \"Ana\"} gives \"Hi Ana\"",
		Tags:        []string{"template", "merge", "mail merge", "fields", "personalize", "email", "text"},
		Config:      json.RawMessage(`{"type":"object","properties":{"plain":{"type":"boolean","title":"Plain text","description":"The text is not Markdown (a subject), so nothing in the values is escaped"}}}`),
		Sample:      cognition.Values{"text": "Hi Ana", "fields": []any{"firstName"}, "missing": []any{}, "unknown": []any{}, "complete": true, "filled": []any{}},
		Pins: cognition.Pins{
			In: []cognition.Pin{
				{ID: "text", Name: "Text", Type: "string", Optional: true, Description: "The template, with fields such as {{firstName}}"},
				{ID: "values", Name: "Values", Type: "json", Optional: true, Description: "{field: value}; name every field there is, a blank one as \"\", so that a misspelt one is told from it"},
				{ID: "fallbacks", Name: "Fallbacks", Type: "json", Optional: true, Description: "{field: the words used when its value is blank}"},
				{ID: "people", Name: "People", Type: "json", Optional: true, Description: "Several people's values, [{field: value}], for filled (forge 7r-4)"},
			},
			Out: []cognition.Pin{
				cognition.DataPin("text", "Text", "string", "The text with its fields filled"),
				cognition.DataPin("fields", "Fields", "json", "The fields the template names, once each"),
				cognition.DataPin("missing", "Missing", "json", "Fields that are blank and have no fallback"),
				cognition.DataPin("unknown", "Unknown", "json", "Fields nothing names, such as a misspelt one"),
				cognition.DataPin("complete", "Complete", "bool", "Whether every field was filled"),
				cognition.DataPin("filled", "Filled", "json", "With people: [{text, missing, unknown}], one for each in their order"),
			},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Plain bool }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			template, _ := cognition.Get[string](in, "text")
			fallbacks := fieldValues(in["fallbacks"])
			f := text.Fill(template, fieldValues(in["values"]), fallbacks, c.Plain)
			people, _ := cognition.Get[[]any](in, "people")
			filled := make([]any, len(people))
			for i, p := range people {
				one := text.Fill(template, fieldValues(p), fallbacks, c.Plain)
				filled[i] = map[string]any{"text": one.Text, "missing": anyList(one.Missing), "unknown": anyList(one.Unknown)}
			}
			return cognition.Values{"text": f.Text, "fields": anyList(f.Fields), "missing": anyList(f.Missing), "unknown": anyList(f.Unknown),
				"complete": len(f.Missing)+len(f.Unknown) == 0, "filled": filled}, "", nil
		},
	})
}

func fieldValues(v any) map[string]string {
	m, _ := v.(map[string]any)
	out := make(map[string]string, len(m))
	for k, x := range m {
		if x == nil {
			out[k] = ""
			continue
		}
		out[k] = fmt.Sprint(x)
	}
	return out
}

func anyList(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}
