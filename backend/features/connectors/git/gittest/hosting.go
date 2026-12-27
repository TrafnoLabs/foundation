package gittest

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// git.hosting@1 on the test server (forge 393e): three accounts, of which
// the last allows no repositories to be made, and the repositories made
// through each connection, which git.repo, git.review and gittest.control
// then take as repository.

// The test server's accounts.
const (
	Tester = "tester" // the person
	Guild  = "guild"  // an organization
	Sealed = "sealed" // an organization that lets nobody make repositories
)

var accounts = []git.Account{
	{Login: Tester, Kind: git.Person, CanCreate: true},
	{Login: Guild, Kind: git.Organization, CanCreate: true},
	{Login: Sealed, Kind: git.Organization, Why: Sealed + " has not let Axiom make repositories: on the test server it never does"},
}

func (x *session) hostedKey(repository string) string {
	return strconv.FormatUint(x.tenant, 10) + "." + x.conn + "/" + strings.ToLower(repository)
}

// in is the repository a call names, or the connection's own; under s.mu.
func (x *session) in(contract string, args json.RawMessage) (*repo, error) {
	name := git.RepositoryOf(args)
	if name == "" || contract == git.HostingRef {
		r := x.s.repo(x.tenant, x.conn)
		x.s.seed(r)
		return r, nil
	}
	if _, _, err := git.SplitRepository(name); err != nil {
		return nil, err
	}
	if r := x.s.repos[x.hostedKey(name)]; r != nil && (!r.gone || contract == ControlRef) {
		return r, nil
	}
	return nil, connectors.Errorf(connectors.CodeNotFound, "the test server has no repository %s on this connection", name)
}

// repositories are those made through the connection, by name; under s.mu.
func (x *session) repositories() []git.Repository {
	out := []git.Repository{}
	for k, r := range x.s.repos {
		if strings.HasPrefix(k, x.hostedKey("")) && r.about != nil {
			out = append(out, *r.about)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Repository < out[j].Repository })
	return out
}

// hosting runs a git.hosting@1 operation.
func (x *session) hosting(ctx adapter.Context, op string, args json.RawMessage) (json.RawMessage, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	switch op {
	case "listAccounts":
		return git.Result(map[string]any{"accounts": accounts})
	case "listRepositories":
		var a struct{ Account, Search string }
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		out := git.Repositories{Repositories: []git.Repository{}}
		for _, r := range x.repositories() {
			if (a.Account == "" || strings.EqualFold(r.Account, a.Account)) && strings.Contains(strings.ToLower(r.Repository), strings.ToLower(a.Search)) {
				out.Repositories = append(out.Repositories, r)
			}
		}
		return git.Result(out)
	case "getRepository":
		r, err := x.in(git.RepoRef, args)
		if err != nil {
			return nil, err
		}
		if r.about == nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "name the repository, owner/name")
		}
		return git.Result(r.about)
	case "createRepository":
		var a git.CreateArgs
		if err := git.Unmarshal(args, &a); err != nil {
			return nil, err
		}
		name, err := git.RepositoryName(a.Name)
		if err != nil {
			return nil, err
		}
		var in *git.Account
		for i := range accounts {
			if strings.EqualFold(accounts[i].Login, a.Account) {
				in = &accounts[i]
			}
		}
		if in == nil {
			return nil, connectors.Errorf(connectors.CodeInvalid, "the test server has no account %q", a.Account)
		}
		if !in.CanCreate {
			return nil, connectors.Errorf(connectors.CodeInvalid, "%s", in.Why)
		}
		full := in.Login + "/" + name
		k := x.hostedKey(full)
		if r := x.s.repos[k]; r != nil {
			if r.key != a.Key {
				return nil, connectors.Errorf(connectors.CodeConflict, "%s already has a repository named %s: choose another name, or use that one", in.Login, name)
			}
			return git.Result(r.about)
		}
		r := newRepo()
		x.s.repos[k] = r
		x.s.seed(r)
		now := x.s.now().UTC().Format(time.RFC3339)
		r.key = a.Key
		r.about = &git.Repository{Repository: full, Account: in.Login, Name: name, Private: true, DefaultBranch: r.def, Description: a.Description,
			URL: "gittest://" + full, CanWrite: true, CreatedAt: now, UpdatedAt: now}
		raw := mustJSON(r.about)
		_ = ctx.Accepted(raw)
		return raw, nil
	}
	return nil, connectors.Errorf(connectors.CodeNotSupported, "no operation %q", op)
}
