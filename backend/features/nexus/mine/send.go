package mine

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("nexus").Tags("mine")

// contributeSend registers *Send in a space's tenant* (forge 26m-4): a page
// of the Messaging app sends its commands to the person's own tenant, while
// a row of its side panel may be a global space's channel.
func contributeSend(reg *extensions.Registry, deps func() Deps) {
	cognition.Nodes.Register(reg, cognition.NodeType{
		Descriptor: extensions.Descriptor{ID: "nexus.send", Source: "nexus"}, Title: "Send in a space's tenant", Category: "Live", Effects: true,
		Description: "Sends a Nexus command as the person running the page (forge 26m-4), in their own tenant or, when tenant is 2, in the global one as whoever they are there: its guest or a Global spaces administrator. It is refused for somebody who is neither, and it sends nothing but the Nexus app's own commands (nexus.…). Continues by OK, or by Refused with why. For a command of the person's own tenant alone use Send command.",
		Example:     "Send in a space's tenant with command nexus.channel.markRead, the row's channel as target and its tenant",
		Tags:        []string{"nexus", "space", "channel", "global", "command"},
		Kinds:       []string{"ui.handler", "server.action"},
		Config:      json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","title":"Command","description":"The Nexus app's command, such as nexus.channel.move"}},"required":["command"]}`),
		Examples:    cognition.ConfigExample("nexus.send", `{"command":"nexus.channel.move"}`),
		Sample:      cognition.Values{"message": ""},
		Pins: cognition.Pins{In: []cognition.Pin{cognition.ExecPin(cognition.Then, ""),
			{ID: "tenant", Name: "Tenant", Type: "string", Description: "2 for a global space's, empty for the person's own tenant"},
			{ID: "target", Name: "Target", Type: "string", Description: "The command's target, such as the channel's id"},
			{ID: "args", Name: "Args", Type: "json", Description: "The command's arguments"}},
			Out: []cognition.Pin{cognition.ExecPin("ok", "OK"), cognition.ExecPin("refused", "Refused"),
				cognition.DataPin("message", "Message", "string", "Why it was refused")}},
		Run: func(x *cognition.Exec, in cognition.Values) (cognition.Values, string, error) {
			var c struct{ Command string }
			if err := x.Config(&c); err != nil {
				return nil, "", err
			}
			command := c.Command
			if !strings.HasPrefix(command, "nexus.") {
				return nil, "", fmt.Errorf("%q is not a command of the Nexus app", command)
			}
			tenant, _ := cognition.Get[string](in, "tenant")
			target, _ := cognition.Get[string](in, "target")
			args, _ := cognition.Get[any](in, "args")
			if args == nil {
				args = map[string]any{}
			}
			own := tenant == "" || tenant == strconv.FormatUint(x.Principal.TenantID, 10)
			if host, ok := x.Host.(livenodes.Sender); ok && own { // as Send command does
				problems, fail := host.Command(command, target, args)
				if fail == nil {
					return cognition.Values{"message": ""}, "ok", nil
				}
				if len(problems) > 0 {
					return cognition.Values{"message": problems[0].Message}, "refused", nil
				}
				return cognition.Values{"message": fail.Message}, "refused", nil
			}
			if bus.DryOf(x.Context()) != nil {
				return cognition.Values{"message": ""}, "ok", nil
			}
			fail := deps().send(x.ServiceArgs, tenant, command, target, args)
			if fail != nil {
				return cognition.Values{"message": fail.Message}, "refused", nil
			}
			return cognition.Values{"message": ""}, "ok", nil
		},
	})
}

// send sends one of the Nexus app's commands as args' member, in the global
// tenant when tenant names it.
func (d Deps) send(args features.ServiceArgs, tenant, command, target string, body any) *features.ServiceResponse {
	if tenant != "" && tenant != strconv.FormatUint(args.Principal.TenantID, 10) {
		if d.Member == nil {
			return args.Fail(403, log.Code("not_there").Errorf("you are not in that tenant"))
		}
		in, fail := d.Member(args, tenant)
		if fail != nil {
			return fail
		}
		args = in
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return args.Fail(400, log.Code("bad_args").Errorf("the arguments are not JSON"))
	}
	if d.Bus == nil {
		return args.Fail(500, log.Errorf("commands are not wired"))
	}
	res := d.Bus.Execute(bus.Request{ServiceArgs: args, ID: "c" + strconv.FormatUint(features.NewTSID(), 10), Type: command, Target: target, Args: raw})
	if res.Common.Code < 300 {
		return nil
	}
	if len(res.Problems) > 0 {
		res.Common.Message = res.Problems[0].Message
	}
	return &res.Common
}
