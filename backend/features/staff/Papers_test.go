package staff

import (
	"fmt"
	"strings"
	"testing"
)

func TestPapers(t *testing.T) {
	people := []Reader{
		{ID: "ana", Team: "design", Starts: "2026-01-05"},
		{ID: "ben", Team: "sales", Starts: "2027-01-10"},
		{ID: "cleo", Team: "design", Created: "2027-01-20T08:00:00Z"},
		{ID: "dan", Team: "design", Left: "2027-01-01"},
		{ID: "eve", Starts: "2027-03-01"},
	}
	papers := []Paper{{ID: "all", Within: 14}, {ID: "design", Teams: []string{"design"}, Within: 7}, {ID: "old", Archived: true}, {ID: "draft"}}
	editions := []Edition{
		{ID: "all-1", Paper: "all", Number: 1, AskAgain: true, AskedAt: "2027-01-02T10:00:00Z"},
		{ID: "all-2", Paper: "all", Number: 2, AskedAt: "2027-01-15T10:00:00Z"}, // a small change
		{ID: "design-1", Paper: "design", Number: 1, AskedAt: "2027-01-02T10:00:00Z"},
		{ID: "old-1", Paper: "old", Number: 1, AskAgain: true, AskedAt: "2027-01-02T10:00:00Z"},
	}
	confirms := []Confirm{{ID: "c1", Paper: "all", Number: 1, Person: "ana", At: "2027-01-03T09:00:00Z"}, {ID: "c2", Paper: "design", Number: 1, Person: "cleo", By: "9"}}
	says := func(today string) string {
		var out []string
		for _, a := range Papers(people, papers, editions, confirms, today) {
			out = append(out, fmt.Sprintf("%s/%s %s %s", a.Paper, a.Person, a.State, a.Due))
		}
		return strings.Join(out, "\n")
	}
	want := `all/ana confirmed 2027-01-16
all/ben late 2027-01-24
all/cleo due 2027-02-03
all/eve soon 2027-03-15
design/ana late 2027-01-09
design/cleo confirmed 2027-01-27`
	if got := says("2027-01-25"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// An edition that asks again asks those who confirmed the one before
	editions = append(editions, Edition{ID: "all-3", Paper: "all", Number: 3, AskAgain: true, AskedAt: "2027-01-25T10:00:00Z"})
	if got := says("2027-01-25"); !strings.HasPrefix(got, "all/ana due 2027-02-08\nall/ben due 2027-02-08") {
		t.Errorf("after a new version:\n%s", got)
	}
	if got := Papers(nil, nil, nil, nil, "2027-01-25"); got == nil || len(got) != 0 {
		t.Errorf("nobody and nothing: %v", got)
	}
}
