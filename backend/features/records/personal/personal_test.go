package personal_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/records/personal"
	"gorm.io/gorm"
)

const ann, ben uint64 = 700000000000000101, 700000000000000102

type files map[string]bool

func (f files) Delete(_ context.Context, tenant uint64, id string) error {
	delete(f, fmt.Sprintf("%d/%s", tenant, id))
	return nil
}

type fixture struct {
	t *testing.T
	d data.Deps
	p *project.Projections
	n int
}

func (f *fixture) send(tenant uint64, typ, target string, args any) string {
	f.t.Helper()
	f.n++
	raw, _ := json.Marshal(args)
	res := f.d.Bus.Execute(bus.Request{ServiceArgs: features.ServiceArgs{Ctx: f.t.Context(), Principal: features.ServicePrincipal(tenant)}, ID: fmt.Sprintf("c%d", f.n), Type: typ, Target: target, Args: raw})
	if res.Common.Code >= 300 {
		f.t.Fatalf("%s: %s %+v", typ, res.Common.Message, res.Problems)
	}
	return res.Target
}

func (f *fixture) have(tenant uint64, entity string) (out []string) {
	f.t.Helper()
	err := data.EveryRecord(f.t.Context(), f.d, tenant, entity, func(_ string, r data.Record) error {
		var s string
		_ = json.Unmarshal(r["text"], &s)
		out = append(out, s)
		return nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// TestRecords removes what is a person's own in two tenants, with what is
// under it, its files, its grants and its events, those they had deleted
// themselves among them; what others hold too, and what they wrote for
// others, stays, and no trigger hears of it. A run stopped midway is
// finished by the next.
func TestRecords(t *testing.T) {
	reg := extensions.NewRegistry()
	f := &fixture{t: t}
	var entityDeps entities.Deps
	entities.Contribute(reg, func() entities.Deps { return entityDeps })
	data.Contribute(reg, func() data.Deps { return f.d })
	f.p = project.New(natsd.StartTest(t).JS(), reg)
	t.Cleanup(f.p.Close)
	f.d = data.Deps{Projections: f.p, Bus: bus.New(f.p)}
	entityDeps = entities.Deps{Projections: f.p, OnPublish: func(a features.ServiceArgs) error { return data.Follow(a, f.d) }}
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, authz.Models()...); err != nil {
		t.Fatal(err)
	}

	const one, two uint64 = 11, 12
	stored := files{}
	id := func(u uint64) string { return strconv.FormatUint(u, 10) }
	agent := uint64(900)
	for _, tenant := range []uint64{one, two} {
		text := map[string]any{"name": "text", "type": "text"}
		who := func(name string) map[string]any {
			return map[string]any{"name": name, "type": "relation", "relation": map[string]any{"entity": "user"}}
		}
		for _, e := range []struct {
			id     string
			fields []any
		}{
			{"box", []any{text, who("owner"), who("members")}},
			{"letter", []any{text, map[string]any{"name": "box", "type": "relation", "relation": map[string]any{"entity": "box"}}, map[string]any{"name": "file", "type": "file"}}},
			{"post", []any{text, who("author")}},
		} {
			f.send(tenant, "entity.create", e.id, map[string]any{"name": e.id, "fields": e.fields})
			f.send(tenant, "entity.publish", e.id, map[string]any{"rev": 1})
			if err := f.p.Settle(t.Context(), tenant, entities.PublishedProjector); err != nil {
				t.Fatal(err)
			}
		}
		mk := func(entity string, values map[string]any) string {
			return f.send(tenant, "record.create", "", map[string]any{"entity": entity, "values": values})
		}
		on := func(id string) string {
			return authz.RecordResource(records.Resource(features.ServicePrincipal(tenant), "box"), id)
		}
		anns := mk("box", map[string]any{"text": "ann's box", "owner": id(ann)})
		bens := mk("box", map[string]any{"text": "ben's box", "owner": id(ben)})
		given := mk("box", map[string]any{"text": "ann's box ben reads", "owner": id(ann)})
		thrown := mk("box", map[string]any{"text": "ann's old box", "owner": id(ann)})
		mk("letter", map[string]any{"text": "in ann's old box", "box": thrown})
		f.send(tenant, "record.delete", thrown, map[string]any{"entity": "box"})
		letter := mk("letter", map[string]any{"text": "in ann's box", "box": anns})
		f.send(tenant, "record.update", letter, map[string]any{"entity": "letter", "set": map[string]any{"text": "in ann's box, again"}})
		mk("letter", map[string]any{"text": "in ben's box", "box": bens})
		mk("letter", map[string]any{"text": "in the box ben reads", "box": given})
		mk("post", map[string]any{"text": "ann wrote this", "author": id(ann)})
		for _, g := range []authz.RoleGrant{{UserID: ben, RoleID: 5, Resource: on(given)}, {AgentID: agent, RoleID: 5, Resource: on(anns)}, {UserID: ben, RoleID: 5, Resource: on(bens)}} {
			if err := gdb.Create(&g).Error; err != nil {
				t.Fatal(err)
			}
		}
		stored[fmt.Sprintf("%d/kept", tenant)] = true
	}
	if err := f.p.Settle(t.Context(), one, data.Projector); err != nil {
		t.Fatal(err)
	}

	personal.Add(reg, "test", append(personal.Under("box", "box", "letter"),
		personal.Goes("box", func(r personal.Record) bool { return personal.Alone("owner", "members")(r) && !r.Shared() }),
		personal.Goes("neverInstalled", personal.Of("user")), personal.Stay(personal.Work, "post")[0])...)
	personal.ContributePart(reg, personal.Deps{Data: func() data.Deps { return f.d }, Grants: func() *gorm.DB { return gdb }, Files: func() personal.Files { return stored }})
	part := removal.People.All(reg)[0]
	p := removal.Person{ID: ann, Tenants: []uint64{one, two}}
	if left, err := part.Left(t.Context(), p); err != nil || len(left) != 4 {
		t.Fatalf("before: %v %v", left, err)
	}
	stopped, stop := context.WithTimeout(t.Context(), 60*time.Millisecond) // somewhere in the middle
	defer stop()
	_ = part.Remove(stopped, p)
	if err := part.Remove(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if left, err := part.Left(t.Context(), p); err != nil || len(left) != 0 {
		t.Errorf("left: %v %v", left, err)
	}
	for _, tenant := range []uint64{one, two} {
		for entity, want := range map[string][]string{"box": {"ann's box ben reads", "ben's box"}, "letter": {"in ben's box", "in the box ben reads"}, "post": {"ann wrote this"}} {
			if got := f.have(tenant, entity); !slices.Equal(got, want) {
				t.Errorf("tenant %d has the %s %q, want %q", tenant, entity, got, want)
			}
		}
		stream, err := f.p.Stream(t.Context(), tenant, live.AreaRecords)
		if err != nil {
			t.Fatal(err)
		}
		info, _ := stream.Info(t.Context())
		for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
			m, err := stream.GetMsg(t.Context(), seq)
			if err != nil {
				continue
			}
			for _, s := range []string{"ann's box\"", "old box", "ann's box, again"} {
				if bytes.Contains(m.Data, []byte(s)) {
					t.Errorf("event %d is still there: %s", seq, m.Data)
				}
			}
		}
	}
	var grants []authz.RoleGrant
	gdb.Find(&grants)
	if len(grants) != 4 || slices.ContainsFunc(grants, func(g authz.RoleGrant) bool { return g.AgentID != 0 }) {
		t.Errorf("the grants are %+v", grants)
	}
	if !strings.Contains(fmt.Sprint(stored), "11/kept") {
		t.Errorf("files that are nobody's went: %v", stored)
	}
}
