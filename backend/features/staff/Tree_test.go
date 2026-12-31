package staff

import (
	"fmt"
	"strings"
	"testing"
)

const today = "2026-12-31"

func chart(people ...Person) string {
	var out []string
	for _, p := range Tree(people, today) {
		out = append(out, fmt.Sprintf("%s:%s/%d/%d/%s", p.ID, p.Boss, p.Level, p.Below, p.Approver.User))
	}
	return strings.Join(out, " ")
}

func TestTree(t *testing.T) {
	ana := Person{ID: "ana", Name: "Ana", User: "1"}
	bo := Person{ID: "bo", Name: "Bo", User: "2", Manager: "ana"}
	cy := Person{ID: "cy", Name: "Cy", User: "3", Manager: "bo"}
	dee := Person{ID: "dee", Name: "Dee", Manager: "bo"} // no sign-in
	eli := Person{ID: "eli", Name: "Eli", User: "5", Manager: "dee"}
	left := bo
	left.Left = "2026-12-30"
	last := bo
	last.Left = today // still here on the last day
	loopA, loopB := ana, bo
	loopA.Manager = "bo"
	for name, c := range map[string]struct {
		people []Person
		want   string
	}{
		"a chain, one without a sign-in":      {[]Person{eli, dee, cy, bo, ana}, "ana:/0/4/ bo:ana/1/3/1 cy:bo/2/0/2 dee:bo/2/1/2 eli:dee/3/0/2"},
		"a manager who left":                  {[]Person{ana, left, cy, dee}, "ana:/0/2/ cy:ana/1/0/1 dee:ana/1/0/1 bo:ana/0/0/1"},
		"a manager on their last day":         {[]Person{ana, last, cy}, "ana:/0/2/ bo:ana/1/1/1 cy:bo/2/0/2"},
		"a manager who is not there any more": {[]Person{cy}, "cy:/0/0/"},
		"a circle is cut, and nobody lost":    {[]Person{loopA, loopB, cy}, "ana:/0/2/ bo:ana/1/1/1 cy:bo/2/0/2"},
		"nobody":                              {nil, ""},
	} {
		if got := chart(c.people...); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
	// Two records of one person: they do not approve their own
	if got := chart(ana, Person{ID: "ana2", Name: "Ana again", User: "1", Manager: "ana"}); got != "ana:/0/1/ ana2:ana/1/0/" {
		t.Error(got)
	}
}

func TestRefuse(t *testing.T) {
	people := []Person{{ID: "ana", Name: "Ana"}, {ID: "bo", Name: "Bo", Manager: "ana"}, {ID: "cy", Name: "Cy", Manager: "bo"}}
	for _, c := range [][3]string{
		{"ana", "", ""}, {"cy", "ana", ""}, {"new", "cy", ""},
		{"ana", "ana", "nobody is their own manager"},
		{"ana", "zed", "this manager is not in the directory"},
		{"ana", "cy", "Cy reports to Ana, so cannot be their manager too"},
	} {
		if got := Refuse(people, c[0], c[1]); got != c[2] {
			t.Errorf("%s under %s: %q", c[0], c[1], got)
		}
	}
}
