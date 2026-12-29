package knowledge

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/config"
	conversationsettings "github.com/SgtFlame/foundation/backend/features/conversation/settings"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
)

// Person is what Deps knows of who asks, apart from what they know.
type Person struct {
	Name string   // their display name
	Zone string   // their time zone, "" when they have not said
	Apps []string // the applications their tenant has, by name
	// Checked are the Chronicles ticked in their Default workspace, which
	// their chat always uses
	Checked []uint64
}

type AboutArgs struct {
	// Knowledge also gives their Chronicles and the names of their Volumes,
	// which a connection must be allowed.
	Knowledge bool `json:"knowledge,omitempty"`
}

// About is who a person is to their chat.
type About struct {
	CallMe string   `json:"callMe"`
	Tone   string   `json:"tone,omitempty"` // relaxed or formal
	Zone   string   `json:"zone,omitempty"`
	Now    string   `json:"now,omitempty"` // the day and time there
	Apps   []string `json:"apps,omitempty"`

	Checked []Remembered `json:"checked,omitempty"` // always used by their chat
	Others  []Kind       `json:"others,omitempty"`
	Volumes []string     `json:"volumes,omitempty"`
}

// Remembered is a Chronicle.
type Remembered struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	Read  string `json:"read"` // what knowledge.read takes for the whole of it
}

// Kind are the Chronicles of one type: how many, and the titles of the
// latest.
type Kind struct {
	Type   string   `json:"type"`
	Count  int      `json:"count"`
	Titles []string `json:"titles"`
}

const (
	maxChecked = 12
	maxSummary = 500 // bytes of one Chronicle
	maxTitles  = 25  // of one type
	maxVolumes = 40
)

// AboutPerson says who args' principal is to their chat.
func AboutPerson(args features.ServiceArgs, d Deps, a AboutArgs) (About, error) {
	if d.Config == nil || d.Person == nil {
		return About{}, errors.New("nothing is known here about the person")
	}
	if a.Knowledge {
		if _, err := policy(args, d); err != nil {
			return About{}, err
		}
	}
	p := d.Person(args)
	you, err := config.Read[conversationsettings.You](d.Config, args, conversationsettings.YouID)
	if err != nil {
		return About{}, log.Wrapf(err, "what to call the person cannot be read")
	}
	out := About{CallMe: you.Name(p.Name), Apps: p.Apps}
	if you.Tone != conversationsettings.ToneNeutral {
		out.Tone = you.Tone
	}
	if at, err := time.LoadLocation(p.Zone); err == nil && p.Zone != "" {
		out.Zone, out.Now = p.Zone, time.Now().In(at).Format("Monday 2 January 2006, 15:04")
	}
	if !a.Knowledge {
		return out, nil
	}
	for _, v := range kblive.Readable(args.Context(), args.Principal, kbservice.RootFor(d.Root, args.Principal)) {
		if len(out.Volumes) < maxVolumes {
			out.Volumes = append(out.Volumes, v.Name)
		}
	}
	if d.Entries == nil {
		return out, nil
	}
	list := d.Entries().List(chronicleservice.ListArgs{ServiceArgs: args})
	if list.Common.Code >= 300 {
		return About{}, errors.New(list.Common.Message)
	}
	// What a writing project keeps is of its book, invented for all this
	// can tell, and is found by naming the book
	entries := slices.DeleteFunc(list.Entries, func(e chronicle.Entry) bool { return e.Scope != "" || e.Status != chronicle.StatusActive })
	entries, err = chronicle.ActiveOnly(args, entries)
	if err != nil {
		return About{}, errors.New("which Chronicles are switched on cannot be told now, so none are given. Try again in a moment")
	}
	checked := withParents(entries, p.Checked)
	slices.SortStableFunc(entries, func(a, b chronicle.Entry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	for _, e := range entries {
		if checked[e.ID] && len(out.Checked) < maxChecked {
			text := e.FullSummary
			if text == "" || len(text) > maxSummary && e.ShortSummary != "" {
				text = e.ShortSummary
			}
			out.Checked = append(out.Checked, Remembered{Title: e.Title, Text: cutText(text, maxSummary), Read: chroniclePrefix + strconv.FormatUint(e.ID, 10)})
			continue
		}
		i := slices.IndexFunc(out.Others, func(k Kind) bool { return k.Type == e.Type })
		if i < 0 {
			i, out.Others = len(out.Others), append(out.Others, Kind{Type: e.Type})
		}
		if out.Others[i].Count++; out.Others[i].Count <= maxTitles {
			out.Others[i].Titles = append(out.Others[i].Titles, e.Title)
		}
	}
	return out, nil
}

// withParents are the entries ticked and those above them, which ticking
// one includes.
func withParents(entries []chronicle.Entry, ticked []uint64) map[uint64]bool {
	above := map[uint64]uint64{}
	for _, e := range entries {
		above[e.ID] = e.ParentID
	}
	out := map[uint64]bool{}
	for _, id := range ticked {
		for ; id != 0 && !out[id]; id = above[id] {
			out[id] = true
		}
	}
	return out
}

func cutText(s string, most int) string {
	s = strings.TrimSpace(s)
	if len(s) <= most {
		return s
	}
	return strings.TrimSpace(strings.ToValidUTF8(s[:most], "")) + " …"
}
