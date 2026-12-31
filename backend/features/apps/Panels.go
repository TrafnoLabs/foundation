package apps

import (
	"fmt"
	"regexp"
	"slices"
)

// Panel is a view an app places in another app's page (forge 40f): a host
// such as mail:thread shows the panels of every installed app that names
// it, each opened as its own page, <appId>/panel:<id>, in its own app's
// context, with the params the host gives as its prefab's props. The CRM
// places its contact panel in Mail's thread view this way, though Mail
// does not require the CRM (the CRM requires Mail).
type Panel struct {
	ID string `json:"id"`
	// Host is the slot it goes in, <app>:<place>, as the host's
	// app.panels node names it (mail:thread).
	Host   string `json:"host"`
	Prefab string `json:"prefab"`
	Title  string `json:"title,omitempty"`
	// Description is what it shows, for a model.
	Description string `json:"description,omitempty"`
	// Reach are entity actions (entity:crmContact.read), any one of which a
	// viewer needs for the host to show the panel; the app's own reach (any
	// of its own types' records, else app.read) when left out. A panel over
	// a required app's types names them here.
	Reach []string `json:"reach,omitempty"`
}

// PanelReach is what a viewer needs to see a panel of v, any one of them,
// as resources below the tenant.
func PanelReach(v Version, p Panel) []struct{ Action, Resource string } {
	return ReachOf(v, p.Reach)
}

// ReachOf is what entity actions of a manifest reach, as resources below
// the tenant.
func ReachOf(v Version, reach []string) (out []struct{ Action, Resource string }) {
	for _, a := range reach {
		entity, acts, ok := EntityAction(a)
		if !ok {
			continue
		}
		owner := v.App
		if req, ok := v.Required[entity]; ok {
			owner = req
		}
		for _, act := range acts {
			out = append(out, struct{ Action, Resource string }{"record." + act, Path(owner, entity)})
		}
	}
	return out
}

// PanelPage is the page name of an app's panel, after "<appId>/".
const PanelPage = "panel:"

var hostName = regexp.MustCompile(`^[a-z][A-Za-z0-9-]*:[a-z][A-Za-z0-9-]*$`)

// FindPanel is one of a manifest's panels.
func (m Manifest) FindPanel(id string) (Panel, bool) {
	i := slices.IndexFunc(m.Panels, func(p Panel) bool { return p.ID == id })
	if i < 0 {
		return Panel{}, false
	}
	return m.Panels[i], true
}

func (c *check) panels() {
	seen := map[string]bool{}
	for _, p := range c.m.Panels {
		path := "panels[" + p.ID + "]"
		switch {
		case !toolName.MatchString(p.ID):
			c.add(path+".id", fmt.Sprintf("%q is not a panel id", p.ID), "use one word of letters and digits, such as contact")
		case seen[p.ID]:
			c.add(path+".id", fmt.Sprintf("the panel %s is declared twice", p.ID), "")
		}
		seen[p.ID] = true
		if !hostName.MatchString(p.Host) {
			c.add(path+".host", fmt.Sprintf("%q is not a host", p.Host), "name the slot as <app>:<place>, such as mail:thread")
		}
		pf, ok := c.prefab(p.Prefab)
		if !ok {
			c.add(path+".prefab", fmt.Sprintf("there is no prefab %q", p.Prefab), "make it with prefab.create first (prefab.list lists them)")
			continue
		}
		c.owned(path+".prefab", "the prefab "+p.Prefab, pf.Owner)
	}
	for _, p := range c.m.Panels {
		c.reach(fmt.Sprintf("panels[%s].reach", p.ID), p.Reach)
	}
}

// reach checks the entity actions a viewer needs.
func (c *check) reach(path string, reach []string) {
	for i, a := range reach {
		entity, _, ok := EntityAction(a)
		at := fmt.Sprintf("%s[%d]", path, i)
		switch {
		case !ok:
			c.add(at, fmt.Sprintf("%q is not an entity action", a), "use entity:<type>.<action>, such as entity:crmContact.read")
		case !slices.Contains(c.m.Entities, entity):
			c.add(at, fmt.Sprintf("the app does not use the entity type %q", entity), "add it with app.addEntity")
		}
	}
}
