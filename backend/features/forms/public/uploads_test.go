package public_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/forms"
	"github.com/SgtFlame/foundation/backend/features/forms/public"
	"github.com/SgtFlame/foundation/backend/features/records"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

// stepsForm makes a public form of two steps, the second asking for a CV
// (a file, PDFs only, at most 1 MB).
func (f *fixture) stepsForm() (string, map[string]string) {
	form := f.ok("record.create", "", map[string]any{"entity": forms.EntityForm, "values": map[string]any{
		"title": "Apply", "entity": "contact", "match": "email", "audience": "public",
		"pages": []any{map[string]any{"id": "you", "title": "About you"}, map[string]any{"id": "cv", "title": "Your CV"}},
	}}).Target
	ids := map[string]string{}
	field := func(name string, v map[string]any) {
		v["form"] = form
		ids[name] = f.ok("record.create", "", map[string]any{"entity": forms.EntityField, "values": v}).Target
	}
	field("email", map[string]any{"page": "you", "kind": "text", "label": "Email", "required": true, "target": map[string]any{"record": "primary", "field": "email"}})
	field("cv", map[string]any{"page": "cv", "kind": "file", "label": "CV", "required": true, "help": "A PDF.",
		"validation": map[string]any{"accept": []any{"application/pdf"}, "maxMB": 1}, "target": map[string]any{"record": "primary", "field": "cv"}})
	f.all(forms.EntityField)
	f.ok(forms.PublishID, form, map[string]any{})
	for _, r := range f.all(forms.EntityForm) {
		if str(r, "_id") == form {
			return str(r, "token"), ids
		}
	}
	f.t.Fatal("no form")
	return "", nil
}

var pdf = []byte("%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n")

type part struct {
	name, file string
	body       []byte
}

func (f *fixture) multipart(path string, fields map[string]string, parts ...part) (int, string) {
	f.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	for _, p := range parts {
		fw, _ := w.CreateFormFile(p.name, p.file)
		_, _ = fw.Write(p.body)
	}
	_ = w.Close()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Post(f.srv.URL+path, w.FormDataContentType(), &b)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

var refRe = regexp.MustCompile(`type="hidden" name="([0-9]+)" value="([^"]+)"`)

// A form with steps and a file: the page draws both steps and a file
// input; a file of the wrong kind or too large is refused at its field; a
// PDF sent with the submission is kept, and a page sent again after a
// problem carries the signed reference in place of the file; the contact
// gets the file, which only this form may set.
func TestUploads(t *testing.T) {
	f := setup(t)
	token, ids := f.stepsForm()
	path := public.Path + token
	code, body := f.get(path)
	if code != 200 || !strings.Contains(body, `enctype="multipart/form-data"`) || !strings.Contains(body, `data-step="1"`) ||
		!strings.Contains(body, "Step 2 of 2") || !strings.Contains(body, `type="file" id="f-`+ids["cv"]+`"`) || !strings.Contains(body, `accept="application/pdf"`) {
		t.Fatalf("page %d %s", code, body)
	}
	send := func(fields map[string]string, parts ...part) (int, string) {
		fields["_stamp"] = f.stamp(path)
		f.wait(10 * time.Second)
		return f.multipart(path, fields, parts...)
	}
	// HTML pretending to be a PDF, and a PDF over 1 MB
	if code, body := send(map[string]string{ids["email"]: "a@b.test"}, part{ids["cv"], "cv.pdf", []byte("<html><script>x()</script></html>")}); code != 422 || !strings.Contains(body, "not taken here") {
		t.Fatalf("html: %d %s", code, body)
	}
	big := append(append([]byte{}, pdf...), bytes.Repeat([]byte("x"), 2<<20)...)
	if code, body := send(map[string]string{ids["email"]: "a@b.test"}, part{ids["cv"], "cv.pdf", big}); code != 422 || !strings.Contains(body, "larger than 1 MB") {
		t.Fatalf("big: %d %s", code, body)
	}
	// A PDF with a missing email: refused, but the file is kept and drawn
	code, body = send(map[string]string{}, part{ids["cv"], "Dana CV.pdf", pdf})
	m := refRe.FindStringSubmatch(body)
	if code != 422 || m == nil || m[1] != ids["cv"] || !strings.Contains(body, "Attached: Dana CV.pdf") {
		t.Fatalf("kept: %d %s", code, body)
	}
	ref := strings.ReplaceAll(m[2], "&#43;", "+")
	// A forged reference is no file
	if code, body := send(map[string]string{ids["email"]: "x@b.test", ids["cv"]: "e30.AAAA"}); code != 422 || !strings.Contains(body, "CV is required") {
		t.Fatalf("forged ref: %d %s", code, body)
	}
	code, body = send(map[string]string{ids["email"]: "dana@b.test", ids["cv"]: ref})
	if code != 200 {
		t.Fatalf("submit %d %s", code, body)
	}
	contacts := f.all("contact")
	if len(contacts) != 1 {
		t.Fatalf("contacts %v", contacts)
	}
	var cv records.FileRef
	_ = json.Unmarshal(contacts[0]["cv"], &cv)
	if cv.Name != "Dana CV.pdf" || cv.ContentType != "application/pdf" || cv.Size != int64(len(pdf)) {
		t.Fatalf("cv %+v", cv)
	}
	// The file may not be set through another form's submission
	other, oids := f.stepsForm()
	_ = other
	var otherID string
	for _, r := range f.all(forms.EntityForm) {
		if str(r, "token") == other {
			otherID = str(r, "_id")
		}
	}
	res := f.exec(forms.SubmitID, "", map[string]any{"form": otherID, "answers": map[string]any{oids["email"]: "sam@b.test", oids["cv"]: cv}})
	if res.Common.Code < 400 || !strings.Contains(res.Problems[0].Message, "attach the file again") {
		t.Fatalf("another form's file: %d %+v", res.Common.Code, res.Problems)
	}
}

// The page's script uploads a file as soon as it is chosen: POST
// /f/<token>/upload with the page's stamp gives a signed reference; without
// a stamp, or for a field that takes no file, it refuses.
func TestUploadEndpoint(t *testing.T) {
	f := setup(t)
	token, ids := f.stepsForm()
	path := public.Path + token
	stamp := f.stamp(path)
	code, body := f.multipart(path+"/upload", map[string]string{"field": ids["cv"], "_stamp": stamp}, part{"file", "cv.pdf", pdf})
	var got struct{ Ref, Name, Error string }
	_ = json.Unmarshal([]byte(body), &got)
	if code != 200 || got.Ref == "" || got.Name != "cv.pdf" {
		t.Fatalf("upload %d %s", code, body)
	}
	if code, _ := f.multipart(path+"/upload", map[string]string{"field": ids["cv"]}, part{"file", "cv.pdf", pdf}); code != 403 {
		t.Fatalf("no stamp: %d", code)
	}
	if code, _ := f.multipart(path+"/upload", map[string]string{"field": ids["email"], "_stamp": stamp}, part{"file", "cv.pdf", pdf}); code != 400 {
		t.Fatalf("not a file field: %d", code)
	}
	// the reference is the submission's file
	f.wait(10 * time.Second)
	if code, body := f.multipart(path, map[string]string{"_stamp": stamp, ids["email"]: "ann@b.test", ids["cv"]: got.Ref}); code != 200 {
		t.Fatalf("submit %d %s", code, body)
	}
	if c := f.all("contact"); len(c) != 1 || !strings.Contains(string(c[0]["cv"]), "cv.pdf") {
		t.Fatalf("contacts %v", c)
	}
}

// embed.js puts the form in an iframe on another site.
func TestEmbed(t *testing.T) {
	f := setup(t)
	token, _ := f.form("public")
	code, body := f.get(public.Path + token + "/embed.js")
	if code != 200 || !strings.Contains(body, "'/f/' + token") || !strings.Contains(body, "'"+token+"'") || !strings.Contains(body, "axiom-form-height") || !strings.Contains(body, "axiom-form-redirect") {
		t.Fatalf("embed %d %s", code, body)
	}
	if code, _ := f.get(public.Path + "nonsense/embed.js"); code != 404 {
		t.Fatalf("unknown embed: %d", code)
	}
}

// Forge 60e-4: somebody signed in sends a file for a form they fill in
// inside the app. It is checked as a visitor's is, taken by form.submit for
// that form alone, and refused for a form they may not fill in.
func TestMemberFiles(t *testing.T) {
	f := setup(t)
	_, ids := f.stepsForm()
	form := str(f.all(forms.EntityForm)[0], "_id")
	f.ok("record.update", form, map[string]any{"entity": forms.EntityForm, "set": map[string]any{"audience": "internal"}})
	f.all(forms.EntityForm)
	who := features.Principal{Kind: features.PrincipalUser, UserID: 7, TenantID: features.LocalTenantID}
	router := gin.New()
	router.Use(rest.Middleware(rest.WithAuthenticate(func(*http.Request) (features.Principal, error) { return who, nil })))
	public.Register(router, func() public.Deps {
		return public.Deps{Records: *f.deps, JetStream: func(context.Context, uint64) (jetstream.JetStream, error) { return f.js, nil }}
	})
	f.srv = httptest.NewServer(router)
	t.Cleanup(f.srv.Close)
	send := func(form, name string, body []byte) (int, string, records.FileRef) {
		code, out := f.multipart(public.MemberFiles, map[string]string{"form": form, "field": ids["cv"]}, part{"file", name, body})
		var got public.MemberFile
		_ = json.Unmarshal([]byte(out), &got)
		if got.File == nil {
			return code, got.Message, records.FileRef{}
		}
		return code, "", *got.File
	}
	code, _, ref := send(form, "Dana CV.pdf", pdf)
	if code != 200 || ref.Name != "Dana CV.pdf" || ref.ContentType != "application/pdf" {
		t.Fatalf("a member's file: %d %+v", code, ref)
	}
	if code, why, _ := send(form, "cv.pdf", []byte("<html><script>x()</script></html>")); code != 422 || !strings.Contains(why, "This kind of file is not taken here") {
		t.Fatalf("html: %d %s", code, why)
	}
	if code, why, _ := send(form, "cv.pdf", append(bytes.Clone(pdf), bytes.Repeat([]byte("x"), 2<<20)...)); code != 422 || !strings.Contains(why, "larger than 1 MB") {
		t.Fatalf("big: %d %s", code, why)
	}
	if code, _, _ := send("nothere", "cv.pdf", pdf); code != 404 {
		t.Fatalf("no form: %d", code)
	}
	f.ok(forms.SubmitID, "", map[string]any{"form": form, "answers": map[string]any{ids["email"]: "dana@b.test", ids["cv"]: ref}})
	if c := f.all("contact"); len(c) != 1 || !strings.Contains(string(c[0]["cv"]), "Dana CV.pdf") {
		t.Fatalf("the contact: %v", c)
	}
	for name, p := range map[string]features.Principal{
		"a guest":        {Kind: features.PrincipalUser, UserID: 60, TenantID: features.LocalTenantID, Guest: true},
		"another tenant": {Kind: features.PrincipalUser, UserID: 7, TenantID: 9},
	} {
		who = p
		if code, _, _ := send(form, "cv.pdf", pdf); code != 404 {
			t.Errorf("%s: %d", name, code)
		}
	}
	who = features.AnonymousPrincipal()
	if code, _, _ := send(form, "cv.pdf", pdf); code != 401 {
		t.Errorf("nobody: %d", code)
	}
}
