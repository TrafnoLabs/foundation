package apps

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// PartKind is a kind of part an app may have beside its prefabs, graphs
// and entity types, which a feature registers: publishing an app pins
// the version of each such part, a document carries them, the check
// reads them and an import writes them into the tenant. The three
// built-in kinds are not registered here.
type PartKind struct {
	// The Descriptor's ID names the kind in a version's Parts, a
	// document's Other and a problem's path; it is none of prefab, graph
	// and entity.
	extensions.Descriptor
	// Name is what people read: "program".
	Name string
	// Pin is asked when an app is published: the parts of this kind the
	// version holds, each with the version pinned.
	Pin func(Pinning) Pinned
	// Read is a part at a version, as a document carries it.
	Read func(r PartReader, id string, version int) (OtherPart, error)
	// Check is what is wrong with a document's part.
	Check func(p OtherPart) []live.Problem
	// Have is the part of that id the tenant has, if any.
	Have func(r PartReader, p OtherPart) (PartHere, bool)
	// Write brings a document's part into the tenant by commands, and
	// gives the last one's sequence.
	Write func(r PartReader, p OtherPart, send func(command, target string, args any) (uint64, error)) error
}

// PartKinds are the registered kinds of parts.
var PartKinds = extensions.NewPoint[PartKind](
	"apps.partKinds",
	"Kinds of parts an app may have beside prefabs, graphs and entity types: how each is pinned at publish, carried by a document, checked and imported",
)

// PartKindOf is a registered kind by its id.
func PartKindOf(reg *extensions.Registry, id string) (PartKind, bool) {
	all := PartKinds.All(reg)
	i := slices.IndexFunc(all, func(k PartKind) bool { return k.ID == id })
	if i < 0 {
		return PartKind{}, false
	}
	return all[i], true
}

// PartReader is how a kind reads the tenant: the principal, and a
// projected value by projector and key.
type PartReader struct {
	Args features.ServiceArgs
	Get  func(projector, key string, into any) bool
}

// Pinning is what a kind pins for: the app, the manifest being published
// and the graphs the version copies. Graphs are the version's own
// copies, so a kind may write the version it pins into a node's config
// there: the published app then runs that version whatever the part
// becomes later.
type Pinning struct {
	PartReader
	App      string
	Version  int // the number the app version will have
	Manifest Manifest
	Graphs   map[string]cognition.Graph
}

// Pinned is a kind's answer at publish: the version of each part, the
// events that go into the publish's batch (each with its own target) and
// the problems that stop it.
type Pinned struct {
	Versions map[string]int
	Events   []live.NewEvent
	Problems []live.Problem
}

// OtherPart is a part of a registered kind in a document.
type OtherPart struct {
	ID          string          `json:"id"`
	Version     int             `json:"version"`
	Name        string          `json:"name,omitempty"`
	Owner       string          `json:"owner,omitempty"`
	PublishedAt time.Time       `json:"publishedAt,omitzero"`
	Definition  json.RawMessage `json:"definition"`
}

// PartHere is a tenant's part of a registered kind beside a document's.
type PartHere struct {
	Owner     string
	Version   int
	UpdatedAt time.Time
	Same      bool // it is what the document has
}

// checkOther checks a document's parts of registered kinds.
func (c *docCheck) checkOther() {
	own := Owner(c.d.App)
	for _, g := range groups {
		other := g.of(c.d).Other
		for _, kind := range slices.Sorted(maps.Keys(other)) {
			k, known := PartKind{}, false
			if i := slices.IndexFunc(c.env.Kinds, func(k PartKind) bool { return k.ID == kind }); i >= 0 {
				k, known = c.env.Kinds[i], true
			}
			for _, p := range other[kind] {
				path := g.name + "." + kind + "[" + p.ID + "]"
				switch {
				case !known:
					c.add(path, fmt.Sprintf("this server has no parts of the kind %q", kind), "import it on a server that has them, or take the part out of the app")
					continue
				case g.name == "parts" && p.Owner != own:
					c.add(path+".owner", fmt.Sprintf("the owner is %q, but it is among the app's own parts", p.Owner), "export the app again with app.export")
				case g.name != "parts" && p.Owner == own:
					c.add(path+".owner", "it is the app's own, but is not among the app's own parts", "export the app again with app.export")
				}
				if k.Check == nil {
					continue
				}
				for _, pr := range k.Check(p) {
					pr.Path = path + "." + pr.Path
					if pr.Code == "" {
						pr.Code = "app_document"
					}
					c.problems = append(c.problems, pr)
				}
			}
		}
	}
}
