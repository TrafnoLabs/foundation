package installs

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features/apps"
)

// Who sees an app: by its own records, else by those of the first app it
// requires that has some, else by reading the app (forge 88c).
func TestReachOf(t *testing.T) {
	installed := map[string]apps.Install{
		"nexus":  {Version: apps.Version{App: "nexus", Owned: []string{"nexusChannel", "nexusSpace"}}},
		"people": {Version: apps.Version{App: "people", Owned: []string{"peopleProfile"}}},
		"links":  {Version: apps.Version{App: "links"}},
	}
	v := apps.Version{App: "messaging"}
	v.Manifest.Requires.Apps = []string{"links", "nexus", "people"}
	if r := reachOf(v, installed); len(r) != 2 || r[0].Resource != "app:nexus/entity:nexusChannel" || r[1].Action != "record.read" {
		t.Errorf("over Nexus: %+v", r)
	}
	v.Manifest.Reach, v.Required = []string{"entity:nexusSpace.update"}, map[string]string{"nexusSpace": "nexus"}
	if r := reachOf(v, installed); len(r) != 1 || r[0].Resource != "app:nexus/entity:nexusSpace" || r[0].Action != "record.update" {
		t.Errorf("as its manifest says: %+v", r)
	}
	v.Manifest.Reach = nil
	v.Owned = []string{"note"}
	if r := reachOf(v, installed); len(r) != 1 || r[0].Resource != "app:messaging/entity:note" {
		t.Errorf("with its own: %+v", r)
	}
	if r := reachOf(apps.Version{App: "links"}, installed); len(r) != 1 || r[0].Action != "app.read" {
		t.Errorf("without records: %+v", r)
	}
}
