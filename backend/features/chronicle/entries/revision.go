package entries

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// Revision is the query that says when the entries somebody sees changed.
const Revision = "chronicle.revision"

// settle gathers changes that come together, such as a whole memory copied
// in, into one answer.
const settle = 300 * time.Millisecond

// contributeRevision registers chronicle.revision (forge 099-181): the
// screens that list Chronicles read them from the service, and read them
// again when this changes, whoever changed them.
func contributeRevision(reg *extensions.Registry, deps func() Deps) {
	live.Queries.Register(reg, live.Query{
		Descriptor:  extensions.Descriptor{ID: Revision, Source: source},
		Title:       "Whether my Chronicles changed",
		Description: "{revision}: a text that is another one after any change to the Chronicles the caller sees, their own and those shared with them. It says nothing of what they hold.",
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Action:      "chronicle.read",
		Resource: func(p features.Principal, _ json.RawMessage) string {
			return authz.Tenant(p) + "/" + authz.Resource("user", p.UserID) + "/chronicles"
		},
		Model: live.ModelNever,
		Run:   func(f live.Feed) error { return revision(f, deps()) },
	})
}

func revision(f live.Feed, d Deps) error {
	args := f.Args()
	wake := make(chan struct{}, 1)
	defer d.Changes.Subscribe(func(c chronicle.Changed) {
		if c.TenantID != args.Principal.TenantID {
			return
		}
		select {
		case wake <- struct{}{}:
		default:
		}
	})()
	last := ""
	for {
		now, err := digest(args, d)
		switch {
		case err != nil && last == "":
			return err
		case err == nil && now != last: // one that fails later stands until the next change
			last = now
			f.Snapshot(map[string]string{"revision": now}, live.Position{})
		}
		select {
		case <-f.Context().Done():
			return nil
		case <-wake:
		}
		select {
		case <-f.Context().Done():
			return nil
		case <-time.After(settle):
		}
		select {
		case <-wake: // gathered
		default:
		}
	}
}

// digest is the same text for the same entries and links.
func digest(args features.ServiceArgs, d Deps) (string, error) {
	r := d.Entries.List(chronicleservice.ListArgs{ServiceArgs: args})
	if r.Common.Code >= 300 {
		return "", log.Code(r.Common.ErrorCode).New(r.Common.Message)
	}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]any{r.Entries, r.Links}); err != nil {
		return "", log.Wrap(err)
	}
	return hex.EncodeToString(h.Sum(nil)[:12]), nil
}
