package prosemirror

import (
	"strings"
	"testing"
)

func TestFromPlainText(t *testing.T) {
	shown := func(n Node) string {
		var out []string
		for _, b := range n.Content {
			switch {
			case b.Type == "pageBreak":
				out = append(out, "^")
			case len(b.Content) == 0:
				out = append(out, "")
			default:
				out = append(out, b.Content[0].Text)
			}
		}
		return strings.Join(out, "|")
	}
	for name, c := range map[string][2]string{
		"a line a paragraph":      {"Chapter One\r\nThe ferry came.\r\n\r\nNobody spoke.\n", "Chapter One|The ferry came.||Nobody spoke."},
		"lines broken at a width": {"The ferry came in late that night, with\nno lights at all, and nobody on the quay\nspoke of it.\n\nIn the morning it was gone again, and so\nwas she.\n\n\nThree days later.", "The ferry came in late that night, with no lights at all, and nobody on the quay spoke of it.|In the morning it was gone again, and so was she.||Three days later."},
		"a form feed":             {"One.\fTwo.", "One.|^|Two."},
		"nothing":                 {" \n\n", ""},
		"tabs":                    {"\tIndented\there.", "Indented here."},
	} {
		if got := shown(FromPlainText(c[0])); got != c[1] {
			t.Errorf("%s: got %q, want %q", name, got, c[1])
		}
	}
}
