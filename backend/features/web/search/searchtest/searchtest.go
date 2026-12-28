// Package searchtest is the Web search test server (forge 67a): a builtin
// connector type, searchtest.web, implementing web.search@1 over a pretend
// web index in memory (Northwind Robotics' site, the webtest site's twin,
// and the pages around it: news about it, a competitor, a partner, a
// person's page, a paper, a page in Swedish), scripted through its own
// contract searchtest.control@1 (results seeded for a query, pages added,
// calls failing or slow) and showing every call it answered, so research
// is built and tested without a search provider.
//
// Unlike the other test servers it needs a connection: a type needing none
// is what web search uses when the tenant has no connection, and searches
// must never land here by default. Connections naming the same index share
// it. Its state lives in the process that serves the type: give it one
// adapter instance, as the other test servers.
package searchtest

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/web/search"
)

// The test server's type and control contract.
const (
	TypeID     = "searchtest.web"
	ControlID  = "searchtest.control"
	ControlRef = "searchtest.control@1"
	// SiteBase is where Northwind's pages are when the connection names no
	// siteBase.
	SiteBase = "https://northwind.example"
	// CostMicros is what the test server says a search costs (half a US
	// cent), so usage records show a price.
	CostMicros = 5000
	// MaxSlow is the longest a call is made to wait.
	MaxSlow = 10 * time.Second
)

func init() {
	search.RegisterProfile(TypeID, search.Profile{
		Supports:   []string{search.SupportsCategory, search.SupportsRecency, search.SupportsDates, search.SupportsSites, search.SupportsLang, search.SupportsText, search.SupportsSimilar},
		CostMicros: CostMicros, Currency: "USD",
	})
}

const settings = `{"type":"object","properties":{
  "index":{"type":"string","title":"Index","description":"The pretend index; connections naming the same one share its seeds and added pages. The connection's own when left empty"},
  "siteBase":{"type":"string","title":"Northwind's address","description":"Where Northwind Robotics' pages are, e.g. a running web test site's address; https://northwind.example when left empty"}}}`

// Type is the test server's connector type.
func Type() connectors.Type {
	return connectors.Type{
		ID: TypeID, Contracts: []string{search.ContractRef, ControlRef}, Source: connectors.SourceBuiltin, Settings: json.RawMessage(settings), Group: search.Group,
		Meta: connectors.Meta{Title: "Web search test server", Description: "A pretend web index in memory: implements web.search@1 (search with every filter, similar pages) over Northwind Robotics' site and the pages around it, plus results and pages a test or a person adds through searchtest.control@1, which also fails or slows calls and shows every call it answered. For tests and trying research by hand without a search provider.", Tags: []string{"web", "search", "test", "research"}},
	}
}

const pageProps = `"url":{"type":"string","description":"The page's address"},
  "title":{"type":"string","description":"Its title"},
  "text":{"type":"string","description":"Its text"},
  "published":{"type":"string","description":"When it was published, RFC 3339 or YYYY-MM-DD"},
  "author":{"type":"string","description":"Who wrote it"},
  "category":{"type":"string","enum":["news","company","people","publication"],"description":"Its kind"},
  "lang":{"type":"string","description":"Its language; en when left out"}`

// ControlContract is searchtest.control@1.
func ControlContract() connectors.Contract {
	ok := json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"Always true"}},"required":["ok"]}`)
	empty := json.RawMessage(`{"type":"object","properties":{}}`)
	return connectors.Contract{
		ID: ControlID, Version: 1,
		Meta: connectors.Meta{Title: "Web search test server control", Description: "Makes the Web search test server answer as a test needs: results seeded for a query, pages added to its index, calls failing or slow, the index back to its fixtures; and shows every call it answered. For tests only.", Tags: []string{"web", "search", "test"}},
		Operations: []connectors.Operation{
			{
				ID: "seed", Title: "Seed results", Description: "Makes search answer a query (its words, case and spacing ignored) with these results, whatever the index holds; filters still apply.",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "query":{"type":"string","description":"The query"},
  "results":{"type":"array","items":` + search.ResultSchema + `,"description":"The results, best first"}},"required":["query","results"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"query":"acme invoices","results":[{"url":"https://acme.example/","title":"Acme","snippet":"Invoices that chase themselves.","site":"acme.example"}]}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "add", Title: "Add a page", Description: "Adds a page to the index (or replaces the page at its address).",
				Effect: connectors.EffectWrite,
				Args:   json.RawMessage(`{"type":"object","properties":{` + pageProps + `},"required":["url","title","text"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"url":"https://acme.example/","title":"Acme","text":"Acme makes invoices that chase themselves.","category":"company"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "fail", Title: "Fail the next calls", Description: "Makes the next times calls of a web.search operation fail with the error kind given (rateLimited and unavailable are retried by jobs).",
				Effect: connectors.EffectWrite,
				Args: json.RawMessage(`{"type":"object","properties":{
  "operation":{"type":"string","enum":["search","similar"],"description":"The web.search operation"},
  "times":{"type":"integer","minimum":1,"description":"How many calls fail; once when left out"},
  "kind":{"type":"string","enum":["auth","invalid","rateLimited","unavailable","notSupported","refused"],"description":"The error code; unavailable when left out"}},"required":["operation"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"operation":"search","kind":"rateLimited"}`), Result: json.RawMessage(`{"ok":true}`)}},
				Errors: []string{connectors.CodeInvalid},
			},
			{
				ID: "slow", Title: "Slow every call", Description: "Makes every web.search call wait this long first (at most 10 s); 0 stops it.",
				Effect: connectors.EffectWrite,
				Args:   json.RawMessage(`{"type":"object","properties":{"ms":{"type":"integer","minimum":0,"description":"How long, in milliseconds"}},"required":["ms"]}`),
				Result: ok, Examples: []connectors.Example{{Args: json.RawMessage(`{"ms":1500}`), Result: json.RawMessage(`{"ok":true}`)}},
			},
			{
				ID: "clear", Title: "Back to the fixtures", Description: "Removes the seeds, the added pages, the call log, the faults and the slowness.",
				Effect: connectors.EffectWrite, Destructive: true, Args: empty, Result: ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
			},
			{
				ID: "check", Title: "Check", Description: "Whether the connection reaches the test server: always ok.",
				Effect: connectors.EffectRead, Args: empty, Result: ok,
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"ok":true}`)}},
			},
			{
				ID: "state", Title: "Show the state", Description: "How many pages the index holds, the pages added to it, the seeded queries, every web.search call it answered (oldest first, with how many results it gave), the faults still to happen and the slowness.",
				Effect: connectors.EffectRead, Args: empty,
				Result: json.RawMessage(`{"type":"object","properties":{
  "pages":{"type":"integer","description":"How many pages the index holds"},
  "added":{"type":"array","description":"The pages added, in order","items":{"type":"object","properties":{` + pageProps + `},"required":["url","title"]}},
  "seeds":{"type":"array","items":{"type":"string"},"description":"The seeded queries"},
  "calls":{"type":"array","description":"The calls it answered, oldest first","items":{"type":"object","properties":{
    "operation":{"type":"string","description":"The operation"},
    "args":{"type":"string","description":"Its arguments as JSON"},
    "results":{"type":"integer","description":"How many results it gave"},
    "error":{"type":"string","description":"The error code, when it failed"}},"required":["operation","args","results"]}},
  "faults":{"type":"array","description":"Faults still to happen","items":{"type":"object","properties":{"operation":{"type":"string","description":"The operation"},"times":{"type":"integer","description":"Calls left to fail"},"kind":{"type":"string","description":"The error code"}},"required":["operation"]}},
  "slowMs":{"type":"integer","description":"How long each call waits"}},"required":["pages","added","seeds","calls","faults","slowMs"]}`),
				Examples: []connectors.Example{{Args: json.RawMessage(`{}`), Result: json.RawMessage(`{"pages":12,"added":[],"seeds":[],"calls":[],"faults":[],"slowMs":0}`)}},
			},
		},
	}
}

// Contribute registers the test server's type and control contract.
func Contribute(reg *extensions.Registry) {
	connectors.ContributeBuiltins(reg, TypeID, []connectors.Contract{ControlContract()}, []connectors.Type{Type()})
}

// Page is one page of the pretend index.
type Page struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	Published string `json:"published,omitempty"`
	Author    string `json:"author,omitempty"`
	Category  string `json:"category,omitempty"`
	Lang      string `json:"lang,omitempty"`
}

// Fixtures are the pages every index starts with, Northwind's at base.
func Fixtures(base string) []Page {
	base = strings.TrimRight(base, "/")
	nw := func(path, title, text, published, category string) Page {
		return Page{URL: base + path, Title: title, Text: text, Published: published, Category: category, Lang: "en"}
	}
	return []Page{
		nw("/", "Northwind Robotics | Robots that move pallets", "Northwind Robotics builds autonomous mobile robots that move pallets in warehouses. Warehouses in twelve countries run our fleet around the clock.", "", "company"),
		nw("/about", "About Northwind Robotics", "Founded in 2014 in Duluth, Minnesota, Northwind Robotics builds autonomous mobile robots for warehouses and factories. We employ 340 people in Duluth, Austin and Rotterdam. Ada Lindqvist is CEO and Marcus Bell is CTO.", "", "company"),
		nw("/newsroom/2026-11-20-northwind-launches-pallet-mover-x2", "Northwind launches Pallet Mover X2", "The X2 lifts 1,500 kg pallets and charges itself between shifts. Shipping starts in January 2027.", "2026-11-20T09:00:00Z", "news"),
		nw("/newsroom/2026-10-02-northwind-raises-series-c", "Northwind raises a $40M Series C", "The round, led by Lakeshore Ventures, funds a second factory and a sales office in Rotterdam.", "2026-10-02T09:00:00Z", "news"),
		nw("/newsroom/2026-06-15-northwind-partners-with-fjord-logistics", "Northwind partners with Fjord Logistics", "Fjord Logistics will run 200 Northwind robots across its Nordic warehouses.", "2026-06-15T09:00:00Z", "news"),
		{URL: "https://warehousewire.example/2026/11/21/hands-on-pallet-mover-x2", Title: "Hands-on with Northwind's Pallet Mover X2", Text: "We drove the Pallet Mover X2 around a test warehouse in Duluth. The robot lifts 1,500 kg pallets and finds its own charger between shifts. Northwind says shipping starts in January.", Published: "2026-11-21T14:00:00Z", Author: "Lena Ortiz", Category: "news", Lang: "en"},
		{URL: "https://warehousewire.example/2026/10/03/northwind-robotics-raises-40m", Title: "Northwind Robotics raises $40M to build a second factory", Text: "Warehouse robot maker Northwind Robotics raised a $40M Series C led by Lakeshore Ventures. The money funds a second factory and a sales office in Rotterdam.", Published: "2026-10-03T08:00:00Z", Author: "Lena Ortiz", Category: "news", Lang: "en"},
		{URL: "https://fjordlogistics.example/", Title: "Fjord Logistics | Warehousing across the Nordics", Text: "Fjord Logistics runs warehouses in Norway, Sweden and Denmark for retailers and manufacturers.", Category: "company", Lang: "en"},
		{URL: "https://palletpro.example/", Title: "PalletPro Automation | Autonomous pallet robots", Text: "PalletPro Automation builds autonomous mobile robots that move pallets in warehouses and distribution centres.", Category: "company", Lang: "en"},
		{URL: "https://people.example/ada-lindqvist", Title: "Ada Lindqvist | CEO, Northwind Robotics", Text: "Ada Lindqvist is the CEO of Northwind Robotics, a maker of autonomous mobile robots for warehouses in Duluth, Minnesota.", Category: "people", Lang: "en"},
		{URL: "https://journals.example/amr-fleet-scheduling", Title: "Scheduling fleets of autonomous mobile robots in warehouses", Text: "We study how fleets of autonomous mobile robots that move pallets share chargers and aisles in large warehouses.", Published: "2025-09-01T00:00:00Z", Author: "M. Okafor", Category: "publication", Lang: "en"},
		{URL: "https://lagerbladet.example/northwind-x2", Title: "Northwind lanserar Pallet Mover X2", Text: "Northwind Robotics nya robot lyfter pallar på 1 500 kg och laddar sig själv mellan skiften.", Published: "2026-11-22T07:00:00Z", Category: "news", Lang: "sv"},
	}
}

// Server holds every pretend index in this process.
type Server struct {
	mu      sync.Mutex
	indexes map[string]*index
	// Now is the clock recency counts back from; time.Now when nil.
	Now func() time.Time
}

// New makes an empty test server.
func New() *Server { return &Server{indexes: map[string]*index{}} }

// Default is the test server the builtin adapter serves.
var Default = New()

// Call is one web.search call the server answered.
type Call struct {
	Operation string `json:"operation"`
	Args      string `json:"args"`
	Results   int    `json:"results"`
	Error     string `json:"error,omitempty"`
}

type fault struct {
	kind  string
	times int
}

type index struct {
	added  []Page
	seeds  map[string][]search.Result
	calls  []Call
	faults map[string]*fault
	slow   time.Duration
	n      int
}

func fresh() *index { return &index{seeds: map[string][]search.Result{}, faults: map[string]*fault{}} }

func (s *Server) index(tenant uint64, name string) *index {
	k := fmt.Sprintf("%d/%s", tenant, name)
	x := s.indexes[k]
	if x == nil {
		x = fresh()
		s.indexes[k] = x
	}
	return x
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Impl is the adapter implementation of the test server's type.
func (s *Server) Impl() adapter.Impl {
	return adapter.Impl{Type: TypeID, Open: func(ctx adapter.Context, conn adapter.Connection) (adapter.Session, error) {
		var st struct{ Index, SiteBase string }
		_ = json.Unmarshal(conn.Settings, &st)
		if st.Index == "" {
			st.Index = conn.ID
		}
		if st.SiteBase == "" {
			st.SiteBase = SiteBase
		}
		return &session{s: s, tenant: ctx.Tenant(), index: st.Index, base: st.SiteBase}, nil
	}}
}

// Options are adapter options serving only the test server, for tests.
func (s *Server) Options(name string) adapter.Options {
	return adapter.Options{Name: name, Types: []connectors.Type{Type()}, Contracts: []connectors.Contract{search.Contract(), ControlContract()}, Impls: []adapter.Impl{s.Impl()}}
}

type session struct {
	s      *Server
	tenant uint64
	index  string
	base   string
}

func (x *session) Close() error { return nil }

func errf(code, format string, args ...any) error { return connectors.Errorf(code, format, args...) }

func (x *session) Call(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	ix := x.s.index(x.tenant, x.index)
	if ctx.Contract == ControlRef {
		defer x.s.mu.Unlock()
		return x.control(ix, op, args)
	}
	if op == "check" {
		x.s.mu.Unlock()
		return json.RawMessage(`{"ok":true}`), nil
	}
	wait := ix.slow
	x.s.mu.Unlock()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, errf(connectors.CodeUnavailable, "the search was given up")
		}
	}
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	out, n, err := x.call(ix, op, args)
	c := Call{Operation: op, Args: string(args), Results: n}
	if err != nil {
		c.Error = codeOf(err)
	}
	ix.calls = append(ix.calls, c)
	return out, err
}

func codeOf(err error) string {
	if ce, ok := err.(*connectors.Error); ok {
		return ce.Code
	}
	return "error"
}

func (x *session) pages(ix *index) []Page {
	out := []Page{}
	at := map[string]int{}
	for _, p := range append(Fixtures(x.base), ix.added...) {
		if i, ok := at[p.URL]; ok {
			out[i] = p
			continue
		}
		at[p.URL] = len(out)
		out = append(out, p)
	}
	return out
}

func (x *session) call(ix *index, op string, args json.RawMessage) (json.RawMessage, int, error) {
	if f := ix.faults[op]; f != nil && f.times > 0 {
		f.times--
		if f.times == 0 {
			delete(ix.faults, op)
		}
		return nil, 0, errf(f.kind, "the test server failed %s as asked", op)
	}
	var r search.Results
	switch op {
	case "search":
		var a search.Args
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, 0, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		a, err := search.Normalize(a)
		if err != nil {
			return nil, 0, err
		}
		r = x.search(ix, a)
	case "similar":
		var a search.SimilarArgs
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, 0, errf(connectors.CodeInvalid, "the arguments cannot be read: %v", err)
		}
		a, err := search.NormalizeSimilar(a)
		if err != nil {
			return nil, 0, err
		}
		r = x.similar(ix, a)
	default:
		return nil, 0, errf(connectors.CodeNotSupported, "the test server has no operation %s", op)
	}
	ix.n++
	r.Provider, r.SearchID = TypeID, fmt.Sprintf("st-%d", ix.n)
	b, _ := json.Marshal(r)
	return b, len(r.Results), nil
}

// words are a text's lowercase words of two letters or more.
func words(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 2 {
			out = append(out, w)
		}
	}
	return out
}

func set(ws []string) map[string]bool {
	m := map[string]bool{}
	for _, w := range ws {
		m[w] = true
	}
	return m
}

func seedKey(q string) string { return strings.Join(words(q), " ") }

func published(p string) time.Time {
	t, _ := search.Date("published", p)
	return t
}

// filtered reports whether a page with this address, date, kind and
// language passes the search's filters.
func filtered(a search.Args, now time.Time, address, date, category, lang string) bool {
	at := published(date)
	since, _ := search.Date("since", a.Since)
	if r := search.Since(a.Recency, now); r.After(since) {
		since = r
	}
	until, _ := search.Date("until", a.Until)
	if (!since.IsZero() && (at.IsZero() || at.Before(since))) || (!until.IsZero() && (at.IsZero() || !at.Before(until))) {
		return false
	}
	if a.Category != "" && category != a.Category {
		return false
	}
	if a.Lang != "" && lang != "" && !strings.EqualFold(lang, a.Lang) {
		return false
	}
	if len(a.Sites) > 0 {
		in := false
		for _, s := range a.Sites {
			in = in || search.OnSite(address, s)
		}
		if !in {
			return false
		}
	}
	for _, s := range a.ExcludeSites {
		if search.OnSite(address, s) {
			return false
		}
	}
	return true
}

// sentences cuts a text into sentences.
func sentences(text string) []string {
	var out []string
	for _, s := range strings.SplitAfter(text, ". ") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utfStart(s[n]) {
		n--
	}
	return s[:n]
}

func utfStart(b byte) bool { return b&0xC0 != 0x80 }

func (x *session) result(p Page, query map[string]bool, contents string, score float64) search.Result {
	var hl []string
	for _, s := range sentences(p.Text) {
		for _, w := range words(s) {
			if query[w] {
				hl = append(hl, s)
				break
			}
		}
	}
	snippet := clip(p.Text, 160)
	if len(hl) > 0 {
		snippet = clip(hl[0], 160)
	}
	r := search.Result{URL: p.URL, Title: p.Title, Snippet: snippet, Published: p.Published, Author: p.Author, Site: search.SiteOf(p.URL), Score: score}
	switch contents {
	case search.ContentsHighlights:
		if len(hl) > 3 {
			hl = hl[:3]
		}
		if len(hl) == 0 {
			hl = []string{snippet}
		}
		r.Highlights = hl
	case search.ContentsText:
		r.Text = clip(p.Text, search.MaxText)
	}
	return r
}

type scored struct {
	p     Page
	score float64
}

func best(list []scored, limit int) []scored {
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	if len(list) > limit {
		list = list[:limit]
	}
	return list
}

func (x *session) search(ix *index, a search.Args) search.Results {
	now := x.s.now()
	q := words(a.Query)
	qs := set(q)
	r := search.Results{Results: []search.Result{}}
	if seeded, ok := ix.seeds[seedKey(a.Query)]; ok {
		for _, s := range seeded {
			if len(r.Results) == a.Limit {
				break
			}
			if filtered(a, now, s.URL, s.Published, a.Category, a.Lang) {
				r.Results = append(r.Results, s)
			}
		}
		return r
	}
	var hits []scored
	for _, p := range x.pages(ix) {
		if !filtered(a, now, p.URL, p.Published, p.Category, p.Lang) {
			continue
		}
		title, body := set(words(p.Title)), set(words(p.Text))
		matched, inTitle := 0, 0
		for w := range qs {
			if title[w] || body[w] {
				matched++
			}
			if title[w] {
				inTitle++
			}
		}
		// Every word of a short query, most of a long one.
		if matched == 0 || matched*3 < len(qs)*2 {
			continue
		}
		score := (float64(matched) + 0.5*float64(inTitle)) / (1.5 * float64(len(qs)))
		hits = append(hits, scored{p, float64(int(score*100+0.5)) / 100})
	}
	for _, h := range best(hits, a.Limit) {
		r.Results = append(r.Results, x.result(h.p, qs, a.Contents, h.score))
	}
	return r
}

// similar gives pages sharing the most words with the page, on other
// sites; nothing for a page the index does not hold.
func (x *session) similar(ix *index, a search.SimilarArgs) search.Results {
	r := search.Results{Results: []search.Result{}}
	pages := x.pages(ix)
	var of *Page
	for i := range pages {
		if strings.TrimRight(pages[i].URL, "/") == strings.TrimRight(a.URL, "/") {
			of = &pages[i]
		}
	}
	if of == nil {
		r.Notices = []string{"the test server's index has no page " + a.URL}
		return r
	}
	mine := set(words(of.Title + " " + of.Text))
	site := search.SiteOf(of.URL)
	var hits []scored
	for _, p := range pages {
		if search.SiteOf(p.URL) == site {
			continue
		}
		theirs := set(words(p.Title + " " + p.Text))
		shared := 0
		for w := range theirs {
			if mine[w] {
				shared++
			}
		}
		if shared < 4 {
			continue
		}
		score := float64(shared) / float64(len(mine)+len(theirs)-shared)
		hits = append(hits, scored{p, float64(int(score*100+0.5)) / 100})
	}
	for _, h := range best(hits, a.Limit) {
		r.Results = append(r.Results, x.result(h.p, mine, search.ContentsNone, h.score))
	}
	return r
}

func (x *session) control(ix *index, op string, args json.RawMessage) (json.RawMessage, error) {
	ok := json.RawMessage(`{"ok":true}`)
	switch op {
	case "check":
		return ok, nil
	case "seed":
		var in struct {
			Query   string          `json:"query"`
			Results []search.Result `json:"results"`
		}
		if err := json.Unmarshal(args, &in); err != nil || seedKey(in.Query) == "" {
			return nil, errf(connectors.CodeInvalid, "seed needs a query and its results")
		}
		for i, r := range in.Results {
			if r.URL == "" || r.Title == "" {
				return nil, errf(connectors.CodeInvalid, "result %d needs a url and a title", i)
			}
			if r.Site == "" {
				in.Results[i].Site = search.SiteOf(r.URL)
			}
		}
		if in.Results == nil {
			in.Results = []search.Result{}
		}
		ix.seeds[seedKey(in.Query)] = in.Results
		return ok, nil
	case "add":
		var p Page
		if err := json.Unmarshal(args, &p); err != nil || p.URL == "" || p.Title == "" || p.Text == "" {
			return nil, errf(connectors.CodeInvalid, "add needs a url, a title and a text")
		}
		if search.SiteOf(p.URL) == "" {
			return nil, errf(connectors.CodeInvalid, "%q is not a page's address", p.URL)
		}
		if p.Published != "" {
			if _, err := search.Date("published", p.Published); err != nil {
				return nil, err
			}
		}
		if p.Category != "" && !contains(search.Categories, p.Category) {
			return nil, errf(connectors.CodeInvalid, "%q is not a category", p.Category)
		}
		if p.Lang == "" {
			p.Lang = "en"
		}
		for i := range ix.added {
			if ix.added[i].URL == p.URL {
				ix.added[i] = p
				return ok, nil
			}
		}
		ix.added = append(ix.added, p)
		return ok, nil
	case "fail":
		var in struct {
			Operation, Kind string
			Times           int
		}
		_ = json.Unmarshal(args, &in)
		if in.Operation != "search" && in.Operation != "similar" {
			return nil, errf(connectors.CodeInvalid, "fail needs the operation search or similar")
		}
		if in.Kind == "" {
			in.Kind = connectors.CodeUnavailable
		}
		ix.faults[in.Operation] = &fault{kind: in.Kind, times: max(in.Times, 1)}
		return ok, nil
	case "slow":
		var in struct{ Ms int64 }
		_ = json.Unmarshal(args, &in)
		ix.slow = min(time.Duration(max(in.Ms, 0))*time.Millisecond, MaxSlow)
		return ok, nil
	case "clear":
		*ix = *fresh()
		return ok, nil
	case "state":
		type f struct {
			Operation string `json:"operation"`
			Times     int    `json:"times"`
			Kind      string `json:"kind"`
		}
		out := struct {
			Pages  int      `json:"pages"`
			Added  []Page   `json:"added"`
			Seeds  []string `json:"seeds"`
			Calls  []Call   `json:"calls"`
			Faults []f      `json:"faults"`
			SlowMs int64    `json:"slowMs"`
		}{Pages: len(x.pages(ix)), Added: append([]Page{}, ix.added...), Seeds: []string{}, Calls: append([]Call{}, ix.calls...), Faults: []f{}, SlowMs: ix.slow.Milliseconds()}
		for q := range ix.seeds {
			out.Seeds = append(out.Seeds, q)
		}
		sort.Strings(out.Seeds)
		for o, ft := range ix.faults {
			out.Faults = append(out.Faults, f{Operation: o, Times: ft.times, Kind: ft.kind})
		}
		sort.Slice(out.Faults, func(i, j int) bool { return out.Faults[i].Operation < out.Faults[j].Operation })
		return json.Marshal(out)
	}
	return nil, errf(connectors.CodeNotSupported, "the test server's control has no operation %s", op)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Seed makes search answer a query of an index of a tenant with these
// results, as the seed control operation does, for Go tests.
func (s *Server) Seed(tenant uint64, index, query string, results []search.Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range results {
		if r.Site == "" {
			results[i].Site = search.SiteOf(r.URL)
		}
	}
	s.index(tenant, index).seeds[seedKey(query)] = results
}

// Calls gives the web.search calls an index of a tenant answered, for Go
// tests.
func (s *Server) Calls(tenant uint64, index string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.index(tenant, index).calls...)
}
