package entities_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
)

type obj = map[string]any

// contact is an application's type that takes fields of people's own, as
// the application ships it.
func contact(max int, more ...obj) obj {
	fields := []obj{{"id": "name", "name": "Name", "type": "text"}, {"id": "email", "name": "Email", "type": "text"}}
	return obj{"entity": obj{"name": "Contact", "owner": "app:crm", "titleField": "name", "own": obj{"max": max}, "fields": append(fields, more...)}}
}

// published reads the type's last published version, once settled.
func (f *fixture) published(id string) records.EntityType {
	f.t.Helper()
	ctx := context.Background()
	if err := f.p.Settle(ctx, features.LocalTenantID, entities.PublishedProjector); err != nil {
		f.t.Fatal(err)
	}
	v, _, err := f.p.Get(ctx, features.LocalTenantID, entities.PublishedProjector, "entity."+id)
	if err != nil {
		f.t.Fatal(err)
	}
	var e records.EntityType
	_ = json.Unmarshal(v.Value, &e)
	return e
}

func (f *fixture) publish(id string) {
	f.t.Helper()
	f.ok("entity.publish", id, obj{"rev": f.describe(id).Rev})
}

// TestFieldsPeopleAddOutliveThePublications: they are in every published
// version and never in the draft, which stays as published as it was; a
// new version of the application leaves them, and one that ships a field
// of the same name keeps both.
func TestFieldsPeopleAddOutliveThePublications(t *testing.T) {
	f := setup(t)
	f.rejected("entity.own.addField", "contact", obj{"name": "Region", "type": "text"}, "no published entity type")
	f.ok("entity.import", "contact", contact(3))
	f.rejected("entity.own.addField", "contact", obj{"name": "Region", "type": "text"}, "no published entity type")
	f.publish("contact")
	was := f.describe("contact")

	f.ok("entity.own.addField", "contact", obj{"name": "Region", "type": "enum", "options": []obj{{"name": "North"}, {"name": "South West"}}})
	f.ok("entity.own.addField", "contact", obj{"name": "Budget", "type": "money", "currency": "USD"})
	now := f.describe("contact")
	if ids(now.Entity) != ids(was.Entity) || now.Changed || now.Rev != was.Rev || now.UpdatedBy != was.UpdatedBy || !now.UpdatedAt.Equal(was.UpdatedAt) || now.Published != 3 {
		t.Errorf("the draft changed: %+v, was %+v", now, was)
	}
	pub := f.published("contact")
	if got := ids(pub); got != "name:Name email:Email own_region:Region own_budget:Budget" || pub.Version != 3 {
		t.Fatalf("published %s, version %d", got, pub.Version)
	}
	if r, _, _ := pub.FieldByID("own_region"); r.Own == nil || r.Required || r.Options[1].ID != "south_west" {
		t.Errorf("region = %+v", r)
	}

	// The application's next version, with a field of the same name, and a
	// document that carries somebody else's own field
	f.ok("entity.import", "contact", contact(3, obj{"id": "region", "name": "Region", "type": "text"}, obj{"id": "own_x", "name": "X", "type": "text", "own": obj{}}))
	if got := ids(f.describe("contact").Entity); strings.Contains(got, "own_") {
		t.Errorf("the draft took an own field: %s", got)
	}
	f.publish("contact")
	pub = f.published("contact")
	if got := ids(pub); got != "name:Name email:Email region:Region own_region:Region own_budget:Budget" || pub.Version != 4 {
		t.Errorf("after the update: %s, version %d", got, pub.Version)
	}
	// each published version is kept, too
	eventually(t, func() bool {
		var n int64
		f.db.Model(&records.EntityTypeVersion{}).Where("entity_id = ?", "contact").Count(&n)
		return n == 4
	})

	// A draft being changed stays as it is, unpublished
	f.ok("entity.addField", "contact", obj{"name": "Own cost", "type": "number"})
	f.ok("entity.own.updateField", "contact", obj{"field": "own_region", "name": "Sales region", "options": []obj{{"name": "south west"}, {"name": "East"}}})
	if v := f.describe("contact"); !v.Changed || !strings.Contains(ids(v.Entity), "field_own_cost") {
		t.Errorf("the draft: changed %v, %s", v.Changed, ids(v.Entity))
	}
	pub = f.published("contact")
	if r, _, _ := pub.FieldByID("own_region"); r.Name != "Sales region" || len(r.Options) != 2 || r.Options[0].ID != "south_west" || strings.Contains(ids(pub), "cost") {
		t.Errorf("after the change: %s %+v", ids(pub), r)
	}
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it did not happen in time")
		}
	}
}

// TestFieldsPeopleAddAreHeldToTheRules: what may be added, how many, under
// what names, and removing and putting back.
func TestFieldsPeopleAddAreHeldToTheRules(t *testing.T) {
	f := setup(t)
	f.ok("entity.import", "contact", contact(2))
	f.publish("contact")
	add := func(a obj) { t.Helper(); f.ok("entity.own.addField", "contact", a) }
	no := func(command string, a obj, why string) { t.Helper(); f.rejected(command, "contact", a, why) }
	no("entity.own.addField", obj{"name": "Total", "type": "formula"}, "one of")
	no("entity.own.addField", obj{"name": "email ", "type": "text"}, "already a field named")
	no("entity.own.addField", obj{"name": " ", "type": "text"}, "needs a name")
	no("entity.own.addField", obj{"name": "Size", "type": "enum"}, "needs options")
	no("entity.own.addField", obj{"name": "Size", "type": "text", "in": "p1"}, "not kept to")
	no("entity.own.useField", obj{"field": "own_size", "in": "p1"}, "not kept to")
	add(obj{"name": "Size", "type": "text"})
	add(obj{"name": "Tier", "type": "text"})
	no("entity.own.addField", obj{"name": "Third", "type": "text"}, "at most 2")
	no("entity.own.updateField", obj{"field": "own_tier", "name": "SIZE"}, "already a field named")
	no("entity.own.updateField", obj{"field": "email", "name": "Mail"}, "no field")
	f.ok("entity.own.moveField", "contact", obj{"field": "own_tier"})
	f.ok("entity.own.removeField", "contact", obj{"field": "own_size"})
	no("entity.own.updateField", obj{"field": "own_size", "name": "X"}, "is removed")
	if got := ids(f.published("contact")); got != "name:Name email:Email own_tier:Tier own_size:Size(hidden)" {
		t.Errorf("published %s", got)
	}
	add(obj{"name": "Size", "type": "number"}) // its name is free, its id is not
	no("entity.own.restoreField", obj{"field": "own_size"}, "already a field named")
	f.ok("entity.own.removeField", "contact", obj{"field": "own_size_2"})
	f.ok("entity.own.restoreField", "contact", obj{"field": "own_size"})
	if got := ids(f.published("contact")); got != "name:Name email:Email own_tier:Tier own_size:Size own_size_2:Size(hidden)" {
		t.Errorf("published %s", got)
	}

	// A type whose application says nothing takes none
	f.ok("entity.create", "ledger", obj{"name": "Ledger", "fields": []obj{{"name": "name", "type": "text"}}})
	f.publish("ledger")
	f.rejected("entity.own.addField", "ledger", obj{"name": "X", "type": "text"}, "does not take fields")
	f.rejected("entity.import", "bad", obj{"entity": obj{"name": "Bad", "own": obj{"by": "nope"}, "fields": []obj{}}}, "not a relation field")
}

// TestTwoPeopleAddFieldsAtOnce: each is kept, and the versions follow one
// another.
func TestTwoPeopleAddFieldsAtOnce(t *testing.T) {
	f := setup(t)
	f.ok("entity.import", "contact", contact(100))
	f.publish("contact")
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			raw, _ := json.Marshal(obj{"name": "Same name " + fmt.Sprint(i%6), "type": "text"})
			f.bus.Execute(bus.Request{ServiceArgs: args(), ID: fmt.Sprint("at-once-", i), Type: "entity.own.addField", Target: "contact", Args: raw})
		})
	}
	wg.Wait()
	e := f.published("contact")
	if len(e.OwnFields()) != 6 || e.Version != 7 {
		t.Errorf("%d fields in version %d: %s", len(e.OwnFields()), e.Version, ids(e))
	}
}
