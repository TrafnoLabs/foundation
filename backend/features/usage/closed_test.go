package usage

import (
	"context"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
)

type noImages struct{ t *testing.T }

func (n noImages) GenerateImages(context.Context, providers.ImageInput) (providers.ImageOutput, error) {
	n.t.Error("the provider was called")
	return providers.ImageOutput{}, nil
}

// forge 81c-1: a run that read something closed to AI asks for no picture
// of it.
func TestNoPictureOfWhatIsClosed(t *testing.T) {
	ctx, _ := dataclass.With(t.Context())
	dataclass.Note(ctx, dataclass.Closed)
	if _, err := ImageProvider(noImages{t}, "x", nil).GenerateImages(ctx, providers.ImageInput{Prompt: "a harbour burning"}); err == nil {
		t.Error("it was drawn")
	}
}
