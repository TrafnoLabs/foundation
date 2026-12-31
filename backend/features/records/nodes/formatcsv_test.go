package recordsnodes

import (
	"strings"
	"testing"
)

func TestFormatCSV(t *testing.T) {
	rows := []any{
		map[string]any{"_id": "1", "answers": map[string]any{"name": "Ada, Countess", "email": "=HYPERLINK(\"x\")", "more": true, "n": 3.0, "tags": []any{"a", "b"}}},
		map[string]any{"_id": "2", "answers": map[string]any{"name": "Bob \"B\"", "email": "+1 555", "more": false, "n": 2.5, "file": map[string]any{"id": "f", "name": "cv.pdf"}}},
		map[string]any{"_id": "3", "answers": map[string]any{"name": "@me", "email": "-x"}},
	}
	cols := []any{
		map[string]any{"id": "answers.name", "title": "Name"}, map[string]any{"id": "answers.email", "title": "Email"},
		map[string]any{"id": "answers.more", "title": "More"}, "answers.n", map[string]any{"field": "answers.tags", "name": "Tags"},
		map[string]any{"id": "answers.file", "title": "-File"},
	}
	got, err := FormatCSV(rows, cols, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		`Name,Email,More,answers.n,Tags,'-File`,
		`"Ada, Countess","'=HYPERLINK(""x"")",Yes,3,a; b,`,
		`"Bob ""B""",'+1 555,No,2.5,,cv.pdf`,
		`'@me,'-x,,,,`,
	}, "\n") + "\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	// Without columns: every key but bookkeeping ones, sorted
	got, _ = FormatCSV([]any{map[string]any{"_id": "1", "b": "x", "a": 1.0}, map[string]any{"c": "y"}}, nil, ';')
	if got != "a;b;c\n1;x;\n;;y\n" {
		t.Fatalf("got %q", got)
	}
	// A choice field's values by name, a list of them too; one no longer
	// among the options as it is (forge 40k)
	opts := []any{map[string]any{"id": "open", "name": "Open"}, map[string]any{"id": "won", "name": "Won, at last"}}
	got, _ = FormatCSV([]any{map[string]any{"s": "won", "m": []any{"open", "gone"}}}, []any{map[string]any{"id": "s", "title": "Stage", "options": opts}, map[string]any{"id": "m", "options": opts}}, 0)
	if got != "Stage,m\n\"Won, at last\",Open; gone\n" {
		t.Fatalf("got %q", got)
	}
}
