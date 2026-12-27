package docs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
)

// FollowSaves marks a page saved (page.saved, 35a-2) whenever its document
// file is written, by a room's writer or anyone else: it sets the page
// record's lastSavedAt and hash as the Volumes' tenant's service
// principal; a file of no page is ignored. Subscribers
// of file events must not block, so each update is sent from its own
// goroutine.
func FollowSaves(ctx context.Context, root string, events volumeservice.FileEvents, b func() *bus.Bus) (stop func()) {
	if events == nil {
		return func() {}
	}
	return events.Subscribe(func(e volumeservice.FileEvent) {
		if e.Op != volumeservice.FileChanged {
			return
		}
		s, ok := SavedPage(root, e.File)
		if !ok {
			return
		}
		s.By = e.By
		at := time.Now().UTC()
		if len(e.Was) > 0 {
			if now, err := os.ReadFile(e.File); err == nil {
				s.FromAI = ChangedFromAI(e.Was, now)
			}
		}
		go MarkSaved(ctx, b(), s, at)
	})
}

// tenantOr is tenant, or the default tenant for none.
func tenantOr(tenant uint64) uint64 {
	if tenant == 0 {
		return features.LocalTenantID
	}
	return tenant
}

// MarkSaved sends page.saved for one page: record.update of lastSavedAt,
// hash and links (the pages it links to, which backlinks read, forge
// 35a-3), refused quietly when the page has no record (a file made by
// hand). Each save sets the whole list, so a retry or a second process
// changes nothing.
func MarkSaved(ctx context.Context, b *bus.Bus, s Saved, at time.Time) {
	if b == nil {
		return
	}
	page, hash := s.Page, s.Hash
	links := s.Links
	if links == nil {
		links = []string{}
	}
	args := features.ServiceArgs{Ctx: ctx, Principal: features.ServicePrincipalFor(tenantOr(s.Tenant), "docs")}
	// Who edited since the last version (forge 35b-4): its next version's
	// authors, added once each, before the hash that keeps a version
	if len(s.By) > 0 {
		items := make([]string, 0, len(s.By))
		for _, u := range s.By {
			items = append(items, strconv.FormatUint(u, 10))
		}
		edRaw, _ := json.Marshal(map[string]any{"entity": EntityPage, "field": "editors", "items": items})
		edRes := b.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("docs-editors-%s-%s-%d", page, hash[:16], at.UnixMilli()), Type: "record.addTo", Target: page, Args: edRaw})
		if edRes.Common.Code >= 300 {
			log.Debug(ctx, "page %s's editors were not kept: %s", page, edRes.Common.Message)
		}
	}
	// Its words and whose edits this save holds (forge 81a-1), in the same
	// change, so an app can tell who wrote how much from the event alone
	savedBy := make([]string, 0, len(s.By))
	for _, u := range s.By {
		savedBy = append(savedBy, strconv.FormatUint(u, 10))
	}
	set := map[string]any{"lastSavedAt": at.Format(time.RFC3339), "hash": hash, "links": links, "words": s.Words, "savedBy": savedBy}
	if s.FromAI != nil {
		s.FromAI.At = at.UnixMilli()
		set["fromAI"] = s.FromAI
	}
	raw, _ := json.Marshal(map[string]any{"entity": EntityPage, "set": set})
	res := b.Execute(bus.Request{ServiceArgs: args, ID: fmt.Sprintf("docs-saved-%s-%s-%d", page, hash[:16], at.UnixMilli()), Type: "record.update", Target: page, Args: raw})
	if res.Common.Code >= 300 {
		log.Debug(ctx, "page %s was saved but not marked: %s", page, res.Common.Message)
	}
}
