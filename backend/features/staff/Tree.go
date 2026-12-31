// Package staff holds what the Staff app works out in Go (forge 65): who
// reports to whom and who approves (Tree). It reads and writes nothing.
package staff

import (
	"sort"
	"strings"
)

// Person is a record of the directory, as records.query gives it.
type Person struct {
	ID      string `json:"_id"`
	Name    string `json:"name"`
	User    string `json:"user"`
	Manager string `json:"manager"`
	Left    string `json:"left"` // the last day, 2026-12-31; empty while they are here
}

// Gone tells whether the person's last day is before today.
func (p Person) Gone(today string) bool { return p.Left != "" && p.Left < today }

// Approver is who decides what somebody asks for. An empty User is the
// staff administrators.
type Approver struct {
	Person string `json:"person"`
	User   string `json:"user"`
	Name   string `json:"name"`
}

// Place is a person's place in the organisation.
type Place struct {
	ID       string   `json:"id"`
	Boss     string   `json:"boss"`    // the nearest manager who is still here
	Level    int      `json:"level"`   // 0 for somebody with no boss
	Chain    []string `json:"chain"`   // the boss, their boss and so on
	Reports  []string `json:"reports"` // who reports to them, by name
	Below    int      `json:"below"`   // everybody under them
	Gone     bool     `json:"gone"`
	Approver Approver `json:"approver"`
}

// Tree works out everybody's place, in the order an organisation chart is
// read: each person before those who report to them, by name. Somebody whose
// manager left reports to that manager's manager. A circle, which two changes
// at one moment could make, is cut at the first of it by name.
func Tree(people []Person, today string) []Place {
	byID := make(map[string]Person, len(people))
	order := append([]Person(nil), people...)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := strings.ToLower(order[i].Name), strings.ToLower(order[j].Name)
		return a < b || a == b && order[i].ID < order[j].ID
	})
	for _, p := range order {
		byID[p.ID] = p
	}
	// The nearest manager who is here, whatever circles there are
	boss := make(map[string]string, len(people))
	for _, p := range order {
		seen := map[string]bool{p.ID: true}
		for m := p.Manager; m != "" && !seen[m]; m = byID[m].Manager {
			seen[m] = true
			if b, ok := byID[m]; ok && !b.Gone(today) {
				boss[p.ID] = m
				break
			}
		}
	}
	for _, p := range order { // cut circles
		seen := map[string]bool{p.ID: true}
		for m := boss[p.ID]; m != ""; m = boss[m] {
			if m == p.ID {
				delete(boss, p.ID)
				break
			}
			if seen[m] {
				break
			}
			seen[m] = true
		}
	}
	under := map[string][]string{}
	for _, p := range order {
		if !p.Gone(today) {
			under[boss[p.ID]] = append(under[boss[p.ID]], p.ID)
		}
	}
	out := make([]Place, 0, len(people))
	var place func(id string, chain []string) int
	place = func(id string, chain []string) int {
		p := byID[id]
		at := len(out)
		out = append(out, Place{ID: id, Boss: boss[id], Level: len(chain), Chain: chain, Reports: nonNil(under[id]), Gone: p.Gone(today), Approver: approver(p, chain, byID)})
		n := 0
		if p.Gone(today) {
			return n // those who reported to them are placed under their boss
		}
		for _, r := range under[id] {
			n += 1 + place(r, append([]string{id}, chain...))
		}
		out[at].Below = n
		return n
	}
	for _, id := range under[""] {
		place(id, []string{})
	}
	for _, p := range order { // those who left, after everybody else
		if p.Gone(today) {
			chain := []string{}
			for m := boss[p.ID]; m != ""; m = boss[m] {
				chain = append(chain, m)
			}
			out = append(out, Place{ID: p.ID, Boss: boss[p.ID], Level: 0, Chain: chain, Reports: []string{}, Gone: true, Approver: approver(p, chain, byID)})
		}
	}
	return out
}

// approver is the nearest of the chain who can sign in, and is not the
// person's own other record.
func approver(p Person, chain []string, byID map[string]Person) Approver {
	for _, id := range chain {
		if m := byID[id]; m.User != "" && m.User != p.User {
			return Approver{Person: id, User: m.User, Name: m.Name}
		}
	}
	return Approver{}
}

// Refuse says in words why manager may not be id's manager, or nothing.
func Refuse(people []Person, id, manager string) string {
	if manager == "" {
		return ""
	}
	if manager == id {
		return "nobody is their own manager"
	}
	byID := make(map[string]Person, len(people))
	for _, p := range people {
		byID[p.ID] = p
	}
	m, ok := byID[manager]
	if !ok {
		return "this manager is not in the directory"
	}
	seen := map[string]bool{}
	for at := m.Manager; at != "" && !seen[at]; at = byID[at].Manager {
		if at == id {
			who := byID[id].Name
			if who == "" {
				who = "them"
			}
			return m.Name + " reports to " + who + ", so cannot be their manager too"
		}
		seen[at] = true
	}
	return ""
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
