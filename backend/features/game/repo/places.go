package gamerepo

import (
	"encoding/json"
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// PlacesCall says where a game may be kept: what a person chooses from.
const PlacesCall = "game.repo.places"

// How many repositories a choice shows, and how many pages are read for
// them: a page of a search may be empty with more after it.
const (
	placesShown = 50
	placesPages = 10
)

// PlacesArgs ask for the places a connection reaches.
type PlacesArgs struct {
	Connection string `json:"connection"`
	Search     string `json:"search,omitempty"` // part of owner/name
}

// Place is a repository to choose, Game the game it holds already.
type Place struct {
	git.Repository
	Game string `json:"game,omitempty"`
}

// Places are the accounts a repository can be made in and the repositories
// there are; More when a search would find others.
type Places struct {
	Accounts     []git.Account `json:"accounts"`
	ConnectURL   string        `json:"connectUrl,omitempty"`
	Repositories []Place       `json:"repositories"`
	More         bool          `json:"more,omitempty"`
}

// mayLink refuses who may not keep games in repositories.
func mayLink(args features.ServiceArgs) error {
	p := args.Principal
	for _, action := range []string{"game.link", "game.write"} {
		if err := authz.Check(args.Context(), p, action, game.Resource(p)).Err(action, game.Resource(p)); err != nil {
			return &refusal{Code: "forbidden", Status: authz.Status, message: "keeping a game in a repository is for an administrator who may change games"}
		}
	}
	return nil
}

// PlacesOf reads the accounts and repositories a connection reaches.
func PlacesOf(args features.ServiceArgs, d Deps, a PlacesArgs) (Places, error) {
	out := Places{Accounts: []git.Account{}, Repositories: []Place{}}
	if err := mayLink(args); err != nil {
		return out, err
	}
	if a.Connection == "" {
		return out, refused("invalid_args", "choose the connection to the git host first")
	}
	accounts, e := call[struct {
		Accounts   []git.Account `json:"accounts"`
		ConnectURL string        `json:"connectUrl"`
	}](args, d, git.HostingRef, a.Connection, "", "listAccounts", nil)
	if e != nil {
		return out, trouble("the repositories cannot be listed", e)
	}
	out.Accounts, out.ConnectURL = append(out.Accounts, accounts.Accounts...), accounts.ConnectURL
	l, err := links(args, d)
	if err != nil {
		return out, err
	}
	cursor := ""
	for range placesPages {
		in := map[string]any{}
		if a.Search != "" {
			in["search"] = a.Search
		}
		if cursor != "" {
			in["cursor"] = cursor
		}
		page, e := call[git.Repositories](args, d, git.HostingRef, a.Connection, "", "listRepositories", in)
		if e != nil {
			return out, trouble("the repositories cannot be listed", e)
		}
		for _, r := range page.Repositories {
			p := Place{Repository: r}
			for _, k := range l {
				if sameRepository(k.Repository, r.Repository) {
					p.Game = k.Game
				}
			}
			out.Repositories = append(out.Repositories, p)
		}
		if cursor = page.Next; cursor == "" || len(out.Repositories) >= placesShown {
			break
		}
	}
	out.More = cursor != "" || len(out.Repositories) > placesShown
	out.Repositories = out.Repositories[:min(len(out.Repositories), placesShown)]
	return out, nil
}

// make makes the private repository a game is to be kept in.
func (a LinkArgs) make(args features.ServiceArgs, d Deps) (string, error) {
	if a.Game == "" {
		return "", refused("invalid_args", "a new repository is made for a game: say which")
	}
	if a.Make.Key == "" {
		return "", refused("invalid_args", "a new repository needs a key, so that asking twice makes one")
	}
	in := map[string]any{"account": a.Make.Account, "name": a.Make.Name, "key": a.Make.Key}
	if a.Make.Description != "" {
		in["description"] = a.Make.Description
	}
	r, e := call[git.Repository](args, d, git.HostingRef, a.Connection, "", "createRepository", in)
	if e != nil {
		return "", trouble("the repository was not made", e)
	}
	return r.Repository, nil
}

func contributePlaces(reg *extensions.Registry, deps func() Deps) {
	live.Calls.Register(reg, live.Call{
		Descriptor: extensions.Descriptor{ID: PlacesCall, Source: source}, Title: "Where a game may be kept",
		Description: "Lists what a git connection reaches, for choosing the repository a game is kept in: {connection, search? (part of owner/name)} ends with one result event {accounts: [{login, kind, canCreate, why, manageUrl}], connectUrl (the host's page for letting Axiom reach another account), repositories: [{repository, private, canWrite, description, url, game (the game it holds here already)}], more}.",
		Run: func(c live.CallRun) *features.ServiceResponse {
			var a PlacesArgs
			if err := json.Unmarshal(c.Args, &a); err != nil {
				return c.Fail(http.StatusBadRequest, log.Code("invalid_args").Wrap(err))
			}
			out, err := PlacesOf(c.ServiceArgs, deps(), a)
			if err != nil {
				return fail(c.ServiceArgs, err)
			}
			c.Emit("result", out)
			return nil
		},
	})
}
