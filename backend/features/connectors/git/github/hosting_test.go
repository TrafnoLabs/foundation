package github_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/contracttest"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/github"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/github/githubtest"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/lfstest"
)

const (
	signedInToken = "ghu_secret-token"
	appPage       = "https://github.com/apps/axiom-example/installations/new"
)

// books keep when a key's work began, as the ledger does.
type books struct {
	connectors.Books
	mu    sync.Mutex
	began map[string]time.Time
}

func (b *books) LedgerBegin(_ context.Context, _ uint64, connection, op, key string) (time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := connection + op + key
	if _, ok := b.began[k]; !ok {
		b.began[k] = time.Now().UTC()
	}
	return b.began[k], nil
}

func (b *books) LedgerPut(context.Context, uint64, string, string, string, connectors.LedgerEntry) error {
	return nil // the dispatcher's ledger is not here, so every retry reaches GitHub
}

// toFake sends what is meant for api.github.com, and for Git LFS at
// github.com, to the fake: a signed-in
// connection takes no other address.
type toFake struct{ to *url.URL }

func (f toFake) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.github.com" && (r.URL.Host != "github.com" || !lfstest.Mine(r.URL.Path)) {
		panic("a request to " + r.URL.Host)
	}
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = f.to.Scheme, f.to.Host
	return http.DefaultTransport.RoundTrip(r)
}

func ctxWith(b connectors.Books) func(contract, op string) adapter.Context {
	return func(contract, op string) adapter.Context {
		return adapter.Context{Context: context.Background(), Contract: contract, Operation: op, Connection: "c1",
			Args: features.ServiceArgs{Ctx: context.Background(), Principal: features.Principal{Kind: features.PrincipalUser, TenantID: 1, UserID: 2}}}.WithBooks(b)
	}
}

// keyed is SessionCaller with the call's key in its context, as the
// adapter runtime puts it there.
func keyed(s adapter.Session, ctx func(contract, op string) adapter.Context) contracttest.Caller {
	return func(contract, op string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		x := ctx(contract, op)
		x.Key = connectors.KeyOf("key", raw)
		return s.Call(x, op, raw)
	}
}

// signedIn opens a connection signed in with GitHub: ann's own account and
// acme allow making repositories, guild does not.
func signedIn(t *testing.T, st github.Settings) (*githubtest.Server, adapter.Session, contracttest.Caller) {
	t.Helper()
	fake := githubtest.Start("acme", "site", signedInToken)
	t.Cleanup(fake.Close)
	fake.Install(githubtest.Installation{Login: "ann", CanCreate: true})
	fake.Install(githubtest.Installation{Login: "acme", Organization: true, CanCreate: true})
	fake.Install(githubtest.Installation{Login: "guild", Organization: true})
	st.SignIn, st.AccessToken, st.AppPage = github.SignInGitHub, signedInToken, appPage
	to, _ := url.Parse(fake.URL)
	sess, err := github.New(st, github.Options{HTTP: &http.Client{Transport: toFake{to}}, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return fake, sess, keyed(sess, ctxWith(&books{began: map[string]time.Time{}}))
}

func withToken(t *testing.T) (*githubtest.Server, contracttest.Caller) {
	t.Helper()
	fake := githubtest.Start("acme", "site", "tok")
	t.Cleanup(fake.Close)
	fake.Install(githubtest.Installation{Login: "ann", CanCreate: true})
	fake.Install(githubtest.Installation{Login: "acme", Organization: true, CanCreate: true})
	sess, err := github.New(github.Settings{Token: "tok", BaseURL: fake.URL}, github.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return fake, keyed(sess, ctxWith(&books{began: map[string]time.Time{}}))
}

// The repository suite passes however the connection gets in, and whether
// it is for one repository or for several.
func TestSuiteForEachCredential(t *testing.T) {
	t.Run("signed in, one repository", func(t *testing.T) {
		_, _, call := signedIn(t, github.Settings{Owner: "acme", Repo: "site"})
		contracttest.Run(t, call, contracttest.Options{Review: true, Merging: true, LFS: true})
	})
	t.Run("signed in, several", func(t *testing.T) {
		_, _, call := signedIn(t, github.Settings{})
		contracttest.Run(t, call, contracttest.Options{Review: true, Merging: true, LFS: true, Repository: "acme/site"})
	})
	t.Run("token, several", func(t *testing.T) {
		_, call := withToken(t)
		contracttest.Run(t, call, contracttest.Options{Review: true, Merging: true, LFS: true, Repository: "acme/site"})
	})
}

func TestHosting(t *testing.T) {
	t.Run("signed in", func(t *testing.T) {
		fake, _, call := signedIn(t, github.Settings{})
		made := contracttest.RunHosting(t, call, contracttest.HostingOptions{Accounts: []string{"ann", "acme"}, Closed: "guild", Lose: fake.LoseNext})
		if fake.Made != 3 {
			t.Fatalf("%d repositories were made, want 3", fake.Made)
		}
		// One just made takes commits and pull requests as any other
		contracttest.Run(t, call, contracttest.Options{Review: true, Merging: true, LFS: true, Repository: made[1]})
	})
	t.Run("token", func(t *testing.T) {
		fake, call := withToken(t)
		contracttest.RunHosting(t, call, contracttest.HostingOptions{Accounts: []string{"ann", "acme"}, Lose: fake.LoseNext})
	})
}

func create(call contracttest.Caller, account, name, key string) (git.Repository, *connectors.Error) {
	raw, err := call(git.HostingRef, "createRepository", map[string]any{"account": account, "name": name, "key": key})
	var r git.Repository
	_ = json.Unmarshal(raw, &r)
	return r, connectors.AsError(err)
}

// says checks an error's code, that it is not tried again, that it does
// not stop the connection, and that it says what to do.
func says(t *testing.T, what string, e *connectors.Error, code string, words ...string) {
	t.Helper()
	if e == nil || e.Code != code || e.Retry {
		t.Fatalf("%s: %+v, want %s, not tried again", what, e, code)
	}
	for _, w := range words {
		if !strings.Contains(e.Message, w) {
			t.Errorf("%s says %q, without %q", what, e.Message, w)
		}
	}
	if strings.Contains(e.Message, signedInToken) {
		t.Errorf("%s gives the token away: %q", what, e.Message)
	}
}

func TestMakingFails(t *testing.T) {
	fake, _, call := signedIn(t, github.Settings{})

	fake.Add("ann", "old", true, time.Hour)
	_, e := create(call, "ann", "old", "k1")
	says(t, "a name that is taken", e, connectors.CodeConflict, "ann already has a repository named old", "another name")

	_, e = create(call, "stranger", "x", "k2")
	says(t, "an account without the App", e, connectors.CodeInvalid, "stranger has not let Axiom in", appPage)

	_, e = create(call, "guild", "x", "k3")
	says(t, "an account that allows none", e, connectors.CodeInvalid, "guild has not let Axiom make repositories", "https://github.com/organizations/guild/settings/installations/")

	fake.PublicNext()
	_, e = create(call, "ann", "open", "k4")
	says(t, "one GitHub made public", e, connectors.CodeInvalid, "anyone can read it", "https://github.com/ann/open")
	_, e = create(call, "ann", "open", "k4") // and a retry does not take it either
	says(t, "one GitHub made public, again", e, connectors.CodeInvalid, "anyone can read it")

	// An account that shows only chosen repositories: the new one is
	// chosen through the API when GitHub did not do it by itself
	fake.Install(githubtest.Installation{Login: "picky", Organization: true, CanCreate: true, Chosen: true, Closed: true})
	if r, e := create(call, "picky", "one", "k5"); e != nil || !r.Private {
		t.Fatalf("in an account that chooses: %+v %+v", r, e)
	}
	fake.Install(githubtest.Installation{Login: "strict", Organization: true, CanCreate: true, Chosen: true, Closed: true, NoChoosing: true})
	_, e = create(call, "strict", "one", "k6")
	says(t, "one the account does not show", e, connectors.CodeNotFound, "strict/one was made", "https://github.com/organizations/strict/settings/installations/")
	_, e = create(call, "strict", "one", "k7")
	says(t, "a taken name it does not show", e, connectors.CodeConflict, "does not show to Axiom")

	fake.Install(githubtest.Installation{Login: "halted", Organization: true, CanCreate: true, Suspended: true})
	_, e = create(call, "halted", "one", "k8")
	says(t, "a suspended account", e, connectors.CodeInvalid, "suspended")
}

func TestReach(t *testing.T) {
	fake, sess, call := signedIn(t, github.Settings{})
	raw, err := call(git.RepoRef, "check", map[string]any{})
	if err != nil || !strings.Contains(string(raw), `"account":"ann"`) {
		t.Fatalf("check: %s %v", raw, err)
	}
	_, err = call(git.RepoRef, "readTree", map[string]any{"ref": "main"})
	says(t, "no repository named", connectors.AsError(err), connectors.CodeInvalid, "say which one")
	_, err = call(git.RepoRef, "readTree", map[string]any{"ref": "main", "repository": "../user"})
	says(t, "a repository that is a path", connectors.AsError(err), connectors.CodeInvalid, "owner/name")

	// Access taken away: said plainly, whatever was asked
	fake.Hide("acme/site")
	for op, args := range map[string]map[string]any{
		"check": {}, "readTree": {"ref": "main"}, "readFile": {"ref": "main", "path": "README.md"}, "listRefs": {},
		"commit": {"branch": "main", "message": "x", "changes": []map[string]any{{"path": "a", "content": "a"}}},
	} {
		args["repository"] = "acme/site"
		_, err := call(git.RepoRef, op, args)
		says(t, op+" without access", connectors.AsError(err), connectors.CodeNotFound, "acme/site", "taken away", appPage)
	}
	_, err = call(git.HostingRef, "getRepository", map[string]any{"repository": "acme/site"})
	says(t, "getRepository without access", connectors.AsError(err), connectors.CodeNotFound, "taken away")

	// A sign-in GitHub refuses stops the connection until its owner signs
	// in again
	fake.Add("acme", "other", true, 0)
	fake.Fail(http.MethodGet, "/repos/acme/other", http.StatusUnauthorized, 1)
	_, err = call(git.RepoRef, "check", map[string]any{"repository": "acme/other"})
	says(t, "a sign-in GitHub refuses", connectors.AsError(err), connectors.CodeAuth, "sign in again")

	// Nothing to watch without a repository
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	x := ctxWith(nil)(git.RepoRef, "")
	x.Context = ctx
	before := len(fake.Requests)
	if err := sess.(adapter.Watcher).Watch(x, nil, func(adapter.Event) error { t.Error("an event"); return nil }); err != nil || len(fake.Requests) != before {
		t.Fatalf("Watch without a repository: %v, %v", err, fake.Requests)
	}
}

func TestOneRepositoryStaysOne(t *testing.T) {
	_, _, call := signedIn(t, github.Settings{Owner: "acme", Repo: "site"})
	_, err := call(git.RepoRef, "readTree", map[string]any{"ref": "main", "repository": "ann/other"})
	says(t, "another repository", connectors.AsError(err), connectors.CodeInvalid, "for acme/site alone")
	if _, err := call(git.RepoRef, "readTree", map[string]any{"ref": "main", "repository": "Acme/Site"}); err != nil {
		t.Fatalf("its own repository by name: %v", err)
	}
	for _, op := range []string{"listAccounts", "listRepositories", "createRepository"} {
		_, err := call(git.HostingRef, op, map[string]any{})
		says(t, op, connectors.AsError(err), connectors.CodeNotSupported)
	}
}

func TestSettings(t *testing.T) {
	for what, st := range map[string]github.Settings{
		"an owner without a repository": {Owner: "acme", Token: "t"},
		"a repository without an owner": {Repo: "site", Token: "t"},
		"not signed in yet":             {SignIn: github.SignInGitHub, Token: "t"},
		// Never a github.com token to another host
		"a sign-in with a server": {SignIn: github.SignInGitHub, AccessToken: "t", BaseURL: "https://git.example.com/api/v3"},
	} {
		if _, err := github.New(st, github.Options{}); err == nil {
			t.Errorf("%s opens", what)
		}
	}
}

// Pages of several accounts follow each other, each repository once.
func TestListingPages(t *testing.T) {
	fake, _, call := signedIn(t, github.Settings{})
	for i := range 130 {
		fake.Add("ann", "r"+string(rune('a'+i/26))+string(rune('a'+i%26)), true, 0)
	}
	seen, cursor, pages := map[string]int{}, "", 0
	for {
		raw, err := call(git.HostingRef, "listRepositories", map[string]any{"cursor": cursor})
		if err != nil {
			t.Fatal(err)
		}
		var page git.Repositories
		_ = json.Unmarshal(raw, &page)
		for _, r := range page.Repositories {
			seen[r.Repository]++
		}
		pages++
		if cursor = page.Next; cursor == "" || pages > 10 {
			break
		}
	}
	if len(seen) != 131 || seen["acme/site"] != 1 {
		t.Fatalf("%d repositories in %d pages", len(seen), pages)
	}
	for _, bad := range []string{"x", "0:1", "1:x"} {
		if _, err := call(git.HostingRef, "listRepositories", map[string]any{"cursor": bad}); code(err).Code != connectors.CodeInvalid {
			t.Errorf("cursor %q: %v", bad, err)
		}
	}
}

// TestRealHosting runs both suites against real GitHub, signed in: the
// user token of a GitHub App (GIT_GITHUB_USER_TOKEN), on accounts made for
// it (GIT_GITHUB_ACCOUNTS, a comma between them). It makes private
// repositories named suite-…, which Axiom cannot delete: delete them after.
// GitHub's answers to what the fake takes from its documentation are what
// it checks: who may make a repository, and whether its maker reaches it.
func TestRealHosting(t *testing.T) {
	token, accounts := os.Getenv("GIT_GITHUB_USER_TOKEN"), os.Getenv("GIT_GITHUB_ACCOUNTS")
	if token == "" || accounts == "" {
		t.Skip("set GIT_GITHUB_USER_TOKEN and GIT_GITHUB_ACCOUNTS to run against GitHub")
	}
	sess, err := github.New(github.Settings{SignIn: github.SignInGitHub, AccessToken: token, AppPage: os.Getenv("GIT_GITHUB_APP_PAGE")}, github.Options{})
	if err != nil {
		t.Fatal(err)
	}
	call := keyed(sess, ctxWith(&books{began: map[string]time.Time{}}))
	run := "-" + time.Now().UTC().Format("20060102-150405")
	for _, r := range contracttest.RunHosting(t, call, contracttest.HostingOptions{Accounts: strings.Split(accounts, ","), Run: run}) {
		t.Logf("made %s", r)
		contracttest.Run(t, call, contracttest.Options{Review: true, Merging: true, LFS: true, Repository: r, Run: run})
	}
}
