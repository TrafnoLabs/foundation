package forms_test

import (
	"testing"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/forms"
)

// forms.open (forge 60d-3): a member with no grant sees the published
// internal forms, and neither a public, an unlisted nor an unpublished one;
// a guest sees none.
func TestOpen(t *testing.T) {
	f := setup(t)
	form, _ := f.contactForm()
	member := features.ServiceArgs{Ctx: args().Ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: 42, TenantID: features.LocalTenantID}}
	n := func(want int, when string) {
		t.Helper()
		f.settle()
		l, err := forms.Open(member, *f.deps)
		if err != nil || len(l) != want || want == 1 && (l[0].ID != form || l[0].Title != "Get in touch" || l[0].Entity != "contact") {
			t.Fatalf("%s: %+v, %v", when, l, err)
		}
	}
	set := func(k string, v any) {
		f.ok("record.update", form, map[string]any{"entity": forms.EntityForm, "set": map[string]any{k: v}})
	}
	n(1, "published")
	guest := member
	guest.Principal.Guest = true
	if l, err := forms.Open(guest, *f.deps); err != nil || len(l) != 0 {
		t.Fatalf("a guest sees %+v, %v", l, err)
	}
	set("unlisted", true)
	n(0, "unlisted")
	set("unlisted", false)
	n(1, "listed again")
	set("audience", "public")
	n(0, "public")
	set("audience", "internal")
	f.ok(forms.UnpublishID, form, map[string]any{})
	n(0, "unpublished")
}
