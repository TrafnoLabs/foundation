package conversationhandlers

import (
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// ChangesQuery is the query a browser follows to read its person's changed
// conversations again.
const ChangesQuery = "conversation.changes"

// ContributeChanges registers the conversation.changes query over the
// service's bus (forge 15m): an empty snapshot, then an upsert keyed by
// conversation id for each of the caller's conversations that changed. It
// tells which one, never what is in it.
func ContributeChanges(reg *extensions.Registry, changes *conversation.Changes) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: ChangesQuery, Source: "chat"},
		Title:       "Chat changes",
		Description: "Each of the caller's own chat conversations that is new or has a new round, name, mode or workspace, keyed by its id, from when the subscription opens; list the conversations again to see them.",
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Model:       live.ModelNever,
		Run: func(f live.Feed) error {
			args := f.Args()
			var mu sync.Mutex
			waiting := map[uint64]bool{} // changed since they were last sent
			wake := make(chan struct{}, 1)
			unsubscribe := changes.Subscribe(func(c conversation.Changed) {
				if c.TenantID != args.Principal.TenantID || c.OwnerID != args.Principal.UserID {
					return
				}
				mu.Lock()
				waiting[c.ConversationID] = true
				mu.Unlock()
				select {
				case wake <- struct{}{}:
				default:
				}
			})
			defer unsubscribe()
			f.Snapshot(map[string]any{}, live.Position{})
			for {
				select {
				case <-args.Context().Done():
					return nil
				case <-wake:
				}
				mu.Lock()
				ids := waiting
				waiting = map[uint64]bool{}
				mu.Unlock()
				at, _ := json.Marshal(time.Now())
				for id := range ids {
					f.Change(live.Delta{Op: "upsert", Key: strconv.FormatUint(id, 10), Value: at}, live.Position{})
				}
			}
		},
	})
}
