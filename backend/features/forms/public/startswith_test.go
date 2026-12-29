package public_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/forms"
	"github.com/SgtFlame/foundation/backend/features/forms/public"
)

// A link starts a drawn field with its own value (forge 88k-1), escaped and
// for the visitor to change; a field that names no parameter, a value that
// is none of a field's options and a very long one are left as they were.
func TestLinkStartsFields(t *testing.T) {
	f := setup(t)
	token, ids := f.form("public")
	add := func(v map[string]any) string {
		v["form"] = f.formID(token)
		return f.ok("record.create", "", map[string]any{"entity": forms.EntityField, "values": v}).Target
	}
	add(map[string]any{"kind": "enum", "label": "Which one?", "fromQuery": "bundle", "options": []any{
		map[string]any{"id": "ideas", "name": "Ideas"}, map[string]any{"id": "shop", "name": "Shop"}}})
	first := add(map[string]any{"kind": "text", "label": "First name", "fromQuery": "first"})
	f.all(forms.EntityField)
	f.ok(forms.PublishID, f.formID(token), map[string]any{})
	f.all(forms.EntityForm)
	path := public.Path + token
	_, body := f.get(path + "?bundle=shop&first=" + url.QueryEscape(`Bea"><script>x`) + "&" + ids["name"] + "=Mallory")
	for _, want := range []string{`<option value="shop" selected>Shop</option>`, `<option value="ideas">`, `id="f-` + first + `" name="` + first + `" value="Bea&#34;&gt;&lt;script&gt;x"`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	// the page's own address, in the form's action, carries the query as it was
	if strings.Contains(body, `value="Mallory`) {
		t.Error("a field that names no parameter was filled from the link")
	}
	if _, body := f.get(path + "?bundle=nothing&first=" + strings.Repeat("x", 501)); strings.Contains(body, " selected") || strings.Contains(body, `value="xxx`) {
		t.Error("a value that cannot be one was drawn")
	}
}
