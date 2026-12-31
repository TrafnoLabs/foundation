package wiring

import (
	"github.com/SgtFlame/foundation/backend/features/ai/transcripts"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// transcriptsEnv is the env the feature was contributed with, read by its
// in-process type when a call comes.
var transcriptsEnv *Env

// Transcripts (forge 63c-5b): speech.transcribe@1, the speech.gemini type over
// the Gemini API with chat's key selection, and the Transcribe audio node.
func init() {
	Register(Feature{
		Name: "transcripts",
		Contribute: func(reg *extensions.Registry, env *Env) error {
			transcriptsEnv = env
			transcripts.Contribute(reg)
			transcripts.ContributeNodes(reg, func() connectors.Deps { return env.Connectors() })
			return nil
		},
		Adapter: func(o *adapter.Options) {
			o.Types = append(o.Types, transcripts.Type())
			o.Contracts = append(o.Contracts, transcripts.Contract())
			o.Impls = append(o.Impls, transcripts.Impl(func() transcripts.Deps {
				d := transcripts.Deps{Listener: transcriptsEnv.SoundListener(), Files: transcriptsEnv.RecordFiles()}
				if transcriptsEnv != nil {
					d.Config = transcriptsEnv.Config
				}
				return d
			}))
		},
	})
}
