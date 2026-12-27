package impl

import (
	"context"
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Which guides a reader is left out of (forge 170j-12): those of applications
// their tenant has not installed; in the global tenant, that no tenant of
// theirs has. Whoever has no tenant there is shown every guide.
func TestGuidesOfInstalledApps(t *testing.T) {
	base := t.TempDir()
	d := volumeservice.Deploy{Name: "axiom-docs", Global: true,
		Guides: map[string][]string{"crm": {"sales"}, "tasks": {"taskboard", "planner"}, "mail": {"mail"}},
		Files: []volumeservice.ManagedFile{{Path: "index.md", Text: "# Guides"}, {Path: "crm.md", Text: "# CRM"}, {Path: "crm/roles.md", Text: "# Roles"},
			{Path: "tasks.md", Text: "# Tasks"}, {Path: "mail.md", Text: "# Mail"}, {Path: "chat.md", Text: "# Chat"}}}
	if _, err := volumeservice.ShipManaged(base, 0, nil, d, dataclass.Public); err != nil {
		t.Fatal(err)
	}
	installs := map[uint64][]string{5: {"planner"}, 6: {"sales"}}
	every := false
	g := &volumeservice.Guides{
		Installed: func(_ context.Context, tenant uint64, app string) bool { return slices.Contains(installs[tenant], app) },
		Tenants: func(_ context.Context, user uint64) []uint64 {
			if user == 7 {
				return []uint64{5, 6}
			}
			return nil
		},
		All: func(features.ServiceArgs) bool { return every },
	}
	ctx := context.Background()
	user := func(id, tenant uint64) features.Principal {
		return features.Principal{Kind: features.PrincipalUser, UserID: id, TenantID: tenant}
	}
	for _, c := range []struct {
		who  string
		p    features.Principal
		want []string
	}{
		{"a member", user(7, 5), []string{"managed/axiom-docs/crm", "managed/axiom-docs/mail"}},
		{"another tenant's", user(8, 6), []string{"managed/axiom-docs/mail", "managed/axiom-docs/tasks"}},
		{"a tenant with nothing installed", user(8, 9), []string{"managed/axiom-docs/crm", "managed/axiom-docs/mail", "managed/axiom-docs/tasks"}},
		{"a person of two tenants in the global one", user(7, features.GlobalTenantID), []string{"managed/axiom-docs/mail"}},
		{"a guest of no tenant", user(9, features.GlobalTenantID), []string{}},
		{"a service of the global tenant", features.ServicePrincipalFor(features.GlobalTenantID, "x"), []string{}},
	} {
		if got := g.Left(ctx, c.p, base); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, not %v", c.who, got, c.want)
		}
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: user(7, 5)}
	want := []string{"managed/axiom-docs/crm.md", "managed/axiom-docs/crm/", "managed/axiom-docs/mail.md", "managed/axiom-docs/mail/"}
	if got := g.Unsearched(args, base); !slices.Equal(got, want) {
		t.Errorf("unsearched %v", got)
	}
	every = true
	if got := g.Unsearched(args, base); len(got) != 0 {
		t.Errorf("everything asked for, and %v left out", got)
	}
	var none *volumeservice.Guides
	if got := none.Left(ctx, args.Principal, base); len(got) != 0 || len(none.Unsearched(args, base)) != 0 {
		t.Errorf("no Guides left %v out", got)
	}

	// A guide must be in the deploy, and about something
	for _, bad := range []map[string][]string{{"nowhere": {"sales"}}, {"crm": nil}} {
		d.Guides = bad
		if err := volumeservice.CheckDeploy(d); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}

func TestWithoutGuides(t *testing.T) {
	text := "# Guides\n\n- [CRM](crm.md): deals\n- [Chat](chat.md)\n- [CRM mail](crm-mail.md)\n* [Roles](./crm/roles.md#who)\n\nSee [CRM](crm.md).\n"
	want := "# Guides\n\n- [Chat](chat.md)\n- [CRM mail](crm-mail.md)\n\nSee [CRM](crm.md).\n"
	if got := volumeservice.WithoutGuides(text, []string{"crm"}); got != want {
		t.Fatalf("got %q", got)
	}
	if got := volumeservice.WithoutGuides(text, nil); got != text {
		t.Fatalf("nothing left out, and got %q", got)
	}
}
