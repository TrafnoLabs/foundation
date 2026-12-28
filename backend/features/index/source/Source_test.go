package indexsource

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

func TestTitle(t *testing.T) {
	for _, c := range []struct {
		path string
		at   retrieval.Location
		want string
	}{
		{"veritas/notes.md", retrieval.Location{}, "veritas/notes"},
		{"veritas/notes.md", retrieval.Location{Heading: "Guide > Install"}, "veritas/notes › Guide › Install"},
		{"top.md", retrieval.Location{Heading: "Intro"}, "top › Intro"},
		{"legal/Lease.pdf", retrieval.Location{Heading: "Term", Page: 14, PageEnd: 14}, "legal/Lease.pdf, page 14"},
		{"legal/Lease.pdf", retrieval.Location{Page: 14, PageEnd: 15}, "legal/Lease.pdf, pages 14 to 15"},
		{"legal/Lease.docx", retrieval.Location{Heading: "Lease > Term"}, "legal/Lease.docx › Lease › Term"},
	} {
		if got := title(c.path, c.at); got != c.want {
			t.Errorf("title(%q, %+v) = %q, want %q", c.path, c.at, got, c.want)
		}
	}
}
