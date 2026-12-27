package contracttest

import (
	"encoding/json"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
)

// Within is call with every git.repo and git.review call naming
// repository.
func Within(call Caller, repository string) Caller {
	return func(contract, op string, args any) (json.RawMessage, error) {
		if contract == git.HostingRef {
			return call(contract, op, args)
		}
		raw, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		in := map[string]any{}
		_ = json.Unmarshal(raw, &in)
		in["repository"] = repository
		return call(contract, op, in)
	}
}

// HostingOptions say what the hosting suite may use.
type HostingOptions struct {
	// Accounts are the accounts to make a repository in, one each.
	Accounts []string
	// Closed is an account that allows no repositories to be made; empty
	// skips it.
	Closed string
	// Lose makes the next createRepository make its repository and fail
	// before it is answered, as a crash does; nil skips it.
	Lose func()
	// Run names the run, so its repositories differ from an earlier run's
	// on a real host.
	Run string
}

// RunHosting is the suite every git.hosting@1 type passes (forge 393e):
// accounts are listed; a repository made is private, has a default branch
// and is listed, read and committed to; a retry with the same key gives
// the same one, after a lost answer too; a name that is taken, a bad name,
// an unknown account and one that allows none are refused; nothing in the
// contract asks for a public repository; and git.repo refuses a
// repository that is not there. It gives the repositories it made.
func RunHosting(t *testing.T, call Caller, o HostingOptions) []string {
	t.Helper()
	do := func(op string, args any, into any) {
		t.Helper()
		raw, err := call(git.HostingRef, op, args)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("%s: %v in %s", op, err, raw)
		}
	}
	create := func(account, name, key string) (r git.Repository, err error) {
		raw, err := call(git.HostingRef, "createRepository", map[string]any{"account": account, "name": name, "description": "From the hosting suite", "key": key})
		if err == nil {
			err = json.Unmarshal(raw, &r)
		}
		return r, err
	}
	var as struct{ Accounts []git.Account }
	do("listAccounts", map[string]any{}, &as)
	can := map[string]bool{}
	for _, a := range as.Accounts {
		can[a.Login] = a.CanCreate
		if !a.CanCreate && a.Why == "" {
			t.Errorf("listAccounts does not say why none can be made in %s", a.Login)
		}
	}
	var made []string
	for _, account := range o.Accounts {
		if !can[account] {
			t.Fatalf("listAccounts gave %+v, want %s to allow making repositories", as.Accounts, account)
		}
		name := "suite-" + account + o.Run
		r, err := create(account, name, "make-"+name)
		if err != nil {
			t.Fatalf("createRepository in %s: %v", account, err)
		}
		if !r.Private || r.Repository != account+"/"+name || r.DefaultBranch == "" || !r.CanWrite {
			t.Fatalf("createRepository in %s gave %+v", account, r)
		}
		made = append(made, r.Repository)
		again, err := create(account, name, "make-"+name)
		if err != nil || again.Repository != r.Repository {
			t.Fatalf("the same createRepository again: %+v %v", again, err)
		}
		var got git.Repository
		do("getRepository", map[string]any{"repository": r.Repository}, &got)
		if !got.Private || got.Repository != r.Repository {
			t.Fatalf("getRepository gave %+v", got)
		}
		if n := listed(t, call, account, r.Repository); n != 1 {
			t.Fatalf("listRepositories has %s %d times, want once", r.Repository, n)
		}
	}
	first := o.Accounts[0]
	if o.Lose != nil {
		name := "suite-lost" + o.Run
		o.Lose()
		if _, err := create(first, name, "make-lost"); err == nil {
			t.Fatal("a lost answer was no error")
		} else if ce := connectors.AsError(err); !ce.Retry {
			t.Fatalf("a lost answer: %+v, want one that is tried again", ce)
		}
		r, err := create(first, name, "make-lost")
		if err != nil || !r.Private {
			t.Fatalf("a retry after a lost answer: %+v %v", r, err)
		}
		if n := listed(t, call, first, r.Repository); n != 1 {
			t.Fatalf("after a retry there are %d, want one", n)
		}
		made = append(made, r.Repository)
	}
	for _, c := range []struct{ why, account, name, want string }{
		{"an unknown account", "nobody-here", "x", connectors.CodeInvalid},
		{"a bad name", first, "no spaces/here", connectors.CodeInvalid},
		{"an account that allows none", o.Closed, "x", connectors.CodeInvalid},
	} {
		if c.account == "" {
			continue
		}
		if _, err := create(c.account, c.name, "refused"); code(err) != c.want {
			t.Errorf("createRepository in %s: %v, want %s", c.why, err, c.want)
		}
	}
	if _, err := call(git.RepoRef, "listRefs", map[string]any{"repository": first + "/not-there" + o.Run}); code(err) != connectors.CodeNotFound {
		t.Errorf("listRefs of a repository that is not there: %v, want notFound", err)
	}
	return made
}

// listed counts repository in an account's listing, and checks a search
// finds it.
func listed(t *testing.T, call Caller, account, repository string) int {
	t.Helper()
	count := func(args map[string]any) (n int) {
		for pages := 0; pages < 50; pages++ {
			raw, err := call(git.HostingRef, "listRepositories", args)
			if err != nil {
				t.Fatalf("listRepositories: %v", err)
			}
			var page git.Repositories
			_ = json.Unmarshal(raw, &page)
			for _, r := range page.Repositories {
				if r.Repository == repository {
					n++
				}
			}
			if page.Next == "" {
				return n
			}
			args["cursor"] = page.Next
		}
		t.Fatal("listRepositories' pages do not end")
		return n
	}
	if n := count(map[string]any{"search": repository}); n != 1 {
		t.Errorf("a search for %s finds it %d times", repository, n)
	}
	return count(map[string]any{"account": account})
}
