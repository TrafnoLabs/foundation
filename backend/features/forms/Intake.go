package forms

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/text"
)

// A form may fill a type whose records only its app's command makes, such
// as a support ticket (forge 60d-1, records.Access.Intake). form.submit then
// writes no such record: it keeps on the submission what the answers say
// (Taken), names the record there under a new id, and the owning app makes
// it from that with its own command.

// Taken is what a submission says for an intake type (formsSubmission.taken).
type Taken struct {
	Entity string `json:"entity"`
	ID     string `json:"id"`
	// Fields are the answers and hidden values that fill a field, by field id
	Fields map[string]json.RawMessage `json:"fields"`
	// Body is every answer that fills no field, as Markdown
	Body string `json:"body,omitempty"`
}

// maxTakenBody bounds the text one submission gives, in bytes.
const maxTakenBody = 90_000

var emailAddress = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

// intakeOf is e's intake, when a form fills it that way.
func intakeOf(e records.EntityType) *records.Intake {
	if len(e.Access.Commands) == 0 {
		return nil
	}
	return e.Access.Intake
}

// checkIntake is what is wrong with a definition whose primary type is an
// intake: Check's rules for it.
func checkIntake(d Definition, e records.EntityType, add func(path, code, format string, a ...any)) {
	in := intakeOf(e)
	if in == nil {
		return
	}
	if d.Match != "" {
		add("match", "intake_match", "each response makes a new %s, so there is nothing to match on", e.Name)
	}
	says := false
	for _, f := range d.Fields {
		if !Holds(f.Kind) || f.Kind == KindHidden {
			continue
		}
		if f.Target == nil {
			says = says || f.Kind != KindFile
			continue
		}
		if f.Target.Record != Primary {
			continue
		}
		says = says || f.Target.Field == e.TitleField
		if !slices.Contains(in.Fields, f.Target.Field) {
			add("fields."+f.ID+".target.field", "intake_field", "a form cannot fill %s's %q", e.Name, f.Target.Field)
		}
	}
	if !says {
		add("fields", "intake_says_nothing", "ask what it is about: a question that fills no field is the message")
	}
}

// CheckAudience is what is wrong with who may fill the form in: a public
// form for an intake has to ask who is writing, while a member is known.
func CheckAudience(d Definition, types Types, form map[string]json.RawMessage) []Problem {
	e, ok := types(d.Entity)
	if !ok {
		return nil
	}
	in := intakeOf(e)
	var audience string
	_ = json.Unmarshal(form["audience"], &audience)
	if in == nil || audience != "public" || in.Name == "" && in.Email == "" {
		return nil
	}
	for _, f := range d.Fields {
		if Holds(f.Kind) && f.Target != nil && f.Target.Record == Primary && f.Target.Field != "" && (f.Target.Field == in.Name || f.Target.Field == in.Email) {
			return nil
		}
	}
	return []Problem{{Path: "fields", Code: "intake_nobody", Message: "ask who is writing: add their email address, or their name"}}
}

// take works out what a submission says for the intake type e. The form's
// publisher must be able to make such records, as with any other type.
func take(d live.Decision, deps data.Deps, as features.Principal, def Definition, e records.EntityType, values, kept map[string]json.RawMessage) (*Taken, []records.FileRef, []live.Problem) {
	in := intakeOf(e)
	res := records.Resource(as, e.ID)
	if authz.Check(d.Context(), as, "record.create", res).Err("record.create", res) != nil {
		return nil, nil, []live.Problem{{Path: "args.form", Code: "form_problem", Message: "this form's publisher can no longer write its records; publish it again"}}
	}
	t := &Taken{Entity: e.ID, ID: strconv.FormatUint(features.NewTSID(), 10), Fields: orEmpty(values)}
	if in.Email != "" {
		for _, f := range def.Fields {
			if f.Target == nil || f.Target.Record != Primary || f.Target.Field != in.Email {
				continue
			}
			var s string
			if json.Unmarshal(kept[f.ID], &s) != nil || strings.TrimSpace(s) == "" {
				continue
			}
			if s = strings.TrimSpace(s); !emailAddress.MatchString(s) {
				return nil, nil, []live.Problem{{Path: "answers." + f.ID, Code: "invalid_answer", Message: labelOf(f) + ": not an email address"}}
			}
			t.Fields[in.Email], _ = json.Marshal(s)
		}
	}
	// A member who did not say is known by their account
	if p := d.Principal; in.Name != "" && p.Kind == features.PrincipalUser && records.IsNull(t.Fields[in.Name]) && deps.Users != nil {
		if u, ok := deps.Users(p.TenantID, []uint64{p.UserID})[p.UserID]; ok {
			name := u.DisplayName
			if name == "" {
				name = u.Username
			}
			t.Fields[in.Name], _ = json.Marshal(name)
		}
	}
	var files []records.FileRef
	type said struct{ label, answer string }
	var all []said
	for _, f := range def.Order() {
		a, ok := kept[f.ID]
		if !ok || f.Target != nil {
			continue
		}
		if f.Kind == KindFile {
			var ref records.FileRef
			if json.Unmarshal(a, &ref) == nil && ref.ID != "" {
				files = append(files, ref)
			}
			continue
		}
		if s := spoken(f, a); s != "" {
			all = append(all, said{labelOf(f), s})
		}
	}
	var b strings.Builder
	for i, s := range all {
		if i > 0 {
			b.WriteString("\n\n")
		}
		// One question is the message; with several, each says which it was
		if len(all) > 1 {
			b.WriteString("**" + text.FromPlain(s.label) + "**\n\n")
		}
		b.WriteString(s.answer)
	}
	t.Body = b.String()
	if len(t.Body) > maxTakenBody {
		return nil, nil, []live.Problem{{Path: "answers", Code: "invalid_answer", Message: "that is too long to send: shorten it"}}
	}
	return t, files, nil
}

// spoken is an answer as Markdown somebody reads: a choice by its name,
// yes or no, and what was typed as it was typed.
func spoken(f Field, a json.RawMessage) string {
	name := func(id string) string {
		for _, o := range f.Options {
			if o.ID == id && o.Name != "" {
				return o.Name
			}
		}
		return id
	}
	var s string
	var list []string
	var yes bool
	switch {
	case json.Unmarshal(a, &s) == nil:
		if len(f.Options) > 0 {
			s = name(s)
		}
	case json.Unmarshal(a, &list) == nil:
		for i, x := range list {
			list[i] = name(x)
		}
		s = strings.Join(list, ", ")
	case json.Unmarshal(a, &yes) == nil:
		s = "No"
		if yes {
			s = "Yes"
		}
	default:
		s = fmt.Sprint(string(a))
	}
	return text.FromPlain(s)
}
