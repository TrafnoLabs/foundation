package authzhandlers

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/authz/rest/authzdto"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

// MeQuery is what GET /api/v1/authz/me answers, kept current (forge 88f).
const MeQuery = "authz.me"

// ContributeLive registers MeQuery. Its subscription runs it again when
// the caller's access changes, as it does every query.
func ContributeLive(reg *extensions.Registry) {
	live.Queries.Register(reg, live.Query{
		Descriptor: extensions.Descriptor{ID: MeQuery, Source: "authz"}, Title: "My permissions",
		Description: "What the caller may do, for hiding or disabling what they may not: {all, self, ownedTypes, fences, grants: [{grant, roleName, permissions}]}, sent again whenever their grants, groups or roles change.",
		Params:      json.RawMessage(`{"type":"object","properties":{}}`),
		Examples:    []json.RawMessage{json.RawMessage(`{}`)},
		Guests:      true, Tenantless: true,
		Model: live.ModelMay,
		Run: func(f live.Feed) error {
			e, err := authz.Installed().EffectiveFor(f.Args().Principal)
			if err != nil {
				return err
			}
			f.Snapshot(authzdto.EffectiveFrom(e), live.Position{})
			<-f.Context().Done()
			return nil
		},
	})
}
