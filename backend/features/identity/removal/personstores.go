package removal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

// PersonRows are the rows of a table that are one person's own: those Where
// selects, with @id, @email and @scope. First is run before the rows that
// say which they are go, so the order below matters.
type PersonRows struct {
	Table, Where string
	// Set clears columns instead of deleting the rows.
	Set map[string]any
}

const (
	theirChats   = "conversation_id IN (SELECT id FROM conversations WHERE owner_id = @id)"
	theirEntries = "owner_id = @id AND shared = '' AND scope = '' AND tenant_id <> @global"
)

// AppPersonRows and TenantPersonRows are what goes of a person's in the
// application and the tenant databases.
var (
	AppPersonRows = []PersonRows{
		{Table: "connected_program_tokens", Where: "program_id IN (SELECT id FROM connected_programs WHERE user_id = @id)"},
		{Table: "connected_programs", Where: "user_id = @id"},
		{Table: "program_notes", Where: "user_id = @id"},
		{Table: "personal_asks", Where: "user_id = @id"},
		{Table: "refresh_tokens", Where: "user_id = @id"},
		{Table: "factors", Where: "user_id = @id"},
		{Table: "recovery_codes", Where: "user_id = @id"},
		{Table: "sign_in_steps", Where: "user_id = @id"},
		{Table: "lost_factors", Where: "user_id = @id"},
		{Table: "private_addresses", Where: "user_id = @id"},
		{Table: "known_devices", Where: "user_id = @id"},
		{Table: "user_log_levels", Where: "user_id = @id"},
		{Table: "group_members", Where: "user_id = @id"},
		{Table: "app_seats", Where: "user_id = @id"},
		{Table: "app_personal_bills", Where: "paid_by = @id", Set: map[string]any{"paid_by": 0}},
		{Table: "app_personal_bills", Where: "said_no = @id", Set: map[string]any{"said_no": 0}},
		{Table: "app_personal_bills", Where: "user_id = @id"},
		{Table: "role_grants", Where: "user_id = @id"},
		{Table: "exports", Where: "user_id = @id"},
		{Table: "busy_shares", Where: "user_id = @id"},
		{Table: "invitations", Where: "user_id = @id OR (@email <> '' AND LOWER(email) = @email)"},
		// One a workspace came of holds their yes to being charged, which stays
		// as long as signup.Purge keeps it
		{Table: "sign_ups", Where: "@email <> '' AND LOWER(email) = @email AND tenant_id = 0 AND state IN ('asked', 'proved', 'refused', 'undone')"},
		{Table: "memberships", Where: "user_id = @id"},
	}
	TenantPersonRows = []PersonRows{
		{Table: "round_segments", Where: "round_id IN (SELECT id FROM rounds WHERE owner_id = @id)"},
		{Table: "cognition_run_steps", Where: "run_id IN (SELECT id FROM cognition_runs WHERE owner_id = @id)"},
		{Table: "cognition_runs", Where: "owner_id = @id"},
		{Table: "usage_captures", Where: "record_id IN (SELECT id FROM usage_records WHERE user_id = @id)"},
		{Table: "tool_calls", Where: "owner_id = @id"},
		{Table: "entry_rounds", Where: theirChats + " OR entry_id IN (SELECT id FROM entries WHERE " + theirEntries + ")"},
		{Table: "entry_links", Where: "scope = '' AND (from_id IN (SELECT id FROM entries WHERE " + theirEntries + ") OR to_id IN (SELECT id FROM entries WHERE " + theirEntries + "))"},
		{Table: "chronicle_shares", Where: "owner_id = @id AND status <> 'approved'"},
		{Table: "chronicle_shares", Where: "owner_id = @id AND status = 'approved' AND owner_name <> @gone", Set: map[string]any{"owner_name": identity.DeletedName}},
		{Table: "entries", Where: theirEntries},
		{Table: "conversation_workspaces", Where: "owner_id = @id"},
		{Table: "rounds", Where: "owner_id = @id"},
		{Table: "conversations", Where: "owner_id = @id"},
		{Table: "configuration_revisions", Where: "configuration_id IN (SELECT id FROM configurations WHERE scope = @scope)"},
		{Table: "configurations", Where: "scope = @scope"},
	}
	// PersonStays are the columns that name a person in rows that stay, and
	// why. A column in neither list fails a test.
	PersonStays = map[string]string{
		"access_audits.user_id":                "who held which role when, by number",
		"access_audits.actor_id":               "who gave a role, by number",
		"agreement_acceptances.user_id":        "who accepted which license agreement, as proof, by number",
		"app_entitlements.joined_by":           "what was paid for",
		"app_entitlements.user_id":             "whom a subscription was for, by number: it is the seller's bookkeeping",
		"app_purchases.user_id":                "whom something was bought for, by number: it is the seller's bookkeeping",
		"page_reports.seen_by":                 "who looked at a reported page, by number",
		"sign_ups.email":                       "who agreed to be charged, as proof, for three years after",
		"app_offers.set_by":                    "who offered an app, by number",
		"app_sales.set_by":                     "who sells an app, by number",
		"app_seller.set_by":                    "who sells here, by number",
		"app_seats.given_by":                   "who gave somebody else a seat, by number",
		"apps_apps.created_by":                 "who made an app, by number",
		"apps_installs.installed_by":           "who installed an app, by number",
		"apps_installs.changed_by":             "who upgraded an app, by number",
		"apps_versions.published_by":           "who published an app, by number",
		"chronicle_shares.tenant_by":           "which moderator decided, by number",
		"chronicle_shares.global_by":           "which moderator decided, by number",
		"configuration_revisions.updated_by":   "who changed a setting, by number",
		"configurations.updated_by":            "who changed a setting, by number",
		"custom_roles.by_app":                  "an app's, no person's",
		"entry_links.owner_id":                 "a link between entries others read, by number",
		"helps.user_id":                        "who was let in to help, by number",
		"helps.ended_by":                       "who ended a visit, by number",
		"invitations.invited_by":               "who invited somebody else, by number",
		"personal_asks.asked_by":               "who asked somebody else, by number",
		"records_entity_versions.published_by": "who published a type, by number",
		"removals.asked_by":                    "that and when a deletion was asked for, by number",
		"removals.ordered_by":                  "who confirmed a deletion, by number",
		"suspensions.by":                       "who suspended a tenant, by number",
		"suspensions.lifted_by":                "who opened it again, by number",
		"role_grants.granted_by":               "who gave a role, by number",
		"secret_audits.user_id":                "who changed a secret, by number",
		"tenants.personal_of":                  "whose a personal tenant was that others are still in, by number",
		"ui_prefab_versions.published_by":      "who published a page, by number",
		"ui_prefabs.published_by":              "who published a page, by number",
		"usage_records.user_id":                "what a call cost, by number",
		"user_log_levels.set_by":               "who set somebody else's logging, by number",
	}
)

func personArgs(p Person) map[string]any {
	return map[string]any{"id": p.ID, "email": strings.ToLower(p.Email), "scope": "user:" + strconv.FormatUint(p.ID, 10), "global": features.GlobalTenantID, "gone": identity.DeletedName}
}

func eraseRows(gdb *gorm.DB, p Person, rows []PersonRows) error {
	return gdb.Transaction(func(tx *gorm.DB) error {
		for _, r := range rows {
			q := tx.Table(r.Table).Where(r.Where, personArgs(p))
			var err error
			if r.Set != nil {
				err = q.Updates(r.Set).Error
			} else {
				err = q.Delete(nil).Error
			}
			if err != nil {
				return fmt.Errorf("erase from %s: %w", r.Table, err)
			}
		}
		return nil
	})
}

func rowsLeft(gdb *gorm.DB, p Person, rows []PersonRows) (left []string, err error) {
	for _, r := range rows {
		var n int64
		if err := gdb.Table(r.Table).Where(r.Where, personArgs(p)).Count(&n).Error; err != nil {
			return nil, fmt.Errorf("look in %s: %w", r.Table, err)
		}
		if n > 0 && !slices.Contains(left, r.Table) {
			left = append(left, r.Table)
		}
	}
	return left, nil
}

// ExportsBucket is where a tenant's copies people take with them wait
// (features/takeout).
func ExportsBucket(tenant uint64) string { return fmt.Sprintf("EXPORTS_%d", tenant) }

// ContributePersonStores contributes what every server keeps of a person.
func ContributePersonStores(reg *extensions.Registry, stores func() Stores) {
	part := func(order int, id, title string, remove func(context.Context, Person) error, left func(context.Context, Person) ([]string, error)) {
		People.Register(reg, PersonPart{Descriptor: extensions.Descriptor{ID: id, Order: order, Source: "identity"}, Title: title, Remove: remove, Left: left})
	}
	part(300, "downloads", "The copies they asked for", func(ctx context.Context, p Person) error {
		s := stores()
		var all []identity.Export
		if err := s.App.WithContext(ctx).Where("user_id = ?", p.ID).Find(&all).Error; err != nil {
			return err
		}
		for _, e := range all {
			js, err := s.of(ctx, e.TenantID)
			if err != nil {
				return err
			}
			b, err := js.ObjectStore(ctx, ExportsBucket(e.TenantID))
			if errors.Is(err, jetstream.ErrBucketNotFound) {
				continue
			}
			if err == nil {
				err = b.Delete(ctx, strconv.FormatUint(e.ID, 10))
			}
			if err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
				return err
			}
		}
		return nil
	}, nil)
	part(400, "chronicle", "What the search holds of their Chronicle", func(ctx context.Context, p Person) error {
		s := stores()
		if s.Entries == nil {
			return nil
		}
		var ids []uint64
		if err := s.Tenant.WithContext(ctx).Table("entries").Where(theirEntries, personArgs(p)).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.Entries.Delete(ctx, id); err != nil {
				return err
			}
		}
		return nil
	}, nil)
	part(500, "tenants", "Their chats, Chronicle and settings", func(ctx context.Context, p Person) error {
		return eraseRows(stores().Tenant.WithContext(ctx), p, TenantPersonRows)
	}, func(ctx context.Context, p Person) ([]string, error) {
		return rowsLeft(stores().Tenant.WithContext(ctx), p, TenantPersonRows)
	})
	part(600, "secrets", "Their passwords and keys in Vault", func(ctx context.Context, p Person) error {
		return stores().destroy(ctx, vaultOf(p))
	}, func(ctx context.Context, p Person) ([]string, error) {
		if kv := stores().Vault; kv != nil {
			return kv.Walk(ctx, vaultOf(p))
		}
		return nil, nil
	})
	// Last: what says who they were, so that everything before it can be
	// done again
	part(1000, "account", "The account", func(ctx context.Context, p Person) error {
		gdb := stores().App.WithContext(ctx)
		if err := eraseRows(gdb, p, AppPersonRows); err != nil {
			return err
		}
		identity.Changed()
		return identity.Tombstone(gdb, p.ID)
	}, func(ctx context.Context, p Person) ([]string, error) {
		gdb := stores().App.WithContext(ctx)
		left, err := rowsLeft(gdb, p, AppPersonRows)
		if err != nil {
			return nil, err
		}
		if there, err := identity.StillNamed(gdb, p.ID); err != nil || there {
			return append(left, "users"), err
		}
		return left, nil
	})
}

func vaultOf(p Person) string { return "config/user:" + strconv.FormatUint(p.ID, 10) }

// of is the JetStream a tenant's own things are in.
func (s Stores) of(ctx context.Context, tenant uint64) (jetstream.JetStream, error) {
	if s.Accounts == nil {
		return s.JetStream, nil
	}
	return s.Accounts.For(ctx, tenant)
}
