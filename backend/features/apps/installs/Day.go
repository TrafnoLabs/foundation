package installs

import (
	"context"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// DaySection is an installed app's section of My day (099-120).
type DaySection struct {
	App    string
	Query  string // <appId>.<name>
	Title  string
	Params []string // those of apps.DayParams its query takes
}

// FollowDaySections gives changed a tenant's sections of My day, by title,
// at once and again whenever an app is installed, upgraded or uninstalled,
// until ctx ends.
func FollowDaySections(ctx context.Context, store live.Store, tenant uint64, changed func([]DaySection)) error {
	entries, err := store.Watch(ctx, tenant, Projector, TargetType+".*")
	if err != nil {
		return err
	}
	byApp := map[string][]DaySection{}
	started := false
	give := func() {
		out := []DaySection{}
		for _, list := range byApp {
			out = append(out, list...)
		}
		slices.SortFunc(out, func(a, b DaySection) int {
			if c := strings.Compare(a.Title, b.Title); c != 0 {
				return c
			}
			return strings.Compare(a.Query, b.Query)
		})
		changed(out)
	}
	for e := range entries {
		if e == nil {
			started = true
			give()
			continue
		}
		id := strings.TrimPrefix(e.Key, TargetType+".")
		var list []DaySection
		if !e.Deleted {
			if in, err := live.Decode[apps.Install](e.Value); err == nil && in.Installed() {
				list = daySections(in)
			}
		}
		if list == nil && byApp[id] == nil {
			continue
		}
		byApp[id] = list
		if started {
			give()
		}
	}
	return ctx.Err()
}

func daySections(in apps.Install) []DaySection {
	var out []DaySection
	for _, q := range in.Version.Manifest.Queries {
		if q.Day == nil {
			continue
		}
		takes, _ := apps.QueryParams(in.Version.Graphs[q.Graph])
		s := DaySection{App: in.App, Query: apps.Scoped(in.App, q.Name), Title: q.Day.Title}
		for _, p := range apps.DayParams {
			if slices.Contains(takes, p) {
				s.Params = append(s.Params, p)
			}
		}
		out = append(out, s)
	}
	return out
}
