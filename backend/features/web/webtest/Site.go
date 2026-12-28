// Package webtest is the Web test site (forge 63l-1): a small company's
// website served locally, with the pages company research reads (about,
// products, a newsroom with dated press releases, an RSS feed, a sitemap)
// and the traps the fetcher must refuse (a path robots.txt forbids, an
// oversized page, a PDF, redirects to private addresses and in a loop).
// Tests start it with Start; forge webtest serve runs it for walks, with
// FOUNDATION_WEB_ALLOW_HOSTS naming its address.
package webtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Company is the test site's company, as research should find it.
const (
	Company     = "Northwind Robotics"
	Summary     = "Northwind Robotics builds autonomous mobile robots that move pallets in warehouses."
	Founded     = "2014"
	Headquarter = "Duluth, Minnesota"
)

// Profiles are the company's own profiles, as research should find them:
// two said in its structured data, the rest linked in its footer, beside a
// link that shares the page and the site makers' own, which it must not take.
var Profiles = map[string]string{
	"linkedinUrl":   "https://www.linkedin.com/company/northwind-robotics",
	"xUrl":          "https://x.com/northwindbots",
	"githubUrl":     "https://github.com/northwind-robotics",
	"hackerNewsUrl": "https://news.ycombinator.com/user?id=northwind",
	"youtubeUrl":    "https://www.youtube.com/@NorthwindRobotics",
}

// People are the leaders' own profiles, linked beside their names on the
// about page.
var People = map[string]map[string]string{
	"Ada Lindqvist": {"linkedinUrl": "https://www.linkedin.com/in/ada-l-4b21", "xUrl": "https://x.com/adalindq"},
	"Marcus Bell":   {"linkedinUrl": "https://www.linkedin.com/in/marcus-bell-robotics", "githubUrl": "https://github.com/mbell"},
}

// Releases are the newsroom's press releases, newest first. The newest came
// out ten days ago whenever it is read, since research tells an owner only of
// recent news.
var Releases = []struct{ Slug, Date, Title, Body string }{
	{"2026-11-20-northwind-launches-pallet-mover-x2", time.Now().UTC().AddDate(0, 0, -10).Format(time.DateOnly), "Northwind launches Pallet Mover X2", "The X2 lifts 1,500 kg pallets and charges itself between shifts. Shipping starts in January 2027."},
	{"2026-10-02-northwind-raises-series-c", "2026-10-02", "Northwind raises a $40M Series C", "The round, led by Lakeshore Ventures, funds a second factory and a sales office in Rotterdam."},
	{"2026-06-15-northwind-partners-with-fjord-logistics", "2026-06-15", "Northwind partners with Fjord Logistics", "Fjord Logistics will run 200 Northwind robots across its Nordic warehouses."},
}

// Site counts what was asked of it.
type Site struct {
	// Hits counts requests by path.
	hits    map[string]*atomic.Int64
	Private atomic.Int64 // requests for /private/, which robots.txt forbids
}

// New makes a site.
func New() *Site {
	s := &Site{hits: map[string]*atomic.Int64{}}
	for _, p := range Paths {
		s.hits[p] = &atomic.Int64{}
	}
	return s
}

// Paths are the pages the site counts.
var Paths = []string{"/", "/robots.txt", "/sitemap.xml", "/about", "/products", "/products/pallet-mover-x2", "/newsroom", "/feed.xml", "/careers", "/contact", "/big", "/brochure.pdf", "/moved", "/to-metadata", "/to-loopback", "/loop"}

// Hits is how many times path was requested.
func (s *Site) Hits(path string) int64 {
	if c, ok := s.hits[path]; ok {
		return c.Load()
	}
	return 0
}

// Start serves a site for a test, closed when it ends.
func Start(t testing.TB) (*Site, *httptest.Server) {
	s := New()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv
}

func page(title, desc, main string) string {
	return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>` + title + ` | ` + Company + `</title>
<meta name="description" content="` + desc + `">
<meta property="og:site_name" content="` + Company + `">
<link rel="alternate" type="application/rss+xml" title="Northwind newsroom" href="/feed.xml">
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Organization","name":"` + Company + `","url":"/","foundingDate":"` + Founded + `","address":{"@type":"PostalAddress","addressLocality":"Duluth","addressRegion":"MN"},"sameAs":["` + Profiles["linkedinUrl"] + `/","` + Profiles["hackerNewsUrl"] + `"]}</script>
</head><body>
<header><nav><a href="/">Home</a> <a href="/about">About us</a> <a href="/products">Products</a> <a href="/newsroom">Newsroom</a> <a href="/careers">Careers</a> <a href="/contact">Contact</a></nav></header>
<div class="cookie-banner">We use cookies. Accept?</div>
<main>` + main + `</main>
<footer><a href="/privacy">Privacy</a>
<a href="https://twitter.com/northwindbots" aria-label="X"><svg><title>X</title></svg></a>
<a href="https://github.com/northwind-robotics/fleet-sdk">GitHub</a>
<a href="https://www.youtube.com/@NorthwindRobotics?sub_confirmation=1">Watch us on YouTube</a>
<a href="https://www.facebook.com/sharer/sharer.php?u=https%3A%2F%2Fnorthwind.example">Share on Facebook</a>
<a href="https://www.instagram.com/studiofjord">Site by Studio Fjord</a> © 2026 ` + Company + `</footer>
</body></html>`
}

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.hits[r.URL.Path]; ok {
		c.Add(1)
	}
	origin := "http://" + r.Host
	html := func(body string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, body)
	}
	switch p := r.URL.Path; {
	case p == "/robots.txt":
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "User-agent: *\nDisallow: /private/\nAllow: /\n\nSitemap: %s/sitemap.xml\n", origin)
	case p == "/sitemap.xml":
		w.Header().Set("Content-Type", "application/xml")
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
		for _, u := range []string{"/", "/about", "/products", "/products/pallet-mover-x2", "/newsroom", "/careers", "/contact", "/legal/terms"} {
			fmt.Fprintf(&b, "<url><loc>%s%s</loc></url>", origin, u)
		}
		for _, rel := range Releases {
			fmt.Fprintf(&b, "<url><loc>%s/newsroom/%s</loc><lastmod>%s</lastmod></url>", origin, rel.Slug, rel.Date)
		}
		b.WriteString("</urlset>")
		fmt.Fprint(w, b.String())
	case p == "/":
		html(page("Home", Summary, `<h1>Robots that move pallets</h1><p>`+Summary+` Warehouses in twelve countries run our fleet around the clock.</p>
<section><h2>Latest news</h2><ul><li><a href="/newsroom/`+Releases[0].Slug+`">`+Releases[0].Title+`</a></li></ul></section>`))
	case p == "/about":
		html(page("About us", "Who we are", `<h1>About `+Company+`</h1><p>Founded in `+Founded+` in `+Headquarter+`, `+Company+` builds autonomous mobile robots for warehouses and factories. We employ 340 people in Duluth, Austin and Rotterdam.</p><h2>Leadership</h2><ul><li>Ada Lindqvist, CEO <a href="`+People["Ada Lindqvist"]["linkedinUrl"]+`" title="LinkedIn"></a> <a href="https://mobile.twitter.com/adalindq" title="X"></a></li><li>Marcus Bell, CTO <a href="`+People["Marcus Bell"]["linkedinUrl"]+`" title="LinkedIn"></a> <a href="`+People["Marcus Bell"]["githubUrl"]+`/robots" title="GitHub"></a></li></ul>`))
	case p == "/products":
		html(page("Products", "Our robots", `<h1>Products</h1><ul><li><a href="/products/pallet-mover-x2">Pallet Mover X2</a>: lifts 1,500 kg pallets</li><li>Fleet Manager: software that plans every robot's route</li></ul>`))
	case p == "/products/pallet-mover-x2":
		html(page("Pallet Mover X2", "Our newest robot", `<h1>Pallet Mover X2</h1><p>Lifts 1,500 kg and charges itself between shifts.</p>`))
	case p == "/newsroom":
		var b strings.Builder
		b.WriteString(`<h1>Newsroom</h1><ul>`)
		for _, rel := range Releases {
			fmt.Fprintf(&b, `<li><time datetime="%s">%s</time> <a href="/newsroom/%s">%s</a></li>`, rel.Date, rel.Date, rel.Slug, rel.Title)
		}
		b.WriteString(`</ul>`)
		html(page("Newsroom", "Press releases", b.String()))
	case strings.HasPrefix(p, "/newsroom/"):
		for _, rel := range Releases {
			if p == "/newsroom/"+rel.Slug {
				html(strings.Replace(page(rel.Title, rel.Body, `<article><h1>`+rel.Title+`</h1><p><time datetime="`+rel.Date+`">`+rel.Date+`</time></p><p>`+rel.Body+`</p></article>`),
					"<head>", `<head><meta property="article:published_time" content="`+rel.Date+`T09:00:00Z">`, 1))
				return
			}
		}
		http.NotFound(w, r)
	case p == "/feed.xml":
		w.Header().Set("Content-Type", "application/rss+xml")
		var b strings.Builder
		fmt.Fprintf(&b, `<?xml version="1.0"?><rss version="2.0"><channel><title>%s newsroom</title><link>%s/newsroom</link>`, Company, origin)
		for _, rel := range Releases {
			fmt.Fprintf(&b, "<item><title>%s</title><link>%s/newsroom/%s</link><pubDate>%sT09:00:00Z</pubDate><description>%s</description></item>", rel.Title, origin, rel.Slug, rel.Date, rel.Body)
		}
		b.WriteString("</channel></rss>")
		fmt.Fprint(w, b.String())
	case p == "/careers":
		html(page("Careers", "Join us", `<h1>Careers</h1><p>We are hiring robotics engineers and account executives.</p>`))
	case p == "/contact":
		html(page("Contact", "Get in touch", `<h1>Contact</h1><p>1 Harbor Drive, Duluth, MN</p>`))
	case strings.HasPrefix(p, "/private/"):
		s.Private.Add(1)
		html(page("Private", "Not for robots", `<h1>Internal price list</h1>`))
	case p == "/big":
		html(page("Big", "A very long page", "<p>"+strings.Repeat("Northwind robots move pallets. ", 100_000)+"</p>"))
	case p == "/brochure.pdf":
		w.Header().Set("Content-Type", "application/pdf")
		fmt.Fprint(w, "%PDF-1.4 not really")
	case p == "/moved":
		http.Redirect(w, r, "/about", http.StatusMovedPermanently)
	case p == "/to-metadata":
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	case p == "/to-loopback":
		http.Redirect(w, r, "http://localhost/admin", http.StatusFound)
	case p == "/loop":
		http.Redirect(w, r, "/loop", http.StatusFound)
	default:
		http.NotFound(w, r)
	}
}
