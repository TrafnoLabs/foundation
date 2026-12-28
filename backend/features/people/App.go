// Package people is the People library app (forge 26l-2a): each member's
// profile (time zone, working hours, status) and the times they are away,
// read by every member through a role every member holds and changed only
// by their person. Its entity types, command and tool graphs and roles are
// embedded here and seeded into every tenant as the Tasks app is.
package people

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	calendarapp "github.com/SgtFlame/foundation/backend/features/calendar/app"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/records"
)

var log = logging.In("people")

// AppID is the People library app.
const AppID = "people"

// Its entity types.
const (
	EntityProfile = "peopleProfile"
	EntityAway    = "peopleAway"
	EntityHoliday = "peopleHoliday"
)

//go:embed app
var appFiles embed.FS

// Files are the app's definitions laid out as a sample app is (app.json,
// entities/, graphs/), for Forge's starter, which seeds it before the Go to
// market app, whose booking keeper role reads its profiles and away periods.
func Files() fs.FS {
	sub, err := fs.Sub(appFiles, "app")
	if err != nil {
		panic(err)
	}
	return sub
}

// Document is the People app as an export document, which SeedApp imports.
// calendarTypes are the calendar's entity types availability reads.
var calendarTypes = []string{calendarapp.EntityCalendar, calendarapp.EntityEvent, calendarapp.EntityOccurrence, calendarapp.EntityAvailability}

func Document() (apps.Document, error) {
	d := apps.Document{Format: apps.DocumentFormat, App: AppID, Version: 1, ExportedAt: time.Now().UTC()}
	raw, err := appFiles.ReadFile("app/app.json")
	if err != nil {
		return d, log.Wrap(err)
	}
	if err := json.Unmarshal(raw, &d.Manifest); err != nil {
		return d, log.Wrapf(err, "app/app.json")
	}
	if err := each("app/entities/*.json", func(name string, raw []byte) error {
		var e records.EntityType
		if err := json.Unmarshal(raw, &e); err != nil {
			return log.Wrapf(err, "%s", name)
		}
		e.Version = 1
		d.Parts.Entities = append(d.Parts.Entities, apps.EntityPart{ID: e.ID, Version: 1, Entity: e})
		return nil
	}); err != nil {
		return d, err
	}
	nodes := map[string]bool{}
	if err := each("app/graphs/*.json", func(name string, raw []byte) error {
		var g cognition.Graph
		if err := json.Unmarshal(raw, &g); err != nil {
			return log.Wrapf(err, "%s", name)
		}
		for _, n := range g.Nodes {
			nodes[n.Type] = true
		}
		d.Parts.Graphs = append(d.Parts.Graphs, apps.GraphPart{ID: g.ID, Version: 1, Graph: g})
		return nil
	}); err != nil {
		return d, err
	}
	// The calendar's types availability reads when Calendar is installed
	// (requires.optionalApps), as an export carries a required app's parts
	cal, err := calendarapp.Document()
	if err != nil {
		return d, err
	}
	for _, e := range cal.Parts.Entities {
		if slices.Contains(calendarTypes, e.ID) {
			d.AppParts.Entities = append(d.AppParts.Entities, e)
		}
	}
	for n := range nodes {
		d.Primitives.Nodes = append(d.Primitives.Nodes, n)
	}
	slices.Sort(d.Primitives.Nodes)
	return d, nil
}

func each(pattern string, fn func(name string, raw []byte) error) error {
	names, err := fs.Glob(appFiles, pattern)
	if err != nil {
		return log.Wrap(err)
	}
	sort.Strings(names)
	for _, n := range names {
		raw, err := appFiles.ReadFile(n)
		if err != nil {
			return log.Wrap(err)
		}
		if err := fn(n, raw); err != nil {
			return err
		}
	}
	return nil
}

// SeedApp imports the People app into a tenant and installs it, once, as
// the tenant's service principal: an installed app is left alone, and an
// imported one is only installed. Its installer role (manager) goes to
// that principal; every member holds its Member role without a grant.
func SeedApp(args features.ServiceArgs, tenant uint64, store live.Store, svc appservice.Service, b *bus.Bus) error {
	args = features.ServiceArgs{Ctx: args.Ctx, Principal: features.ServicePrincipal(tenant), Meta: args.Meta}
	ctx := args.Context()
	if p, ok := store.(interface {
		Settle(context.Context, uint64, string) error
	}); ok {
		_ = p.Settle(ctx, tenant, installs.Projector)
	}
	if _, ok := installs.Get(ctx, store, tenant, AppID); ok {
		return nil
	}
	if _, ok := manifests.GetVersion(args, store, AppID, 1); !ok {
		d, err := Document()
		if err != nil {
			return err
		}
		resp := svc.Import(appservice.ImportArgs{ServiceArgs: args, Document: d})
		if resp.Common.Code >= 300 && resp.Common.ErrorCode != "app_import_exists" {
			return log.Code("seed_failed").Errorf("cannot import the People app: %s", problems(resp.Common.Message, resp))
		}
	}
	raw, _ := json.Marshal(map[string]any{"version": 1})
	res := b.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("people-install-%d", tenant), Type: "app.install", Target: AppID, Args: raw})
	if res.Common.Code >= 300 {
		return log.Code("seed_failed").Errorf("cannot install the People app: %s", res.Common.Message)
	}
	log.Info(ctx, "installed the People app in tenant %d", tenant)
	return nil
}

func problems(msg string, v any) string {
	raw, _ := json.Marshal(v)
	s := string(raw)
	if len(s) > 800 {
		s = s[:800]
	}
	return strings.TrimSpace(fmt.Sprintf("%s %s", msg, s))
}
