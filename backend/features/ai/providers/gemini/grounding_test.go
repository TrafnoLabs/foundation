package gemini

import (
	"slices"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	"google.golang.org/genai"
)

// Google's metadata becomes sources named once, marks after the words they
// are about, and the suggestions as they came.
func TestGrounding(t *testing.T) {
	const reply = "Città is a city. It rained."
	var out chatservice.ChatOutput
	ground(&out, &genai.GroundingMetadata{})
	if out.Grounding != nil {
		t.Fatal("a reply that searched nothing is grounded")
	}
	ground(&out, &genai.GroundingMetadata{
		WebSearchQueries: []string{"citta", " ", "rain"},
		SearchEntryPoint: &genai.SearchEntryPoint{RenderedContent: "<style>a{}</style><a>citta</a>"},
		GroundingChunks: []*genai.GroundingChunk{
			{Web: &genai.GroundingChunkWeb{URI: "https://a.example/", Title: "a.example"}}, {},
			{Web: &genai.GroundingChunkWeb{URI: "https://b.example/"}}, {Web: &genai.GroundingChunkWeb{URI: "https://a.example/", Title: "again"}},
		},
		GroundingSupports: []*genai.GroundingSupport{
			{Segment: &genai.Segment{Text: "It rained.", StartIndex: 2, EndIndex: 12, PartIndex: 1}, GroundingChunkIndices: []int32{2, 0, 3, 9}},
			{Segment: &genai.Segment{Text: "Città is a city.", EndIndex: 17}, GroundingChunkIndices: []int32{3}},
			{Segment: &genai.Segment{Text: "Nowhere", EndIndex: 7}, GroundingChunkIndices: []int32{0}},
			{Segment: &genai.Segment{Text: "It", EndIndex: 20}, GroundingChunkIndices: []int32{1}},
		},
	})
	place(out.Grounding, reply)
	g := out.Grounding
	if g == nil || g.Queries != 2 || g.Suggestions != "<style>a{}</style><a>citta</a>" ||
		!slices.Equal(g.Sources, []chatservice.GroundingSource{{Title: "a.example", URL: "https://a.example/"}, {Title: "https://b.example/", URL: "https://b.example/"}}) {
		t.Fatalf("%+v", g)
	}
	if len(g.Marks) != 2 || g.Marks[0].End != 17 || !slices.Equal(g.Marks[0].Sources, []int{0}) || g.Marks[1].End != len(reply) || !slices.Equal(g.Marks[1].Sources, []int{1, 0}) {
		t.Fatalf("%+v", g.Marks)
	}
}
