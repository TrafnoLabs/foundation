package impl

import (
	"net/http"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

// Embed embeds args.Texts, splitting them into as many provider calls as the
// batch size needs.
func (s *service) Embed(args embedservice.EmbedArgs) embedservice.EmbedResponse {
	if s.provider == nil {
		return embedFail(args, providers.ErrNotConfigured.Code, providers.Wrap(providers.ErrNotConfigured))
	}
	switch args.Purpose {
	case "":
		args.Purpose = embedservice.PurposeDocument
	case embedservice.PurposeDocument, embedservice.PurposeQuery:
	default:
		return embedFail(args, http.StatusBadRequest, log.Code("unknown_purpose").Errorf("unknown purpose %s", args.Purpose))
	}
	if len(args.Texts) == 0 {
		return embedFail(args, http.StatusBadRequest, log.Code("no_texts").New("no texts to embed"))
	}
	for _, text := range args.Texts {
		if strings.TrimSpace(text) == "" {
			return embedFail(args, http.StatusBadRequest, log.Code("empty_text").New("cannot embed an empty text"))
		}
	}
	ctx := args.CallContext()

	info := s.provider.EmbedModel()
	model := args.Model
	if model == "" {
		model = info.Model
	}
	provider := info.Provider
	if provider == "" {
		provider = s.providerName
	}
	if failed := s.checkModel(&args, provider, model); failed != nil {
		return embedservice.EmbedResponse{Common: *failed}
	}
	ctx = args.CallContext() // with the classes the check added
	resp := embedservice.EmbedResponse{Model: model, Vectors: make([][]float32, 0, len(args.Texts))}
	n := s.batch()
	for start := 0; start < len(args.Texts); start += n {
		texts := args.Texts[start:min(start+n, len(args.Texts))]
		out, err := s.provider.Embed(ctx, embedservice.EmbedInput{Provider: provider, Model: model, Texts: texts, Purpose: args.Purpose, Title: args.Title})
		if err != nil {
			return embedFail(args, providers.Code(err), providers.Wrap(err))
		}
		if len(out.Vectors) != len(texts) {
			return embedFail(args, http.StatusBadGateway, log.Code("provider_failed").Public("the AI provider returned the wrong number of embeddings").Errorf("provider returned %d embeddings for %d texts", len(out.Vectors), len(texts)))
		}
		resp.Vectors = append(resp.Vectors, out.Vectors...)
		resp.Usage.InputTokens += out.Usage.InputTokens
	}
	resp.Dimensions = len(resp.Vectors[0])
	resp.Common = features.OK()
	return resp
}

func embedFail(args embedservice.EmbedArgs, code uint16, err error) embedservice.EmbedResponse {
	return embedservice.EmbedResponse{Common: *args.Fail(code, err)}
}

// checkModel applies the model policy to an embedding call (forge 64f-2):
// the texts' data classes (the caller's Meta and run) must be allowed to
// reach the embedding model, else the call is refused with 403
// model_not_allowed. There is no fallback: another model's vectors would
// not match the index's.
func (s *service) checkModel(args *embedservice.EmbedArgs, provider, model string) *features.ServiceResponse {
	args.Meta.Classes |= dataclass.Held(args.Context())
	if closed := aisettings.ClosedToAI(model, args.Meta.Classes); closed != nil {
		return args.Fail(http.StatusForbidden, log.Code("model_not_allowed").
			With("model", closed.Model, "class", closed.Class).Public(closed.Public()).New(closed.Error()))
	}
	if s.config == nil {
		return nil
	}
	policy, err := aisettings.ReadPolicy(s.config, args.ServiceArgs)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if !policy.Restricts() {
		return nil
	}
	models, err := config.Read[aisettings.Models](s.config, args.ServiceArgs, aisettings.ModelsID)
	if err != nil {
		return args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	if provider == "" {
		provider = aisettings.ProviderGemini
	}
	entry, ok := models.Find(provider, model)
	if !ok {
		entry = aisettings.Model{Provider: provider, Model: model, Kind: "embed"}
	}
	if refused := policy.Check(entry, args.Meta.Classes); refused != nil {
		return args.Fail(http.StatusForbidden, log.Code("model_not_allowed").
			With("model", refused.Model, "class", refused.Class, "classes", args.Meta.Classes.String()).
			Public(refused.Error()+".").New(refused.Error()))
	}
	return nil
}
