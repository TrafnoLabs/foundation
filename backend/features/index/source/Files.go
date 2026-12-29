package indexsource

import (
	"context"
	"net/url"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// Files is the library.file point: features whose own things are files of a
// Volume, such as Docs' pages (forge 84a-1).
var Files = extensions.NewPoint[FileOwner](
	"library.file",
	"Library files that are a feature's own things, such as Docs pages: how a passage of one is cited, which are not to be found, and which someone may read without the Library",
)

// FileOwner is a feature that keeps things of its own in Volume files.
type FileOwner struct {
	extensions.Descriptor
	// Cite tells about the files that are the feature's; the others,
	// and those it cannot tell about now, are left out of the answer.
	Cite func(ctx context.Context, p features.Principal, files []File) map[string]Described
	// Shared are the files in these Volumes, none of which p may read, that
	// p may read all the same.
	Shared func(ctx context.Context, p features.Principal, volumes []uint64) []File
}

// File is a Volume file: its path relative to the tenant's root.
type File struct {
	VolumeID uint64
	Path     string
}

// Described is how a passage of a file is cited.
type Described struct {
	Hidden           bool // not to be found, such as a page in the trash
	Title            string
	Entity, RecordID string
	Link             string // the workbench: link that opens it, without parameters
	// Above are the pages above RecordID, topmost first, by which the
	// fiction it belongs to is found (forge 77g-8)
	Above []string
	// Fiction is that work's title, set by the source
	Fiction string
}

// quoteWords is how many of a passage's first words its link carries, for
// the editor to find it by.
const quoteWords = 16

// linkAt is link with the first words of the passage, its headings left out.
func linkAt(link, passage string) string {
	if link == "" {
		return ""
	}
	for line := range strings.Lines(passage) {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		words := strings.Fields(text.Plain(line, 0))
		if len(words) < 3 {
			continue
		}
		return link + "?quote=" + url.QueryEscape(strings.Join(words[:min(len(words), quoteWords)], " "))
	}
	return link
}
