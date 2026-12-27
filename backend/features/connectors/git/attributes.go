package git

import (
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitattributes"
)

// Attributes is a repository's .gitattributes, for what it says of Git LFS.
type Attributes struct {
	text    string
	matcher gitattributes.Matcher
}

// AttributesFile is where a repository keeps it.
const AttributesFile = ".gitattributes"

// ReadAttributes reads the file's text; what in it cannot be read is left
// as it is.
func ReadAttributes(text string) *Attributes {
	a := &Attributes{text: text}
	a.read()
	return a
}

func (a *Attributes) read() {
	var stack []gitattributes.MatchAttribute
	for line := range strings.Lines(a.text) {
		if m, err := gitattributes.ParseAttributesLine(strings.TrimSpace(line), nil, true); err == nil {
			stack = append(stack, m)
		}
	}
	a.matcher = gitattributes.NewMatcher(stack)
}

// String is the file's text.
func (a *Attributes) String() string { return a.text }

// LFS is whether the repository keeps a path with Git LFS, by any line of
// the file.
func (a *Attributes) LFS(path string) bool {
	found, _ := a.matcher.Match(strings.Split(path, "/"), []string{"filter"})
	f := found["filter"]
	return f != nil && f.IsValueSet() && f.Value() == "lfs"
}

// KeepLFS adds the line that keeps a path with Git LFS.
func (a *Attributes) KeepLFS(path string) {
	if a.text != "" && !strings.HasSuffix(a.text, "\n") {
		a.text += "\n"
	}
	a.text += Attribute(path) + "\n"
	a.read()
}

// Forget takes that line out again, and no other that somebody wrote.
func (a *Attributes) Forget(path string) {
	lines := slices.Collect(strings.Lines(a.text))
	kept := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.TrimSpace(l) == Attribute(path) })
	if len(kept) < len(lines) {
		a.text = strings.Join(kept, "")
		a.read()
	}
}
