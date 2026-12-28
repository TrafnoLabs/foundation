// Package infracli holds the operator's commands for Infrastructure as Code
// that both Foundation's cli and Forge's add: importing a configuration
// draft into a running serve, as the seed does (forge 22o), and connecting
// a provider account, as the bootstrap does (forge 23d-1).
package infracli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
	"github.com/spf13/cobra"
)

// ImportCommand is the import command under the name use gives (import
// <dir> under Foundation's infra; infra-import <dir> in Forge, whose
// infra is its developer tool).
func ImportCommand(use string) *cobra.Command {
	var (
		infraServer   string
		infraUsername string
		infraConfig   string
		infraMessage  string
		infraApplied  bool
		infraPlan     bool

		infraConnections map[string]string
		infraContainers  []string
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Write an export's YAML folder as the configuration's draft and commit it",
		Long: `Sign in to a running serve as --username (the password read from stdin,
never from the command line), switch to the root tenant, write the YAML
files under <dir> as the configuration's draft (infra.config.import) and
commit it with --message, marked applied with --applied (forge 22o: the
seed's first version describes what the seed made). Run again with the same
files it commits nothing.

For a hand-over (forge 23e-3c: another server's export read into this one),
--connection azure=Azure gives an account this server's connection of that
name, --containers westus2=vault,nats describes containers made by hand as
profiles and placements named after them (the records infra adopt made),
and --plan plans the committed version, failing when it has anything to
do: it never applies.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := infra.ReadFolder(args[0])
			if err != nil {
				return err
			}
			containers, err := parseContainers(infraContainers)
			if err != nil {
				return err
			}
			password, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil && password == "" {
				return fmt.Errorf("reading the password from stdin: %w", err)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
			defer cancel()
			lc, err := open(ctx, infraServer, infraUsername, strings.TrimRight(password, "\r\n"))
			if err != nil {
				return err
			}
			defer lc.Close()
			if len(infraConnections) > 0 || len(containers) > 0 {
				doc, ps := infra.Import(files)
				if len(ps) > 0 {
					return fmt.Errorf("%s: %s", ps[0].Path, ps[0].Message)
				}
				conns := map[string]string{}
				for acct, name := range infraConnections {
					provider := ""
					for _, a := range doc.Accounts {
						if a.ID == acct {
							provider = a.Provider
						}
					}
					if provider == "" {
						return fmt.Errorf("the configuration has no account %q", acct)
					}
					id, err := infra.FindConnection(ctx, lc, "infra."+provider, name)
					if err != nil {
						return err
					}
					if id == "" {
						return fmt.Errorf("there is no infra.%s connection named %q on %s (make it with infra connect)", provider, name, infraServer)
					}
					conns[acct] = id
				}
				if files, err = Reshape(files, conns, containers); err != nil {
					return err
				}
			}
			r, err := infra.SeedDraft(ctx, lc, infraConfig, files, infraMessage, infraApplied)
			if err != nil {
				return err
			}
			if r.Committed {
				fmt.Printf("committed version %d\n", r.Version)
			} else {
				fmt.Printf("the draft is version %d already\n", r.Version)
			}
			if !infraPlan {
				return nil
			}
			plan, err := PlanVersion(ctx, lc, infraConfig, r.Version, os.Stdout)
			if err != nil {
				return err
			}
			if len(plan.Steps) > 0 || len(plan.Refusals) > 0 {
				return fmt.Errorf("the plan of version %d has %d step(s) and %d refusal(s): nothing was applied", r.Version, len(plan.Steps), len(plan.Refusals))
			}
			return nil
		},
	}
	c.Flags().StringVar(&infraServer, "server", "http://localhost:8080", "the server")
	c.Flags().StringVar(&infraUsername, "username", "", "the root tenant's administrator")
	c.Flags().StringVar(&infraConfig, "config", "", "the configuration (default main)")
	c.Flags().StringVar(&infraMessage, "message", "The seed", "the version's message")
	c.Flags().BoolVar(&infraApplied, "applied", false, "mark the version applied")
	c.Flags().StringToStringVar(&infraConnections, "connection", nil, "ACCOUNT=NAME: give the account the server's connection of that name (repeatable; forge 23e-3c, a hand-over)")
	c.Flags().StringArrayVar(&infraContainers, "containers", nil, "SITE=a,b,c: a container profile and a placement of one instance at the site for each name the configuration lacks (repeatable; containers made by hand, adopted with infra adopt)")
	c.Flags().BoolVar(&infraPlan, "plan", false, "plan the committed version and fail when the plan has steps or refusals (nothing is ever applied)")
	return c
}

// mayKeepKeys fails when the account must set up two-factor sign-in before
// Axiom keeps a key of its (forge 88l-4).
func mayKeepKeys(ctx context.Context, lc *liveclient.Client) error {
	raw, err := lc.Post(ctx, "/identity/factors/list", map[string]any{})
	if err != nil {
		return err
	}
	var has struct{ Needed bool }
	if err := json.Unmarshal(raw, &has); err != nil {
		return err
	}
	if has.Needed {
		return errors.New(identity.NeedsSecondStepText)
	}
	return nil
}

// ConnectCommand is the command making or updating the root tenant's
// connection to a provider account (connect under Foundation's infra;
// infra-connect in Forge).
func ConnectCommand(use string) *cobra.Command {
	var (
		server, username, typ, name string
		settings                    map[string]string
		exists, noSecrets           bool
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Make or update the root tenant's connection to a provider account",
		Long: `Sign in to a running serve as --username and make or update the root
tenant's --type connection named --name (forge 23d-1: the bootstrap's Azure
service principal). Stdin holds the password on its first line, then
optionally a JSON object {"settings": {...}, "secrets": {...}} merged over
the --setting flags, so secrets never reach a command line or a file:

  { printf '%s\n' "$password"; az ad sp create-for-rbac ... | jq '{settings: {tenantId: .tenant, clientId: .appId}, secrets: {clientSecret: .password}}'; } \
    | cli infra connect --username tony --type infra.azure --name Azure --setting subscriptionId=...

Run again with the same settings and no secrets it changes nothing. With
--exists it only prints the connection's id, and nothing when there is
none.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			in := bufio.NewReader(cmd.InOrStdin())
			password, err := in.ReadString('\n')
			if err != nil && password == "" {
				return fmt.Errorf("reading the password from stdin: %w", err)
			}
			a := infra.ConnectArgs{Type: typ, Name: name, Settings: map[string]any{}, NoSecrets: noSecrets}
			for k, v := range settings {
				a.Settings[k] = v
			}
			rest, err := io.ReadAll(in)
			if err != nil {
				return fmt.Errorf("reading stdin: %w", err)
			}
			if s := strings.TrimSpace(string(rest)); s != "" {
				var more struct {
					Settings map[string]any    `json:"settings"`
					Secrets  map[string]string `json:"secrets"`
				}
				dec := json.NewDecoder(strings.NewReader(s))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&more); err != nil {
					return fmt.Errorf("stdin after the password is not {\"settings\": ..., \"secrets\": ...}: %w", err)
				}
				for k, v := range more.Settings {
					a.Settings[k] = v
				}
				a.Secrets = more.Secrets
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
			defer cancel()
			lc, err := open(ctx, server, username, strings.TrimRight(password, "\r\n"))
			if err != nil {
				return err
			}
			defer lc.Close()
			if exists {
				id, err := infra.FindConnection(ctx, lc, typ, name)
				if err != nil {
					return err
				}
				if id != "" {
					fmt.Fprintln(cmd.OutOrStdout(), id)
					return nil
				}
				return mayKeepKeys(ctx, lc) // before a script makes the key it is to keep
			}
			r, err := infra.Connect(ctx, lc, a)
			if err != nil {
				return err
			}
			switch {
			case r.Created:
				fmt.Fprintf(cmd.OutOrStdout(), "created connection %s\n", r.ID)
			case r.Updated:
				fmt.Fprintf(cmd.OutOrStdout(), "updated connection %s\n", r.ID)
			default:
				fmt.Fprintf(cmd.OutOrStdout(), "connection %s is current\n", r.ID)
			}
			return nil
		},
	}
	c.Flags().StringVar(&server, "server", "http://localhost:8080", "the server")
	c.Flags().StringVar(&username, "username", "", "the root tenant's administrator")
	c.Flags().StringVar(&typ, "type", "infra.azure", "the connector type")
	c.Flags().StringVar(&name, "name", "", "the connection's name, what makes it the same connection on a second run")
	c.Flags().StringToStringVar(&settings, "setting", nil, "a setting that is not secret, key=value (repeatable)")
	c.Flags().BoolVar(&exists, "exists", false, "only print the connection's id, nothing when there is none")
	c.Flags().BoolVar(&noSecrets, "no-secrets", false, "make the connection without secrets, for a type that takes none (infratest)")
	_ = c.MarkFlagRequired("name")
	return c
}
