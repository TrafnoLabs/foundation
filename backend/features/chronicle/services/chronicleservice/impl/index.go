package impl

import (
	"context"
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"gorm.io/gorm"
)

// index brings one entry's row in the entries table up to date in the
// background, after the request has answered.
func (s *service) index(args features.ServiceArgs, id uint64) {
	if s.store == nil {
		return
	}
	args.Ctx = context.WithoutCancel(args.Context())
	s.indexing.Add(1)
	go func() {
		defer s.indexing.Done()
		if _, _, err := s.indexNow(args, id); err != nil {
			log.With("entryId", id).Error(args.Context(), err, "cannot index entry %d", id)
		}
	}()
}

// indexNow writes the entry as it now is: an active entry is embedded
// (when that fails it is still found by keywords, and Reindex tries
// again), anything else is removed. It reports whether it wrote a row, and
// why the row has no vector.
func (s *service) indexNow(args features.ServiceArgs, id uint64) (wrote bool, missed *features.ServiceResponse, err error) {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	ctx := args.Context()
	var e chronicle.Entry
	err = s.db.WithContext(ctx).First(&e, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && e.Status != chronicle.StatusActive) {
		return false, nil, s.store.Delete(ctx, id)
	}
	if err != nil {
		return false, nil, err
	}
	// What is closed to AI is kept without a vector, found by its words
	// (forge 81c-1)
	closed, err := chronicle.Closed(ctx, e.TenantID, e.Scope)
	if err != nil {
		return false, nil, err // left as it is: the next reindex asks again
	}
	model := s.embedModel(args)
	hash := indexedAs(e, model, closed)
	if hash == e.IndexedHash {
		return false, nil, nil
	}
	var vector []float32
	if !closed {
		vector, missed = s.embed(args, e)
	}
	if err := s.store.Put(ctx, chronicle.Row{EntryID: e.ID, TenantID: e.TenantID, OwnerID: e.OwnerID, Shared: e.Shared != "", Scope: e.Scope, Hash: hash, Title: e.Title, Text: e.Text(), Model: model, Vector: vector}); err != nil {
		return false, nil, err
	}
	if vector == nil && !closed {
		return true, missed, nil // found by keywords until it can be embedded
	}
	return true, nil, s.db.WithContext(ctx).Model(&e).UpdateColumn("indexed_hash", hash).Error
}

// indexedAs is the hash an entry is kept under in the entries table: one
// closed to AI has its own, whatever the model, so that closing and opening
// its project each index it again.
func indexedAs(e chronicle.Entry, model string, closed bool) string {
	if closed {
		return e.Hash() + "@closed"
	}
	return e.HashWith(model)
}

// embed returns the entry's vector, or nil when it cannot be embedded (no
// embedder, no API key); the failure is logged by Fail.
func (s *service) embed(args features.ServiceArgs, e chronicle.Entry) (vector []float32, missed *features.ServiceResponse) {
	if s.embedder == nil {
		return nil, nil
	}
	call := args
	call.Meta = call.Meta.WithFeature("embed-chronicle")
	resp := s.embedder.Embed(embedservice.EmbedArgs{ServiceArgs: call, Texts: []string{e.Text()}, Purpose: embedservice.PurposeDocument, Title: e.Title})
	if resp.Common.Code >= 300 {
		return nil, &resp.Common
	}
	if len(resp.Vectors) == 0 || len(resp.Vectors[0]) != s.store.Dimensions() {
		return nil, &features.ServiceResponse{Code: http.StatusConflict, Message: "the embedding model has just changed"}
	}
	return resp.Vectors[0], nil
}

// embedModel is the embedding model's name, which the stored hash
// carries (forge 64f-3); "" when there is none.
func (s *service) embedModel(args features.ServiceArgs) string {
	return s.describe(args).Model
}

// describe is the embedding model in use; its zero value when there is none.
func (s *service) describe(args features.ServiceArgs) embedservice.DescribeResponse {
	if s.embedder == nil {
		return embedservice.DescribeResponse{}
	}
	d := s.embedder.Describe(embedservice.DescribeArgs{ServiceArgs: args})
	if d.Common.Code >= 300 {
		return embedservice.DescribeResponse{}
	}
	return d
}

// clip cuts s to at most n bytes, on a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
