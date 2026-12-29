package changes

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// CommandsArgs are change.commands'.
type CommandsArgs struct {
	Command string `json:"command,omitempty"` // describe this one in full
	Search  string `json:"search,omitempty"`  // only those whose id, title or description has this text
}

// CommandInfo is a command a preview takes.
type CommandInfo struct {
	Command     string            `json:"command"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Changes     string            `json:"changes,omitempty"` // definitions, records or an app's own data: one preview is one of them
	Args        json.RawMessage   `json:"args,omitempty"`
	Examples    []json.RawMessage `json:"examples,omitempty"`
}

func previewable(c live.Command) bool { return !c.Internal && !c.NoTool && c.Seal == nil }

// Commands lists the commands a preview takes in the caller's tenant, the
// installed apps' among them, or describes one in full. Whether the
// caller may send one is decided when it is previewed.
func Commands(args features.ServiceArgs, deps Deps, a CommandsArgs) ([]CommandInfo, *features.ServiceResponse) {
	info := func(id string, c live.Command) CommandInfo {
		return CommandInfo{Command: id, Title: c.Title, Description: c.Description, Changes: deps.areaName(c.Area)}
	}
	if a.Command != "" {
		c, ok := deps.Bus.CommandFor(args, a.Command)
		if !ok || !previewable(c) {
			return nil, args.Fail(http.StatusNotFound, log.Code("unknown_command").Errorf("there is no command %q to preview in this tenant", a.Command))
		}
		x := info(a.Command, c)
		x.Args, x.Examples = c.Args, c.Examples
		return []CommandInfo{x}, nil
	}
	out := []CommandInfo{}
	add := func(id string, c live.Command) {
		x := info(id, c)
		if a.Search != "" && !strings.Contains(strings.ToLower(id+" "+x.Title+" "+x.Description), strings.ToLower(a.Search)) {
			return
		}
		x.Description = first(x.Description)
		out = append(out, x)
	}
	for _, c := range live.Commands.All(deps.Reg) {
		if previewable(c) && authz.HasApp(args.Principal.TenantID, authz.AppOf(deps.Reg, c.Action)) {
			add(c.ID, c)
		}
	}
	d := describer{args: args, deps: deps}
	for _, in := range d.installed() {
		for _, mc := range in.Version.Manifest.Commands {
			id := in.App + "." + mc.Type
			if c, ok := deps.Bus.CommandFor(args, id); ok && previewable(c) {
				add(id, c)
			}
		}
	}
	slices.SortFunc(out, func(a, b CommandInfo) int { return cmp.Compare(a.Command, b.Command) })
	return out, nil
}

// first is a description's first sentence.
func first(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i+1]
	}
	return oneLine(s, 160)
}
