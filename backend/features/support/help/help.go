// Package supporthelp serves a tenant's public help pages (forge 60k-1):
// articles written in Docs and published from the Support app, at
// /help/<tenant>, for anybody and without an account, a cookie or a script.
package supporthelp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
	"github.com/nats-io/nats.go/jetstream"
)

var log = logging.In("support").Tags("chat")

const (
	// App is the Support app, whose principal reads what is public.
	App = "support"
	// Path is where the help pages are.
	Path = "/help/"

	entityHelp    = "supHelp"
	entitySection = "supSection"
	entityArticle = "supArticle"
	// centreID is the one help centre of a tenant.
	centreID = "help"
)

// Deps are what the pages read through.
type Deps struct {
	Records data.Deps
	// JetStream is a tenant's, where the limits are kept.
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// Now is the clock (time.Now when nil), for tests.
	Now func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

type centre struct {
	tenant uint64
	Active bool   `json:"active"`
	Title  string `json:"title"`
	Intro  string `json:"intro"`
	Colour string `json:"colour"`
	Site   string `json:"site"`
	Found  bool   `json:"found"` // search engines may list it
	Offer  *bool  `json:"offer"` // offered while somebody writes; yes when never said
}

func (h centre) title() string {
	if t := strings.TrimSpace(h.Title); t != "" {
		return t
	}
	return "Help"
}

type section struct {
	ID          string `json:"_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Rank        string `json:"rank"`
}

type article struct {
	ID          string          `json:"_id"`
	Title       string          `json:"title"`
	Summary     string          `json:"summary"`
	Section     string          `json:"section"`
	Rank        string          `json:"rank"`
	Page        string          `json:"page"`
	Status      string          `json:"status"`
	Hash        string          `json:"hash"`
	PublishedAt string          `json:"publishedAt"`
	Document    records.FileRef `json:"document"`
}

func (a article) title() string {
	if t := strings.TrimSpace(a.Title); t != "" {
		return t
	}
	return "Untitled"
}

// file is the published copy's id.
func (a article) file() string { return a.Document.ID }

func as(ctx context.Context, tenant uint64) features.ServiceArgs {
	return features.ServiceArgs{Ctx: ctx, Principal: features.AppPrincipal(tenant, App)}
}

func quote(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func into(r any, v any) bool {
	raw, err := json.Marshal(r)
	return err == nil && json.Unmarshal(raw, v) == nil
}

// find is a tenant's help centre while it is on; anything else does not
// exist for a visitor.
func find(ctx context.Context, d Deps, tenant uint64) (centre, bool) {
	if tenant == 0 || authz.HeldWhy(tenant, App) != "" {
		return centre{}, false
	}
	res, err := data.Find(as(ctx, tenant), d.Records, data.Query{Entity: entityHelp, Where: map[string]json.RawMessage{"_id": quote(centreID)}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return centre{}, false
	}
	h := centre{tenant: tenant}
	return h, into(res.Records[0], &h) && h.Active
}

// shelf is a section with its public articles.
type shelf struct {
	Section  section
	Articles []article
}

// most is how many articles a help centre shows.
const most = 1000

// shelves are the public articles in their sections, both in their order;
// those of no section, or of one that is gone, come last under More. An
// empty section is left out.
func shelves(ctx context.Context, d Deps, tenant uint64) ([]shelf, error) {
	args := as(ctx, tenant)
	res, err := data.Find(args, d.Records, data.Query{Entity: entitySection, Sort: []data.Sort{{Field: "rank"}}, Limit: 200})
	if err != nil {
		return nil, err
	}
	var sections []section
	into(res.Records, &sections)
	articles, err := public(ctx, d, tenant)
	if err != nil {
		return nil, err
	}
	in := map[string][]article{}
	for _, a := range articles {
		if !slices.ContainsFunc(sections, func(s section) bool { return s.ID == a.Section }) {
			a.Section = ""
		}
		in[a.Section] = append(in[a.Section], a)
	}
	var out []shelf
	for _, s := range sections {
		if len(in[s.ID]) > 0 {
			out = append(out, shelf{s, in[s.ID]})
		}
	}
	if rest := in[""]; len(rest) > 0 {
		s := section{Name: "More"}
		if len(out) == 0 {
			s.Name = "Articles"
		}
		out = append(out, shelf{s, rest})
	}
	return out, nil
}

// public are the articles anybody may read, in their order.
func public(ctx context.Context, d Deps, tenant uint64) ([]article, error) {
	res, err := data.Find(as(ctx, tenant), d.Records, data.Query{Entity: entityArticle, Where: map[string]json.RawMessage{"status": quote("published")},
		Fields: []string{"title", "summary", "section", "rank", "page", "status", "publishedAt"}, Sort: []data.Sort{{Field: "rank"}, {Field: "title"}}, Limit: most})
	if err != nil {
		return nil, err
	}
	var out []article
	into(res.Records, &out)
	return out, nil
}

var recordID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// one is a public article.
func one(ctx context.Context, d Deps, tenant uint64, id string) (article, bool) {
	if !recordID.MatchString(id) {
		return article{}, false
	}
	r, _, err := data.Get(as(ctx, tenant), d.Records, entityArticle, id)
	var a article
	if err != nil || r == nil || !into(r, &a) || a.Status != "published" || a.file() == "" {
		return article{}, false
	}
	return a, true
}

// document is an article's text as it was published.
func document(ctx context.Context, d Deps, tenant uint64, a article) (prosemirror.Node, error) {
	_, r, problem, err := data.OpenHeld(as(ctx, tenant), d.Records, data.HeldBy{Entity: entityArticle, Record: a.ID, Field: "document"}, a.file())
	if err != nil {
		return prosemirror.Node{}, err
	}
	if problem != "" {
		return prosemirror.Node{}, log.Code("no_document").Errorf("a public article has lost its text: %s", problem)
	}
	defer r.Close()
	raw, err := io.ReadAll(r)
	if err != nil {
		return prosemirror.Node{}, log.Wrap(err)
	}
	return prosemirror.Parse(raw)
}

// Slug is a title as it stands in an address, for people to read; the
// article is found by its id.
func Slug(title string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(title) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		gap = false
		if b.Len() > 80 {
			break
		}
		b.WriteRune(r)
	}
	if s := strings.Trim(b.String(), "-"); s != "" {
		return s
	}
	return "article"
}

func (h centre) path() string { return fmt.Sprintf("%s%d", Path, h.tenant) }

func (h centre) at(a article) string { return h.path() + "/" + a.ID + "/" + Slug(a.title()) }
