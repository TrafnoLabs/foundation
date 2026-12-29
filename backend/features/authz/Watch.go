package authz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
)

// accessSettle is how long a change of grants waits for others before the
// watched principals are compared: one gesture writes several grants, and
// a change is heard both here and through NATS.
const accessSettle = 100 * time.Millisecond

// accessWatch is what a watched principal could do when last looked at,
// and who is told when that changes.
type accessWatch struct {
	print string
	told  map[chan struct{}]struct{}
}

// WatchAccess is signalled whenever what p may do changes, its own grants,
// its groups' or a role it holds, until ctx ends (forge 88f). A change for
// others signals nothing. It is nil, and so never signalled, for a
// principal whose access does not change and before a policy is installed.
func WatchAccess(ctx context.Context, p features.Principal) <-chan struct{} {
	pol := installed.Load()
	if pol == nil {
		return nil
	}
	return pol.WatchAccess(ctx, p)
}

// WatchAccess is the package's WatchAccess against this policy.
func (pol *Policy) WatchAccess(ctx context.Context, p features.Principal) <-chan struct{} {
	switch p.Kind {
	case features.PrincipalUser, features.PrincipalAgent, features.PrincipalApp:
	default:
		return nil
	}
	told := make(chan struct{}, 1)
	// Watched first and read after, so no change between is missed
	pol.mu.Lock()
	w := pol.watches[p]
	if w == nil {
		w = &accessWatch{told: map[chan struct{}]struct{}{}}
		if pol.watches == nil {
			pol.watches = map[features.Principal]*accessWatch{}
		}
		pol.watches[p] = w
	}
	w.told[told] = struct{}{}
	known := w.print != ""
	pol.mu.Unlock()
	if !known {
		if print, err := pol.accessPrint(p); err == nil {
			pol.mu.Lock()
			if w.print == "" {
				w.print = print
			}
			pol.mu.Unlock()
		}
	}
	context.AfterFunc(ctx, func() {
		pol.mu.Lock()
		defer pol.mu.Unlock()
		delete(w.told, told)
		if len(w.told) == 0 && pol.watches[p] == w {
			delete(pol.watches, p)
		}
	})
	return told
}

// compareSoon compares the watched principals once changes settle. The
// caller holds pol.mu.
func (pol *Policy) compareSoon() {
	if pol.comparing || len(pol.watches) == 0 {
		return
	}
	pol.comparing = true
	time.AfterFunc(accessSettle, pol.compare)
}

func (pol *Policy) compare() {
	pol.mu.Lock()
	pol.comparing = false // a change from here on compares again
	who := make([]features.Principal, 0, len(pol.watches))
	for p := range pol.watches {
		who = append(who, p)
	}
	pol.mu.Unlock()
	for _, p := range who {
		print, err := pol.accessPrint(p)
		if err != nil {
			log.Warn(context.Background(), "authz: cannot tell whether someone's access changed: %v", err)
			continue
		}
		pol.mu.Lock()
		if w := pol.watches[p]; w != nil && w.print != print {
			first := w.print == ""
			w.print = print
			if !first {
				for told := range w.told {
					select {
					case told <- struct{}{}:
					default:
					}
				}
			}
		}
		pol.mu.Unlock()
	}
}

// accessPrint is everything a principal's access comes from, as text to
// compare: its grants with their roles, its groups, and what it lacks for
// want of an app or a seat.
func (pol *Policy) accessPrint(p features.Principal) (string, error) {
	roles, err := pol.Roles()
	if err != nil {
		return "", err
	}
	grants, err := pol.grantsFor(p, roles)
	if err != nil {
		return "", err
	}
	if p.Kind == features.PrincipalUser {
		groups, err := pol.groupsOf(p.UserID)
		if err != nil {
			return "", err
		}
		grants = append(slices.Clip(grants), groups...)
	}
	type part struct {
		Resource           string
		Group, GroupRoleID uint64
		Expires            *time.Time
		Role               Role
	}
	parts := make([]string, 0, len(grants)+3)
	closed, err := pol.closedTo(context.Background(), grants)
	if err != nil {
		return "", err
	}
	parts = append(parts, "closed "+strings.Join(closed, " "))
	parts = append(parts, strings.Join(pol.missingTypes(p.TenantID), " "), "seats "+strings.Join(pol.lacking(p), " "))
	for _, g := range grants {
		raw, err := json.Marshal(part{Resource: g.Resource, Group: g.GroupID, GroupRoleID: g.GroupRoleID, Expires: g.ExpiresAt, Role: roles[g.RoleID]})
		if err != nil {
			return "", err
		}
		parts = append(parts, string(raw))
	}
	slices.Sort(parts) // the order of grants means nothing
	raw, err := json.Marshal(parts)
	return string(raw), err
}
