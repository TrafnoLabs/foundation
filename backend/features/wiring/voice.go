package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/voice"
	"github.com/SgtFlame/foundation/backend/features/voice/voicetest"
)

// voiceEnv is the env the voice feature was contributed with, read by its
// in-process types when a call comes.
var voiceEnv *Env

// Phone calls (forge 63c-1): voice.calls@1, the contract for phone
// carriers, and the Telephony test server with its control call.
func init() {
	Register(Feature{
		Name: "voice",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			voiceEnv = env
			voice.Contribute(reg)
			voicetest.Contribute(reg)
			voicetest.ContributeLive(reg, func() connections.Deps { return env.Connections() }) // voicetest.call, for forge voicetest
			return nil
		},
		Adapter: func(o *adapter.Options) {
			files := func() recordsfiles.Files {
				if voiceEnv == nil {
					return nil
				}
				return voiceEnv.RecordFiles()
			}
			o.Types = append(o.Types, voicetest.Type())
			o.Contracts = append(o.Contracts, voice.Contract(), voicetest.ControlContract())
			o.Impls = append(o.Impls, voicetest.Default.Impl(files))
		},
	})
}
