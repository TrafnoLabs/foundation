package impl

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/fiction"
	"github.com/SgtFlame/foundation/backend/features/metrics"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	"github.com/SgtFlame/foundation/backend/features/retrieval/fuse"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	"github.com/SgtFlame/foundation/backend/features/retrieval/settings"
)

const maxTopK = 50

// Retrieve runs the pipeline: one query embedding, both searches of every
// enabled source concurrently, per-source RRF, the axis and grounding
// multipliers, then deduplication and the window.
func (s *service) Retrieve(args retrievalservice.RetrieveArgs) retrievalservice.RetrieveResponse {
	const action = "retrieval.read"
	resource := authz.Tenant(args.Principal)
	if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
		return fail(args, authz.Status, err)
	}
	query := strings.TrimSpace(args.Query)
	switch {
	case query == "":
		return fail(args, http.StatusBadRequest, log.Code("empty_query").New("the query is empty"))
	case args.LexicalSemantic < -5 || args.LexicalSemantic > 5 || args.ChronicleLibrary < -5 || args.ChronicleLibrary > 5:
		return fail(args, http.StatusBadRequest, log.Code("invalid_axis").New("the dials go from -5 to 5"))
	case args.TopK < 0 || args.TopK > maxTopK:
		return fail(args, http.StatusBadRequest, log.Code("invalid_top_k").Errorf("top-K must be between 1 and %d", maxTopK))
	case s.config == nil:
		return fail(args, http.StatusServiceUnavailable, log.Code("retrieval_not_configured").New("retrieval is not configured"))
	}
	conf, err := config.Read[retrievalsettings.Retrieval](s.config, args.ServiceArgs, retrievalsettings.ID)
	if err != nil {
		return fail(args, http.StatusInternalServerError, log.Wrap(err))
	}
	grounding, err := config.Read[retrievalsettings.Feedback](s.config, args.ServiceArgs, retrievalsettings.FeedbackID)
	if err != nil {
		return fail(args, http.StatusInternalServerError, log.Wrap(err))
	}
	topK := args.TopK
	if topK == 0 {
		topK = max(conf.DefaultTopK, 1)
	}
	budget := conf.MaxBudgetTokens
	if args.ContextWindow > 0 {
		budget = min(budget, int(conf.BudgetShare*float64(args.ContextWindow)))
	}
	if args.Apart { // no model reads it
		budget = math.MaxInt32
	}
	resp := retrievalservice.RetrieveResponse{Common: features.OK(), BudgetTokens: budget}

	var sources []retrieval.Source
	for _, src := range retrieval.Sources.All(s.registry) {
		if searched(args, src) {
			sources = append(sources, src)
		}
	}
	if len(sources) == 0 {
		return resp
	}
	filter, err := s.fiction(args, &resp)
	if err != nil {
		return fail(args, http.StatusNotFound, log.Code("book_not_found").Wrap(err))
	}
	if filter.Fiction.Only != "" { // only a book's text and its story bible
		sources = slices.DeleteFunc(sources, func(src retrieval.Source) bool { return src.ID != "library" && src.ID != "chronicle" })
	}

	// Axis 1: the vector search's share of each ranking; at either end the
	// unused search is skipped
	weight := float64(args.LexicalSemantic+5) / 10
	var vector []float32
	if weight > 0 {
		if vector = s.embed(args, query); vector == nil {
			resp.VectorSkipped = true
			weight = 0 // the keyword ranking alone
		}
	}

	k := max(conf.CandidateFactor*topK, conf.MinCandidates, topK)
	ctx := args.CallContext()
	ranked := make([][]fuse.Ranked[retrieval.Segment], len(sources))
	notes := make([]string, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Go(func() {
			var vec, kw []retrieval.Segment
			var err error
			start := time.Now()
			ctx, step := metrics.Step(ctx, metrics.KindSearch, src.ID)
			defer func() {
				outcome := "ok"
				if err != nil {
					outcome = "failed"
				}
				searches.Done(start, args.Principal.TenantID, outcome, src.ID)
				step.End(outcome)
			}()
			if vector != nil && src.VectorSearch != nil {
				if vec, err = src.VectorSearch(ctx, vector, k, filter); err != nil {
					log.With("source", src.ID).Warn(args.Context(), "the %s source's vector search failed, so it is skipped: %v", src.ID, err)
					return
				}
			}
			weight := weight
			if src.VectorSearch == nil {
				weight = 0 // it is searched by words alone, wherever the dial stands
			}
			if weight < 1 && src.KeywordSearch != nil {
				if kw, err = src.KeywordSearch(ctx, query, k, filter); err != nil {
					if told := (*retrieval.Told)(nil); errors.As(err, &told) {
						notes[i] = told.Text
					}
					log.With("source", src.ID).Warn(args.Context(), "the %s source's keyword search failed, so it is skipped: %v", src.ID, err)
					return
				}
			}
			ranked[i] = fuse.Fuse(vec, kw, func(seg retrieval.Segment) string { return seg.ID }, weight, conf.RRFK)
		})
	}
	wg.Wait()
	for _, n := range notes {
		if n != "" {
			resp.Notes = append(resp.Notes, n)
		}
	}

	// Axis 2 and grounding
	var candidates []retrieval.Scored
	for i, src := range sources {
		mult := axisMultiplier(src.Axis, args.ChronicleLibrary, conf.AxisBase)
		counts, err := s.feedback(args, src.ID, ranked[i])
		if err != nil {
			log.With("source", src.ID).Warn(args.Context(), "cannot read the %s source's feedback, so it goes ungrounded: %v", src.ID, err)
		}
		for _, r := range ranked[i] {
			// The sources leave out what is closed to AI, so that it takes
			// no place; one that has not is not believed (forge 81c-1)
			if r.Item.Class == dataclass.Closed && !args.Closed {
				continue
			}
			r.Item.Title = fiction.Marked(r.Item.Title, r.Item.Fiction) // forge 77g-8
			c := counts[r.Item.Key]
			g := grounding.Grounding(c[0], c[1])
			candidates = append(candidates, retrieval.Scored{
				Segment: r.Item, Keys: []string{r.Item.Key}, RRF: r.Score, AxisMult: mult, Grounding: g, Score: r.Score * mult * g,
				VectorRank: r.VectorRank, KeywordRank: r.KeywordRank, Tokens: tokens(r.Item.Text),
			})
		}
	}
	resp.Candidates = len(candidates)
	resp.Segments = assemble(candidates, topK, budget, args.Apart)
	// A run that retrieves holds what it found (forge 64f-2)
	retrieval.Hold(args.Context(), resp.Segments)
	return resp
}

// fiction is what the sources search, with the invented works they leave out
// (forge 77g-8): a book the search names alone, else what the call's rule
// gives. A search that leaves out fiction its caller could have named says so.
func (s *service) fiction(args retrievalservice.RetrieveArgs, resp *retrievalservice.RetrieveResponse) (retrieval.Filter, error) {
	filter := retrieval.Filter{VolumeIDs: args.VolumeIDs, ExceptVolumeIDs: args.ExceptVolumeIDs, ExceptPaths: args.ExceptPaths, Partitions: args.Partitions, Collections: args.Collections, Closed: args.Closed, Fiction: args.Fiction}
	ctx := args.CallContext()
	// What the workspace this is asked for in says of a work (forge 16e-6)
	said, unsaid := chronicle.SaidIn(args.ServiceArgs)
	filter.Fiction = said.Rule(filter.Fiction)
	if strings.TrimSpace(args.Book) != "" {
		w, err := fiction.Named(ctx, args.Principal, args.Book)
		if err != nil {
			return filter, err
		}
		filter.Fiction.Only = w.Page
	}
	var err error
	if filter.Works, err = fiction.Works(ctx, args.Principal.TenantID); err != nil {
		log.Warn(args.Context(), "it cannot be told what is fiction, so writing projects are left out: %v", err)
		filter.WorksUnknown = true
	}
	if unsaid != nil && !args.Closed {
		log.Warn(args.Context(), "it cannot be told what is switched off in the workspace, so writing projects are left out: %v", unsaid)
		filter.WorksUnknown = true
	}
	if args.Closed && filter.Fiction.Only == "" {
		filter.Fiction = fiction.Rule{All: true}
	}
	for _, w := range filter.Works {
		if w.Page == filter.Fiction.Only {
			if !filter.Fiction.All && slices.Contains(filter.Fiction.Never, w.Scope()) {
				resp.Notes = append(resp.Notes, fiction.SwitchedOff)
			}
			if len(filter.VolumeIDs) == 0 {
				filter.VolumeIDs = []uint64{w.Volume}
			}
		}
	}
	if filter.Fiction.All || filter.Fiction.Only != "" {
		return filter, nil
	}
	left := slices.DeleteFunc(slices.Clone(filter.Works), func(w fiction.Work) bool {
		return !w.Fiction || !filter.Fiction.LeavesOut(w, args.VolumeIDs) || slices.Contains(filter.Fiction.Never, w.Scope())
	})
	if len(fiction.Readable(ctx, args.Principal, left)) > 0 {
		resp.Notes = append(resp.Notes, fiction.NotSearched)
	}
	return filter, nil
}

var searches = metrics.Operation("axiom_search", "Searches for context, by what was searched (source)", "source")

// searched reports whether a retrieval searches a source: by its switch
// when it has switches (forge 18f), else by the sources named, none naming
// every source that is not optional.
func searched(args retrievalservice.RetrieveArgs, src retrieval.Source) bool {
	if args.Switches != nil {
		if on, set := args.Switches[src.ID]; set {
			return on
		}
		return !src.Optional || src.InChat
	}
	return len(args.Sources) == 0 && !src.Optional || slices.Contains(args.Sources, src.ID)
}

// embed returns the query's vector, or nil when embedding fails: the
// failure is logged by Fail, and the round goes on with keywords.
func (s *service) embed(args retrievalservice.RetrieveArgs, query string) []float32 {
	if s.embedder == nil {
		return nil
	}
	call := args.ServiceArgs
	call.Meta = call.Meta.WithFeature("embed-query")
	resp := s.embedder.Embed(embedservice.EmbedArgs{ServiceArgs: call, Texts: []string{query}, Purpose: embedservice.PurposeQuery})
	if resp.Common.Code >= 300 || len(resp.Vectors) == 0 {
		return nil
	}
	return resp.Vectors[0]
}

// feedback reads the up and down counts of the ranked segments' keys.
func (s *service) feedback(args retrievalservice.RetrieveArgs, source string, ranked []fuse.Ranked[retrieval.Segment]) (map[string][2]int, error) {
	out := map[string][2]int{}
	if s.db == nil || len(ranked) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(ranked))
	for _, r := range ranked {
		if r.Item.Key != "" {
			keys = append(keys, r.Item.Key)
		}
	}
	var rows []retrieval.SegmentFeedback
	err := s.db.WithContext(args.Context()).Scopes(db.InTenant(args.Principal.TenantID)).
		Where("source_id = ? AND segment_key IN ?", source, keys).Find(&rows).Error
	for _, f := range rows {
		out[f.SegmentKey] = [2]int{f.Up, f.Down}
	}
	return out, err
}

// axisMultiplier is B^(a/5) for the library and B^(−a/5) for Chronicle
// memory: exponential, so each notch is an even step, and ±5 favours one
// side B² : 1 without excluding the other.
func axisMultiplier(axis retrieval.Axis, a int, base float64) float64 {
	if base <= 0 {
		base = 4
	}
	if axis == retrieval.AxisChronicle {
		a = -a
	}
	return math.Pow(base, float64(a)/5)
}

// tokens estimates a text's tokens at about four characters each.
func tokens(text string) int {
	return (len(text) + 3) / 4
}

func fail(args retrievalservice.RetrieveArgs, code uint16, err error) retrievalservice.RetrieveResponse {
	return retrievalservice.RetrieveResponse{Common: *args.Fail(code, err)}
}
