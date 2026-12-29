package alerts

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
)

// maxDetail is how much of a log record's message an alert keeps.
const maxDetail = 300

// detail is what the log says in the records that broke a log rule: the
// commonest message among them. A code or a part's name tells a person
// nothing by itself (forge 099-043). "" when it cannot be told, which never
// keeps an alert from opening.
func (e *Engine) detail(ctx context.Context, r Rule, labels map[string]string, at time.Time) string {
	if r.Kind != "log" || e.Deps.Logs == nil || !e.Deps.Logs().Configured() {
		return ""
	}
	// It counts everywhere, and quotes nothing of a person's own tenant
	own, err := authz.AllOwnTenants(ctx)
	if err != nil {
		return ""
	}
	got, err := e.Deps.Logs().Logs(ctx, detailQuery(r.Expr, labels, logsservice.Without(own)), at)
	if err != nil {
		log.Debug(ctx, "what the log says about %s is not known: %v", r.Title, err)
		return ""
	}
	if len(got) == 0 {
		return ""
	}
	return cut(strings.Join(strings.Fields(got[0].Labels["_msg"]), " "), maxDetail)
}

// detailQuery asks for the commonest message of the records a log rule
// counted for one thing: the rule's own filter, narrowed to its labels.
func detailQuery(expr string, labels map[string]string, but string) string {
	var b strings.Builder
	b.WriteString("(" + strings.TrimSpace(expr[:filterEnd(expr)]) + ")")
	names := make([]string, 0, len(labels))
	for k := range labels {
		if k != "__name__" {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	for _, k := range names {
		b.WriteString(" " + strconv.Quote(k) + ":=" + strconv.Quote(labels[k]))
	}
	if but != "" {
		b.WriteString(" " + but)
	}
	return b.String() + " | stats by (_msg) count() n | sort by (n desc) | limit 1"
}

// filterEnd is where a LogsQL query's first pipe is, leaving out those
// inside parentheses and quotes.
func filterEnd(expr string) int {
	depth, quote := 0, byte(0)
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case quote != 0:
			if c == '\\' && quote != '`' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == '|' && depth == 0:
			return i
		}
	}
	return len(expr)
}

func cut(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
}
