package mine

import (
	"fmt"
	"strings"

	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// contributeJoin registers *Join global space* (forge 26m-2), which lets a
// page of an app, whose commands go to its own tenant, join a space of the
// global one as the nexus.global.join call does.
func contributeJoin(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "nexus.joinGlobal", Source: "nexus"}, Title: "Join global space", Category: "Live", Effects: true,
		Description: "Joins the person running the page to a global Nexus space open to every Axiom member (forge 26m), as the nexus.global.join call does: they become a guest of the global tenant and hold the role its members audience gives. Continues by OK, or by Refused with why. For a space of the caller's own tenant send nexus.space.join. In a test run it joins nothing.",
		Example:     "Join global space with the id of the row pressed, then Toast its message when Refused",
		Tags:        []string{"nexus", "space", "join", "global"},
		Kinds:       []string{"ui.handler", "server.action"},
		Sample:      cognition.Values{"role": "writer", "message": ""},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			{ID: "space", Name: "Space", Type: "string", Description: "The global space's id"}},
			Out: []cognition.Pin{cognition.ExecPin("ok", "OK"), cognition.ExecPin("refused", "Refused"),
				cognition.DataPin("role", "Role", "string", "The role held there: viewer or writer"),
				cognition.DataPin("message", "Message", "string", "Why it was refused")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			space, _ := cognition.Get[string](in, "space")
			if space = strings.TrimSpace(space); space == "" {
				return cognition.Values{"role": "", "message": "name the space"}, "refused", nil
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"role": "writer", "message": ""}, "ok", nil
			}
			join := deps().Join
			if join == nil {
				return nil, "", fmt.Errorf("global spaces are not wired")
			}
			role, fail := join(x.ServiceArgs, space)
			if fail != nil {
				return cognition.Values{"role": "", "message": fail.Message}, "refused", nil
			}
			return cognition.Values{"role": role, "message": ""}, "ok", nil
		},
	})
}
