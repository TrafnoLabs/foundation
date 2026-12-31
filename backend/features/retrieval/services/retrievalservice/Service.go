package retrievalservice

import (
	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
)

// Service finds the context for a chat round across every retrieval.source
// (documentation/ContextRetrieval.md): each source's vector and
// keyword rankings are fused by Reciprocal Rank Fusion weighted by the
// Lexical ↔ Semantic dial, multiplied by the Chronicle ↔ Library dial and by
// the grounding feedback has earned, then deduplicated and cut to Top-K and
// the token budget. Every step is deterministic, and the response explains
// every segment.
type Service interface {
	Retrieve(args RetrieveArgs) RetrieveResponse
	// VoteOnce counts a verdict ("up" or "down") on segments tenant-wide,
	// once per Key (retrieval.VoteOnce; retrieval.vote on the tenant), for
	// the retrieval.vote tool and node in any process (forge 21d-2). Cast
	// says whether it counted. Only Go code calls it.
	//svc:idempotent
	VoteOnce(args VoteOnceArgs) VoteOnceResponse
}

type VoteOnceArgs struct {
	features.ServiceArgs
	Key      string
	Segments []retrieval.SegmentRef
	Verdict  string
}

type VoteOnceResponse struct {
	Common features.ServiceResponse
	Cast   bool
}

type RetrieveArgs struct {
	features.ServiceArgs
	Query            string
	LexicalSemantic  int      // Axis 1, −5 (keywords only) … +5 (vectors only)
	ChronicleLibrary int      // Axis 2, −5 (favour Chronicle memory) … +5 (favour the library)
	TopK             int      // segments to inject, 1…50; 0 is the retrieval section's default
	ContextWindow    int      // the round's model's, in tokens; the budget is a share of it. 0 uses the largest budget
	Sources          []string // the source IDs to search; empty searches every source
	VolumeIDs        []uint64 // optional; only these volumes
	ExceptVolumeIDs  []uint64 // optional; never these volumes (forge 16c)
	ExceptPaths      []string // optional; never these files, or folders ending in '/' (forge 170j-12)
	// Switches, when set, choose the sources in place of Sources (forge
	// 18f): a source switched on or off is or is not searched; one left out
	// is searched unless it is optional and not InChat. RAG Search's
	// sources settings are switches.
	Switches map[string]bool
	// Partitions and Collections narrow the sources that have them (forge
	// 18f: Blackboards' branches and spaces); see retrieval.Filter.
	Partitions  []string
	Collections []string
	// Closed also finds what is closed to AI (forge 81c-1): set it only for
	// a person's own search, whose results are shown and given to no model.
	// It finds fiction too.
	Closed bool
	// Apart keeps passages of one file that touch as they were found (forge
	// 81a-8), for a person who is shown where each is; without it they are
	// joined, so that a model reads no words twice. No budget of tokens then
	// holds them back, only TopK.
	Apart bool
	// Fiction says which invented works are searched (forge 77g-8): the
	// call's own, retrieval.FictionFrom(ctx). Without it none is.
	Fiction fiction.Rule
	// Book, when a search names one, is a book's, series' or writing
	// project's title or page id: only its text and its story bible are
	// searched.
	Book string
}

type RetrieveResponse struct {
	Common       features.ServiceResponse
	Segments     []retrieval.Scored // in citation order, [1] first
	Candidates   int                // distinct segments found before selection
	BudgetTokens int
	// VectorSkipped says the vector searches did not run, though the dial
	// asked for them: embedding the query failed (no API key, say), so the
	// keyword ranking was used alone.
	VectorSkipped bool
	// Notes say what was not searched and why, for whoever asked (forge
	// 67c): a source's retrieval.Told.
	Notes []string
}
