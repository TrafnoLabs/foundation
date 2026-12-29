package bus

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/nats-io/nats.go"
)

// Commands as they are decided (forge 72b-2). A sandboxed run's are not
// counted: nothing of theirs happened.
var (
	commands = metrics.Operation("axiom_command", "Commands decided", "command")
	retries  = metrics.Counter("axiom_command_retries_total", "Commands decided again because someone else changed the same thing meanwhile.", "command")
	lockWait = metrics.Histogram("axiom_command_lock_seconds", "How long commands waited for others on the same target in this process.")
)

// commandLabel is a command's name as a label: an app's draft's are one,
// since authors name them as they go.
func commandLabel(typ string) string {
	if strings.HasPrefix(typ, "draft.") {
		return "draft"
	}
	return typ
}

// commitOutcome is how a commit ended, for its step.
func commitOutcome(conflict bool, err error) string {
	switch {
	case conflict:
		return "conflict"
	case err != nil:
		return "failed"
	}
	return "ok"
}

// traced names on an event's message the request it is part of (forge
// 72e-1) and the workspace it was asked for in (forge 16e-4), for what
// follows it.
func traced(ctx context.Context, in features.WorkspaceRef, m *nats.Msg) {
	if in.ID != "" {
		m.Header.Set(live.HeaderWorkspace, in.String())
	}
	if t := logging.TraceFrom(ctx); t != "" {
		m.Header.Set(live.HeaderTrace, t)
		if s := metrics.StepOf(ctx); s != "" {
			m.Header.Set(live.HeaderStep, s)
		}
	}
}

func measure(start time.Time, r Request, typ string, res Result) string {
	outcome := "ok"
	switch code := int(res.Common.Code); {
	case res.Common.ErrorCode == "unknown_command":
		typ, outcome = "other", "unknown"
	case len(res.Problems) > 0:
		outcome = "rejected"
	case code == http.StatusConflict:
		outcome = "conflict"
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		outcome = "denied"
	case code >= 500:
		outcome = "failed"
	case code >= 400:
		outcome = "rejected"
	case res.Duplicate:
		outcome = "duplicate"
	}
	commands.Done(start, r.Principal.TenantID, outcome, commandLabel(typ))
	return outcome
}
