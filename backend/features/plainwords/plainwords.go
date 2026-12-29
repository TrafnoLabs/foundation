// Package plainwords keeps the plan's own numbers out of what people read.
// A title, a description, a message or a tool's text says what the thing
// does; which slice of the plan built it ("forge 62a-3", "part 30h") belongs
// in a comment, a commit and the documentation of the build.
//
// Check looks through the text a server and its pages ship: every string of the
// JSON files, every string literal of the Go code, every Markdown file but a
// README, and the browser's code without its comments. Clean takes out the plain cases,
// such as a trailing "(forge 62a-3)", and is what the tests' -fix runs.
package plainwords

import (
	"encoding/json"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// An id of the plan is a number with a letter ("62a", "62a-3b", "49b-1-2") or
// a defect's ("099-040").
const (
	id    = `(?:099-\d{3}|\d{1,3}[a-z]{1,2}(?:-\d{1,2}[a-z]?)*)`
	named = `(?:[Ff]orge|[Ff]oundation|[Pp]arts?|[Ss]lices?|[Ii]terations?|[Pp]lans?)\s+(?:part\s+)?(?:` + id + `|\d{2,3})`
	one   = `(?:` + named + `|` + id + `)`
	// the first says it is one: "40px", "15m" and "2xx" look like an id too
	sure  = `(?:` + named + `|099-\d{3}|\d{2,3}[a-z]{1,2}(?:-\d{1,2}[a-z]?)+)`
	refs  = sure + `(?:(?:\s*[,;]\s*(?:and\s+)?|\s+(?:and|to)\s+)` + one + `)*`
	space = `(?:[ \n]|\\n)*`
)

var (
	found = regexp.MustCompile(`\b(?:` +
		`(?i:forge|foundation|parts?|slices?|iterations?|plans?) #?(?:part )?` + id +
		`|(?i:forge|foundation|slices?|iterations?) #?\d{1,3}` +
		`|\d{2,3}[a-z]{1,2}-\d{1,2}[a-z]?` +
		`|099-\d{3})\b`)

	// not text about the plan: a path in the checkout, and a drawing's path
	other = regexp.MustCompile(`documentation/\S+|<path [^>]*>`)

	whole   = regexp.MustCompile(space + `\(` + refs + `\)`)
	first   = regexp.MustCompile(`\(` + refs + `[:,;]\s+`)
	last    = regexp.MustCompile(`(\([^()]*?)[,;:]\s+` + refs + `([),;])`)
	begins  = regexp.MustCompile("((?:^|[\"`]|[.!?)] ))(?:Since )?(?:[Ff]orge|[Pp]art) " + id + `(?:'s|[:,])? ([a-zA-Z{])`)
	comment = regexp.MustCompile(`(?s)/\*.*?\*/|(?m:(?:^|[^:"'` + "`" + `\w])//[^\n]*$)`)

	since = regexp.MustCompile(`([;:,] |and )since ` + refs + `,? ([a-z])`)
	until = regexp.MustCompile(`,? since ` + refs + `([,);.:"])`)
)

// Clean is s without the plan's numbers where taking them out leaves a
// sentence; what it cannot judge stays, for Find to report.
func Clean(s string) string {
	s = whole.ReplaceAllString(s, "")
	s = first.ReplaceAllString(s, "(")
	s = last.ReplaceAllString(s, "$1$2")
	s = begins.ReplaceAllStringFunc(s, func(m string) string {
		p := begins.FindStringSubmatch(m)
		return p[1] + strings.ToUpper(p[2])
	})
	s = since.ReplaceAllString(s, "$1$2")
	return until.ReplaceAllString(s, "$1")
}

// Find gives the plan's numbers in s.
func Find(s string) []string {
	return found.FindAllString(other.ReplaceAllString(s, " "), -1)
}

// Check gives a line for each text under root that names the plan, leaving
// out tests, their data and the paths (from root) that skip accepts. With fix
// it cleans the files first.
func Check(root string, fix bool, skip func(path string) bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); n == "testdata" || n == "out" || n == "node_modules" || (skip != nil && skip(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		code := strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go")
		page := strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx")
		plain := strings.HasSuffix(rel, ".md") && d.Name() != "README.md"
		if (!code && !page && !plain && !strings.HasSuffix(rel, ".json")) || strings.HasSuffix(rel, ".test.ts") || (skip != nil && skip(rel)) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !found.Match(data) {
			return nil
		}
		if page || plain {
			s := string(data)
			if page {
				// a comment goes, its line breaks stay for the line numbers
				s = comment.ReplaceAllStringFunc(s, func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) })
			}
			for i, l := range strings.Split(s, "\n") {
				if refs := Find(l); refs != nil {
					out = append(out, fmt.Sprintf("%s:%d: %s", rel, i+1, strings.Join(refs, ", ")))
				}
			}
			return nil
		}
		if fix {
			next := Clean(string(data))
			if code {
				next = cleanCode(data)
			}
			if next != string(data) {
				if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
					return err
				}
				data = []byte(next)
			}
		}
		if code {
			for _, l := range literals(data) {
				s, _ := strconv.Unquote(string(data[l.from:l.to]))
				if refs := Find(s); refs != nil {
					out = append(out, fmt.Sprintf("%s:%d: %s", rel, l.line, strings.Join(refs, ", ")))
				}
			}
			return nil
		}
		var v any
		if json.Unmarshal(data, &v) != nil {
			return nil // a file of another kind, such as a bundle's lines
		}
		texts(v, "", func(at, s string) {
			if refs := Find(s); refs != nil {
				out = append(out, fmt.Sprintf("%s%s: %s", rel, at, strings.Join(refs, ", ")))
			}
		})
		return nil
	})
	return out, err
}

func texts(v any, at string, fn func(at, s string)) {
	switch v := v.(type) {
	case string:
		fn(at, v)
	case []any:
		for i, x := range v {
			texts(x, fmt.Sprintf("%s[%d]", at, i), fn)
		}
	case map[string]any:
		for k, x := range v {
			texts(x, at+" "+k, fn)
		}
	}
}

type literal struct{ from, to, line int }

// literals are the string literals of a Go file.
func literals(src []byte) []literal {
	var out []literal
	files := token.NewFileSet()
	file := files.AddFile("", -1, len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0)
	for {
		pos, tok, text := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok == token.STRING {
			from := file.Offset(pos)
			out = append(out, literal{from, from + len(text), file.Line(pos)})
		}
	}
}

func cleanCode(src []byte) string {
	var b strings.Builder
	at := 0
	for _, l := range literals(src) {
		b.Write(src[at:l.from])
		b.WriteString(Clean(string(src[l.from:l.to])))
		at = l.to
	}
	b.Write(src[at:])
	return b.String()
}
