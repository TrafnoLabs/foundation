package web

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/web/social"
	"github.com/SgtFlame/foundation/backend/features/web/webtest"
)

// The two nodes over real pages of the Web test site: the company's
// profiles from its structured data and footer, and each leader's from
// their own line of the about page (forge 099-086).
func TestProfiles(t *testing.T) {
	_, srv, d := testFetcher(t)
	r, e := ReadPage(t.Context(), d, 1, srv.URL+"/about")
	if e != nil {
		t.Fatal(e)
	}
	reg := extensions.NewRegistry()
	reg.Declare(cognition.Nodes)
	contributeSocial(reg)
	find := func(id, name string) map[string]string {
		t.Helper()
		for _, n := range cognition.Nodes.All(reg) {
			if n.ID != id {
				continue
			}
			out, _, err := n.Run(nil, cognition.Values{"page": asValue(r), "name": name})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(out["profiles"])
			var got map[string]social.Found
			_ = json.Unmarshal(b, &got)
			urls := map[string]string{}
			for f, p := range got {
				urls[f] = p.URL
				if p.From != r.FinalURL {
					t.Errorf("%s was found on %q", f, p.From)
				}
			}
			return urls
		}
		t.Fatalf("no node %s", id)
		return nil
	}
	same := func(what string, got, want map[string]string) {
		t.Helper()
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Errorf("%s: %s, want %s", what, a, b)
		}
	}
	same("the company", find(CompanyProfilesID, webtest.Company), webtest.Profiles)
	for name, want := range webtest.People {
		same(name, find(PersonProfilesID, name), want)
	}
	same("nobody", find(PersonProfilesID, "Sam Ortiz"), map[string]string{})
}
