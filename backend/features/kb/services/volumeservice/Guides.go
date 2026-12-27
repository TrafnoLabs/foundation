package volumeservice

import (
	"context"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
)

// Guides decides which guides of the documentation a reader is shown and
// finds (forge 170j-12): those of the applications they have, and those that
// belong to none. A managed Volume's marker names the applications a guide
// is about (Managed.Guides). It is what is offered, never access: a link, a
// citation or a path still opens any guide. A nil Guides leaves none out.
type Guides struct {
	// Installed tells whether an application is installed in a tenant.
	Installed func(ctx context.Context, tenant uint64, app string) bool
	// Tenants are the tenants a person is a member of, for one who reads in
	// the global tenant, where nobody is a member.
	Tenants func(ctx context.Context, user uint64) []uint64
	// All tells whether the caller asked for every guide (their setting).
	All func(args features.ServiceArgs) bool
}

// Of are the guides of m about applications p has not got, by their path in
// the Volume without an extension: "crm" is crm.md and what is in crm/. A
// person in the global tenant has what any tenant of theirs has; one with no
// tenant, and anything else that runs there, is shown every guide.
func (g *Guides) Of(ctx context.Context, p features.Principal, m Marker) []string {
	if g == nil || g.Installed == nil || m.Managed == nil || len(m.Managed.Guides) == 0 {
		return nil
	}
	tenants := []uint64{p.TenantID}
	if p.TenantID == features.GlobalTenantID {
		tenants = nil
		if p.Kind == features.PrincipalUser && g.Tenants != nil {
			tenants = g.Tenants(ctx, p.UserID)
		}
	}
	if len(tenants) == 0 || tenants[0] == 0 {
		return nil
	}
	has := map[string]bool{}
	installed := func(app string) bool {
		on, known := has[app]
		if !known {
			on = slices.ContainsFunc(tenants, func(t uint64) bool { return g.Installed(ctx, t, app) })
			has[app] = on
		}
		return on
	}
	var out []string
	for guide, apps := range m.Managed.Guides {
		if !slices.ContainsFunc(apps, installed) {
			out = append(out, guide)
		}
	}
	sort.Strings(out)
	return out
}

// Left are the guides of every global managed Volume under base that Of
// leaves out for p, by their path from the global tenant's root, without an
// extension (managed/axiom-docs/crm).
func (g *Guides) Left(ctx context.Context, p features.Principal, base string) []string {
	out := []string{}
	if g == nil {
		return out
	}
	for _, v := range GlobalVolumes(base) {
		m, err := ReadMarker(v.Dir)
		if err != nil {
			continue
		}
		for _, guide := range g.Of(ctx, p, m) {
			out = append(out, ManagedFolder+"/"+v.Name+"/"+guide)
		}
	}
	return out
}

// Unsearched are the paths a search for args' principal leaves out
// (indexservice.Filter.ExceptPaths): Left's, unless they asked for every
// guide.
func (g *Guides) Unsearched(args features.ServiceArgs, base string) []string {
	if g == nil || (g.All != nil && g.All(args)) {
		return nil
	}
	return GuidePaths("", g.Left(args.Context(), args.Principal, base))
}

// GuidePaths are guides' files and folders under dir, as a search leaves
// them out: dir/crm.md and dir/crm/.
func GuidePaths(dir string, guides []string) []string {
	var out []string
	for _, guide := range guides {
		p := path.Join(dir, guide)
		out = append(out, p+".md", p+"/")
	}
	return out
}

// InGuide tells whether a path in a Volume is one of guides' pages or
// folders.
func InGuide(guides []string, rel string) bool {
	rel = strings.TrimSuffix(rel, ".md")
	return slices.ContainsFunc(guides, func(g string) bool { return rel == g || strings.HasPrefix(rel, g+"/") })
}

// IndexFile is the page of a managed Volume that lists its guides.
const IndexFile = "index.md"

var listed = regexp.MustCompile(`^\s*[-*] \[[^\]]*\]\(([^)#\s]+)`)

// WithoutGuides is an index page's text without its list items that lead to
// guides (guideLines in the browser's editors/markdown/guides.ts).
func WithoutGuides(text string, guides []string) string {
	if len(guides) == 0 {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool {
		m := listed.FindStringSubmatch(line)
		return m != nil && InGuide(guides, path.Clean(m[1]))
	}), "")
}

// Under is Of for the Volume at dir, for a page that reads its folder.
func (g *Guides) Under(ctx context.Context, p features.Principal, dir string) []string {
	if g == nil {
		return nil
	}
	m, err := ReadMarker(dir)
	if err != nil {
		return nil
	}
	return g.Of(ctx, p, m)
}
