package ui

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
)

// Inspecting (forge 97c-1): while a person changes an app, their session
// says of each node where it came from, so that a click in the browser can
// be led to the requirement the thing serves. Ordinary sessions send none
// of it. Whether a person may ask is the service's to decide (app.write on
// the page's app).
//
// A node's Src is then one place or several, innermost first, separated by
// spaces: <prefab>@<version>:<key path in its template>, without a version
// for a draft. A node that is a prefab's root has that place and the one
// its instance was put at; an app's page adds page:<route>, its route as
// the manifest has it.

// PagePlace is the prefix of the place that names an app's page.
const PagePlace = "page:"

// placeSep separates the places of one node; no id, key or route holds it.
const placeSep = " "

// Inspecting reports whether the session is asked where its nodes came from.
func (r *Render) Inspecting() bool { return r.s.inspect }

// place joins a node's own places and the one it was put at.
func place(own, put string) string {
	return strings.TrimSpace(own + placeSep + put)
}

// templateOf is the prefix of a template's places.
func templateOf(prefab string, version int, draft bool) string {
	if draft || version == 0 {
		return prefab + ":"
	}
	return fmt.Sprintf("%s@%d:", prefab, version)
}

// Inspect begins or ends inspecting and sends the whole tree, with each
// node's places or without them. It is refused where the opener may not.
func (s *Session) Inspect(args features.ServiceArgs, on bool) *features.ServiceResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if on && !s.o.MayInspect {
		return args.Fail(http.StatusForbidden, Log.Code("may_not_inspect").New("you may not change this app"))
	}
	if s.inspect == on {
		return nil
	}
	s.inspect = on
	for name, q := range s.queries {
		if strings.HasPrefix(name, definitionQuery) {
			q.def = nil // read again, with its places or without
		}
	}
	// What was waiting to be sent is in the tree
	s.rebind()
	s.fresh, s.changed = nil, nil
	s.tree = s.renderRoot()
	s.rev++
	s.sendTree(false)
	s.save()
	s.settle()
	return nil
}
