package recordsnodes

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/records/data"
)

// FindPeopleID is the Find people node (forge 26l-3d).
const FindPeopleID = "records.findPeople"

// contributeFindPeople registers Find people: a tenant's members found by
// a name, as a person names them in a chat ("Is Mei around?").
func contributeFindPeople(reg *extensions.Registry, deps func() data.Deps) {
	node(reg, 655, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: FindPeopleID}, Title: "Find people", Category: "People",
		Description: "Finds the tenant's people by a name as someone would say it (Mei, mei.chen, Chen, Mei Chen), for a tool that needs a user id from a name: the matches, best first (a whole name, then a name's start, then any part), each with its id (text), display name and username. Only people of the run's own tenant are found, and only for a principal of that tenant (a person, an agent, an app or the service); a guest of the tenant is marked. Nothing is found for an empty name, unless Everyone is set, which gives all of them by name.",
		Example:     "Find people named \"Mei\", then the People app's availability for the first match's id",
		Tags:        []string{"people", "users", "members", "name", "lookup", "directory", "who"},
		Pins: cognition.Pins{
			In: []cognition.Pin{cognition.DataPin("name", "Name", "string", "A first name, last name, full name or username"),
				{ID: "limit", Name: "Limit", Type: "number", Optional: true, Description: "The most matches (5 when left out, at most 25; not for Everyone)"},
				{ID: "everyone", Name: "Everyone", Type: "bool", Optional: true, Description: "All of the tenant's people by name, whatever the name, such as to fill a directory"}},
			Out: []cognition.Pin{cognition.DataPin("people", "People", "json", "[{id, name, username, guest}], best first"),
				cognition.DataPin("count", "Count", "number", "How many were found")},
		},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			name, _ := cognition.Get[string](in, "name")
			limit := 5
			if n, err := cognition.Get[float64](in, "limit"); err == nil && n > 0 {
				limit = min(int(n), 25)
			}
			var members []data.Member
			if p := x.ServiceArgs.Principal; mayList(p) {
				if d := deps(); d.Members != nil {
					members = d.Members(p.TenantID)
				}
			}
			found := FindPeople(members, name, limit)
			if all, _ := cognition.Get[bool](in, "everyone"); all {
				found = append([]data.Member(nil), members...)
				sort.SliceStable(found, func(i, j int) bool { return fold(displayName(found[i])) < fold(displayName(found[j])) })
			}
			out := make([]any, len(found))
			for i, m := range found {
				out[i] = map[string]any{"id": strconv.FormatUint(m.ID, 10), "name": displayName(m), "username": m.Username, "guest": m.Guest}
			}
			return cognition.Values{"people": out, "count": len(out)}, "", nil
		},
	})
}

// mayList tells whether a principal may look its tenant's people up.
func mayList(p features.Principal) bool {
	switch p.Kind {
	case features.PrincipalUser, features.PrincipalAgent, features.PrincipalApp, features.PrincipalService:
		return p.TenantID != 0
	}
	return false
}

func displayName(m data.Member) string {
	if m.DisplayName != "" {
		return m.DisplayName
	}
	return m.Username
}

// FindPeople ranks members against a name: a whole name or username
// first, then one whose word starts with it, then one holding it; ties
// by name.
func FindPeople(members []data.Member, name string, limit int) []data.Member {
	q := fold(name)
	if q == "" {
		return nil
	}
	type hit struct {
		m     data.Member
		score int
	}
	var hits []hit
	for _, m := range members {
		full, user := fold(displayName(m)), fold(m.Username)
		score := -1
		switch {
		case full == q || user == q:
			score = 0
		case startsWord(full, q) || startsWord(user, q):
			score = 1
		case strings.Contains(full, q) || strings.Contains(user, q):
			score = 2
		}
		if score >= 0 {
			hits = append(hits, hit{m, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score < hits[j].score
		}
		return fold(displayName(hits[i].m)) < fold(displayName(hits[j].m))
	})
	var out []data.Member
	for _, h := range hits {
		if len(out) == limit {
			break
		}
		out = append(out, h.m)
	}
	return out
}

// fold is a name lower-cased with its separators as single spaces.
func fold(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "@"))), func(r rune) bool {
		return unicode.IsSpace(r) || r == '.' || r == '_' || r == '-'
	}), " ")
}

func startsWord(s, q string) bool {
	if strings.HasPrefix(s, q) {
		return true
	}
	return strings.Contains(s, " "+q)
}
