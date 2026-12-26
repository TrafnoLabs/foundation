// Package manuscriptapp is the writing library app (forge 81a-1): its
// entity types (series, books, sections, days of writing), commands,
// queries, tools and triggers, and its manifest, as JSON under files/ laid
// out as a sample app is. Forge seeds it after Docs, whose pages hold the
// text and whose roles decide who reaches it.
package manuscriptapp

import (
	"embed"
	"encoding/json"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	docsapp "github.com/SgtFlame/foundation/backend/features/docs/app"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/manuscript"
	"github.com/SgtFlame/foundation/backend/features/people"
	"github.com/SgtFlame/foundation/backend/features/records"
)

// AppID is the library app's id.
const AppID = manuscript.AppID

var log = logging.In("manuscript")

//go:embed files
var embedded embed.FS

// Files are the app's definitions: app.json, entities/*.json and
// graphs/*.json, as Forge's starter.LoadDir reads a sample app.
var Files fs.FS = mustSub(embedded, "files")

func mustSub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}

// Document is the app as an export document (version 1), for importing it
// with appservice as controlplane.SeedApp does.
func Document() (apps.Document, error) {
	d := apps.Document{Format: apps.DocumentFormat, App: AppID, Version: 1, ExportedAt: time.Now().UTC()}
	raw, err := fs.ReadFile(Files, "app.json")
	if err != nil {
		return d, log.Wrap(err)
	}
	if err := json.Unmarshal(raw, &d.Manifest); err != nil {
		return d, log.Wrapf(err, "app.json")
	}
	for _, n := range names("entities") {
		var e records.EntityType
		if err := read(path.Join("entities", n), &e); err != nil {
			return d, err
		}
		e.ID, e.Version = strings.TrimSuffix(n, ".json"), 1
		d.Parts.Entities = append(d.Parts.Entities, apps.EntityPart{ID: e.ID, Version: 1, Entity: e})
	}
	for _, n := range names("graphs") {
		var g cognition.Graph
		if err := read(path.Join("graphs", n), &g); err != nil {
			return d, err
		}
		d.Parts.Graphs = append(d.Parts.Graphs, apps.GraphPart{ID: g.ID, Version: 1, Graph: g})
		for _, n := range g.Nodes {
			if !slices.Contains(d.Primitives.Nodes, n.Type) {
				d.Primitives.Nodes = append(d.Primitives.Nodes, n.Type)
			}
		}
	}
	// Docs' and People's types, which its graphs read, as an export carries
	// a required app's parts
	docs, err := docsapp.Document()
	if err != nil {
		return d, err
	}
	who, err := people.Document()
	if err != nil {
		return d, err
	}
	d.AppParts.Entities = append(docs.Parts.Entities, who.Parts.Entities...)
	sort.Strings(d.Primitives.Nodes) // the node types its graphs use, so appservice imports it
	return d, nil
}

func names(dir string) []string {
	entries, _ := fs.ReadDir(Files, dir)
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func read(name string, v any) error {
	raw, err := fs.ReadFile(Files, name)
	if err != nil {
		return log.Wrap(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return log.Wrapf(err, "%s", name)
	}
	return nil
}
