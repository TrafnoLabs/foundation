package staff

import "time"

// Paper is a policy to confirm (forge 65e-1), as records.query gives it. It
// is no Policy, which is a kind of time off.
type Paper struct {
	ID       string   `json:"_id"`
	Teams    []string `json:"teams"`  // whom it is for; everybody when empty
	Within   float64  `json:"within"` // days to confirm it
	Archived bool     `json:"archived"`
}

// Edition is a version of a policy as it was published.
type Edition struct {
	ID       string  `json:"_id"`
	Paper    string  `json:"paper"`
	Number   float64 `json:"number"`
	AskAgain bool    `json:"askAgain"`
	AskedAt  string  `json:"askedAt"`
}

// Confirm is somebody's word that they read an edition.
type Confirm struct {
	ID     string  `json:"_id"`
	Paper  string  `json:"paper"`
	Number float64 `json:"number"`
	Person string  `json:"person"`
	At     string  `json:"at"`
	By     string  `json:"by"`
}

// Reader is somebody of the directory, as a policy asks them.
type Reader struct {
	ID      string `json:"_id"`
	User    string `json:"user"`
	Team    string `json:"team"`
	Starts  string `json:"starts"`
	Left    string `json:"left"`
	Created string `json:"_createdAt"`
}

// Asked is how one person stands with one policy.
type Asked struct {
	Paper   string `json:"paper"`
	Person  string `json:"person"`
	User    string `json:"user"`
	State   string `json:"state"`   // confirmed, due, late, or soon before their first day
	Since   string `json:"since"`   // the day it asked them
	Due     string `json:"due"`     // the last day to confirm it in time
	Edition string `json:"edition"` // the edition that asks
	Confirm string `json:"confirm"` // their word for it, by id
	Number  int    `json:"number"`  // the edition they confirmed
	At      string `json:"at"`
	By      string `json:"by"` // the administrator who entered it, for paper
}

// Papers works out who has confirmed which policy and who has still to. A
// policy is for the people of its teams, or for everybody, who work here
// today or will; it asks with its latest edition that asks again, and a
// word for that one or a later one is enough. The days to do so are counted
// from that edition, or from the person's first day, or from when they came
// into the directory if that day is not known, whichever is later.
func Papers(people []Reader, papers []Paper, editions []Edition, confirms []Confirm, today string) []Asked {
	out := []Asked{}
	asks := map[string]Edition{}
	for _, e := range editions {
		if was, ok := asks[e.Paper]; (e.AskAgain || e.Number == 1) && (!ok || e.Number > was.Number) {
			asks[e.Paper] = e
		}
	}
	type key struct{ paper, person string }
	words := map[key]Confirm{}
	for _, c := range confirms {
		k := key{c.Paper, c.Person}
		if was, ok := words[k]; !ok || c.Number > was.Number {
			words[k] = c
		}
	}
	for _, p := range papers {
		e, published := asks[p.ID]
		if p.Archived || !published {
			continue
		}
		teams := map[string]bool{}
		for _, t := range p.Teams {
			teams[t] = true
		}
		for _, r := range people {
			if r.Left != "" && dayOf(r.Left) < today || len(teams) > 0 && !teams[r.Team] {
				continue
			}
			a := Asked{Paper: p.ID, Person: r.ID, User: r.User, Edition: e.ID, Since: dayOf(e.AskedAt), State: "due"}
			from := dayOf(r.Starts)
			if from == "" {
				from = dayOf(r.Created)
			}
			a.Since = max(a.Since, from)
			a.Due = a.Since
			if t, err := time.Parse(day, a.Since); err == nil {
				a.Due = t.AddDate(0, 0, int(p.Within)).Format(day)
			}
			c, said := words[key{p.ID, r.ID}]
			if said {
				a.Number, a.At = int(c.Number), c.At
			}
			switch {
			case said && c.Number >= e.Number:
				a.State, a.By, a.Confirm = "confirmed", c.By, c.ID
			case a.Since > today:
				a.State = "soon"
			case a.Due < today:
				a.State = "late"
			}
			out = append(out, a)
		}
	}
	return out
}

func dayOf(at string) string {
	if len(at) > 10 {
		return at[:10]
	}
	return at
}
