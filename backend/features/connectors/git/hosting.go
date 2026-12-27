package git

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// Account is a person's or an organization's account at a host, as
// git.hosting listAccounts gives it (forge 393e).
type Account struct {
	Login string `json:"login"`
	// Kind is person or organization.
	Kind string `json:"kind"`
	// CanCreate is whether a repository can be made in it through this
	// connection; Why says why not.
	CanCreate bool   `json:"canCreate"`
	Why       string `json:"why,omitempty"`
	// Chosen is set when the account lets Axiom reach only the
	// repositories it chose.
	Chosen bool `json:"chosen,omitempty"`
	// ManageURL is where the account changes what Axiom may reach.
	ManageURL string `json:"manageUrl,omitempty"`
}

// The kinds of account.
const (
	Person       = "person"
	Organization = "organization"
)

// Repository is a repository at a host, as git.hosting gives it.
type Repository struct {
	Repository    string `json:"repository"` // owner/name
	Account       string `json:"account"`
	Name          string `json:"name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"defaultBranch"`
	Description   string `json:"description,omitempty"`
	URL           string `json:"url,omitempty"`
	CanWrite      bool   `json:"canWrite"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
	// Size is how much its history holds, in bytes, without what Git LFS
	// keeps; 0 when the host does not say.
	Size int64 `json:"size,omitempty"`
}

// CreateArgs are createRepository's arguments.
type CreateArgs struct {
	Account     string `json:"account"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Key         string `json:"key"`
}

// Repositories is a page of listRepositories.
type Repositories struct {
	Repositories []Repository `json:"repositories"`
	Next         string       `json:"next,omitempty"`
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
var ownerName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9_-]{0,98}[A-Za-z0-9])?$`)

// RepositoryName checks a repository's name: letters, digits, dots,
// dashes and underscores.
func RepositoryName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if !repoName.MatchString(n) || n == "." || n == ".." || strings.HasSuffix(strings.ToLower(n), ".git") {
		return "", connectors.Errorf(connectors.CodeInvalid, "%q is not a repository name: use letters, digits, dashes, dots and underscores, at most 100", name)
	}
	return n, nil
}

// SplitRepository splits owner/name.
func SplitRepository(repository string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(strings.TrimSpace(repository), "/")
	if ok && ownerName.MatchString(owner) {
		if name, err = RepositoryName(name); err == nil {
			return owner, name, nil
		}
	}
	return "", "", connectors.Errorf(connectors.CodeInvalid, "%q is not a repository: write owner/name", repository)
}

// RepositoryOf is the repository a call names; empty when it names none.
func RepositoryOf(args json.RawMessage) string {
	var a struct {
		Repository string `json:"repository"`
	}
	_ = json.Unmarshal(args, &a)
	return strings.TrimSpace(a.Repository)
}

// OnlyOne refuses a call naming a repository, for a type whose connection
// is always for one.
func OnlyOne(args json.RawMessage) error {
	if r := RepositoryOf(args); r != "" {
		return connectors.Errorf(connectors.CodeInvalid, "this connection is for one repository: leave repository out rather than naming %s", r)
	}
	return nil
}

// PublicRepository is the refusal of a repository that was to be private
// and is not: whoever asked must never put anything in it.
func PublicRepository(r Repository) *connectors.Error {
	return connectors.Errorf(connectors.CodeInvalid, "%s was made, but anyone can read it. Axiom put nothing in it and does not use it: delete it or make it private at %s", r.Repository, r.URL).NotRetryable()
}

const accountSchema = `{"type":"object","properties":{
  "login":{"type":"string","description":"The account's name, the owner in owner/name"},
  "kind":{"type":"string","enum":["person","organization"],"description":"person or organization"},
  "canCreate":{"type":"boolean","description":"Whether createRepository can make a repository in it"},
  "why":{"type":"string","description":"Why not, and what to do about it"},
  "chosen":{"type":"boolean","description":"True when the account lets Axiom reach only the repositories it chose"},
  "manageUrl":{"type":"string","description":"The host's page where the account changes what Axiom may reach"}},"required":["login","kind","canCreate"]}`

const repositorySchema = `{"type":"object","properties":{
  "repository":{"type":"string","description":"owner/name: what the git.repo and git.review operations take as repository"},
  "account":{"type":"string","description":"The account it belongs to"},
  "name":{"type":"string","description":"Its name"},
  "private":{"type":"boolean","description":"True when only those invited can read it"},
  "defaultBranch":{"type":"string","description":"Its default branch"},
  "description":{"type":"string","description":"What it is, in the owner's words"},
  "url":{"type":"string","description":"Its page at the host"},
  "canWrite":{"type":"boolean","description":"True when the connection may push to it"},
  "createdAt":{"type":"string","description":"When it was made, RFC 3339"},
  "updatedAt":{"type":"string","description":"When it last changed, RFC 3339"},
  "size":{"type":"integer","description":"How much its whole history holds, in bytes, without what Git LFS keeps; a host may be hours behind"}},"required":["repository","account","name","private","defaultBranch","canWrite"]}`

const exampleRepository = `{"repository":"acme/castle-game","account":"acme","name":"castle-game","private":true,"defaultBranch":"main","description":"The files of our game","url":"https://github.com/acme/castle-game","canWrite":true,"createdAt":"2026-12-26T18:04:11Z","updatedAt":"2026-12-26T18:04:11Z","size":4194304}`

// HostingContract is git.hosting@1 (forge 393e): the accounts and
// repositories a connection reaches at a host, and making a private one.
func HostingContract() connectors.Contract {
	return connectors.Contract{
		ID: HostingID, Version: 1,
		Meta: connectors.Meta{Title: "Git hosting", Description: "The accounts and repositories one connection reaches at a git host: list them, read one, and make a new repository, which is always private. Use it to choose or make the repository that git.repo and git.review then work in, naming it as their repository argument.", Tags: append([]string{"hosting"}, tags...)},
		Operations: []connectors.Operation{
			{
				ID: "listAccounts", Title: "List accounts", Description: "Lists the accounts (the person's own and organizations) in which the connection reaches repositories, whether a repository can be made in each and, when not, why; connectUrl is the page for letting Axiom reach another account.",
				Effect: connectors.EffectRead,
				Args:   j(`{"type":"object","properties":{}}`),
				Result: j(`{"type":"object","properties":{
  "accounts":{"type":"array","description":"The accounts, the person's own first","items":` + accountSchema + `},
  "connectUrl":{"type":"string","description":"The host's page for letting Axiom reach another account; empty when the host has none"}},"required":["accounts"]}`),
				Examples: []connectors.Example{{Args: j(`{}`), Result: j(`{"accounts":[{"login":"ann","kind":"person","canCreate":true,"manageUrl":"https://github.com/settings/installations/41"},{"login":"acme","kind":"organization","canCreate":false,"why":"acme has not let Axiom make repositories: an owner allows it at https://github.com/organizations/acme/settings/installations/42","chosen":true,"manageUrl":"https://github.com/organizations/acme/settings/installations/42"}],"connectUrl":"https://github.com/apps/axiom/installations/new"}`)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "listRepositories", Title: "List repositories", Description: "Lists the repositories the connection reaches, at most 100 a page (next gives the cursor for the following page).",
				Effect: connectors.EffectRead,
				Args: j(`{"type":"object","properties":{
  "account":{"type":"string","description":"Only this account's; every account's when left out"},
  "search":{"type":"string","description":"Only those whose owner/name holds this, in any case"},
  "cursor":{"type":"string","description":"The next of the previous page"}}}`),
				Result: j(`{"type":"object","properties":{
  "repositories":{"type":"array","description":"The repositories","items":` + repositorySchema + `},
  "next":{"type":"string","description":"The cursor of the next page; empty on the last. A page of a search may be empty and still have a next"}},"required":["repositories"]}`),
				Examples: []connectors.Example{{Args: j(`{"account":"acme"}`), Result: j(`{"repositories":[` + exampleRepository + `]}`)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "getRepository", Title: "Read a repository", Description: "Reads what one repository is: whether it is private, its default branch and whether the connection may push to it.",
				Effect: connectors.EffectRead,
				Args: j(`{"type":"object","properties":{
  "repository":{"type":"string","description":"owner/name"}},"required":["repository"]}`),
				Result:   j(repositorySchema),
				Examples: []connectors.Example{{Args: j(`{"repository":"acme/castle-game"}`), Result: j(exampleRepository)}},
				Errors:   []string{connectors.CodeAuth, connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
			{
				ID: "createRepository", Title: "Make a private repository", Description: "Makes a new repository in an account, with a first commit so its default branch exists. It is always private: there is no way to ask for a public one, and one the host made public anyway is an error, never used. A name the account already has is a conflict. Calls with the same key make one repository.",
				Effect: connectors.EffectWrite, Key: "key",
				Args: j(`{"type":"object","properties":{
  "account":{"type":"string","description":"The account to make it in (listAccounts names those that allow it)"},
  "name":{"type":"string","description":"Its name: letters, digits, dashes, dots and underscores"},
  "description":{"type":"string","description":"What it is, in a line"},
  "key":{"type":"string","description":"An idempotency key, such as the command or run id: calls with the same key make one repository"}},"required":["account","name","key"]}`),
				Result:   j(repositorySchema),
				Examples: []connectors.Example{{Args: j(`{"account":"acme","name":"castle-game","description":"The files of our game","key":"run-7340032"}`), Result: j(exampleRepository)}},
				Errors:   []string{connectors.CodeConflict, connectors.CodeAuth, connectors.CodeInvalid, connectors.CodeNotFound, connectors.CodeNotSupported, connectors.CodeRateLimited, connectors.CodeUnavailable},
			},
		},
	}
}
