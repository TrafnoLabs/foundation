package controlplane

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// The infra.shellcheck query (forge 23e-4b): an infraScript record's
// content checked by shellcheck, again whenever it changes, for the script
// editor's markers. shellcheck runs as a child process with the script on
// stdin and a time limit; where it is not installed the answer says so
// (available false) and the editor shows no markers.

// Finding is one shellcheck comment, lines and columns from 1, as doc.code's
// markers take them.
type Finding struct {
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	EndLine   int    `json:"endLine"`
	EndColumn int    `json:"endColumn"`
	Severity  string `json:"severity"` // error, warning, info or hint
	Message   string `json:"message"`
	Code      string `json:"code"` // SC2086
}

// ShellcheckResult is the query's value.
type ShellcheckResult struct {
	Available bool      `json:"available"`
	Findings  []Finding `json:"findings"`
	Error     string    `json:"error,omitempty"`
}

// shellcheckLimit bounds one check; shellcheckWait is how long the text
// must stay still before it is checked again while someone types.
var (
	shellcheckLimit = 10 * time.Second
	shellcheckWait  = 600 * time.Millisecond
	// ShellcheckPath is the program run; tests point it elsewhere
	ShellcheckPath = "shellcheck"
)

// maxShellcheckOutput bounds what a check may print.
const maxShellcheckOutput = 4 << 20

// ContributeShellcheck registers the infra.shellcheck query.
func ContributeShellcheck(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: "infra.shellcheck", Source: "controlplane"}, Title: "A script's shellcheck findings",
		Description: "shellcheck's findings on an infraScript record's content (bash; sourced files not followed): {available, findings: [{line, column, endLine, endColumn, severity (error, warning, info, hint), message, code (SC2086)}], error?}, checked again a moment after the content changes. available is false where shellcheck is not installed. Root tenant only.",
		Params:      json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"The infraScript record's id"}},"required":["id"]}`),
		Examples:    []json.RawMessage{json.RawMessage(`{"id":"builtin_maintain"}`)},
		Action:      "infra.read", // on the principal's tenant, which the infra type pins to the root tenant
		Model:       live.ModelMay,
		Run:         runShellcheck,
	})
}

func runShellcheck(f live.Feed) error {
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(f.Params(), &p)
	if !live.ValidToken(p.ID) {
		return log.Code("script_not_found").Errorf("%q is not a script", p.ID)
	}
	args := f.Args()
	entries, err := f.Store().Watch(f.Context(), args.Principal.TenantID, "records.record", EntityScript+"."+p.ID)
	if err != nil {
		return err
	}
	var (
		content string
		checked *string // the content last checked
		pos     live.Position
		started bool
		timer   <-chan time.Time
	)
	send := func() {
		if checked != nil && *checked == content {
			return
		}
		c := content
		checked = &c
		r := Shellcheck(f.Context(), c)
		if started {
			raw, _ := json.Marshal(r)
			f.Change(live.Delta{Op: "replace", Value: raw}, pos)
		} else {
			started = true
			f.Snapshot(r, pos)
		}
	}
	for {
		select {
		case <-f.Context().Done():
			return nil
		case <-timer:
			timer = nil
			send()
		case e, ok := <-entries:
			if !ok {
				return nil
			}
			if e == nil { // the snapshot's end: check at once
				send()
				continue
			}
			pos = pos.Merge(e.Value.Position())
			content = ""
			if !e.Deleted {
				var rec struct {
					Content string `json:"content"`
				}
				_ = json.Unmarshal(e.Value.Value, &rec)
				content = rec.Content
			}
			if started {
				timer = time.After(shellcheckWait)
			}
		}
	}
}

// Shellcheck checks a bash script with shellcheck in a child process.
func Shellcheck(ctx context.Context, script string) ShellcheckResult {
	path, err := exec.LookPath(ShellcheckPath)
	if err != nil {
		return ShellcheckResult{Findings: []Finding{}}
	}
	ctx, cancel := context.WithTimeout(ctx, shellcheckLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--format=json1", "--shell=bash", "--exclude=SC1091", "-")
	cmd.Stdin = strings.NewReader(script)
	var out, errOut limitedBuffer
	out.max, errOut.max = maxShellcheckOutput, 64<<10
	cmd.Stdout, cmd.Stderr = &out, &errOut
	runErr := cmd.Run() // exit 1 means findings
	r := ShellcheckResult{Available: true, Findings: []Finding{}}
	var parsed struct {
		Comments []struct {
			Line      int    `json:"line"`
			EndLine   int    `json:"endLine"`
			Column    int    `json:"column"`
			EndColumn int    `json:"endColumn"`
			Level     string `json:"level"`
			Code      int    `json:"code"`
			Message   string `json:"message"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		switch {
		case ctx.Err() != nil:
			r.Error = "shellcheck took too long"
		case runErr != nil:
			r.Error = "shellcheck failed: " + strings.TrimSpace(firstLine(errOut.String()))
		default:
			r.Error = "shellcheck's answer could not be read"
		}
		return r
	}
	for _, c := range parsed.Comments {
		r.Findings = append(r.Findings, Finding{
			Line: c.Line, Column: c.Column, EndLine: c.EndLine, EndColumn: c.EndColumn,
			Severity: shellcheckSeverity(c.Level), Message: c.Message, Code: fmt.Sprintf("SC%d", c.Code),
		})
	}
	return r
}

func shellcheckSeverity(level string) string {
	switch level {
	case "error", "warning", "info":
		return level
	default: // style
		return "hint"
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// limitedBuffer keeps at most max bytes and drops the rest.
type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}
