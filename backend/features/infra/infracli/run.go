package infracli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/live/liveclient"
	"github.com/spf13/cobra"
)

// RunSpec is a script run a person asks for (forge 23e-5a).
type RunSpec struct {
	Title   string
	Script  string   // the infraScript record's id, or a built-in's name (steps/nats)
	Targets []string // target keys: host.<id>, inst.<id>
	Args    json.RawMessage
	DryRun  bool
	Timeout time.Duration
}

// RunResult is how a run ended.
type RunResult struct {
	Run    string `json:"run"`
	Status string `json:"status"`
}

// StartRun makes the run's infraRun record, which the control plane sends,
// and follows it until it ends or wait passes, writing its machines' news
// and output lines to progress as they come.
func StartRun(ctx context.Context, c Live, spec RunSpec, wait time.Duration, progress io.Writer) (RunResult, error) {
	script := spec.Script
	if strings.Contains(script, "/") || !strings.HasPrefix(script, "builtin_") && !isDigits(script) {
		script = controlplane.BuiltinRecord(script)
	}
	values := map[string]any{"script": script, "targets": spec.Targets, "dryRun": spec.DryRun}
	if spec.Title != "" {
		values["title"] = spec.Title
	}
	if len(spec.Args) > 0 {
		values["args"] = spec.Args
	}
	if spec.Timeout > 0 {
		values["timeoutSeconds"] = int(spec.Timeout.Seconds())
	}
	b, _ := json.Marshal(map[string]any{"entity": controlplane.EntityRun, "values": values})
	r, err := c.Send(ctx, liveclient.Command{Command: "record.create", Args: b, Actor: "run"})
	if err != nil || !r.OK {
		return RunResult{}, replyErr("record.create", r, err)
	}
	res := RunResult{Run: r.Target}
	fmt.Fprintf(progress, "run %s started\n", res.Run)
	seen := map[string]string{}
	deadline := time.Now().Add(wait)
	for {
		params, _ := json.Marshal(map[string]string{"entity": controlplane.EntityRun, "id": res.Run})
		raw, err := c.Snapshot(ctx, "records.get", params)
		if err != nil {
			return res, err
		}
		var run struct {
			Status  string `json:"status"`
			Message string `json:"message"`
			Lines   []struct {
				Target string `json:"target"`
				Seq    int    `json:"seq"`
				Line   string `json:"line"`
			} `json:"lines"`
		}
		_ = json.Unmarshal(raw, &run)
		for _, l := range run.Lines {
			if k := fmt.Sprintf("line %s %d", l.Target, l.Seq); seen[k] == "" {
				seen[k] = "1"
				fmt.Fprintf(progress, "  %s\n", l.Line)
			}
		}
		params, _ = json.Marshal(map[string]any{"entity": controlplane.EntityRunMachine, "where": map[string]string{"run": res.Run}})
		if raw, err := c.Snapshot(ctx, "records.list", params); err == nil {
			var ms []runMachine
			for _, row := range liveclient.Rows(raw) {
				var m runMachine
				if json.Unmarshal(row, &m) == nil {
					ms = append(ms, m)
				}
			}
			sort.Slice(ms, func(i, j int) bool { return ms[i].Order < ms[j].Order })
			for _, m := range ms {
				line := m.Machine + ": " + m.Phase
				if m.Message != "" {
					line += ", " + m.Message
				}
				if m.NeedsReboot {
					line += "; needs a reboot"
				}
				if seen["machine "+m.Machine] != line {
					seen["machine "+m.Machine] = line
					fmt.Fprintln(progress, line)
				}
			}
		}
		res.Status = run.Status
		switch run.Status {
		case controlplane.RunDone:
			return res, nil
		case controlplane.RunFailed, controlplane.RunRefused:
			return res, fmt.Errorf("the run %s: %s", run.Status, strings.TrimSpace(run.Message))
		}
		if time.Now().After(deadline) {
			return res, fmt.Errorf("the run is still %s after %s; follow it in the Infrastructure app", run.Status, wait)
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// runMachine is what the CLI prints of a run's machine.
type runMachine struct {
	Machine     string `json:"machine"`
	Order       int    `json:"order"`
	Phase       string `json:"phase"`
	Message     string `json:"message"`
	NeedsReboot bool   `json:"needsReboot"`
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// RunCommand is cli infra run: start a script run and follow it.
func RunCommand(use string) *cobra.Command {
	var (
		server, username, script, title, args string
		targets                               []string
		dryRun                                bool
		timeout, wait                         time.Duration
	)
	c := &cobra.Command{
		Use:   use,
		Short: "Run a signed script on hosts and instances through their axiomd, and follow it",
		Long: `Sign in to a running serve as --username (the password read from stdin's
first line, never from the command line), switch to the root tenant, make
an infraRun of --script (a record id, or a built-in's name such as
maintain or steps/nats) on each --target (host.<host record id> or
inst.<instance record id>) with --args (a JSON object written to the
script's arguments file: never a secret) and follow it, printing each
machine's news and the output, until it ends. The run is
also in the Infrastructure app.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if args != "" && !json.Valid([]byte(args)) {
				return fmt.Errorf("--args is not JSON")
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), wait+time.Minute)
			defer cancel()
			lc, err := SignedIn(ctx, server, username)
			if err != nil {
				return err
			}
			defer lc.Close()
			spec := RunSpec{Title: title, Script: script, Targets: targets, DryRun: dryRun, Timeout: timeout}
			if args != "" {
				spec.Args = json.RawMessage(args)
			}
			res, err := StartRun(ctx, lc, spec, wait, os.Stderr)
			out, _ := json.Marshal(res)
			fmt.Println(string(out))
			return err
		},
	}
	f := c.Flags()
	f.StringVar(&server, "server", "http://localhost:8080", "the server")
	f.StringVar(&username, "username", "", "the root tenant's administrator or operator")
	f.StringVar(&script, "script", "", "the script: a record id, or a built-in's name (maintain, steps/nats)")
	f.StringVar(&title, "title", "", "the run's title")
	f.StringArrayVar(&targets, "target", nil, "host.<host record id> or inst.<instance record id> (repeat)")
	f.StringVar(&args, "args", "", "the script's arguments, a JSON object")
	f.BoolVar(&dryRun, "dry-run", false, "a dry run (dryRun in the arguments)")
	f.DurationVar(&timeout, "timeout", 0, "how long the script may run on each target (10m by default)")
	f.DurationVar(&wait, "wait", 70*time.Minute, "how long to follow the run")
	_ = c.MarkFlagRequired("script")
	_ = c.MarkFlagRequired("target")
	return c
}
