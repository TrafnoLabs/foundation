package infracli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// ParseSets reads key=value flags into an item's fields: a value that
// reads as JSON (a number, true, a list) is that value, anything else
// text; unset keys are null, which Change removes from the item.
func ParseSets(id string, sets, unsets []string) (map[string]any, error) {
	if id == "" {
		return nil, fmt.Errorf("--id is needed")
	}
	item := map[string]any{"id": id}
	for _, s := range sets {
		k, v, ok := strings.Cut(s, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || k == "id" {
			return nil, fmt.Errorf("--set %q is not field=value (and not id)", s)
		}
		var val any
		if err := json.Unmarshal([]byte(v), &val); err != nil || val == nil {
			val = v
		}
		item[k] = val
	}
	for _, k := range unsets {
		if k == "" || k == "id" {
			return nil, fmt.Errorf("--unset %q names no field", k)
		}
		item[k] = nil
	}
	return item, nil
}

// PutCommand is the put command (put under Foundation's infra; infra-put
// in Forge): one item's fields changed in place, then commit, plan and
// optionally apply, as Deploy does.
func PutCommand(use string) *cobra.Command {
	var (
		server, username, config, kind, id, message string
		sets, unsets                                []string
		apply                                       bool
		wait                                        time.Duration
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Change fields of one configuration item, commit, plan and (with --apply) apply it",
		Long: `Sign in to a running serve as --username (the password read from stdin's
first line, never from the command line), switch to the root tenant, and
lay --set field=value (a JSON value, or text) and --unset field over the
draft's --kind item --id, keeping its other fields (making it when it is
missing). It commits the draft when it changed, plans the head version and
prints the plan; with --apply it applies the plan and follows it until it
ends. Run again it changes nothing and plans nothing (a host
pool's inboundPorts).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			item, err := ParseSets(id, sets, unsets)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), wait+5*time.Minute)
			defer cancel()
			lc, err := SignedIn(ctx, server, username)
			if err != nil {
				return err
			}
			defer lc.Close()
			if message == "" {
				message = "Change " + kind + " " + id
			}
			res, err := Change(ctx, lc, config, []Item{{Kind: kind, Item: item}}, message, apply, wait, os.Stderr)
			if res.Plan.ID != "" {
				out, _ := json.Marshal(res)
				fmt.Println(string(out))
			}
			return err
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator")
	f.StringVar(&config, "config", "", "the configuration (default main)")
	f.StringVar(&kind, "kind", "", "the item's kind: accounts, sites, clusters, hostPools, profiles, stacks, placements or overrides")
	f.StringVar(&id, "id", "", "the item's id")
	f.StringArrayVar(&sets, "set", nil, "field=value to set (repeat)")
	f.StringArrayVar(&unsets, "unset", nil, "a field to remove (repeat)")
	f.StringVar(&message, "message", "", "the version's message")
	f.BoolVar(&apply, "apply", false, "apply the plan (else only plan)")
	f.DurationVar(&wait, "wait", 20*time.Minute, "how long to follow the apply")
	_ = c.MarkFlagRequired("kind")
	return c
}
