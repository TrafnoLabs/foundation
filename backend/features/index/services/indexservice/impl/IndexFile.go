package impl

import (
	"context"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/dataclass"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/text/prosemirror"
)

// IndexFile indexes the volume file at args.Path now, re-embedding only the
// chunks that changed since it was last indexed.
func (s *service) IndexFile(args indexservice.IndexFileArgs) indexservice.IndexFileResponse {
	if !volumeservice.IsText(args.Type) {
		return indexservice.IndexFileResponse{Common: *args.Fail(http.StatusBadRequest, log.Code("unsupported_file_type").Errorf("cannot index file type %q", args.Type))}
	}
	path := args.Path
	path.Type(args.Type)
	file, failure := volumeservice.Resolve(args.ServiceArgs, kbservice.RootFor(s.root, args.Principal), path, true)
	if failure != nil {
		return indexservice.IndexFileResponse{Common: *failure}
	}
	chunks, embedded, failure := s.indexFile(args.ServiceArgs, file, true, false)
	if failure != nil {
		return indexservice.IndexFileResponse{Common: *failure}
	}
	return indexservice.IndexFileResponse{Common: features.OK(), Chunks: chunks, Embedded: embedded}
}

// indexFile brings the stores and the sidecar of file up to date. Unless
// force is set, a file whose content and model match its sidecar is skipped.
// Chunks whose text is unchanged keep their vectors, unless fresh is set.
// Chunks that cannot be embedded now are kept without vectors, found by
// keywords: with no AI key until one is set, and after a failed call (whose
// failure is returned, so the worker tries again) until one succeeds.
// The sidecar is written last, so a failure part way leaves it stale and the
// file is indexed again later.
func (s *service) indexFile(args features.ServiceArgs, file string, force, fresh bool) (chunks, embedded int, failure *features.ServiceResponse) {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()

	if s.embedder == nil || s.stores == nil {
		return 0, 0, args.Fail(http.StatusServiceUnavailable, errNotConfigured())
	}
	ctx := args.Context()
	// A PDF's and Word file's content is what they were read to say (forge 84b-3)
	content, err := volumeservice.ReadSource(file)
	if unread := (*volumeservice.NotRead)(nil); errors.As(err, &unread) {
		// Not read yet, or with no text to find: what it said before is gone,
		// and FileRead says when there is something new
		if err := s.removeFile(ctx, file); err != nil {
			return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return 0, 0, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		if err := s.removeFile(ctx, file); err != nil {
			return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
		return 0, 0, args.Fail(http.StatusNotFound, log.Code("file_not_found").Errorf("%q does not exist", s.rel(file)))
	}
	if err != nil {
		return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	volumeID := s.volumeOf(file)
	tenant, root := s.tenantOf(file)
	if volumeID == 0 || tenant == 0 {
		return 0, 0, args.Fail(http.StatusBadRequest, log.Code("not_in_volume").Errorf("%q is not inside a Library", s.rel(file)))
	}
	store, err := s.storeOf(ctx, tenant)
	if err != nil {
		return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	desc := s.embedder.Describe(embedservice.DescribeArgs{ServiceArgs: args})
	if f := failed(desc.Common); f != nil {
		return 0, 0, f
	}
	if !holds(store, desc) {
		return 0, 0, args.Fail(http.StatusServiceUnavailable, errModelChanged())
	}

	// A document is chunked by its derived Markdown (forge 35a-1), whose
	// lines its citations name; the sidecar's hash is of the file itself
	fileHash := hashText(string(content))
	text, err := volumeservice.TextOf(fileType(file), content)
	text = prosemirror.BriefPictures(text)
	if err != nil {
		return 0, 0, args.Fail(http.StatusUnprocessableEntity, log.Code("invalid_document").Wrapf(err, "%q is not a document", s.rel(file)))
	}
	meta, metaErr := indexservice.ReadMeta(file)
	sameModel := metaErr == nil && meta.Current() && meta.Model == desc.Model && meta.Dimensions == desc.Dimensions
	// What is closed to AI has no vectors, and none are made (forge 81c-1)
	class := volumeservice.ClassOf(root, filepath.Dir(file))
	closed := class == dataclass.Closed
	if !force && sameModel && meta.FileHash == fileHash && meta.KeywordOnly == closed {
		return len(meta.Chunks), 0, nil
	}

	rel := s.rel(file)
	cut := s.chunker.split(text, volumeservice.PagesOf(fileType(file), content))
	vectors := map[string][]float32{}
	if sameModel && !fresh && !closed {
		if vectors, err = store.Vectors(ctx, rel); err != nil {
			return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
		}
	}
	if from := s.movedFrom(file); from != "" && !fresh && !closed && metaErr != nil {
		// The same text under another name keeps its vectors
		if old, err := indexservice.ReadMeta(from); err == nil && old.Current() && old.Model == desc.Model && old.Dimensions == desc.Dimensions {
			if vectors, err = store.Vectors(ctx, s.rel(from)); err != nil {
				return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
			}
		}
	}
	keywordOnly := closed
	var later *features.ServiceResponse // why the missing vectors are not there yet
	var missing []string
	for _, c := range cut {
		if _, ok := vectors[c.Hash]; !ok {
			vectors[c.Hash] = nil // once per distinct text
			missing = append(missing, c.Text)
		}
	}
	if len(missing) > 0 && !closed {
		embedArgs := args
		embedArgs.Meta = args.Meta.WithFeature("embed-index")
		// The texts are their Volume's class (forge 64f-2)
		embedArgs.Meta.Classes |= dataclass.Of(class)
		resp := s.embedder.Embed(embedservice.EmbedArgs{
			ServiceArgs: embedArgs,
			Texts:       missing,
			Purpose:     embedservice.PurposeDocument,
			Title:       title(file),
		})
		switch {
		case refused(resp.Common):
			// The policy keeps this Volume's class from the embedding
			// model (forge 64f-3): its chunks are kept without vectors,
			// found by keywords alone, and no vector of it is kept
			keywordOnly = true
			vectors = map[string][]float32{}
			log.With("path", s.rel(file)).Info(ctx, "%s: %s; its chunks are found by keywords only", s.rel(file), resp.Common.Message)
		case resp.Common.ErrorCode == "provider_not_configured":
			// No AI key for the server: setting one reindexes the file
			keywordOnly = true
		case failed(resp.Common) != nil:
			keywordOnly, later = true, failed(resp.Common)
		default:
			for i, v := range resp.Vectors {
				vectors[hashText(missing[i])] = v
			}
		}
	}

	// Vectors go only into their own model's table, which the setting may
	// have changed from while they were made
	if now := s.embedder.Describe(embedservice.DescribeArgs{ServiceArgs: args}); failed(now.Common) != nil || !holds(store, now) {
		return 0, 0, args.Fail(http.StatusServiceUnavailable, errModelChanged())
	}
	for _, v := range vectors {
		if v != nil && len(v) != desc.Dimensions {
			return 0, 0, args.Fail(http.StatusUnprocessableEntity, log.Code("dimension_mismatch").
				Public(fmt.Sprintf("The embedding model %s makes vectors of %d dimensions, not %d: set its Dimensions to %d in Settings › AI › Models.", desc.Model, len(v), desc.Dimensions, len(v))).
				Errorf("the embedding model %s makes %d dimensions, not %d", desc.Model, len(v), desc.Dimensions))
		}
	}

	rows := make([]indexservice.Chunk, len(cut))
	scans := volumeservice.ScansOf(fileType(file), content)
	metaChunks := make([]indexservice.MetaChunk, len(cut))
	for i, c := range cut {
		rows[i] = indexservice.Chunk{VolumeID: volumeID, Path: rel, Ordinal: i, Hash: c.Hash, Text: c.Text, Vector: vectors[c.Hash]}
		metaChunks[i] = indexservice.MetaChunk{
			Hash: c.Hash, Start: c.Start, End: c.End, StartLine: c.StartLine, EndLine: c.EndLine,
			Heading: c.Heading, Head: c.Head, Tail: c.Tail, Page: c.Page, PageEnd: c.PageEnd, Scan: scans.Has(c.Page, c.PageEnd),
		}
	}
	if err := store.Replace(ctx, rel, rows); err != nil {
		return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrap(err))
	}
	meta = indexservice.Meta{
		Version: indexservice.MetaVersion, Model: desc.Model, Dimensions: desc.Dimensions,
		FileHash: fileHash, KeywordOnly: keywordOnly, IndexedAt: time.Now().UTC(), Chunks: metaChunks,
	}
	if err := indexservice.WriteMeta(file, meta); err != nil {
		return 0, 0, args.Fail(http.StatusInternalServerError, log.Wrapf(err, "cannot write the index of %q", rel))
	}
	if keywordOnly {
		return len(cut), 0, later
	}
	return len(cut), len(missing), nil
}

// holds tells whether store keeps the vectors of the model described.
func holds(store indexservice.Store, desc embedservice.DescribeResponse) bool {
	return store.Dimensions() == desc.Dimensions && (store.Model() == "" || store.Model() == desc.Model)
}

func errModelChanged() error {
	return log.Code("embedding_model_changed").Public("the embedding model has just changed; the file is indexed again").New("the embedding model changed while a file was indexed")
}

// refused reports a call the model policy refused (forge 64f-2).
func refused(r features.ServiceResponse) bool {
	return r.Code == http.StatusForbidden && r.ErrorCode == "model_not_allowed"
}

// removeFile forgets a file that no longer exists.
func (s *service) removeFile(ctx context.Context, file string) error {
	tenant, _ := s.tenantOf(file)
	if tenant == 0 {
		return nil
	}
	store, err := s.storeOf(ctx, tenant)
	if err != nil {
		return err
	}
	if err := store.Delete(ctx, s.rel(file)); err != nil {
		return err
	}
	if err := os.Remove(indexservice.MetaFile(file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
