// Package fiction keeps what is invented apart from what is true when a
// model searches (forge 77g-8, documentation/ContextRetrieval.md › Changed
// in forge 77g-8). A novel says that a harbour burned in the same plain
// sentences in which a note says that rent is due, so its text and its story
// bible are left out of a search that is not about it, and say what they are
// when they are given.
//
// Which works are fiction is told by whoever keeps them (Set); what a search
// leaves out is decided in one place, Rule.LeavesOut.
package fiction

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/SgtFlame/foundation/backend/features"
)

// Work is something written as a tree of pages: a writing project, such as
// a series, or a book in one.
type Work struct {
	Page  string // its top page's id
	Title string
	// Project is the page of the writing project it is in, whose story bible
	// it shares: its own Page for the project itself.
	Project string
	Volume  uint64
	// Fiction is whether it is invented; a project that is not is told of
	// too, since what lies in it is not fiction whatever it lies in.
	Fiction bool
	// Alone is whether its Volume holds no pages but fiction's: what else is
	// kept there, a plan in Word or a scanned map, is then of the story too.
	Alone bool
}

// Scope is the scope of the Chronicle entries of the work's project.
func (w Work) Scope() string { return "project:" + w.Project }

// Teller knows the works of a tenant.
type Teller struct {
	// Works are all of a tenant's, fiction or not.
	Works func(ctx context.Context, tenant uint64) ([]Work, error)
	// May tells which of them p may read and give to a model.
	May func(ctx context.Context, p features.Principal, works []Work) []Work
	// PageAt is the page whose text the Volume file at path is; false for a
	// file that is none's.
	PageAt func(path string) (string, bool)
	// Above are the pages above a page, topmost first; false when there is
	// no such page.
	Above func(ctx context.Context, tenant uint64, page string) ([]string, bool)
}

var teller atomic.Pointer[Teller]

// Set sets who tells which works are fiction; with nil nothing is.
func Set(t *Teller) { teller.Store(t) }

// Works are a tenant's works, fiction or not.
func Works(ctx context.Context, tenant uint64) ([]Work, error) {
	t := teller.Load()
	if t == nil || t.Works == nil {
		return nil, nil
	}
	return t.Works(ctx, tenant)
}

// Of is the work a page belongs to, fiction or not, the nearest above it: a
// scene's book rather than its series. above are the pages above it, topmost
// first.
func Of(works []Work, page string, above []string) (Work, bool) {
	at := map[string]Work{}
	for _, w := range works {
		at[w.Page] = w
	}
	for _, id := range slices.Backward(append(slices.Clone(above), page)) {
		if w, ok := at[id]; ok {
			return w, true
		}
	}
	return Work{}, false
}

// InVolume is the fiction a file that is no page belongs to: that whose
// Volume it is kept in, when the Volume is a story's own.
func InVolume(works []Work, volume uint64) (Work, bool) {
	for _, w := range works {
		if w.Alone && w.Volume == volume {
			return w, true
		}
	}
	return Work{}, false
}

// OfScope is the project whose story bible a Chronicle scope is.
func OfScope(works []Work, scope string) (Work, bool) {
	for _, w := range works {
		if w.Page == w.Project && w.Scope() == scope {
			return w, true
		}
	}
	return Work{}, false
}

// OfFile is the work the text of a file of a Volume belongs to.
func OfFile(ctx context.Context, tenant, volume uint64, path string) (Work, bool) {
	if t := teller.Load(); t != nil && t.PageAt != nil {
		if page, ok := t.PageAt(path); ok {
			return OfPage(ctx, tenant, page)
		}
	}
	works, err := Works(ctx, tenant)
	if err != nil {
		return Work{}, false
	}
	return InVolume(works, volume)
}

// OfPage is the work a page belongs to, fiction or not.
func OfPage(ctx context.Context, tenant uint64, page string) (Work, bool) {
	t := teller.Load()
	if t == nil || t.Above == nil {
		return Work{}, false
	}
	above, ok := t.Above(ctx, tenant, page)
	if !ok {
		return Work{}, false
	}
	works, err := Works(ctx, tenant)
	if err != nil {
		return Work{}, false
	}
	return Of(works, page, above)
}

// Readable is the fiction among works that p may read and give to a model.
func Readable(ctx context.Context, p features.Principal, works []Work) []Work {
	t := teller.Load()
	if t == nil || t.May == nil {
		return nil
	}
	var out []Work
	for _, w := range works {
		if w.Fiction {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return t.May(ctx, p, out)
}

// Named is the book, series or other work a search names, by its title or
// its page's id, among those p may read and give to a model. One that is
// closed to AI is said to be none, as one that is not there is.
func Named(ctx context.Context, p features.Principal, name string) (Work, error) {
	name = strings.TrimSpace(name)
	works, err := Works(ctx, p.TenantID)
	if err != nil {
		return Work{}, errors.New("the books cannot be looked up now")
	}
	t := teller.Load()
	if t != nil && t.May != nil {
		works = t.May(ctx, p, works)
	}
	var found []Work
	for _, w := range works {
		if w.Page == name {
			return w, nil
		}
		if plain(w.Title) == plain(name) {
			found = append(found, w)
		}
	}
	switch len(found) {
	case 0:
		return Work{}, errors.New("there is no book of that name that you may search. Say so, and ask the person for its exact title")
	case 1:
		return found[0], nil
	}
	ids := make([]string, len(found))
	for i, w := range found {
		ids[i] = w.Page
	}
	return Work{}, errors.New("several books have that name: ask the person which they mean, and name it by its id, one of " + strings.Join(ids, ", "))
}

// plain is a title as people type it: without quotes, a leading article or
// a difference of case.
func plain(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(s), `"'“”‘’*_`)), " "))
	for _, article := range []string{"the ", "a ", "an "} {
		if rest, ok := strings.CutPrefix(s, article); ok && rest != "" {
			return rest
		}
	}
	return s
}

// Rule says which fiction a search gives. The zero Rule leaves out all of
// it: a search is about the world unless something says otherwise.
type Rule struct {
	// All gives every fiction: a person's own search, which no model sees.
	All bool `json:"all,omitempty"`
	// Only is the page of the one work searched, when a search names it.
	Only string `json:"only,omitempty"`
	// Also are the scopes (project:<page>) of fiction given beside the rest:
	// the book a chat is held in, and those switched on in a workspace.
	Also []string `json:"also,omitempty"`
	// Never are the scopes of works never given, even when one is named,
	// invented or not: those switched off in a workspace (forge 16e-6).
	Never []string `json:"never,omitempty"`
}

// LeavesOut decides whether what is of a work (the zero Work for what is of
// none) is left out of a search; volumes are the
// Volumes the search names, which name what is kept in them. This is the one
// place where it is decided.
func (r Rule) LeavesOut(w Work, volumes []uint64) bool {
	switch {
	case r.All:
		return false
	case w.Project != "" && slices.Contains(r.Never, w.Scope()):
		return true
	case r.Only != "":
		return r.Only != w.Page && r.Only != w.Project
	case !w.Fiction:
		return false
	}
	return !slices.Contains(r.Also, w.Scope()) && !slices.Contains(volumes, w.Volume)
}

// Mark is a passage's title with where it comes from, for a model and a
// person alike.
func Mark(title string, w Work) string {
	return title + " (fiction, from “" + w.Title + "”)"
}

// Scope is the scope of the fiction a page is of, for Inside; empty for one
// of none.
func Scope(ctx context.Context, tenant uint64, page string) []string {
	if w, ok := OfPage(ctx, tenant, page); ok && w.Fiction {
		return []string{w.Scope()}
	}
	return nil
}

// Marked is Mark by a work's title alone; title itself for none.
func Marked(title, work string) string {
	if work == "" {
		return title
	}
	return Mark(title, Work{Title: work})
}

const (
	// NotSearched is what a search that left fiction out says.
	NotSearched = "Fiction was not searched: name a book to look in it."
	// SwitchedOff is what a search of a book that its reader's workspace
	// switched off says (forge 16e-6).
	SwitchedOff = "That book is switched off in this workspace, so nothing of it is given here. Say so: the person can switch it on in the Context view."
	// Told is what a model is told beside fiction it is given.
	Told = "The passages marked as fiction are from a story, and true only inside it. Say which book they are from. Never give them as a fact about the person, their work or the world, and never keep them as a Chronicle outside that book's own."
)

// Inside holds the scopes of the fiction a run is held in, for its searches:
// a chat with a book's writer mode finds that book out while it gathers.
type Inside struct {
	mu     sync.Mutex
	scopes []string
}

// Add notes the scope of a work the run is about.
func (i *Inside) Add(scope string) {
	if i == nil || scope == "" {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if !slices.Contains(i.scopes, scope) {
		i.scopes = append(i.scopes, scope)
	}
}

// Rule is r with the works the run is about.
func (i *Inside) Rule(r Rule) Rule {
	if i == nil {
		return r
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	r.Also = append(slices.Clone(r.Also), i.scopes...)
	return r
}
