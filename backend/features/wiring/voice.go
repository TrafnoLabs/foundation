package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/voice"
	"github.com/SgtFlame/foundation/backend/features/voice/twilio"
	"github.com/SgtFlame/foundation/backend/features/voice/voicetest"
)

// voiceEnv is the env the voice feature was contributed with, read by its
// in-process types when a call comes.
var voiceEnv *Env

// Phone calls (forge 63c-1): voice.calls@1, the contract for phone
// carriers, the Telephony test server with its control call, and Twilio
// (voice.twilio, forge 63c-4).
func init() {
	Register(Feature{
		Name: "voice",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			voiceEnv = env
			voice.Contribute(reg)
			voicetest.Contribute(reg)
			twilio.Contribute(reg)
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
			o.Types = append(o.Types, voicetest.Type(), twilio.Type())
			o.Contracts = append(o.Contracts, voice.Contract(), voicetest.ControlContract())
			o.Impls = append(o.Impls, voicetest.Default.Impl(files), twilio.Impl(twilio.Options{}, files))
		},
	})
}
