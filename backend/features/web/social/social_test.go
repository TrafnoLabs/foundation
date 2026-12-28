package social

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/web/read"
)

func TestRecognize(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.linkedin.com/company/northwind-robotics/about/": "linkedinUrl https://www.linkedin.com/company/northwind-robotics",
		"https://uk.linkedin.com/in/ada-byron?trk=x":                 "linkedinUrl https://www.linkedin.com/in/ada-byron",
		"https://www.linkedin.com/shareArticle?mini=true&url=x":      "",
		"https://twitter.com/northwind":                              "xUrl https://x.com/northwind",
		"https://x.com/@northwind/status/123":                        "xUrl https://x.com/northwind",
		"https://twitter.com/intent/tweet?text=x":                    "",
		"https://x.com/share?url=x":                                  "",
		"https://github.com/northwind/fleet-sdk/blob/main/README.md": "githubUrl https://github.com/northwind",
		"https://github.com/orgs/northwind/repositories":             "githubUrl https://github.com/northwind",
		"https://github.com/features/actions":                        "",
		"https://gist.github.com/ada/1":                              "",
		"https://news.ycombinator.com/user?id=ada_b":                 "hackerNewsUrl https://news.ycombinator.com/user?id=ada_b",
		"https://news.ycombinator.com/item?id=123":                   "",
		"https://bsky.app/profile/northwind.example":                 "blueskyUrl https://bsky.app/profile/northwind.example",
		"https://hachyderm.io/@ada":                                  "mastodonUrl https://hachyderm.io/@ada",
		"https://medium.com/@ada":                                    "",
		"https://ada.substack.com/@ada":                              "",
		"https://m.facebook.com/northwind":                           "facebookUrl https://www.facebook.com/northwind",
		"https://www.facebook.com/sharer/sharer.php?u=x":             "",
		"https://www.facebook.com/profile.php?id=1000":               "facebookUrl https://www.facebook.com/profile.php?id=1000",
		"https://www.instagram.com/northwind/":                       "instagramUrl https://www.instagram.com/northwind",
		"https://www.instagram.com/p/Cxyz/":                          "",
		"https://www.youtube.com/@Northwind/videos":                  "youtubeUrl https://www.youtube.com/@Northwind",
		"https://www.youtube.com/watch?v=abc":                        "",
		"https://youtu.be/abc":                                       "",
		"https://www.tiktok.com/@northwind":                          "tiktokUrl https://www.tiktok.com/@northwind",
		"https://user:pw@github.com/northwind":                       "",
		"javascript:alert(1)":                                        "",
		"https://x.com.evil.example/northwind":                       "",
		"https://github.com/north%22%3E%3Cwind":                      "",
	} {
		p, ok := Recognize(in)
		got := ""
		if ok {
			got = p.Field + " " + p.URL
		}
		if got != want {
			t.Errorf("%s gave %q, want %q", in, got, want)
		}
	}
}

func TestCompany(t *testing.T) {
	links := []read.Link{
		{URL: "https://www.linkedin.com/in/ada", Text: "LinkedIn", Area: "footer"},                    // a person's
		{URL: "https://github.com/gohugoio/hugo", Text: "Built with Hugo", Area: "footer"},            // the site's maker
		{URL: "https://github.com/themer/theme", Text: "Theme on GitHub", Area: "footer"},             // the theme's
		{URL: "https://x.com/bigcustomer", Text: "Big Customer on X", Area: "main"},                   // a customer's
		{URL: "https://www.instagram.com/acme.widgets", Text: "our workshop", Area: "main"},           // fits
		{URL: "https://twitter.com/getacme", Text: "Follow us on X", Area: "footer"},                  // fits
		{URL: "https://www.youtube.com/channel/UCabc123", Text: "", Area: "footer"},                   // an icon
		{URL: "https://www.facebook.com/wearewidgets", Text: "Acme Widgets Facebook", Area: "header"}, // called by the network
	}
	ld := []json.RawMessage{
		json.RawMessage(`{"@type":"Organization","name":"Big Customer","url":"https://big.example","sameAs":["https://github.com/bigcustomer"]}`),
		json.RawMessage(`{"@type":["Organization","Corporation"],"name":"Acme Widgets, Inc.","sameAs":"https://github.com/aw-eng"}`),
	}
	got := Company("https://acme.example/", "Acme Widgets, Inc.", "acme.example", links, ld, nil)
	want := map[string]string{"githubUrl": "https://github.com/aw-eng", "instagramUrl": "https://www.instagram.com/acme.widgets", "xUrl": "https://x.com/getacme",
		"youtubeUrl": "https://www.youtube.com/channel/UCabc123", "facebookUrl": "https://www.facebook.com/wearewidgets"}
	check(t, got, want)

	// A later page's surer finding replaces a less sure one, never the other way
	next := Company("https://acme.example/about", "Acme Widgets, Inc.", "acme.example", []read.Link{
		{URL: "https://www.youtube.com/@acmewidgets", Area: "footer"}, {URL: "https://github.com/acme", Area: "footer"}}, nil, got)
	want["youtubeUrl"] = "https://www.youtube.com/@acmewidgets"
	check(t, next, want)
	if next["youtubeUrl"].From != "https://acme.example/about" || next["xUrl"].From != "https://acme.example/" {
		t.Errorf("pages: %v", next)
	}
}

func TestPerson(t *testing.T) {
	links := []read.Link{
		{URL: "https://www.linkedin.com/company/acme", Near: "José Núñez, CTO", Area: "main"},      // the company's
		{URL: "https://github.com/jn", Near: "Dr. José Núñez, CTO", Area: "main"},                  // his card
		{URL: "https://x.com/other", Near: "Ana Núñez, CEO", Area: "main"},                         // somebody else's
		{URL: "https://bsky.app/profile/j.example", Text: "Jose Nunez on Bluesky", Area: "main"},   // said
		{URL: "https://www.linkedin.com/in/jose-nunez-88", Area: "main"},                           // its address holds the name
		{URL: "https://news.ycombinator.com/user?id=jn", Near: "Joséphine Núñezova", Area: "main"}, // not the whole words
	}
	check(t, Person("p", "José Núñez", links, nil), map[string]string{"githubUrl": "https://github.com/jn", "blueskyUrl": "https://bsky.app/profile/j.example", "linkedinUrl": "https://www.linkedin.com/in/jose-nunez-88"})
	check(t, Person("p", "José", links, nil), map[string]string{})
}

func check(t *testing.T, got map[string]Found, want map[string]string) {
	t.Helper()
	for f, u := range want {
		if got[f].URL != u {
			t.Errorf("%s is %q, want %q", f, got[f].URL, u)
		}
	}
	for f, g := range got {
		if want[f] == "" {
			t.Errorf("took %s %s", f, g.URL)
		}
	}
}
