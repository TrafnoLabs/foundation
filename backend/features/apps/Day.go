package apps

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
)

// DaySection makes one of an app's queries a section of My day (099-120):
// what the app has for a person today and tomorrow, beside their events and
// tasks. The query runs as that person, with those of DayParams its spec
// takes, and gives {items: [{id, title, detail?, due?, link?}]}: due a date
// or an instant (today when left out), link a workbench: link to open.
type DaySection struct {
	// Title heads the section, such as Follow-ups.
	Title string `json:"title"`
}

// DayParams are the params a section's query may take: the person's date
// (2026-12-29), the date after it and their IANA time zone.
var DayParams = []string{"today", "tomorrow", "zone"}

// QueryParams are the params a data.query graph's spec takes, by name, and
// those of them it requires.
func QueryParams(g cognition.Graph) (all, required []string) {
	var spec struct {
		Params struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		} `json:"params"`
	}
	_ = json.Unmarshal(g.Spec, &spec)
	for name := range spec.Params.Properties {
		all = append(all, name)
	}
	slices.Sort(all)
	return all, spec.Params.Required
}

// day checks a query that is a section of My day.
func (c *check) day(path string, q Query) {
	if q.Day == nil {
		return
	}
	if strings.TrimSpace(q.Day.Title) == "" {
		c.add(path+".day.title", "a section of My day needs a title", "name what it lists, such as Follow-ups")
	}
	if c.env.Graph == nil {
		return
	}
	g, ok := c.env.Graph(q.Graph)
	if !ok {
		return // said of the graph
	}
	_, required := QueryParams(g)
	for _, r := range required {
		if !slices.Contains(DayParams, r) {
			c.add(path+".day", fmt.Sprintf("My day cannot give the param %s, which the query %s requires", r, q.Name), "require none but "+strings.Join(DayParams, ", "))
		}
	}
}
