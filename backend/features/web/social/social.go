// Package social recognizes the addresses of profiles on social networks,
// GitHub and Hacker News, and picks from a page's links those that are a
// company's or a person's own (forge 099-086, documentation Web.md). It is
// pure and deterministic: no address is guessed and no profile is read.
package social

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/SgtFlame/foundation/backend/features/web/read"
)

// Fields are the fields a profile is kept in, in the order people read
// them; the CRM's contacts and companies have one for each.
var Fields = []string{"linkedinUrl", "xUrl", "githubUrl", "hackerNewsUrl", "blueskyUrl", "mastodonUrl", "facebookUrl", "instagramUrl", "youtubeUrl", "tiktokUrl"}

// names are what a link to each network is called, in lower case.
var names = map[string][]string{
	"linkedinUrl": {"linkedin"}, "xUrl": {"twitter", "x"}, "githubUrl": {"github"}, "hackerNewsUrl": {"hacker news", "hackernews", "hn", "y combinator"},
	"blueskyUrl": {"bluesky", "bsky"}, "mastodonUrl": {"mastodon"}, "facebookUrl": {"facebook"}, "instagramUrl": {"instagram"}, "youtubeUrl": {"youtube"}, "tiktokUrl": {"tiktok"},
}

// Profile is one recognized address: the field it belongs in, its one
// form, the name it goes by on the network, and whether it is a page only
// a company (Company) or only a person (Person) has.
type Profile struct {
	Field   string
	URL     string
	Handle  string
	Company bool
	Person  bool
}

var handleRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,100}$`)

// reserved are first path segments that are a network's own pages, not
// somebody's profile.
var reserved = map[string]map[string]bool{
	"xUrl":      set("home", "share", "intent", "search", "hashtag", "i", "explore", "login", "signup", "about", "privacy", "tos", "settings", "compose", "messages", "notifications", "jobs"),
	"githubUrl": set("about", "features", "pricing", "marketplace", "sponsors", "topics", "collections", "trending", "search", "login", "join", "signup", "settings", "apps", "orgs", "enterprise", "security", "contact", "site", "customer-stories", "readme", "explore", "issues", "pulls", "notifications", "new", "codespaces", "copilot", "solutions", "resources", "gist"),
	"facebookUrl": set("sharer", "sharer.php", "share", "share.php", "dialog", "plugins", "tr", "login", "login.php", "help", "policies", "policy.php", "privacy", "terms", "events", "watch", "hashtag", "photo", "photo.php", "story.php",
		"permalink.php", "groups", "marketplace", "business", "ads", "legal", "l.php", "home.php"),
	"instagramUrl": set("p", "reel", "reels", "stories", "explore", "tv", "accounts", "about", "legal", "developer", "share"),
	"blueskyUrl":   set(),
	"tiktokUrl":    set(),
}

func set(s ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range s {
		m[x] = true
	}
	return m
}

// Recognize gives the profile an address is, or false: a link that shares
// a page, one post, a search or a network's own page is none. A
// repository gives its owner, and a profile's tabs the profile.
func Recognize(address string) (Profile, bool) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return Profile{}, false
	}
	host := strings.ToLower(u.Hostname())
	for _, p := range []string{"www.", "m.", "mobile."} {
		host = strings.TrimPrefix(host, p)
	}
	var seg []string
	for _, s := range strings.Split(u.Path, "/") {
		if s != "" {
			seg = append(seg, s)
		}
	}
	at := func(i int) string {
		if i < len(seg) {
			return seg[i]
		}
		return ""
	}
	first := strings.ToLower(at(0))
	plain := func(field, prefix, h string) (Profile, bool) {
		if h == "" || !handleRe.MatchString(h) || reserved[field][strings.ToLower(h)] {
			return Profile{}, false
		}
		return Profile{Field: field, URL: prefix + h, Handle: h}, true
	}
	switch {
	case host == "linkedin.com" || strings.HasSuffix(host, ".linkedin.com"):
		h := at(1)
		if h == "" || strings.ContainsAny(h, "?#<>\"' ") {
			return Profile{}, false
		}
		p := Profile{Field: "linkedinUrl", URL: "https://www.linkedin.com/" + first + "/" + url.PathEscape(h), Handle: h}
		switch first {
		case "in":
			p.Person = true
		case "company", "school", "showcase":
			p.Company = true
		default:
			return Profile{}, false
		}
		return p, true
	case host == "x.com" || host == "twitter.com":
		return plain("xUrl", "https://x.com/", strings.TrimPrefix(at(0), "@"))
	case host == "github.com":
		if first == "orgs" || first == "sponsors" {
			return plain("githubUrl", "https://github.com/", at(1))
		}
		return plain("githubUrl", "https://github.com/", at(0))
	case host == "news.ycombinator.com":
		if id := u.Query().Get("id"); first == "user" && handleRe.MatchString(id) {
			return Profile{Field: "hackerNewsUrl", URL: "https://news.ycombinator.com/user?id=" + id, Handle: id}, true
		}
	case host == "bsky.app":
		if first == "profile" {
			return plain("blueskyUrl", "https://bsky.app/profile/", at(1))
		}
	case host == "facebook.com" || host == "fb.com":
		if id := u.Query().Get("id"); first == "profile.php" && handleRe.MatchString(id) {
			return Profile{Field: "facebookUrl", URL: "https://www.facebook.com/profile.php?id=" + id, Handle: id}, true
		}
		if first == "pages" || first == "people" || first == "p" { // /pages/<name>/<id>, /p/<name-id>
			if at(1) == "" {
				return Profile{}, false
			}
			return Profile{Field: "facebookUrl", URL: "https://www.facebook.com/" + strings.Join(escaped(seg), "/"), Handle: at(1)}, true
		}
		return plain("facebookUrl", "https://www.facebook.com/", at(0))
	case host == "instagram.com":
		return plain("instagramUrl", "https://www.instagram.com/", at(0))
	case host == "youtube.com":
		switch {
		case strings.HasPrefix(at(0), "@") && handleRe.MatchString(at(0)[1:]):
			return Profile{Field: "youtubeUrl", URL: "https://www.youtube.com/" + at(0), Handle: at(0)[1:]}, true
		case (first == "channel" || first == "c" || first == "user") && handleRe.MatchString(at(1)):
			return Profile{Field: "youtubeUrl", URL: "https://www.youtube.com/" + first + "/" + at(1), Handle: at(1)}, true
		}
	case host == "tiktok.com":
		if strings.HasPrefix(at(0), "@") && handleRe.MatchString(at(0)[1:]) {
			return Profile{Field: "tiktokUrl", URL: "https://www.tiktok.com/" + at(0), Handle: at(0)[1:]}, true
		}
	case strings.HasPrefix(at(0), "@") && len(seg) == 1 && handleRe.MatchString(at(0)[1:]) && !elsewhere(host):
		// Mastodon has no one address: any server, at /@name
		return Profile{Field: "mastodonUrl", URL: "https://" + host + "/" + at(0), Handle: at(0)[1:]}, true
	}
	return Profile{}, false
}

// elsewhere are well-known sites whose profiles are at /@name too but
// which are no Mastodon server.
func elsewhere(host string) bool {
	for _, h := range []string{"medium.com", "threads.net", "threads.com", "substack.com", "dev.to", "lbry.tv", "odysee.com", "rumble.com", "npmjs.com", "flipboard.com", "t.me", "producthunt.com", "vimeo.com", "hashnode.com", "warpcast.com"} {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

func escaped(seg []string) []string {
	out := make([]string, len(seg))
	for i, s := range seg {
		out[i] = url.PathEscape(s)
	}
	return out
}

// Found is one profile found on a page: its address, the page it was
// found on, and how sure the finding is (0 is surest).
type Found struct {
	URL  string `json:"url"`
	From string `json:"from"`
	Rank int    `json:"rank"`
}

// The ranks, surest first.
const (
	rankSaid   = 0 // the page's structured data names it as the company's
	rankNamed  = 1 // in the header, menu or footer, and the name fits
	rankFramed = 2 // in the header, menu or footer
	rankText   = 3 // in the page's text, and the name fits
)

// Company picks a company's own profiles from one page of its website,
// adding to what earlier pages gave (have); a surer finding replaces one
// less sure, and the first of equals stays. The page's structured data
// (sameAs of the organization) comes first; then links in its header,
// menu or footer; a link in its text counts only when the name fits the
// company's, since pages link to customers and partners. A link in the
// footer whose name does not fit counts only when it is an icon or is
// called by the network's name, since footers name the makers of the site.
func Company(page, name, domain string, links []read.Link, jsonLD []json.RawMessage, have map[string]Found) map[string]Found {
	out := map[string]Found{}
	for k, v := range have {
		out[k] = v
	}
	put := func(p Profile, rank int) {
		if old, ok := out[p.Field]; !p.Person && (!ok || rank < old.Rank) {
			out[p.Field] = Found{URL: p.URL, From: page, Rank: rank}
		}
	}
	for _, u := range sameAs(jsonLD, name, domain) {
		if p, ok := Recognize(u); ok {
			put(p, rankSaid)
		}
	}
	for _, l := range links {
		p, ok := Recognize(l.URL)
		if !ok {
			continue
		}
		fits := resembles(p.Handle, name, domain)
		framed := l.Area == "nav" || l.Area == "header" || l.Area == "footer"
		switch {
		case framed && fits:
			put(p, rankNamed)
		case framed && called(l.Text, p.Field, name):
			put(p, rankFramed)
		case fits:
			put(p, rankText)
		}
	}
	return out
}

// Person picks a person's own profiles from a page of their company's
// website, adding to have: a link counts when what it is called or what
// stands beside it (a team page's card) holds their whole name, or when it
// is a LinkedIn profile whose address holds it.
func Person(page, name string, links []read.Link, have map[string]Found) map[string]Found {
	out := map[string]Found{}
	for k, v := range have {
		out[k] = v
	}
	words := nameWords(name)
	if len(words) < 2 { // a first name alone could be anyone
		return out
	}
	put := func(p Profile, rank int) {
		if old, ok := out[p.Field]; !p.Company && (!ok || rank < old.Rank) {
			out[p.Field] = Found{URL: p.URL, From: page, Rank: rank}
		}
	}
	for _, l := range links {
		p, ok := Recognize(l.URL)
		if !ok {
			continue
		}
		switch {
		case holds(nameWords(l.Text), words) || holds(nameWords(l.Near), words):
			put(p, rankNamed)
		case p.Person && holds(nameWords(p.Handle), words):
			put(p, rankText)
		}
	}
	return out
}

// sameAs are the addresses the page's organization says are its own.
func sameAs(objects []json.RawMessage, name, domain string) []string {
	var out []string
	for _, raw := range objects {
		var o struct {
			Type   any `json:"@type"`
			Name   any `json:"name"`
			URL    any `json:"url"`
			SameAs any `json:"sameAs"`
		}
		if json.Unmarshal(raw, &o) != nil || o.SameAs == nil || !organization(o.Type) {
			continue
		}
		// A page may name another company's organization, such as a partner
		n, _ := o.Name.(string)
		u, _ := o.URL.(string)
		if n != "" && u != "" && !resembles(n, name, domain) && hostOf(u) != "" && hostOf(u) != bare(domain) {
			continue
		}
		switch s := o.SameAs.(type) {
		case string:
			out = append(out, s)
		case []any:
			for _, e := range s {
				if x, ok := e.(string); ok {
					out = append(out, x)
				}
			}
		}
	}
	return out
}

func organization(t any) bool {
	switch x := t.(type) {
	case string:
		return x == "Organization" || x == "Corporation" || x == "LocalBusiness" || x == "NGO" || x == "EducationalOrganization"
	case []any:
		for _, e := range x {
			if organization(e) {
				return true
			}
		}
	}
	return false
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return bare(p.Hostname())
}

func bare(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.IndexAny(host, ":/"); i >= 0 {
		host = host[:i]
	}
	return strings.TrimPrefix(host, "www.")
}

// filler are the words a link to a profile has beside the network's name.
var filler = set("a", "an", "and", "at", "channel", "connect", "find", "follow", "go", "icon", "in", "join", "like", "link", "logo", "new", "on", "open", "opens", "our", "page", "profile", "see", "social", "subscribe", "tab", "the", "to", "us", "visit", "watch", "we", "window", "with")

// called says a link is called by the network's name and nothing else: an
// icon without words, "LinkedIn", "Follow us on X", "Northwind on GitHub";
// not "Built with Hugo" or "Our theme on GitHub".
func called(text, field, company string) bool {
	t := " " + strings.Join(words(text), " ") + " "
	if t == "  " {
		return true
	}
	named := false
	for _, n := range names[field] {
		if strings.Contains(t, " "+n+" ") {
			named = true
			t = strings.ReplaceAll(t, " "+n+" ", " ")
		}
	}
	own := set(words(company)...)
	for _, w := range strings.Fields(t) {
		if !filler[w] && !own[w] {
			return false
		}
	}
	return named
}

// legal are words of a company's name that its handles leave out.
var legal = set("inc", "llc", "ltd", "limited", "gmbh", "corp", "corporation", "co", "company", "plc", "ag", "sa", "bv", "ab", "oy", "srl", "the", "group", "holdings")

// resembles says a handle could be the company's: letters and digits
// alone, one holds the other's name or the name of its domain. Names of
// fewer than three letters must be the same.
func resembles(handle, name, domain string) bool {
	h := squash(handle)
	var core []string
	for _, w := range words(name) {
		if !legal[w] {
			core = append(core, w)
		}
	}
	d := bare(domain)
	if i := strings.IndexByte(d, '.'); i > 0 {
		d = d[:i]
	}
	for _, c := range []string{strings.Join(core, ""), squash(d)} {
		if c == "" || h == "" {
			continue
		}
		if h == c || (len(c) >= 4 && strings.Contains(h, c)) || (len(h) >= 4 && strings.HasPrefix(c, h)) {
			return true
		}
	}
	return false
}

// words are a text's words in lower case, accents dropped.
func words(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

func squash(s string) string { return strings.Join(words(s), "") }

// nameWords are a person's name's words, but for initials and titles.
func nameWords(s string) []string {
	var out []string
	for _, w := range words(s) {
		if len([]rune(w)) > 1 && w != "dr" && w != "mr" && w != "mrs" && w != "ms" && w != "prof" {
			out = append(out, w)
		}
	}
	return out
}

// holds says text has name's words, one after another.
func holds(text, name []string) bool {
	for i := 0; i+len(name) <= len(text); i++ {
		same := true
		for j := range name {
			if text[i+j] != name[j] {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}
