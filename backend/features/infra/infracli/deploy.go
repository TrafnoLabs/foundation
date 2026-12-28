package infracli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/infra"
	infraapply "github.com/SgtFlame/foundation/backend/features/infra/apply"
	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
	"github.com/spf13/cobra"
)

// Live is what Deploy needs of a live connection (liveclient.Client).
type Live interface {
	Snapshot(ctx context.Context, query string, params json.RawMessage) (json.RawMessage, error)
	Send(ctx context.Context, cmd liveclient.Command) (liveclient.Reply, error)
	Call(ctx context.Context, call string, args json.RawMessage) ([]liveclient.Event, error)
}

// HostSpec is one host pool a deployment makes, at a site of a provider
// account (forge 23d-3: the first deployment's VM).
type HostSpec struct {
	Config     string // the configuration, main when empty
	Account    string // the account's id in the configuration
	Provider   string // azure, digitalocean, lxd…
	Connection string // the connection's id
	Site       string // the site's id
	Region     string
	Pool       string
	Size       string
	Image      string
	Count      int
	Message    string // the version's message
}

// Items are the configuration items spec puts.
func (s HostSpec) Items() []struct {
	Kind string
	Item map[string]any
} {
	img := map[string]any{"id": s.Pool, "site": s.Site, "size": s.Size, "count": s.Count}
	if s.Image != "" {
		img["image"] = s.Image
	}
	return []struct {
		Kind string
		Item map[string]any
	}{
		{"accounts", map[string]any{"id": s.Account, "name": s.Account, "provider": s.Provider, "connection": s.Connection}},
		{"sites", map[string]any{"id": s.Site, "name": s.Site, "account": s.Account, "region": s.Region}},
		{"hostPools", img},
	}
}

// DeployResult is what Deploy did.
type DeployResult struct {
	Version   int               `json:"version"`
	Committed bool              `json:"committed"`
	Plan      infra.PlanRecord  `json:"plan"`
	Apply     *infraapply.Apply `json:"apply,omitempty"`
}

// Item is one configuration item a change puts: the fields given are laid
// over the draft's item of that kind and id (made when missing), so fields
// not given are kept.
type Item struct {
	Kind string
	Item map[string]any
}

// Deploy puts spec's items into the configuration's draft and plans, and
// with apply applies, the result: Change with spec's items.
func Deploy(ctx context.Context, c Live, spec HostSpec, apply bool, wait time.Duration, progress io.Writer) (DeployResult, error) {
	msg := spec.Message
	if msg == "" {
		msg = "Deploy " + spec.Pool + " at " + spec.Site
	}
	var items []Item
	for _, it := range spec.Items() {
		items = append(items, Item(it))
	}
	return Change(ctx, c, spec.Config, items, msg, apply, wait, progress)
}

// Change lays items over the configuration's draft (putting only those
// that differ, so a second run changes nothing; fields an item leaves out
// keep the draft's values), commits the draft when it changed, plans the
// head version and, with apply, applies the plan and waits up to wait for
// the apply to end (forge 23e-3d, from 23d-3's Deploy). A plan with
// refusals is never applied. The client must be signed in to the root
// tenant.
func Change(ctx context.Context, c Live, config string, items []Item, message string, apply bool, wait time.Duration, progress io.Writer) (DeployResult, error) {
	if config == "" {
		config = infra.DefaultConfig
	}
	var res DeployResult
	read := func() (infra.Config, error) {
		raw, err := c.Snapshot(ctx, "infra.config", json.RawMessage(`{"config":`+strconv.Quote(config)+`}`))
		var cfg infra.Config
		if err == nil {
			_ = json.Unmarshal(raw, &cfg)
		}
		return cfg, err
	}
	send := func(cmd, target string, args any) error {
		raw, _ := json.Marshal(args)
		r, err := c.Send(ctx, liveclient.Command{Command: cmd, Target: target, Args: raw, Actor: "deploy"})
		if err != nil || !r.OK {
			return replyErr(cmd, r, err)
		}
		return nil
	}
	cfg, err := read()
	if err != nil {
		return res, err
	}
	have := map[string]map[string]any{}
	raw, _ := json.Marshal(cfg.Draft)
	var lists map[string][]map[string]any
	_ = json.Unmarshal(raw, &lists)
	for kind, items := range lists {
		for _, it := range items {
			id, _ := it["id"].(string)
			have[kind+"/"+id] = it
		}
	}
	for _, it := range items {
		want, _ := json.Marshal(it.Item)
		var norm map[string]any
		_ = json.Unmarshal(want, &norm)
		id, _ := norm["id"].(string)
		if id == "" {
			return res, fmt.Errorf("a %s item needs an id", it.Kind)
		}
		cur, ok := have[it.Kind+"/"+id]
		if ok && subset(norm, cur) {
			continue
		}
		merged := map[string]any{}
		for k, v := range cur {
			merged[k] = v
		}
		for k, v := range norm {
			if v == nil {
				delete(merged, k)
			} else {
				merged[k] = v
			}
		}
		fmt.Fprintf(progress, "deploy: putting %s %s\n", it.Kind, id)
		if err := send("infra.config.put", config, map[string]any{"kind": it.Kind, "item": merged}); err != nil {
			return res, err
		}
	}
	if cfg, err = read(); err != nil {
		return res, err
	}
	res.Version = cfg.Head
	if cfg.Head == 0 || cfg.Dirty() {
		if message == "" {
			message = "Change the configuration"
		}
		if err := send("infra.config.commit", config, map[string]any{"message": message, "expect": cfg.Rev}); err != nil {
			return res, err
		}
		res.Version, res.Committed = cfg.Head+1, true
		fmt.Fprintf(progress, "deploy: committed version %d\n", res.Version)
	}
	args, _ := json.Marshal(map[string]any{"config": config, "version": res.Version})
	evs, err := c.Call(ctx, "infra.plan", args)
	if err != nil {
		return res, err
	}
	if err := resultOf(evs, &res.Plan); err != nil {
		return res, err
	}
	for _, s := range res.Plan.Steps {
		fmt.Fprintf(progress, "deploy: plan: %s\n", s.Summary)
	}
	for _, r := range res.Plan.Refusals {
		fmt.Fprintf(progress, "deploy: refused: %s: %s %s\n", r.Resource, r.Reason, r.Fix)
	}
	if len(res.Plan.Refusals) > 0 {
		return res, fmt.Errorf("the plan has %d refusal(s)", len(res.Plan.Refusals))
	}
	if !apply || len(res.Plan.Steps) == 0 {
		if len(res.Plan.Steps) == 0 {
			fmt.Fprintln(progress, "deploy: nothing to do")
		}
		return res, nil
	}
	if err := send("infra.apply", "", map[string]any{"plan": res.Plan.ID}); err != nil {
		return res, err
	}
	deadline := time.Now().Add(wait)
	last := map[string]string{}
	for {
		raw, err := c.Snapshot(ctx, "infra.applyOf", json.RawMessage(`{"id":`+strconv.Quote(res.Plan.ID)+`}`))
		if err != nil {
			return res, err
		}
		var a infraapply.Apply
		if string(raw) != "null" && json.Unmarshal(raw, &a) == nil && a.ID != "" {
			res.Apply = &a
			for _, s := range a.Steps {
				line := s.Status + " " + s.Message
				if last[s.ID] != line {
					last[s.ID] = line
					fmt.Fprintf(progress, "deploy: %s: %s %s\n", s.ID, s.Status, s.Message)
				}
			}
			switch a.Status {
			case infraapply.ApplyDone:
				return res, nil
			case infraapply.ApplyFailed:
				return res, fmt.Errorf("the apply failed: run again to plan and apply again")
			case infraapply.ApplyWaiting:
				return res, fmt.Errorf("the apply waits for approvals of removals (infra.apply.approve)")
			}
		}
		if time.Now().After(deadline) {
			return res, fmt.Errorf("the apply is still running after %s: follow it with infra.applyOf %s", wait, res.Plan.ID)
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

// pollEvery is how often Deploy reads the apply (shortened in tests).
var pollEvery = 2 * time.Second

// subset tells whether every field of want is in have with the same value.
func subset(want, have map[string]any) bool {
	for k, v := range want {
		if !reflect.DeepEqual(v, have[k]) {
			return false
		}
	}
	return true
}

func resultOf(evs []liveclient.Event, into any) error {
	for _, e := range evs {
		if e.Event == "result" {
			var r struct {
				Content json.RawMessage `json:"content"`
			}
			if err := json.Unmarshal(e.Data, &r); err != nil {
				return err
			}
			return json.Unmarshal(r.Content, into)
		}
	}
	return fmt.Errorf("the call gave no result")
}

func replyErr(cmd string, r liveclient.Reply, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", cmd, err)
	}
	msg := r.Message
	if len(r.Problems) > 0 {
		msg += " " + string(r.Problems)
	}
	return fmt.Errorf("%s was refused: %s", cmd, msg)
}

// DeployCommand is the deploy command (deploy under Foundation's infra;
// infra-deploy in Forge).
func DeployCommand(use string) *cobra.Command {
	var (
		server, username, connName string
		spec                       HostSpec
		apply                      bool
		wait                       time.Duration
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Put a host pool in the configuration, commit, plan and (with --apply) apply it",
		Long: `Sign in to a running serve as --username (the password read from
stdin's first line, never from the command line), switch to the root
tenant, and put an account (the connection --connection names), a site at
--region and a pool of --count hosts of --size into the configuration's
draft, changing only what differs. It commits the draft when it changed,
plans the head version and prints the plan; with --apply it applies the
plan and follows it until it ends (forge 23d-3: the first deployment's VM).
Run again it changes nothing and plans nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			line, err := readLine(os.Stdin)
			if err != nil {
				return err
			}
			if spec.Pool == "" || spec.Size == "" || spec.Region == "" {
				return fmt.Errorf("--pool, --size and --region are needed")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), wait+5*time.Minute)
			defer cancel()
			lc, err := open(ctx, server, username, line)
			if err != nil {
				return err
			}
			defer lc.Close()
			if err := lc.SignIn(ctx); err != nil {
				return err
			}
			if _, err := lc.Post(ctx, "/identity/switch-tenant", map[string]string{"tenantId": strconv.FormatUint(features.RootTenantID, 10)}); err != nil {
				return fmt.Errorf("switching to the root tenant: %w", err)
			}
			typ := "infra." + spec.Provider
			if spec.Provider == "infratest" { // the test server's type is its provider name
				typ = spec.Provider
			}
			id, err := infra.FindConnection(ctx, lc, typ, connName)
			if err != nil {
				return err
			}
			if id == "" {
				return fmt.Errorf("there is no %s connection named %q (make it with infra connect)", typ, connName)
			}
			spec.Connection = id
			if spec.Site == "" {
				spec.Site = spec.Region
			}
			res, err := Deploy(ctx, lc, spec, apply, wait, os.Stderr)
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
	f.StringVar(&connName, "connection", "Azure", "the provider connection's name")
	f.StringVar(&spec.Config, "config", "", "the configuration (default main)")
	f.StringVar(&spec.Account, "account", "azure", "the account's id in the configuration")
	f.StringVar(&spec.Provider, "provider", "azure", "the provider (azure, digitalocean, lxd)")
	f.StringVar(&spec.Site, "site", "", "the site's id (default the region)")
	f.StringVar(&spec.Region, "region", "", "the region, e.g. westus2")
	f.StringVar(&spec.Pool, "pool", "main", "the host pool's id")
	f.StringVar(&spec.Size, "size", "", "the hosts' size, e.g. Standard_B2as_v2")
	f.StringVar(&spec.Image, "image", "ubuntu-24.04", "the hosts' image")
	f.IntVar(&spec.Count, "count", 1, "how many hosts")
	f.StringVar(&spec.Message, "message", "", "the version's message")
	f.BoolVar(&apply, "apply", false, "apply the plan (else only plan)")
	f.DurationVar(&wait, "wait", 20*time.Minute, "how long to follow the apply")
	return c
}

// readLine reads stdin's first line (the password).
func readLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if buf[0] == '\n' {
				break
			}
			b.WriteByte(buf[0])
		}
		if err != nil {
			if b.Len() == 0 {
				return "", fmt.Errorf("reading the password from stdin: %w", err)
			}
			break
		}
	}
	return strings.TrimRight(b.String(), "\r"), nil
}
