package files

import (
	"fmt"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// TakeBackID is the node by which an author takes a shared book back where
// it is shared (forge 81n-3): it needs nothing of the writing app, which
// their tenant may no longer have.
const TakeBackID = "nexus.takeBackBook"

// ContributeNodes registers the nodes over messages' books.
func ContributeNodes(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: TakeBackID, Source: "nexus"}, Title: "Take back shared book", Category: "Messaging", Effects: true,
		Description: "Takes back a book the run's person shared in a channel (forge 81n-3), for good: the copy there is deleted at once and nobody can read it any more. Somebody else's book is refused. It works whether or not their own tenant still has the writing app. Continues by OK, or by Refused with why.",
		Example:     "Take back shared book with the nexusBook's id, after Take it back is confirmed on its card",
		Tags:        []string{"book", "share", "channel", "messaging", "author", "delete"},
		Kinds:       []string{"ui.handler"},
		Sample:      cognition.Values{"message": ""},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			{ID: "book", Name: "Book", Type: "string", Description: "The shared book (nexusBook), by id, in the page's tenant"}},
			Out: []cognition.Pin{cognition.ExecPin("ok", "OK"), cognition.ExecPin("refused", "Refused"),
				cognition.DataPin("message", "Message", "string", "Why it was refused")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			id, _ := cognition.Get[string](in, "book")
			p := x.Principal
			refused := func(why string) (cognition.Values, string, error) {
				return cognition.Values{"message": why}, "refused", nil
			}
			if p.Kind != features.PrincipalUser || id == "" {
				return refused("a book is taken back by its author")
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"message": ""}, "ok", nil
			}
			if err := deps().TakeBack(x.Context(), p.TenantID, id, fmt.Sprint(p.UserID)); err != nil {
				return refused(err.Error())
			}
			return cognition.Values{"message": ""}, "ok", nil
		},
	})
}
