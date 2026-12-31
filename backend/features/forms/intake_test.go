package forms_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/forms"
)

// ticketForm is a published form for an intake type: a command-only type
// that says what a form may ask for it.
func (f *fixture) ticketForm(audience string) (string, map[string]string) {
	f.ok("entity.import", "ticket", map[string]any{"entity": map[string]any{
		"id": "ticket", "name": "Ticket", "titleField": "subject", "fields": []any{
			map[string]any{"id": "subject", "name": "Subject", "type": "text", "required": true},
			map[string]any{"id": "who", "name": "Who", "type": "text"},
			map[string]any{"id": "mail", "name": "Mail", "type": "text"},
			map[string]any{"id": "team", "name": "Team", "type": "text"},
			map[string]any{"id": "state", "name": "State", "type": "text"},
		},
		"access": map[string]any{"commands": []any{"desk.open"}, "intake": map[string]any{
			"fields": []any{"subject", "who", "mail", "team"}, "asked": []any{"subject", "who", "mail"}, "name": "who", "email": "mail"}},
	}})
	f.publish("ticket")
	form := f.ok("record.create", "", map[string]any{"entity": forms.EntityForm, "values": map[string]any{
		"title": "Contact support", "entity": "ticket", "audience": audience}}).Target
	return form, map[string]string{}
}

func (f *fixture) question(form string, ids map[string]string, name string, v map[string]any) {
	v["form"] = form
	ids[name] = f.ok("record.create", "", map[string]any{"entity": forms.EntityField, "values": v}).Target
	f.settle()
}

func into(field string) map[string]any { return map[string]any{"record": "primary", "field": field} }

// A form for a type only its app's command makes writes no such record: the
// submission says what the ticket is to be, once, under an id of its own.
func TestIntake(t *testing.T) {
	f := setup(t)
	form, ids := f.ticketForm("public")
	refused := func(code string) {
		t.Helper()
		f.settle()
		if res := f.exec(forms.PublishID, form, map[string]any{}); res.Common.Code != 422 || !strings.Contains(fmt.Sprint(res.Problems), code) {
			t.Fatalf("publishing says %d %+v, want %s", res.Common.Code, res.Problems, code)
		}
	}
	f.question(form, ids, "team", map[string]any{"kind": "hidden", "default": "billing", "target": into("team")})
	refused("intake_says_nothing")
	f.question(form, ids, "message", map[string]any{"kind": "longText", "label": "How can we help?", "required": true})
	refused("intake_nobody")
	f.question(form, ids, "mail", map[string]any{"kind": "text", "label": "Email", "required": true, "target": into("mail")})
	f.question(form, ids, "state", map[string]any{"kind": "text", "label": "State", "target": into("state")})
	refused("intake_field")
	f.ok("record.delete", ids["state"], map[string]any{"entity": forms.EntityField})
	f.question(form, ids, "plan", map[string]any{"kind": "enum", "label": "Your plan", "options": []any{map[string]any{"id": "p1", "name": "Team *plan*"}}})
	f.settle()
	f.ok(forms.PublishID, form, map[string]any{})
	f.settle()

	res := f.exec(forms.SubmitID, "", map[string]any{"form": form, "answers": map[string]any{ids["mail"]: "not an address", ids["message"]: "Help"}})
	if res.Common.Code != 422 || !strings.Contains(fmt.Sprint(res.Problems), "not an email address") {
		t.Fatalf("a bad address: %d %+v", res.Common.Code, res.Problems)
	}
	f.ok(forms.SubmitID, "", map[string]any{"form": form, "answers": map[string]any{
		ids["mail"]: " dana@acme.test ", ids["message"]: "It *broke*", ids["plan"]: "p1", ids["team"]: "forged"}})
	f.ok(forms.SubmitID, "", map[string]any{"form": form, "answers": map[string]any{ids["mail"]: "evan@acme.test", ids["message"]: "Only this"}})
	if n := len(f.all("ticket")); n != 0 {
		t.Fatalf("the form wrote %d tickets itself", n)
	}
	got := map[string]forms.Taken{}
	for _, s := range f.all(forms.EntitySubmission) {
		var k forms.Taken
		if err := json.Unmarshal(s["taken"], &k); err != nil {
			t.Fatal(err)
		}
		if k.Entity != "ticket" || k.ID == "" || !strings.Contains(string(s["records"]), k.ID) {
			t.Errorf("taken %s, records %s", s["taken"], s["records"])
		}
		got[string(k.Fields["mail"])] = k
	}
	dana, evan := got[`"dana@acme.test"`], got[`"evan@acme.test"`]
	if string(dana.Fields["team"]) != `"billing"` || dana.Body != "**How can we help?**\n\nIt \\*broke\\*\n\n**Your plan**\n\nTeam \\*plan\\*" {
		t.Errorf("Dana's says %+v %q", dana.Fields, dana.Body)
	}
	if evan.Body != "Only this" || evan.ID == dana.ID {
		t.Errorf("Evan's says %q under %s", evan.Body, evan.ID)
	}
}
