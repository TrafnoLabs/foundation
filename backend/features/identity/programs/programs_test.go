package programs

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/knowledge"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/gin-gonic/gin"
)

func TestSendsTo(t *testing.T) {
	web, _ := find("https://claude.ai/oauth/mcp-oauth-client-metadata")
	code, _ := find("https://claude.ai/oauth/claude-code-client-metadata")
	for _, c := range []struct {
		k    Known
		to   string
		want bool
	}{
		{web, "https://claude.ai/api/mcp/auth_callback", true},
		{web, "https://claude.ai.example.org/api/mcp/auth_callback", false},
		{web, "https://claude.ai/api/mcp/auth_callback?x=1", false},
		{web, "http://localhost:4000/callback", false},
		{code, "http://localhost:51234/callback", true},
		{code, "http://127.0.0.1:51234/callback", true},
		{code, "http://localhost/callback", true},
		{code, "https://localhost:51234/callback", false},
		{code, "http://localhost:51234/other", false},
		{code, "http://localhost:51234/callback#x", false},
		{code, "http://localhost.example.org:80/callback", false},
		{code, "http://me@localhost:80/callback", false},
		{code, "http://10.0.0.1:80/callback", false},
	} {
		if got := c.k.sendsTo(c.to); got != c.want {
			t.Errorf("%s to %s: %v", c.k.Name, c.to, got)
		}
	}
	if _, ok := find("https://example.org/claude"); ok {
		t.Error("a program that is not known was found")
	}
}

// Claude's way in, from being refused at the address to its tokens.
func TestConnect(t *testing.T) {
	gdb, err := db.Open(db.WithPath(filepath.Join(t.TempDir(), "app.db")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(gdb, identity.Models()...); err != nil {
		t.Fatal(err)
	}
	u := identity.User{Model: db.Model{ID: 7}, Username: "claude", PasswordHash: "x"}
	for _, row := range []any{&u, &identity.Tenant{ID: 5, Name: "Lab"}, &identity.Membership{TenantID: 5, UserID: 7},
		&identity.Tenant{ID: 8, Name: "Home"}, &identity.Membership{TenantID: 8, UserID: 7}} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	signer := identity.NewSigner([]byte("0123456789abcdef0123456789abcdef"))
	auth, err := identity.NewAuthenticator(gdb, signer)
	if err != nil {
		t.Fatal(err)
	}
	on, search, home := true, false, false
	deps := func() Deps {
		return Deps{Programs: identity.Programs{DB: gdb, Signer: signer}, Enabled: func(context.Context) bool { return on },
			Knowledge: func(_ context.Context, tenant uint64) bool { return search && tenant == 5 || home && tenant == 8 }}
	}
	Offer(Resource{Path: "/mcp", Name: "Axiom"})
	t.Cleanup(func() { offered.Store(nil) })
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(rest.Middleware(rest.WithAuthenticate(auth.Authenticate)))
	Register(r, deps)
	r.Any("/mcp", func(c *gin.Context) {
		if p, ok := deps().Bearer(c.Writer, c.Request); ok {
			c.String(http.StatusOK, p.Name)
		}
	})
	srv := httptest.NewServer(r)
	defer srv.Close()

	do := func(method, path, bearer, contentType, body string, cookie bool) (int, http.Header, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie {
			token, _, err := signer.Issue(u, 5)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: identity.AccessCookie, Value: token})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, resp.Header, out
	}
	post := func(path string, in any, cookie bool) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(in)
		status, _, out := do("POST", path, "", "application/json", string(raw), cookie)
		return status, out
	}

	// Refused, it is told where to look, and finds the rest from there
	status, h, _ := do("POST", "/mcp", "", "", "", false)
	where := h.Get("WWW-Authenticate")
	if status != 401 || !strings.Contains(where, `resource_metadata="`+srv.URL+`/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("%d %q", status, where)
	}
	_, _, res := do("GET", "/.well-known/oauth-protected-resource/mcp", "", "", "", false)
	if res["resource"] != srv.URL+"/mcp" {
		t.Errorf("%v", res)
	}
	_, _, meta := do("GET", "/.well-known/oauth-authorization-server", "", "", "", false)
	if meta["issuer"] != srv.URL || meta["client_id_metadata_document_supported"] != true || meta["authorization_endpoint"] != srv.URL+"/connect" {
		t.Errorf("%v", meta)
	}

	const verifier = "a-verifier-of-at-least-forty-three-characters"
	sum := sha256.Sum256([]byte(verifier))
	ask := map[string]any{"clientId": "https://claude.ai/oauth/mcp-oauth-client-metadata", "redirectUri": "https://claude.ai/api/mcp/auth_callback", "responseType": "code",
		"state": "s&1", "codeChallenge": base64.RawURLEncoding.EncodeToString(sum[:]), "codeChallengeMethod": "S256", "resource": srv.URL + "/mcp"}
	with := func(more map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range ask {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	if status, _ := post("/api/v1/identity/programs/look", ask, false); status != 401 {
		t.Errorf("looked at signed out: %d", status)
	}
	if status, out := post("/api/v1/identity/programs/look", ask, true); status != 200 || out["name"] != "Claude" || out["sendsTo"] != "claude.ai" {
		t.Errorf("%d %v", status, out)
	}
	for _, wrong := range []map[string]any{{"clientId": "https://example.org/c"}, {"redirectUri": "https://example.org/back"}, {"codeChallengeMethod": "plain"},
		{"codeChallenge": ""}, {"responseType": "token"}, {"resource": "https://example.org/mcp"}} {
		if status, out := post("/api/v1/identity/programs/approve", with(map[string]any{"allow": true, "tenantId": "5", "clientId": ask["clientId"]}), true); status != 200 {
			t.Fatalf("%d %v", status, out)
		}
		in := with(wrong)
		in["allow"], in["tenantId"] = true, "5"
		if status, out := post("/api/v1/identity/programs/approve", in, true); status != 400 || out["redirect"] != nil {
			t.Errorf("%v: %d %v", wrong, status, out)
		}
	}
	if status, _ := post("/api/v1/identity/programs/approve", with(map[string]any{"allow": true, "tenantId": "6"}), true); status != 403 {
		t.Errorf("a tenant that is not theirs: %d", status)
	}
	if _, out := post("/api/v1/identity/programs/approve", with(map[string]any{"allow": false, "tenantId": "0"}), true); !strings.Contains(out["redirect"].(string), "error=access_denied") {
		t.Errorf("cancelled: %v", out)
	}
	_, out := post("/api/v1/identity/programs/approve", with(map[string]any{"allow": true, "tenantId": "5"}), true)
	back, err := url.Parse(out["redirect"].(string))
	if err != nil || back.Host != "claude.ai" || back.Query().Get("state") != "s&1" || back.Query().Get("iss") != srv.URL {
		t.Fatalf("%v %v", back, err)
	}

	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {ask["clientId"].(string)}, "code": {back.Query().Get("code")},
		"code_verifier": {verifier}, "redirect_uri": {ask["redirectUri"].(string)}, "resource": {srv.URL + "/mcp"}}
	status, h, tokens := do("POST", "/oauth/token", "", "application/x-www-form-urlencoded", form.Encode(), false)
	if status != 200 || tokens["token_type"] != "Bearer" || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", status, tokens)
	}
	access := tokens["access_token"].(string)
	if status, _, _ := do("POST", "/mcp", access, "", "", false); status != 200 {
		t.Errorf("with its token: %d", status)
	}
	status, _, bad := do("POST", "/oauth/token", "", "application/x-www-form-urlencoded", "grant_type=refresh_token&client_id=x&refresh_token=y", false)
	if status != 400 || bad["error"] != "invalid_grant" {
		t.Errorf("%d %v", status, bad)
	}

	// The person sees it, and ends it
	_, list := post("/api/v1/identity/programs/list", map[string]any{}, true)
	rows := list["programs"].([]any)
	if len(rows) != 1 || list["address"] != srv.URL+"/mcp" {
		t.Fatalf("%v", list)
	}
	id := rows[0].(map[string]any)["id"]
	if row := rows[0].(map[string]any); row["knowledge"] != false || row["withinTenant"] != true {
		t.Errorf("%v", row)
	}

	// It searches when both its tenant and the person say so (forge 77g-2)
	may := func() error {
		t.Helper()
		p, _, err := deps().Programs.Verify(t.Context(), access, srv.URL+"/mcp")
		if err != nil {
			t.Fatal(err)
		}
		return deps().MaySearch(t.Context(), p, 5)
	}
	allow := func(v bool) (int, any) {
		t.Helper()
		status, out := post("/api/v1/identity/programs/update", map[string]any{"id": id, "knowledge": v}, true)
		return status, out["errorCode"]
	}
	if err := may(); !errors.Is(err, ErrSearchOff) {
		t.Errorf("before the tenant allows it: %v", err)
	}
	search = true
	if err := may(); !errors.Is(err, ErrSearchNotAllowed) {
		t.Errorf("before the person does: %v", err)
	}
	if status, _ := allow(true); status != 200 || may() != nil {
		t.Errorf("allowed: %d", status)
	}
	if status, _ := allow(false); status != 200 || !errors.Is(may(), ErrSearchNotAllowed) {
		t.Errorf("stopped: %d", status)
	}
	if status, _ := post("/api/v1/identity/programs/update", map[string]any{"id": "99", "knowledge": true}, true); status != 404 {
		t.Errorf("another's: %d", status)
	}

	// A connection reaches every tenant of its person: one that allows it is
	// searched, though the one it starts in does not (forge 099-165)
	in := func(tenant uint64) error {
		t.Helper()
		p, _, err := deps().Programs.Verify(t.Context(), access, srv.URL+"/mcp")
		if err != nil {
			t.Fatal(err)
		}
		return deps().MaySearch(t.Context(), p, tenant)
	}
	search, home = false, true
	said := map[string]any{}
	_, list = post("/api/v1/identity/programs/list", map[string]any{}, true)
	for _, v := range list["tenants"].([]any) {
		said[v.(map[string]any)["name"].(string)] = v.(map[string]any)["knowledge"]
	}
	if len(said) != 2 || said["Lab"] != false || said["Home"] != true {
		t.Errorf("where it may search: %v", said)
	}
	if status, _ := allow(true); status != 200 || in(8) != nil || !errors.Is(in(5), ErrSearchOff) {
		t.Errorf("allowed for the other tenant: %d, %v there, %v where it starts", status, in(8), in(5))
	}
	for _, c := range []struct{ home, want bool }{{true, true}, {false, false}} {
		home = c.home
		if status, out := post("/api/v1/identity/programs/approve", with(map[string]any{"allow": true, "tenantId": "5", "knowledge": true}), true); status != 200 {
			t.Fatalf("%d %v", status, out)
		}
		var made identity.ConnectedProgram
		if err := gdb.Order("id DESC").First(&made).Error; err != nil || made.TenantID != 5 || made.Knowledge != c.want {
			t.Errorf("connected with Home %v: %+v %v", c.home, made, err)
		}
	}
	allow(false)
	search, home = true, false

	// How it searches (forge 77g-5) is this connection's alone
	set := func(id any, v any) int {
		t.Helper()
		status, _ := post("/api/v1/identity/programs/search", map[string]any{"id": id, "search": v}, true)
		return status
	}
	searches := func() *knowledge.Settings {
		t.Helper()
		p, _, err := deps().Programs.Verify(t.Context(), access, srv.URL+"/mcp")
		if err != nil {
			t.Fatal(err)
		}
		return knowledge.ParseSettings(p.Search)
	}
	other := identity.ConnectedProgram{UserID: 7, TenantID: 5, Name: "Claude", CodeHash: "another"}
	if err := gdb.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if status := set(id, map[string]any{"lexicalSemantic": 3, "topK": 5}); status != 200 || searches() == nil || searches().LexicalSemantic != 3 {
		t.Errorf("kept: %d %+v", status, searches())
	}
	if gdb.First(&other, other.ID); other.Search != "" {
		t.Errorf("another connection searches by %s", other.Search)
	}
	if status := set(id, map[string]any{"lexicalSemantic": 9, "topK": 5}); status != 400 || searches().LexicalSemantic != 3 {
		t.Errorf("out of range: %d %+v", status, searches())
	}
	if status := set("99", nil); status != 404 {
		t.Errorf("another's: %d", status)
	}
	if status := set(id, nil); status != 200 || searches() != nil {
		t.Errorf("as the chat again: %d %+v", status, searches())
	}

	// Where it keeps its own work without asking: one project, of a tenant of
	// its person's, set by them alone and never for one that only looks
	keeps := func(id any, v any) (int, any) {
		t.Helper()
		status, out := post("/api/v1/identity/programs/work", map[string]any{"id": id, "work": v}, true)
		return status, out["errorCode"]
	}
	board := map[string]any{"tenantId": "5", "project": "board-1"}
	worker := identity.ConnectedProgram{UserID: 7, TenantID: 5, Name: "Claude", CodeHash: "worker", Changes: true}
	if err := gdb.Create(&worker).Error; err != nil {
		t.Fatal(err)
	}
	wid := strconv.FormatUint(worker.ID, 10)
	kept := func() *Work {
		t.Helper()
		var row identity.ConnectedProgram
		if err := gdb.First(&row, worker.ID).Error; err != nil {
			t.Fatal(err)
		}
		return ParseWork(row.Work)
	}
	if status, _ := keeps(wid, board); status != 200 || kept() == nil || *kept() != (Work{5, "board-1"}) {
		t.Errorf("kept: %d %+v", status, kept())
	}
	for what, c := range map[string]struct {
		id, work any
		status   int
	}{
		"one that only looks":     {strconv.FormatUint(other.ID, 10), board, 404},
		"another's":               {"99", board, 404},
		"a tenant not theirs":     {wid, map[string]any{"tenantId": "77", "project": "board-1"}, 403},
		"something not a project": {wid, map[string]any{"tenantId": "5", "project": "a b"}, 400},
		"no project":              {wid, map[string]any{"tenantId": "5"}, 400},
	} {
		if status, code := keeps(c.id, c.work); status != c.status {
			t.Errorf("%s: %d %v", what, status, code)
		}
	}
	if w := kept(); w == nil || w.Project != "board-1" {
		t.Errorf("after the refusals: %+v", w)
	}

	// Where it keeps its notes, the same way
	jots := func(id any, v any) (int, any) {
		t.Helper()
		status, out := post("/api/v1/identity/programs/notes", map[string]any{"id": id, "notes": v}, true)
		return status, out["errorCode"]
	}
	shelf := map[string]any{"tenantId": "5", "chronicle": "11", "library": "12"}
	noted := func() *Notes {
		t.Helper()
		var row identity.ConnectedProgram
		if err := gdb.First(&row, worker.ID).Error; err != nil {
			t.Fatal(err)
		}
		return ParseNotes(row.Notes)
	}
	if status, _ := jots(wid, shelf); status != 200 || noted() == nil || *noted() != (Notes{5, 11, 12}) {
		t.Errorf("notes: %d %+v", status, noted())
	}
	for what, c := range map[string]struct {
		id, notes any
		status    int
	}{
		"one that only looks": {strconv.FormatUint(other.ID, 10), shelf, 404},
		"a tenant not theirs": {wid, map[string]any{"tenantId": "77", "chronicle": "11", "library": "12"}, 403},
		"no Library":          {wid, map[string]any{"tenantId": "5", "chronicle": "11", "library": "0"}, 400},
	} {
		if status, code := jots(c.id, c.notes); status != c.status {
			t.Errorf("notes, %s: %d %v", what, status, code)
		}
	}
	// What it keeps there is remembered under a name, once
	programs := identity.Programs{DB: gdb}
	ctx := context.Background()
	note := identity.ProgramNote{UserID: 7, TenantID: 5, Place: "chronicle:11", Name: "rules", Ref: "21"}
	first, err := programs.SaveNote(ctx, note)
	if err != nil || first.Ref != "21" {
		t.Fatalf("first: %+v %v", first, err)
	}
	note.Ref = "22"
	if again, err := programs.SaveNote(ctx, note); err != nil || again.Ref != "21" || again.ID != first.ID {
		t.Errorf("at once: %+v %v", again, err)
	}
	first.Hash = "h"
	if _, err := programs.SaveNote(ctx, *first); err != nil {
		t.Error(err)
	}
	if now, err := programs.Note(ctx, 7, 5, "chronicle:11", "rules"); err != nil || now == nil || now.Hash != "h" {
		t.Errorf("kept: %+v %v", now, err)
	}
	if err := programs.ForgetNote(ctx, first.ID); err != nil {
		t.Error(err)
	}
	if now, err := programs.Note(ctx, 7, 5, "chronicle:11", "rules"); err != nil || now != nil {
		t.Errorf("forgotten: %+v %v", now, err)
	}

	// With a second step, allowing it asks who they are, stopping it does not
	now := time.Now()
	if err := gdb.Create(&identity.Factor{UserID: 7, Kind: identity.FactorApp, ConfirmedAt: &now}).Error; err != nil {
		t.Fatal(err)
	}
	if status, code := allow(true); status != 403 || code != "confirm_needed" || may() == nil {
		t.Errorf("unconfirmed: %d %v", status, code)
	}
	if status, _ := allow(false); status != 200 {
		t.Errorf("stopped, unconfirmed: %d", status)
	}
	if status, code := keeps(wid, map[string]any{"tenantId": "5", "project": "board-2"}); status != 403 || code != "confirm_needed" || kept().Project != "board-1" {
		t.Errorf("another project, unconfirmed: %d %v", status, code)
	}
	if status, code := jots(wid, shelf); status != 403 || code != "confirm_needed" {
		t.Errorf("notes, unconfirmed: %d %v", status, code)
	}
	if status, _ := jots(wid, nil); status != 200 || noted() != nil {
		t.Errorf("notes nowhere, unconfirmed: %d %+v", status, noted())
	}
	if status, _ := keeps(wid, nil); status != 200 || kept() != nil {
		t.Errorf("nowhere, unconfirmed: %d %+v", status, kept())
	}

	// Turned off, nothing works; turned on again, it does
	on = false
	if status, _, _ := do("POST", "/mcp", access, "", "", false); status != 404 {
		t.Errorf("turned off: %d", status)
	}
	if status, _, _ := do("GET", "/.well-known/oauth-authorization-server", "", "", "", false); status != 404 {
		t.Errorf("turned off: %d", status)
	}
	on = true
	if status, _ := post("/api/v1/identity/programs/disconnect", map[string]any{"id": id}, true); status != 200 {
		t.Errorf("disconnect: %d", status)
	}
	if status, _, _ := do("POST", "/mcp", access, "", "", false); status != 401 {
		t.Errorf("once disconnected: %d", status)
	}
	if status, _ := post("/api/v1/identity/programs/disconnect", map[string]any{"id": id}, true); status != 404 {
		t.Errorf("again: %d", status)
	}
}
