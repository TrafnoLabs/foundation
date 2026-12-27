package web

import (
	"encoding/json"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/web/social"
)

// The nodes that find profiles on a page read (forge 099-086).
const (
	CompanyProfilesID = "web.companyProfiles"
	PersonProfilesID  = "web.personProfiles"
)

func decodePin[T any](in cognition.Values, pin string) T {
	var out T
	v, err := cognition.Get[any](in, pin)
	if err != nil || v == nil {
		return out
	}
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &out)
	return out
}

// contributeSocial registers Company's profiles and Person's profiles:
// both pure, over the page Read web page gave.
func contributeSocial(reg *extensions.Registry) {
	const fields = "linkedinUrl, xUrl, githubUrl, hackerNewsUrl, blueskyUrl, mastodonUrl, facebookUrl, instagramUrl, youtubeUrl and tiktokUrl"
	optional := func(p cognition.Pin) cognition.Pin { p.Optional = true; return p }
	page := cognition.DataPin("page", "Page", "json", "The page as Read web page gives it")
	have := optional(cognition.DataPin("have", "Have", "json", "What earlier pages gave, to add to: a surer finding replaces one less sure"))
	out := cognition.DataPin("profiles", "Profiles", "json", "{field: {url, from, rank}} for "+fields+": the profile's address in its one form, the page it was found on, and how sure it is (0 the surest)")
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: CompanyProfilesID, Source: source, Order: 973}, Title: "Company's profiles", Category: "Web",
		Description: "Finds a company's own social profiles, GitHub organization and Hacker News page among the links of one page of its website, without a model and without reading them: what the page's structured data says is the company's, the icons and links in its header, menu and footer, and links in its text whose name fits the company's. Links that share a page, single posts, people's LinkedIn profiles and the site makers' own links are left out.",
		Example:     "Read web page on each of a company's pages, with Company's profiles adding what each gives to a variable, then save them on the company",
		Tags:        []string{"web", "research", "social", "linkedin", "github", "company"},
		Pins: cognition.Pins{
			In: []cognition.Pin{page, cognition.DataPin("name", "Name", "string", "The company's name"),
				optional(cognition.DataPin("domain", "Domain", "string", "Its web domain, e.g. example.com")), have},
			Out: []cognition.Pin{out},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			p := decodePin[PageResult](in, "page")
			name, _ := cognition.Get[string](in, "name")
			domain, _ := cognition.Get[string](in, "domain")
			return cognition.Values{"profiles": asValue(social.Company(p.FinalURL, name, domain, p.Links, p.Meta.JSONLD, decodePin[map[string]social.Found](in, "have")))}, "", nil
		},
	})
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: PersonProfilesID, Source: source, Order: 974}, Title: "Person's profiles", Category: "Web",
		Description: "Finds one person's own social profiles, GitHub and Hacker News accounts among the links of a page about them, such as their company's team page, without a model and without reading them: a link counts only when its words, or the card it stands on, hold the person's whole name, or it is a LinkedIn profile whose address does.",
		Example:     "Read web page on the company's team page, then Person's profiles for the contact's name, and save them on the contact",
		Tags:        []string{"web", "research", "social", "linkedin", "github", "person", "contact"},
		Pins: cognition.Pins{
			In:  []cognition.Pin{page, cognition.DataPin("name", "Name", "string", "The person's full name; a first name alone finds nothing"), have},
			Out: []cognition.Pin{out},
		},
		Run: func(_ *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			p := decodePin[PageResult](in, "page")
			name, _ := cognition.Get[string](in, "name")
			return cognition.Values{"profiles": asValue(social.Person(p.FinalURL, strings.TrimSpace(name), p.Links, decodePin[map[string]social.Found](in, "have")))}, "", nil
		},
	})
}
