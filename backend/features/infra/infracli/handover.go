package infracli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
	"github.com/spf13/cobra"
)

// Reshape changes an export's files before they are imported into another
// server (forge 23e-3c, a hand-over): each account named in connections
// gets that connection id, and each site in containers gets, per name, a
// container profile and a placement of one instance there, both named
// after it (unless the configuration has them), so the configuration
// describes the containers a host was seeded with by hand and its plan
// names the records infra adopt made. The files come back as an export.
func Reshape(files map[string]string, connections map[string]string, containers map[string][]string) (map[string]string, error) {
	doc, ps := infra.Import(files)
	if len(ps) > 0 {
		return nil, fmt.Errorf("%s: %s", ps[0].Path, ps[0].Message)
	}
	for acct, conn := range connections {
		found := false
		for i := range doc.Accounts {
			if doc.Accounts[i].ID == acct {
				doc.Accounts[i].Connection, found = conn, true
			}
		}
		if !found {
			return nil, fmt.Errorf("the configuration has no account %q", acct)
		}
	}
	profiles, placements := map[string]bool{}, map[string]bool{}
	for _, p := range doc.Profiles {
		profiles[p.ID] = true
	}
	for _, p := range doc.Placements {
		placements[p.ID] = true
	}
	sites := make([]string, 0, len(containers))
	for s := range containers {
		sites = append(sites, s)
	}
	sort.Strings(sites)
	for _, site := range sites {
		known := false
		for _, s := range doc.Sites {
			known = known || s.ID == site
		}
		if !known {
			return nil, fmt.Errorf("the configuration has no site %q", site)
		}
		for _, name := range containers[site] {
			if !validName(name) {
				return nil, fmt.Errorf("%q is not a container's name (letters, digits and -)", name)
			}
			if !profiles[name] {
				doc.Profiles = append(doc.Profiles, infra.Profile{ID: name, Name: name, Kind: "container"})
				profiles[name] = true
			}
			if !placements[name] {
				doc.Placements = append(doc.Placements, infra.Placement{ID: name, Profile: name, Sites: []infra.SiteCount{{Site: site, Count: 1}}})
				placements[name] = true
			}
		}
	}
	if ps := doc.Normalized().Check(); len(ps) > 0 {
		return nil, fmt.Errorf("%s: %s", ps[0].Path, ps[0].Message)
	}
	out, ps := infra.Export(doc)
	if len(ps) > 0 {
		return nil, fmt.Errorf("%s: %s", ps[0].Path, ps[0].Message)
	}
	return out, nil
}

// ExportFiles reads a configuration as an export's files: version 0 is the
// head version (the draft when nothing is committed). The client must be
// signed in to the root tenant.
func ExportFiles(ctx context.Context, c Live, config string, version int) (map[string]string, error) {
	if config == "" {
		config = infra.DefaultConfig
	}
	if version == 0 {
		raw, err := c.Snapshot(ctx, "infra.config", json.RawMessage(`{"config":`+strconv.Quote(config)+`}`))
		if err != nil {
			return nil, err
		}
		var cfg infra.Config
		_ = json.Unmarshal(raw, &cfg)
		version = cfg.Head
	}
	params, _ := json.Marshal(map[string]any{"config": config, "version": version})
	raw, err := c.Snapshot(ctx, "infra.config.export", params)
	if err != nil {
		return nil, err
	}
	var out struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Files, nil
}

// PlanVersion plans a configuration's version and writes its steps,
// refusals and notes to progress.
func PlanVersion(ctx context.Context, c Live, config string, version int, progress io.Writer) (infra.PlanRecord, error) {
	if config == "" {
		config = infra.DefaultConfig
	}
	var plan infra.PlanRecord
	args, _ := json.Marshal(map[string]any{"config": config, "version": version})
	evs, err := c.Call(ctx, "infra.plan", args)
	if err != nil {
		return plan, err
	}
	if err := resultOf(evs, &plan); err != nil {
		return plan, err
	}
	for _, s := range plan.Steps {
		fmt.Fprintf(progress, "plan: %s\n", s.Summary)
	}
	for _, r := range plan.Refusals {
		fmt.Fprintf(progress, "plan: refused: %s: %s %s\n", r.Resource, r.Reason, r.Fix)
	}
	for _, n := range plan.Notes {
		fmt.Fprintf(progress, "plan: note: %s\n", n)
	}
	if len(plan.Steps) == 0 && len(plan.Refusals) == 0 {
		fmt.Fprintln(progress, "plan: nothing to do")
	}
	return plan, nil
}

// SignedIn is a client signed in to the root tenant with the password on
// stdin's first line.
func SignedIn(ctx context.Context, server, username string) (*liveclient.Client, error) {
	line, err := readLine(os.Stdin)
	if err != nil {
		return nil, err
	}
	lc, err := open(ctx, server, username, line)
	if err != nil {
		return nil, err
	}
	if err := rootTenant(ctx, lc); err != nil {
		lc.Close()
		return nil, err
	}
	return lc, nil
}

// KeptSignIn gives the sign-in to a server's root tenant that this machine
// keeps for an account, nil when it keeps none; Forge sets it to those of
// forge login (forge 88l-4). A password alone does not sign in to an
// account with two-factor sign-in, and a code works once, which is too few
// for a script that signs in several times.
var KeptSignIn func(ctx context.Context, server, username string) (*liveclient.Client, error)

// open signs in to the server with the password, or, when the account has
// two-factor sign-in and the password is right, with the sign-in kept here.
func open(ctx context.Context, server, username, password string) (*liveclient.Client, error) {
	lc := liveclient.New(server, username, password)
	err := lc.SignIn(ctx)
	if err == nil {
		return lc, nil
	}
	lc.Close()
	if !errors.Is(err, liveclient.ErrSecondStep) || KeptSignIn == nil {
		return nil, err
	}
	kept, keptErr := KeptSignIn(ctx, lc.Server, username)
	if keptErr != nil {
		return nil, keptErr
	}
	if kept == nil {
		return nil, fmt.Errorf("%s has two-factor sign-in, so a password is not enough here: run \"forge login production --server %s --username %s\" once, which asks for the code, then this again", username, lc.Server, username)
	}
	return kept, nil
}

// rootTenant signs in and switches to the root tenant.
func rootTenant(ctx context.Context, lc *liveclient.Client) error {
	if err := lc.SignIn(ctx); err != nil {
		return err
	}
	if _, err := lc.Post(ctx, "/identity/switch-tenant", map[string]string{"tenantId": strconv.FormatUint(features.RootTenantID, 10)}); err != nil {
		return fmt.Errorf("switching to the root tenant: %w", err)
	}
	return nil
}

// ExportCommand is the export command (export <dir> under Foundation's
// infra; infra-export <dir> in Forge).
func ExportCommand(use string) *cobra.Command {
	var (
		server, username, config string
		version                  int
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Write a configuration version as an export's YAML files into a folder",
		Long: `Sign in to a running serve as --username (the password read from stdin's
first line, never from the command line), switch to the root tenant, and
write the configuration's --version (default the head version) as YAML
files under <dir>: config.yaml, sites/<id>.yaml, stacks/<id>.yaml and
placements.yaml, what infra import reads back. An export never holds a
secret (forge 22b). Files of the same names are replaced.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
			defer cancel()
			lc, err := SignedIn(ctx, server, username)
			if err != nil {
				return err
			}
			defer lc.Close()
			files, err := ExportFiles(ctx, lc, config, version)
			if err != nil {
				return err
			}
			return WriteFolder(args[0], files)
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator")
	f.StringVar(&config, "config", "", "the configuration (default main)")
	f.IntVar(&version, "version", 0, "the version (default the head version)")
	return c
}

// WriteFolder writes an export's files under dir.
func WriteFolder(dir string, files map[string]string) error {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		clean := filepath.Clean(filepath.FromSlash(n))
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return fmt.Errorf("the export names a file outside its folder: %s", n)
		}
		p := filepath.Join(dir, clean)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(files[n]), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// parseContainers reads --containers SITE=a,b,c flags.
func parseContainers(flags []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, f := range flags {
		site, names, ok := strings.Cut(f, "=")
		if !ok || site == "" || names == "" {
			return nil, fmt.Errorf("--containers is SITE=name,name: %q", f)
		}
		for _, n := range strings.Split(names, ",") {
			if n = strings.TrimSpace(n); n != "" {
				out[site] = append(out[site], n)
			}
		}
	}
	return out, nil
}
