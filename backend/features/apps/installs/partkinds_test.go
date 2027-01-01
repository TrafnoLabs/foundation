package installs_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// jingle is a stand-in for a part of a kind a feature registers: a text
// with an owner, whose version counts its changes. An app has the one of
// its own id.
type jingle struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Owner   string `json:"owner"`
	Version int    `json:"version"`
	Pins    int    `json:"pins"` // how many app versions pinned it
}

const jingles = "test.jingles"

// contributeJingles registers the stand-in kind with its command and
// projector.
func contributeJingles(reg *extensions.Registry) {
	live.Projectors.Register(reg, live.Projector{
		Descriptor: extensions.Descriptor{ID: jingles, Source: "test"}, Title: "Jingles", Description: "Each jingle, keyed jingle.<id>",
		Area: live.AreaDefinitions, Types: []string{"jingle"},
		Fold: func(f live.Fold) (json.RawMessage, error) {
			var j jingle
			_ = json.Unmarshal(f.State, &j)
			switch f.Event.Type {
			case "jingleSet":
				v := j.Version
				if err := json.Unmarshal(f.Event.Data, &j); err != nil {
					return nil, err
				}
				j.ID, j.Version = f.Event.Target.ID, v+1
			case "jinglePinned":
				j.Pins++
			}
			return json.Marshal(j)
		},
	})
	live.Commands.Register(reg, live.Command{
		Descriptor: extensions.Descriptor{ID: "jingle.set", Source: "test"}, Title: "Set a jingle", Description: "Sets a jingle's text and owner.",
		Args: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"},"owner":{"type":"string"}}}`), Examples: []json.RawMessage{json.RawMessage(`{"text":"la"}`)},
		Events: []string{"jingleSet"}, Area: live.AreaDefinitions, TargetType: "jingle", Projection: jingles, Action: "app.read",
		Resource: func(p features.Principal, _ live.Target) string { return apps.Resource(p, "") },
		Decide: func(d live.Decision) ([]live.NewEvent, []live.Problem) {
			return []live.NewEvent{{Type: "jingleSet", Data: d.Args}}, nil
		},
	})
	read := func(r apps.PartReader, id string) (jingle, bool) {
		var j jingle
		return j, r.Get(jingles, "jingle."+id, &j) && j.ID != ""
	}
	apps.PartKinds.Register(reg, apps.PartKind{
		Descriptor: extensions.Descriptor{ID: "jingle", Source: "test"}, Name: "jingle",
		Pin: func(p apps.Pinning) apps.Pinned {
			j, ok := read(p.PartReader, p.App)
			switch {
			case !ok || j.Owner != apps.Owner(p.App) || p.Version < 1:
				return apps.Pinned{}
			case strings.Contains(j.Text, "!"):
				return apps.Pinned{Problems: []live.Problem{{Path: "[" + j.ID + "].text", Message: "a jingle is never shouted"}}}
			}
			target := live.Target{Area: live.AreaDefinitions, Type: "jingle", ID: j.ID}
			return apps.Pinned{Versions: map[string]int{j.ID: j.Version}, Events: []live.NewEvent{{Type: "jinglePinned", Data: map[string]any{}, Target: &target}}}
		},
		Read: func(r apps.PartReader, id string, version int) (apps.OtherPart, error) {
			j, ok := read(r, id)
			if !ok {
				return apps.OtherPart{}, fmt.Errorf("no jingle %q", id)
			}
			def, _ := json.Marshal(map[string]string{"text": j.Text})
			return apps.OtherPart{ID: id, Version: version, Name: "Jingle", Owner: j.Owner, Definition: def}, nil
		},
		Check: func(p apps.OtherPart) []live.Problem {
			var d struct{ Text string }
			if json.Unmarshal(p.Definition, &d) != nil || d.Text == "" {
				return []live.Problem{{Path: "definition.text", Message: "the jingle has no text"}}
			}
			return nil
		},
		Have: func(r apps.PartReader, p apps.OtherPart) (apps.PartHere, bool) {
			j, ok := read(r, p.ID)
			var d struct{ Text string }
			_ = json.Unmarshal(p.Definition, &d)
			return apps.PartHere{Owner: j.Owner, Version: j.Version, Same: j.Text == d.Text}, ok
		},
		Write: func(r apps.PartReader, p apps.OtherPart, send func(string, string, any) (uint64, error)) error {
			var d struct{ Text string }
			_ = json.Unmarshal(p.Definition, &d)
			_, err := send("jingle.set", p.ID, map[string]string{"text": d.Text, "owner": p.Owner})
			return err
		},
	})
}

// A part of a kind a feature registers is pinned when its app is
// published, carried by the document, checked, asked about when the
// tenant has another and written by an import.
func TestPartsOfARegisteredKind(t *testing.T) {
	f := setup(t)
	f.exportable()
	res := f.ok("jingle.set", "tasks", map[string]string{"text": "Tasks, tasks!", "owner": "app:tasks"})
	f.wait(jingles, "jingle.tasks", res.Seq)
	d := f.draft("tasks", 0)
	if r := f.do("app.publish", "tasks", map[string]any{"rev": d.Rev}); !slices.ContainsFunc(r.Problems, func(p live.Problem) bool { return p.Path == "parts.jingle.[tasks].text" }) {
		t.Fatalf("a kind's problem does not stop the publish: %d %+v", r.Common.Code, r.Problems)
	}
	res = f.ok("jingle.set", "tasks", map[string]string{"text": "Tasks, tasks", "owner": "app:tasks"})
	f.wait(jingles, "jingle.tasks", res.Seq)
	res = f.ok("app.publish", "tasks", map[string]any{"rev": d.Rev})
	f.wait(manifests.VersionProjector, "appVersion.tasks-v2", res.Seq)
	v, _ := manifests.GetVersion(args(), f.p, "tasks", 2)
	if v.Parts["jingle"]["tasks"] != 2 {
		t.Fatalf("pinned = %+v", v.Parts)
	}
	var j jingle
	_ = json.Unmarshal(f.wait(jingles, "jingle.tasks", res.Seq-1).Value, &j)
	if j.Pins != 1 {
		t.Errorf("the kind's event was not in the publish: %+v", j)
	}

	doc := f.export(1, false)
	got := doc.Parts.Other["jingle"]
	if len(got) != 1 || got[0].ID != "tasks" || got[0].Version != 2 || got[0].Owner != "app:tasks" {
		t.Fatalf("the document's jingles = %+v", got)
	}
	svc := f.service()
	bad := f.export(1, false)
	bad.Parts.Other["jingle"][0].Definition = json.RawMessage(`{}`)
	bad.Parts.Other["chime"] = []apps.OtherPart{{ID: "c", Owner: "app:tasks"}}
	bad.TenantParts.Other = map[string][]apps.OtherPart{"jingle": {{ID: "mine", Owner: "app:tasks", Definition: json.RawMessage(`{"text":"x"}`)}}}
	problems := svc.Check(appservice.CheckArgs{ServiceArgs: args(), Document: bad}).Problems
	for _, path := range []string{"parts.jingle[tasks].definition.text", "parts.chime[c]", "tenantParts.jingle[mine].owner"} {
		if !slices.ContainsFunc(problems, func(p live.Problem) bool { return p.Path == path }) {
			t.Errorf("the check names nothing at %s: %+v", path, problems)
		}
	}

	// Into an empty tenant it is new, and the version published there pins it
	resp := svc.Import(appservice.ImportArgs{ServiceArgs: in(3), Document: doc})
	if !resp.Imported {
		t.Fatalf("import: %d %s %+v", resp.Common.Code, resp.Common.Message, resp.Problems)
	}
	if i := slices.IndexFunc(resp.Plan.Parts, func(p appservice.PartPlan) bool { return p.Type == "jingle" }); i < 0 || resp.Plan.Parts[i].Status != appservice.PartNew {
		t.Errorf("the plan = %+v", resp.Plan.Parts)
	}
	dst, _ := manifests.GetVersion(in(3), f.p, "tasks", 0)
	if dst.Parts["jingle"]["tasks"] != 1 {
		t.Errorf("tenant 3 pinned %+v", dst.Parts)
	}
	if again := f.export(3, false).Parts.Other["jingle"]; len(again) != 1 || string(again[0].Definition) != string(got[0].Definition) {
		t.Errorf("the round trip gave %+v", again)
	}
	// Where the tenant has another, the import asks
	res = f.okIn(4, "jingle.set", "tasks", map[string]string{"text": "Another", "owner": "app:tasks"})
	f.waitIn(4, jingles, "jingle.tasks", res.Seq)
	resp = svc.Import(appservice.ImportArgs{ServiceArgs: in(4), Document: doc})
	if resp.Imported || !slices.ContainsFunc(resp.Problems, func(p live.Problem) bool { return p.Code == "app_import_duplicate" && p.Path == "parts.jingle[tasks]" }) {
		t.Fatalf("a different jingle was not asked about: %+v", resp.Problems)
	}
	resp = svc.Import(appservice.ImportArgs{ServiceArgs: in(4), Document: doc, Overwrite: []string{"jingle:tasks"}})
	if !resp.Imported {
		t.Fatalf("import with overwrite: %s %+v", resp.Common.Message, resp.Problems)
	}
	_ = json.Unmarshal(f.waitIn(4, jingles, "jingle.tasks", 0).Value, &j)
	if j.Text != "Tasks, tasks" {
		t.Errorf("overwritten as %+v", j)
	}
}
