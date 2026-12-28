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
	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/infra"
	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
	"github.com/spf13/cobra"
)

// AdoptSpec is a host made before Axiom managed it, with the instances
// already running on it (forge 23e-3b: the first deployment's VM, whose
// containers the host scripts made).
type AdoptSpec struct {
	Site      string   // the site's id
	Pool      string   // the host pool's id
	Index     int      // the host's number in its pool, from 1
	Provider  string   // azure, digitalocean, lxd…
	Address   string   // the host's address
	Instances []string // the instances' LXD names
}

// HostRecord is the host's desired-state record id, as an apply of its
// pool makes it.
func (s AdoptSpec) HostRecord() string {
	return infra.RecordID(infra.HostID(s.Site, s.Pool, s.Index))
}

// InstanceRecord is an instance's record id: the instance of a placement
// and a profile both named after it, so a configuration describing it
// later (23e-3c) names the same record.
func (s AdoptSpec) InstanceRecord(name string) string {
	return infra.RecordID(infra.InstanceID(s.Site, name, name, 1))
}

// AdoptResult is what Adopt did, with the targets to enroll each daemon as
// (host.<id>, inst.<id> by instance name).
type AdoptResult struct {
	Host      string            `json:"host"`
	Instances map[string]string `json:"instances"`
	Changed   []string          `json:"changed"`
}

// Adopt makes the host's record and its instances' records in the root
// tenant, under the ids an apply would use, changing only what differs, so
// a second run changes nothing. The client must be signed in to the root
// tenant.
func Adopt(ctx context.Context, c Live, spec AdoptSpec, progress io.Writer) (AdoptResult, error) {
	res := AdoptResult{Host: "host." + spec.HostRecord(), Instances: map[string]string{}, Changed: []string{}}
	if spec.Site == "" || spec.Pool == "" || spec.Index < 1 {
		return res, fmt.Errorf("the host's site, pool and number are needed")
	}
	host := map[string]any{"name": infra.ProviderName(spec.Site, spec.Pool, spec.Index), "site": spec.Site, "provider": spec.Provider, "status": "active"}
	if spec.Address != "" {
		host["address"] = spec.Address
	}
	if err := ensureRecord(ctx, c, controlplane.EntityHost, spec.HostRecord(), host, &res, progress); err != nil {
		return res, err
	}
	for _, name := range spec.Instances {
		if !validName(name) {
			return res, fmt.Errorf("%q is not an instance name", name)
		}
		id := spec.InstanceRecord(name)
		inst := map[string]any{"name": name, "host": spec.HostRecord(), "kind": "container", "status": "running"}
		if err := ensureRecord(ctx, c, controlplane.EntityInstance, id, inst, &res, progress); err != nil {
			return res, err
		}
		res.Instances[name] = "inst." + id
	}
	return res, nil
}

// ensureRecord creates a record, or updates the fields of it that differ.
func ensureRecord(ctx context.Context, c Live, entity, id string, values map[string]any, res *AdoptResult, progress io.Writer) error {
	params, _ := json.Marshal(map[string]string{"entity": entity, "id": id})
	raw, err := c.Snapshot(ctx, "records.get", params)
	if err != nil {
		return fmt.Errorf("reading %s %s: %w", entity, id, err)
	}
	var have map[string]any
	_ = json.Unmarshal(raw, &have)
	send := func(cmd string, args any) error {
		b, _ := json.Marshal(args)
		r, err := c.Send(ctx, liveclient.Command{Command: cmd, Target: id, Args: b, Actor: "adopt"})
		if err != nil || !r.OK {
			return replyErr(cmd, r, err)
		}
		res.Changed = append(res.Changed, entity+" "+id)
		return nil
	}
	if have == nil {
		fmt.Fprintf(progress, "adopt: making %s %s\n", entity, id)
		return send("record.create", map[string]any{"entity": entity, "values": values})
	}
	set := map[string]any{}
	for k, v := range values {
		var norm any
		b, _ := json.Marshal(v)
		_ = json.Unmarshal(b, &norm)
		if !reflect.DeepEqual(norm, have[k]) {
			set[k] = v
		}
	}
	if len(set) == 0 {
		return nil
	}
	fmt.Fprintf(progress, "adopt: updating %s %s\n", entity, id)
	return send("record.update", map[string]any{"entity": entity, "set": set})
}

// validName is an LXD instance name: letters, digits and dashes.
func validName(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// AdoptCommand is the adopt command (adopt under Foundation's infra;
// infra-adopt in Forge).
func AdoptCommand(use string) *cobra.Command {
	var (
		server, username, instances string
		spec                        AdoptSpec
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Make the root tenant's records of a host and the instances on it that were made by hand",
		Long: `Sign in to a running serve as --username (the password read from
stdin's first line, never from the command line), switch to the root
tenant, and make the infraHost record of the --index'th host of pool
--pool at --site and an infraInstance record on it for each of
--instances, under the ids an apply of the same configuration would use,
changing only what differs (forge 23e-3b: the first deployment's VM, whose
containers the host scripts made). Prints the daemon targets to enroll as
JSON: {"host": "host.<id>", "instances": {"<name>": "inst.<id>"}}. Run
again it changes nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			line, err := readLine(os.Stdin)
			if err != nil {
				return err
			}
			for _, n := range strings.Split(instances, ",") {
				if n = strings.TrimSpace(n); n != "" {
					spec.Instances = append(spec.Instances, n)
				}
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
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
			res, err := Adopt(ctx, lc, spec, os.Stderr)
			if err != nil {
				return err
			}
			out, _ := json.Marshal(res)
			fmt.Println(string(out))
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator")
	f.StringVar(&spec.Site, "site", "", "the site's id, e.g. westus2")
	f.StringVar(&spec.Pool, "pool", "main", "the host pool's id")
	f.IntVar(&spec.Index, "index", 1, "the host's number in its pool")
	f.StringVar(&spec.Provider, "provider", "azure", "the provider")
	f.StringVar(&spec.Address, "address", "", "the host's address")
	f.StringVar(&instances, "instances", "", "the instances on it, comma separated")
	return c
}
