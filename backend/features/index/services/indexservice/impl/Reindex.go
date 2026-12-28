package impl

import (
	"context"
	"errors"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// manage checks that a person may change the application's settings:
// reindexing embeds everything at the application's cost. Background work
// always may.
func manage(args features.ServiceArgs) *features.ServiceResponse {
	const action, resource = "config.write", "app"
	if err := authz.Check(args.Context(), args.Principal, action, resource).Err(action, resource); err != nil {
		return args.Fail(authz.Status, err)
	}
	return nil
}

// Reindex walks the root and queues every volume markdown file whose sidecar
// is missing or out of date (every one with args.Force). It also forgets the
// files that no longer exist, in the stores and their sidecars, and starts
// reindexing the other parts search covers.
func (s *service) Reindex(args indexservice.ReindexArgs) indexservice.ReindexResponse {
	if s.embedder == nil || s.stores == nil {
		return indexservice.ReindexResponse{Common: *args.Fail(http.StatusServiceUnavailable, errNotConfigured())}
	}
	if f := manage(args.ServiceArgs); f != nil {
		return indexservice.ReindexResponse{Common: *f}
	}
	for _, p := range s.parts {
		p.ask(args.Force)
	}
	desc := s.embedder.Describe(embedservice.DescribeArgs{ServiceArgs: args.ServiceArgs})
	if f := failed(desc.Common); f != nil {
		return indexservice.ReindexResponse{Common: *f}
	}
	ctx := args.Context()

	// Every tenant's root is indexed into its own store (forge 68s-1)
	tenants, err := kbservice.Tenants(s.root)
	if err != nil {
		return indexservice.ReindexResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
	}
	queued := 0
	for _, tenant := range tenants {
		root := kbservice.TenantRoot(s.root, tenant)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // skip what cannot be read
			}
			if d.IsDir() {
				return nil
			}
			if source := indexservice.SourceFile(p); source != "" {
				if _, err := os.Stat(source); err != nil {
					_ = os.Remove(p) // an orphaned sidecar
				}
				return nil
			}
			if !indexable(p) || !volumeservice.InsideVolume(root, filepath.Dir(p)) {
				return nil
			}
			if args.Force || stale(root, p, desc) {
				s.queue.push(p, args.Force)
				queued++
			}
			return nil
		})
		if err != nil {
			return indexservice.ReindexResponse{Common: *args.Fail(http.StatusInternalServerError, log.Wrap(err))}
		}
		if err := s.forgetMissing(ctx, tenant); err != nil {
			log.Tags("reindex").Log(ctx, slog.LevelWarn, err, "cannot forget removed files")
		}
	}
	// With every file queued, the worker drops what other models made once
	// it has gone through them
	s.settling.after(tenants, desc.Model, desc.Dimensions)
	s.queue.nudge()
	return indexservice.ReindexResponse{Common: features.OK(), Queued: queued}
}

// stale reports whether file's sidecar does not describe its current content
// embedded by the current model. A keyword-only file is always stale, since
// the policy or its Volume's class may since allow the model, but in a
// Volume closed to AI (forge 81c-1) it is as it should be, and one with
// vectors is stale.
//
// A PDF or Word file with no text to give, such as one not read yet, is
// stale only while it is still found.
func stale(root, file string, desc embedservice.DescribeResponse) bool {
	content, unreadable := volumeservice.ReadSource(file)
	meta, err := indexservice.ReadMeta(file)
	if unread := (*volumeservice.NotRead)(nil); errors.As(unreadable, &unread) {
		return err == nil
	}
	if err != nil || !meta.Current() || meta.Model != desc.Model || meta.Dimensions != desc.Dimensions ||
		meta.KeywordOnly != volumeservice.ClosedToAI(root, filepath.Dir(file)) {
		return true
	}
	return unreadable != nil || hashText(string(content)) != meta.FileHash
}

// forgetMissing removes the stored chunks of files that no longer exist.
func (s *service) forgetMissing(ctx context.Context, tenant uint64) error {
	store, err := s.storeOf(ctx, tenant)
	if err != nil {
		return err
	}
	paths, err := store.Paths(ctx)
	if err != nil {
		return err
	}
	for _, rel := range paths {
		if _, err := os.Stat(s.abs(tenant, rel)); err == nil {
			continue
		}
		s.indexMu.Lock()
		err := s.removeFile(ctx, s.abs(tenant, rel))
		s.indexMu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}
