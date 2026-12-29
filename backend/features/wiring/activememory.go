package wiring

import (
	"errors"

	foundation "github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/workspace"
)

// Which memory a workspace's AI may use (forge 16e): the workspace says what
// is switched off, and the Chronicle service what that covers.
func init() {
	Register(Feature{
		Name: "activememory",
		Contribute: func(_ *extensions.Registry, env *Env) error {
			if env != nil {
				chronicle.SetSwitched(func(args foundation.ServiceArgs) (map[uint64]bool, error) { return switchedOff(env, args) })
				chronicle.SetSaid(&chronicle.Said{
					Of: func(args foundation.ServiceArgs) (chronicle.Switches, error) { return said(env, args) },
					Off: func(args foundation.ServiceArgs, s chronicle.Switches) (map[uint64]bool, error) {
						return offBy(env, args, s)
					},
				})
				chronicle.SetWatchSwitches(func(args foundation.ServiceArgs, changed func()) error {
					projections := env.Connections().Projections
					if projections == nil {
						return nil
					}
					return workspace.WatchSwitches(args.Context(), projections, args.Principal.TenantID, args.Meta.Workspace, changed)
				})
			}
			return nil
		},
	})
}

func said(env *Env, args foundation.ServiceArgs) (chronicle.Switches, error) {
	projections := env.Connections().Projections
	if projections == nil {
		return chronicle.Switches{}, errors.New("the workspaces cannot be read yet")
	}
	return workspace.SwitchesOf(args.Context(), projections, args.Principal.TenantID, args.Meta.Workspace)
}

func switchedOff(env *Env, args foundation.ServiceArgs) (map[uint64]bool, error) {
	switches, err := said(env, args)
	if err != nil || switches.AllOn() {
		return nil, err
	}
	return offBy(env, args, switches)
}

func offBy(env *Env, args foundation.ServiceArgs, switches chronicle.Switches) (map[uint64]bool, error) {
	if env.Chronicle == nil {
		return nil, errors.New("the Chronicles cannot be read yet")
	}
	tenant := args.Principal.TenantID
	resp := env.Chronicle().MemoryOff(chronicleservice.MemoryOffArgs{Switches: switches,
		ServiceArgs: foundation.ServiceArgs{Ctx: args.Context(), Principal: foundation.ServicePrincipalFor(tenant, "chronicle"), Meta: args.Meta}})
	if resp.Common.Code >= 300 {
		return nil, errors.New("what is switched off in this workspace cannot be read now")
	}
	off := make(map[uint64]bool, len(resp.Entries))
	for _, id := range resp.Entries {
		off[id] = true
	}
	return off, nil
}
