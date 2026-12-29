package public_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/approvals/public"
	"github.com/SgtFlame/foundation/backend/features/docs"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/social/contracttest"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

// volume makes the Volume 42 in the default tenant and gives its folder.
func (f *fixture) volume() string {
	dir := filepath.Join(kbservice.TenantRoot(f.root, 1), "marketing")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	f.file(filepath.Join(dir, ".volume.json"), []byte(`{"id":"42"}`))
	return dir
}

func (f *fixture) file(path string, b []byte) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func fingerprint(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// asked makes a waiting request of a launch with a post per network, one
// with an image.
func (f *fixture) asked(id string, approver string, hash string) {
	f.ok("record.create", id, map[string]any{"entity": "apprRequest", "values": map[string]any{"entity": "gtmContentItem", "record": id, "title": "Launch post",
		"shown": "Launch post\n\nThe long draft.", "version": 4, "requestedBy": "1", "approvers": []string{approver}, "status": "waiting",
		"posts": []any{
			map[string]any{"post": "p1", "network": "bluesky", "text": "Beans <b>for</b> everyone.", "images": []any{map[string]any{"volumeId": "42", "path": "dot.png", "name": "dot.png", "alt": "A red dot", "hash": hash}}},
			map[string]any{"post": "p2", "network": "linkedin", "text": "We roast on Mondays.", "images": []any{}},
		}}})
}

func (f *fixture) signIn(c *http.Client, page string) {
	f.t.Helper()
	post(f.t, c, page+"/code", nil)
	if code, body := post(f.t, c, page+"/verify", url.Values{"code": {f.lastCode()}}); code != 200 {
		f.t.Fatalf("signing in (%d): %s", code, body)
	}
}

// The review page draws each network's post with its images, which only the
// approver's session opens, and only while they are the images asked about.
func TestPostsPerNetwork(t *testing.T) {
	f := setup(t)
	dir := f.volume()
	png, _ := base64.StdEncoding.DecodeString(contracttest.PNG)
	f.file(filepath.Join(dir, "dot.png"), png)
	f.asked("rq1", fmt.Sprint(guestID), fingerprint(png))
	f.asked("rq2", "8", fingerprint(png))
	token := f.link("lnk1", nil)
	time.Sleep(300 * time.Millisecond)
	srv := f.serve()
	page := srv.URL + "/r/" + token
	priya := browser()

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if res, err := noFollow.Get(page + "/i/rq1/0/0"); err != nil || res.StatusCode != http.StatusSeeOther {
		t.Fatalf("an image without a session: %v %v", res, err)
	}
	f.signIn(priya, page)
	_, body := get(t, priya, page)
	for _, want := range []string{"Bluesky", "LinkedIn", "Beans &lt;b&gt;for&lt;/b&gt; everyone.", "We roast on Mondays.", `src="/r/` + token + `/i/rq1/0/0"`, `alt="A red dot"`, "The long draft."} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "rq2") {
		t.Error("another approver's request is on the page")
	}
	res, err := priya.Get(page + "/i/rq1/0/0")
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("the image: %v %v", res, err)
	}
	res.Body.Close()
	for _, bad := range []string{"rq1/0/1", "rq1/1/0", "rq1/9/0", "rq1/-1/0", "rq1/x/0", "rq2/0/0", "nope/0/0"} {
		if code, _ := get(t, priya, page+"/i/"+bad); code != http.StatusNotFound {
			t.Errorf("%s: %d", bad, code)
		}
	}
	// Replaced under the same name, the image is not the one asked about
	f.file(filepath.Join(dir, "dot.png"), append(png, 0))
	if code, _ := get(t, priya, page+"/i/rq1/0/0"); code != http.StatusNotFound {
		t.Errorf("a replaced image: %d", code)
	}
}

// A Docs page asked about is read on its own page while it is the content
// that was asked about, and refused once it changed.
func TestAskedDocsPage(t *testing.T) {
	f := setup(t)
	dir := f.volume()
	f.ok("entity.import", "docsPage", map[string]any{"entity": map[string]any{"id": "docsPage", "name": "Page", "fields": []any{map[string]any{"id": "volume", "name": "Library", "type": "text"}}}})
	res := f.ok("entity.publish", "docsPage", map[string]any{"rev": 1})
	if _, err := f.p.WaitFor(context.Background(), 1, entities.PublishedProjector, "entity.docsPage", res.Seq, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"format":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Our autumn plan"}]}]}}`)
	file := filepath.Join(dir, filepath.FromSlash(docs.PageFile("42", "900001").Path))
	f.file(file, raw)
	f.ok("record.create", "900001", map[string]any{"entity": "docsPage", "values": map[string]any{"volume": "42"}})
	f.ok("record.create", "rq1", map[string]any{"entity": "apprRequest", "values": map[string]any{"entity": "docsPage", "record": "900001", "title": "Autumn", "shown": fingerprint(raw),
		"version": 1, "requestedBy": "1", "approvers": []string{fmt.Sprint(guestID)}, "status": "waiting"}})
	token := f.link("lnk1", nil)
	time.Sleep(300 * time.Millisecond)
	page := f.serve().URL + "/r/" + token
	priya := browser()
	f.signIn(priya, page)
	if _, body := get(t, priya, page); strings.Contains(body, fingerprint(raw)) || !strings.Contains(body, "/r/"+token+"/p/rq1") {
		t.Fatalf("the page shows the fingerprint or no link: %s", body)
	}
	if code, body := get(t, priya, page+"/p/rq1"); code != 200 || !strings.Contains(body, "Our autumn plan") {
		t.Fatalf("reading the page (%d): %s", code, body)
	}
	f.file(file, []byte(strings.Replace(string(raw), "autumn", "secret", 1)))
	if code, body := get(t, priya, page+"/p/rq1"); code != http.StatusConflict || strings.Contains(body, "secret") {
		t.Errorf("a changed page (%d): %s", code, body)
	}
}

// The images of a card in Messaging: a guest's by their guest session, a
// member's by theirs.
func TestCardImages(t *testing.T) {
	f := setup(t)
	dir := f.volume()
	png, _ := base64.StdEncoding.DecodeString(contracttest.PNG)
	f.file(filepath.Join(dir, "dot.png"), png)
	f.asked("rq1", fmt.Sprint(guestID), fingerprint(png))
	f.asked("rq2", "8", fingerprint(png))
	time.Sleep(300 * time.Millisecond)
	router := gin.New()
	router.Use(rest.Middleware(rest.WithAuthenticate(func(r *http.Request) (features.Principal, error) {
		if r.Header.Get("X-Test-User") == "" {
			return features.AnonymousPrincipal(), nil
		}
		return features.LocalPrincipal(), nil
	})))
	public.Register(router, func() public.Deps {
		return public.Deps{Records: *f.deps, Root: func() string { return f.root }, JetStream: func(context.Context, uint64) (jetstream.JetStream, error) { return f.js, nil },
			Guest: func(r *http.Request) (features.Principal, error) {
				if r.Header.Get("X-Test-Guest") == "" {
					return features.AnonymousPrincipal(), fmt.Errorf("no session")
				}
				return features.Principal{Kind: features.PrincipalUser, UserID: guestID, Guest: true}, nil
			}}
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	for _, c := range []struct {
		path, header string
		want         int
	}{
		{public.SpacePath + "1/i/rq1/0/0", "X-Test-Guest", 200},
		{public.SpacePath + "1/i/rq1/0/0", "", 401},
		{public.SpacePath + "1/i/rq2/0/0", "X-Test-Guest", 404},
		{public.MemberPath + "rq1/i/0/0", "X-Test-User", 200},
		{public.MemberPath + "rq1/i/0/0", "", 401},
		{public.MemberPath + "rq1/i/0/5", "X-Test-User", 404},
	} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+c.path, nil)
		if c.header != "" {
			req.Header.Set(c.header, "1")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s as %q: %d, want %d", c.path, c.header, res.StatusCode, c.want)
		}
	}
}
