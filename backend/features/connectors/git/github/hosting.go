package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// git.hosting@1 on GitHub (forge 393e). Signed in, the accounts are those
// that installed the GitHub App and that the person can reach (GET
// /user/installations), and what may be done in each is what the
// installation was given; with a token, they are the person's own and
// their organizations, and GitHub decides when asked.

// skew is how far GitHub's clock may be behind ours when a repository's
// making is compared with when we asked for it.
const skew = 2 * time.Minute

// readBack are the waits between looks for a repository just made, which
// GitHub may not show at once.
var readBack = []time.Duration{0, 500 * time.Millisecond, time.Second, 2 * time.Second}

type userInfo struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

func (s *Session) user(ctx context.Context) (userInfo, error) {
	var u userInfo
	_, err := s.api(ctx, http.MethodGet, "/user", nil, nil, &u)
	return u, err
}

// installation is one account that installed the GitHub App.
type installation struct {
	ID          int64             `json:"id"`
	Account     userInfo          `json:"account"`
	HTMLURL     string            `json:"html_url"`
	Permissions map[string]string `json:"permissions"`
	Selection   string            `json:"repository_selection"` // all or selected
	SuspendedAt *time.Time        `json:"suspended_at"`
}

func (s *Session) installations(ctx context.Context) ([]installation, error) {
	var out []installation
	for page := 1; page <= 20; page++ {
		var got struct {
			Installations []installation `json:"installations"`
		}
		if _, err := s.api(ctx, http.MethodGet, "/user/installations", paged(page), nil, &got); err != nil {
			return nil, err
		}
		out = append(out, got.Installations...)
		if len(got.Installations) < perPage {
			break
		}
	}
	return out, nil
}

const perPage = 100

func paged(page int) url.Values {
	return url.Values{"per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
}

// account is an installation as listAccounts gives it; me is the person.
func (i installation) account(me string) git.Account {
	a := git.Account{Login: i.Account.Login, Kind: git.Person, Chosen: i.Selection == "selected", ManageURL: i.HTMLURL}
	if i.Account.Type == "Organization" {
		a.Kind = git.Organization
	}
	switch {
	case i.SuspendedAt != nil:
		a.Why = fmt.Sprintf("%s has suspended Axiom: an owner lifts it at %s", a.Login, a.ManageURL)
	case a.Kind == git.Person && !strings.EqualFold(a.Login, me):
		a.Why = fmt.Sprintf("only %s can make repositories in their own account", a.Login)
	case i.Permissions["repository_creation"] != "write" && i.Permissions["administration"] != "write":
		a.Why = fmt.Sprintf("%s has not let Axiom make repositories: an owner allows it at %s", a.Login, a.ManageURL)
	default:
		a.CanCreate = true
	}
	return a
}

// accounts are the accounts the connection reaches, the person's own
// first.
func (s *Session) accounts(ctx context.Context) ([]git.Account, error) {
	me, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	out := []git.Account{}
	if s.st.signedIn() {
		all, err := s.installations(ctx)
		if err != nil {
			return nil, err
		}
		for _, i := range all {
			out = append(out, i.account(me.Login))
		}
	} else {
		out = append(out, git.Account{Login: me.Login, Kind: git.Person, CanCreate: true})
		for page := 1; page <= 20; page++ {
			var orgs []userInfo
			if _, err := s.api(ctx, http.MethodGet, "/user/orgs", paged(page), nil, &orgs); err != nil {
				return nil, err
			}
			for _, o := range orgs {
				out = append(out, git.Account{Login: o.Login, Kind: git.Organization, CanCreate: true})
			}
			if len(orgs) < perPage {
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := strings.EqualFold(out[i].Login, me.Login), strings.EqualFold(out[j].Login, me.Login); a != b {
			return a
		}
		return strings.ToLower(out[i].Login) < strings.ToLower(out[j].Login)
	})
	return out, nil
}

func (r repoInfo) toRepository() git.Repository {
	return git.Repository{Repository: r.FullName, Account: r.Owner.Login, Name: r.Name, Private: r.Private, DefaultBranch: r.DefaultBranch,
		Description: r.Description, URL: r.HTMLURL, CanWrite: r.Permissions.Push, CreatedAt: stamp(r.CreatedAt), UpdatedAt: stamp(r.UpdatedAt), Size: r.Size << 10}
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// hosting runs a git.hosting@1 operation.
func (s *Session) hosting(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	if !s.many {
		return nil, connectors.Errorf(connectors.CodeNotSupported, "this connection is for %s/%s alone: use one without a repository to list or make repositories", s.st.Owner, s.st.Repo)
	}
	switch op {
	case "listAccounts":
		as, err := s.accounts(ctx)
		if err != nil {
			return nil, err
		}
		return git.Result(map[string]any{"accounts": as, "connectUrl": s.st.AppPage})
	case "listRepositories":
		var a struct{ Account, Search, Cursor string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		page, err := s.repositories(ctx, a.Account, a.Cursor)
		if err != nil {
			return nil, err
		}
		if q := strings.ToLower(strings.TrimSpace(a.Search)); q != "" {
			found := []git.Repository{}
			for _, r := range page.Repositories {
				if strings.Contains(strings.ToLower(r.Repository), q) {
					found = append(found, r)
				}
			}
			page.Repositories = found
		}
		return git.Result(page)
	case "getRepository":
		one, err := s.in(git.RepositoryOf(args))
		if err != nil {
			return nil, err
		}
		r, err := one.repo(ctx)
		if ce := connectors.AsError(err); ce != nil && ce.Code == connectors.CodeNotFound {
			return nil, one.gone()
		}
		if err != nil {
			return nil, err
		}
		return git.Result(r.toRepository())
	case "createRepository":
		var a git.CreateArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		r, err := s.create(ctx, a)
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(r.toRepository())
		_ = ctx.Accepted(raw)
		return raw, nil
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "git.github has no operation %q", op)
}

// repositories is one page of the repositories reached. Signed in, a
// cursor is <installation>:<page>, one installation after the other; with
// a token, it is <page>.
func (s *Session) repositories(ctx context.Context, account, cursor string) (git.Repositories, error) {
	out := git.Repositories{Repositories: []git.Repository{}}
	bad := connectors.Errorf(connectors.CodeInvalid, "%q is not a cursor of listRepositories", cursor)
	number := func(v string) (int, bool) { n, err := strconv.Atoi(v); return n, err == nil && n > 0 }
	add := func(got []repoInfo) {
		for _, r := range got {
			if account == "" || strings.EqualFold(r.Owner.Login, account) {
				out.Repositories = append(out.Repositories, r.toRepository())
			}
		}
	}
	if !s.st.signedIn() {
		page := 1
		if cursor != "" {
			var ok bool
			if page, ok = number(cursor); !ok {
				return out, bad
			}
		}
		q := paged(page)
		q.Set("sort", "updated")
		var got []repoInfo
		if _, err := s.api(ctx, http.MethodGet, "/user/repos", q, nil, &got); err != nil {
			return out, err
		}
		add(got)
		if len(got) == perPage {
			out.Next = strconv.Itoa(page + 1)
		}
		return out, nil
	}
	all, err := s.installations(ctx)
	if err != nil {
		return out, err
	}
	var from []installation
	for _, i := range all {
		if i.SuspendedAt == nil && (account == "" || strings.EqualFold(i.Account.Login, account)) {
			from = append(from, i)
		}
	}
	if len(from) == 0 {
		if account != "" {
			return out, s.notConnected(account)
		}
		return out, nil
	}
	at, page := 0, 1
	if cursor != "" {
		id, p, ok := strings.Cut(cursor, ":")
		if page, ok = number(p); !ok {
			return out, bad
		}
		at = -1
		for k, i := range from {
			if strconv.FormatInt(i.ID, 10) == id {
				at = k
			}
		}
		if at < 0 { // its account took access away between two pages
			return out, bad
		}
	}
	var got struct {
		Repositories []repoInfo `json:"repositories"`
	}
	if _, err := s.api(ctx, http.MethodGet, fmt.Sprintf("/user/installations/%d/repositories", from[at].ID), paged(page), nil, &got); err != nil {
		return out, err
	}
	add(got.Repositories)
	sort.SliceStable(out.Repositories, func(i, j int) bool { return out.Repositories[i].UpdatedAt > out.Repositories[j].UpdatedAt })
	switch {
	case len(got.Repositories) == perPage:
		out.Next = fmt.Sprintf("%d:%d", from[at].ID, page+1)
	case at+1 < len(from):
		out.Next = fmt.Sprintf("%d:1", from[at+1].ID)
	}
	return out, nil
}

// notConnected is the error for an account that has not let Axiom in.
func (s *Session) notConnected(account string) *connectors.Error {
	msg := account + " has not let Axiom in on GitHub"
	if s.st.AppPage != "" {
		msg += ": its owner does at " + s.st.AppPage
	}
	return connectors.Errorf(connectors.CodeInvalid, "%s", msg).NotRetryable()
}

// create makes a private repository. Nothing on GitHub remembers the key,
// so when work with it first began is noted before GitHub is asked: a name
// GitHub then says is taken is this call's own when the repository was
// made since (a crash, or an answer that was lost), and somebody else's
// when it is older. What was made is always read again, and only one that
// is private is given.
func (s *Session) create(ctx adapter.Context, a git.CreateArgs) (repoInfo, error) {
	name, err := git.RepositoryName(a.Name)
	if err != nil {
		return repoInfo{}, err
	}
	as, err := s.accounts(ctx)
	if err != nil {
		return repoInfo{}, err
	}
	var in *git.Account
	for i := range as {
		if strings.EqualFold(as[i].Login, strings.TrimSpace(a.Account)) {
			in = &as[i]
		}
	}
	switch {
	case in == nil && s.st.signedIn():
		return repoInfo{}, s.notConnected(a.Account)
	case in == nil:
		return repoInfo{}, connectors.Errorf(connectors.CodeInvalid, "the access token does not reach the account %q", a.Account).NotRetryable()
	case !in.CanCreate:
		return repoInfo{}, connectors.Errorf(connectors.CodeInvalid, "%s", in.Why).NotRetryable()
	}
	one, err := s.in(in.Login + "/" + name)
	if err != nil {
		return repoInfo{}, err
	}
	began, err := ctx.Began()
	if err != nil {
		return repoInfo{}, &connectors.Error{Code: connectors.CodeUnavailable, Message: "the call could not be noted, so nothing was made; try again", Retry: true}
	}
	path := "/user/repos"
	if in.Kind == git.Organization {
		path = "/orgs/" + url.PathEscape(in.Login) + "/repos"
	}
	var made repoInfo
	_, err = s.api(ctx, http.MethodPost, path, nil, map[string]any{"name": name, "description": a.Description, "private": true, "auto_init": true}, &made)
	taken := false
	if ce := connectors.AsError(err); ce != nil {
		if ce.Code != connectors.CodeConflict {
			return repoInfo{}, ce
		}
		taken = true
	}
	r, err := one.shown(ctx)
	ce := connectors.AsError(err)
	switch {
	case ce != nil && ce.Code != connectors.CodeNotFound:
		return repoInfo{}, ce
	case ce != nil && taken:
		return repoInfo{}, connectors.Errorf(connectors.CodeConflict, "%s already has a repository named %s, which it does not show to Axiom: choose another name%s", in.Login, name, orAt(in, ", or let Axiom reach it at ")).NotRetryable()
	case ce != nil:
		// The account shows only chosen repositories: ask for this one
		if in.Chosen {
			if s.choose(ctx, in.Login, made.ID) == nil {
				if r, err = one.shown(ctx); err == nil {
					break
				}
			}
		}
		return repoInfo{}, connectors.Errorf(connectors.CodeNotFound, "%s/%s was made, but GitHub does not show it to Axiom: choose it for Axiom%s, then pick it from the list", in.Login, name, orAt(in, " at ")).NotRetryable()
	case taken && r.CreatedAt.Before(began.Add(-skew)):
		return repoInfo{}, connectors.Errorf(connectors.CodeConflict, "%s already has a repository named %s: choose another name, or use that one", in.Login, name).NotRetryable()
	}
	if !r.Private {
		return repoInfo{}, git.PublicRepository(r.toRepository())
	}
	return r, nil
}

func orAt(a *git.Account, words string) string {
	if a.ManageURL == "" {
		return ""
	}
	return words + a.ManageURL
}

// shown reads the repository, waiting for one just made to show up.
func (s *Session) shown(ctx context.Context) (repoInfo, error) {
	var r repoInfo
	var err error
	for _, d := range readBack {
		select {
		case <-ctx.Done():
			return r, connectors.Errorf(connectors.CodeUnavailable, "cancelled")
		case <-time.After(d):
		}
		r, err = s.repo(ctx)
		if ce := connectors.AsError(err); ce == nil || ce.Code != connectors.CodeNotFound {
			return r, err
		}
	}
	return r, err
}

// choose adds a repository to those an account lets the GitHub App reach.
func (s *Session) choose(ctx context.Context, account string, id int64) error {
	all, err := s.installations(ctx)
	if err != nil {
		return err
	}
	for _, i := range all {
		if strings.EqualFold(i.Account.Login, account) {
			_, err := s.api(ctx, http.MethodPut, fmt.Sprintf("/user/installations/%d/repositories/%d", i.ID, id), nil, nil, nil)
			return err
		}
	}
	return s.notConnected(account)
}
