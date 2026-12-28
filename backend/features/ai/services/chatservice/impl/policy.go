package impl

import (
	"net/http"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// checkModel applies the model policy and the model's limits to a call
// whose model is resolved (forge 64f-2): the call holds the data classes
// its run has read; a model the policy keeps them from refuses the call
// with 403 model_not_allowed, unless the refusing rule's fallback is
// allowed, where the call goes instead (and says so in Meta.Fallback).
// A model that cannot call tools, look at pictures or follow a JSON Schema
// refuses a call needing them before it is sent.
func (s *service) checkModel(args *chatservice.CompleteArgs, in *chatservice.ChatInput) *features.ServiceResponse {
	args.Meta.Classes |= dataclass.Held(args.Context())
	if closed := aisettings.ClosedToAI(in.Model, args.Meta.Classes); closed != nil {
		return args.Fail(http.StatusForbidden, log.Code("model_not_allowed").
			With("model", closed.Model, "class", closed.Class).Public(closed.Public()).New(closed.Error()))
	}
	if err := chatservice.CheckImages(in.Messages); err != nil {
		return args.Fail(http.StatusBadRequest, log.Code("bad_image").Wrap(err))
	}
	google := func() *features.ServiceResponse {
		if !in.GoogleSearch || aisettings.Googles(in.Provider, in.Model) {
			return nil
		}
		return args.Fail(http.StatusBadRequest, log.Code("model_lacks_google").With("model", in.Model).
			Errorf("answers from Google need a Gemini 3 model or later, and %s is not one: choose a level that uses one, or turn Google answers off", in.Model))
	}
	if s.config == nil {
		return google()
	}
	policy, err := aisettings.ReadPolicy(s.config, args.ServiceArgs)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	models, err := config.Read[aisettings.Models](s.config, args.ServiceArgs, aisettings.ModelsID)
	if err != nil {
		if !policy.Restricts() {
			return google() // no catalog to read limits from, and nothing to enforce
		}
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	provider := in.Provider
	if provider == "" {
		provider = aisettings.ProviderGemini
	}
	model, _ := models.Find(provider, in.Model)
	if model.ID == "" {
		model = aisettings.Model{Provider: provider, Model: in.Model, Kind: "chat"}
	}
	if policy.Restricts() {
		to, fellBack, refused := policy.Decide(models, model, args.Meta.Classes)
		if refused != nil {
			return args.Fail(http.StatusForbidden, log.Code("model_not_allowed").
				With("model", refused.Model, "class", refused.Class, "classes", args.Meta.Classes.String()).
				Public(refused.Error()+".").New(refused.Error()))
		}
		if fellBack {
			args.Meta.Fallback = model.ID + " (" + string(args.Meta.Classes.Highest()) + ")"
			if model.ID == "" {
				args.Meta.Fallback = in.Model + " (" + string(args.Meta.Classes.Highest()) + ")"
			}
			log.With("from", in.Model, "to", to.Model, "classes", args.Meta.Classes.String(), "feature", args.Meta.Feature).
				Info(args.Context(), "the model policy moved a %s call from %s to %s", args.Meta.Feature, in.Model, to.Model)
			in.Model, in.Provider, model = to.Model, to.Provider, to
		}
	}
	if failed := google(); failed != nil {
		return failed
	}
	switch {
	case model.NoTools && len(in.Tools) > 0:
		return args.Fail(http.StatusBadRequest, log.Code("model_lacks_tools").With("model", model.ID).
			Errorf("%s cannot call tools: choose another model for this step", model.Title+orID(model)))
	case model.NoImages && chatservice.HasImages(in.Messages):
		return args.Fail(http.StatusBadRequest, log.Code("model_lacks_images").With("model", model.ID).
			Errorf("%s cannot look at pictures: choose another model for this step", model.Title+orID(model)))
	case model.NoJSONSchema && len(in.JSONSchema) > 0:
		return args.Fail(http.StatusBadRequest, log.Code("model_lacks_json").With("model", model.ID).
			Errorf("%s cannot answer in a JSON Schema: choose another model for this step", model.Title+orID(model)))
	}
	return nil
}

// orID is the model's catalog ID in parentheses when it has a title, else
// its ID alone.
func orID(m aisettings.Model) string {
	if m.Title == "" {
		return m.ID
	}
	return " (" + m.ID + ")"
}
