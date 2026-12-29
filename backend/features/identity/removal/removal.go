// Package removal removes the data of a deleted tenant for good (forge
// 88k-10, documentation/MultiTenant.md › Deleting a tenant): 60 days
// after it was deleted, if a Super Administrator switched that on, or as
// soon as one of those it was says so. Whatever keeps something of a tenant
// contributes a Part; what is kept in the databases, in streams named after
// a tenant and in the usual folders is found without being told.
package removal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"gorm.io/gorm"
)

var log = logging.In("identity").Tags("removal")

// Part is one place that keeps something of a tenant. Every function may be
// run any number of times, and in any process.
type Part struct {
	extensions.Descriptor
	// Title says what it keeps, for whoever watches a removal.
	Title string
	// Quiet stops what runs outside for a tenant that was just deleted and
	// may yet come back, such as reading its mailboxes (optional).
	Quiet func(ctx context.Context, tenant uint64) error
	// Remove removes what it keeps, for good (optional).
	Remove func(ctx context.Context, tenant uint64) error
	// Left names what is still there after Remove (optional).
	Left func(ctx context.Context, tenant uint64) ([]string, error)
	// Here removes what this process alone keeps, such as folders on its
	// disk; every process runs it (optional).
	Here func(ctx context.Context, tenant uint64) error
}

// Parts are contributed by whatever keeps something of a tenant that is not
// found by itself.
var Parts = extensions.NewPoint[Part]("identity.removal", "What keeps something of a tenant, and how it is removed when the tenant was deleted")

// SectionID is the settings section of removing, app scope only.
const SectionID = "identity.removal"

// Settings are how deleted tenants are removed.
type Settings struct {
	// Automatic lets removing begin by itself once a tenant has been
	// deleted for identity.KeepDeleted.
	Automatic bool `json:"automatic"`
}

// Contribute declares the point's settings section.
func Contribute(reg *extensions.Registry) {
	config.Sections.Register(reg, config.Section{
		Descriptor:  extensions.Descriptor{ID: SectionID, Order: 120, Source: "identity"},
		Title:       "Deleted tenants",
		Description: "A deleted tenant can be brought back for 60 days. Its data is listed under Administration › Tenants › Deleted until somebody removes it, or it goes by itself if you allow that here.",
		Category:    []string{"System", "Tenants"},
		Scopes:      []string{"app"},
		Schema:      json.RawMessage(`{"type": "object", "properties": {"automatic": {"type": "boolean", "title": "Remove by itself after 60 days", "description": "The data of a tenant deleted 60 days ago is removed for good, without anybody being asked. Backups keep it until they run out."}}}`),
		Defaults:    json.RawMessage(`{"automatic": false}`),
		Version:     1,
	})
}

// Remover is a process's part in removing. Every process has one; they
// share the work by a lease on each row.
type Remover struct {
	DB       *gorm.DB // the application database
	Registry *extensions.Registry
	// Automatic tells whether what is due begins by itself.
	Automatic func(ctx context.Context) bool
	// Forget lets go of the tenant's streams and followers in this process.
	Forget func(tenant uint64)
	// Tell mails a person that what was theirs goes now, before their
	// address does (forge 88k-9).
	Tell func(ctx context.Context, u identity.User) error
	// Settle is how long after a change every process has surely heard of
	// it; Lease how long one works on a tenant before another may.
	Settle, Lease time.Duration
	Now           func() time.Time

	mu   sync.Mutex
	here map[uint64]time.Time // when this process last removed its own
}

func (r *Remover) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

func (r *Remover) settle() time.Duration {
	if r.Settle > 0 {
		return r.Settle
	}
	return 30 * time.Second
}

func (r *Remover) lease() time.Duration {
	if r.Lease > 0 {
		return r.Lease
	}
	return 10 * time.Minute
}

func (r *Remover) rows(ctx context.Context) *gorm.DB {
	return r.DB.WithContext(ctx).Model(&identity.Removal{})
}

// Sweep hears which tenants and people were deleted and does what is to be
// done about them now.
func (r *Remover) Sweep(ctx context.Context) error {
	if err := identity.HearRemovals(ctx, r.DB); err != nil {
		return err
	}
	var all []identity.Removal
	if err := r.rows(ctx).Where("state <> ?", identity.RemovalUndone).Order("state_at").Find(&all).Error; err != nil {
		return err
	}
	errs := []error{r.quietSuspended(ctx)}
	for _, row := range all {
		if ctx.Err() != nil {
			break
		}
		if row.Kind == identity.RemovalPerson {
			errs = append(errs, r.person(ctx, row))
			continue
		}
		if row.State != identity.RemovalClosed {
			// Such as after one database alone was restored
			if there, err := r.there(ctx, row.Subject); err != nil || there {
				if err == nil {
					err = fmt.Errorf("tenant %d is there: nothing of it is removed", row.Subject)
				}
				errs = append(errs, err)
				continue
			}
			errs = append(errs, r.own(ctx, row))
		}
		now := r.now()
		switch {
		case row.State == identity.RemovalClosed && !row.Quiet:
			errs = append(errs, r.quiet(ctx, row))
		case row.State == identity.RemovalClosed && (row.OrderedBy != 0 || (row.Snapshot != "" && !now.Before(row.RemoveAt) && r.Automatic != nil && r.Automatic(ctx))):
			errs = append(errs, r.begin(ctx, row))
		case row.State == identity.RemovalRunning && r.due(row):
			errs = append(errs, r.remove(ctx, row, r.ofTenant(row.Subject)))
		}
	}
	return errors.Join(errs...)
}

// there tells whether the tenant exists, or is one that always does.
func (r *Remover) there(ctx context.Context, tenant uint64) (bool, error) {
	var n int64
	err := r.DB.WithContext(ctx).Model(&identity.Tenant{}).Where("id = ?", tenant).Count(&n).Error
	return n > 0 || tenant <= features.RootTenantID, err
}

func (r *Remover) stop(ctx context.Context, tenant uint64) error {
	for _, p := range Parts.All(r.Registry) {
		if p.Quiet == nil {
			continue
		}
		if err := p.Quiet(ctx, tenant); err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
	}
	return nil
}

// quietSuspended stops what runs outside for the tenants that were suspended
// (forge 88k-5).
func (r *Remover) quietSuspended(ctx context.Context) error {
	var rows []identity.Suspension
	open := func() *gorm.DB {
		return r.DB.WithContext(ctx).Model(&identity.Suspension{}).Where("lifted_at IS NULL AND quiet = ?", false)
	}
	if err := open().Find(&rows).Error; err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		err := r.stop(ctx, row.TenantID)
		if err == nil {
			err = open().Where("id = ?", row.ID).Update("quiet", true).Error
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// quiet stops what runs outside for a tenant that was deleted.
func (r *Remover) quiet(ctx context.Context, row identity.Removal) error {
	if err := r.stop(ctx, row.Subject); err != nil {
		return err
	}
	return r.rows(ctx).Where("id = ? AND state = ?", row.ID, identity.RemovalClosed).Update("quiet", true).Error
}

// begin turns the last page: from here there is no way back.
func (r *Remover) begin(ctx context.Context, row identity.Removal) error {
	now := r.now()
	res := r.rows(ctx).Where("id = ? AND state = ?", row.ID, identity.RemovalClosed).
		Updates(map[string]any{"state": identity.RemovalRunning, "state_at": now, "next_at": now, "snapshot": "", "clean": 0, "attempts": 0, "error": ""})
	if res.Error == nil && res.RowsAffected > 0 {
		log.With("tenantId", row.Subject).Info(ctx, "removing the data of deleted tenant %d", row.Subject)
		return identity.HearRemovals(ctx, r.DB)
	}
	return res.Error
}

// own removes what this process alone keeps, at first and every hour: a
// process that was away finds it when it is back.
func (r *Remover) own(ctx context.Context, row identity.Removal) error {
	r.mu.Lock()
	if r.here == nil {
		r.here = map[uint64]time.Time{}
	}
	last := r.here[row.Subject]
	r.mu.Unlock()
	if r.now().Sub(last) < time.Hour && !(row.State == identity.RemovalRunning && r.now().Sub(last) >= r.settle()) {
		return nil
	}
	if r.Forget != nil {
		r.Forget(row.Subject)
	}
	for _, p := range Parts.All(r.Registry) {
		if p.Here == nil {
			continue
		}
		if err := p.Here(ctx, row.Subject); err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
	}
	r.mu.Lock()
	r.here[row.Subject] = r.now()
	r.mu.Unlock()
	return nil
}

// looks is how many looks in a row must find nothing before it is done:
// a process that heard late may have written once more in between.
const looks = 2

// due tells whether it is time for the next pass over a row.
func (r *Remover) due(row identity.Removal) bool {
	now := r.now()
	return !now.Before(row.StateAt.Add(r.settle())) && !now.Before(row.NextAt)
}

// job is a part's work for one tenant or person.
type job struct {
	title  string
	remove func(ctx context.Context) error
	left   func(ctx context.Context) ([]string, error)
}

func (r *Remover) ofTenant(tenant uint64) (out []job) {
	for _, p := range Parts.All(r.Registry) {
		j := job{title: p.Title}
		if p.Remove != nil {
			j.remove = func(ctx context.Context) error { return p.Remove(ctx, tenant) }
		}
		if p.Left != nil {
			j.left = func(ctx context.Context) ([]string, error) { return p.Left(ctx, tenant) }
		}
		out = append(out, j)
	}
	return out
}

// remove does every job, under a lease, and looks whether anything is left.
func (r *Remover) remove(ctx context.Context, row identity.Removal, jobs []job) error {
	now := r.now()
	res := r.rows(ctx).Where("id = ? AND state = ? AND lease_until < ? AND next_at <= ?", row.ID, identity.RemovalRunning, now, now).
		Updates(map[string]any{"lease_until": now.Add(r.lease()), "attempts": gorm.Expr("attempts + 1")})
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error // another process is at it
	}
	set := func(v map[string]any) error {
		return r.rows(ctx).Where("id = ? AND state = ?", row.ID, identity.RemovalRunning).Updates(v).Error
	}
	left, err := r.run(ctx, jobs, set)
	if err != nil {
		if ctx.Err() != nil {
			return nil // the server stops: the next start goes on
		}
		wait := min(time.Duration(row.Attempts+1)*time.Minute, time.Hour)
		return errors.Join(err, set(map[string]any{"error": err.Error(), "clean": 0, "lease_until": time.Time{}, "next_at": r.now().Add(wait)}))
	}
	if len(left) > 0 {
		// Some take a second pass, which is no fault yet
		said := ""
		if row.Attempts > 3 {
			said = "still there: " + strings.Join(left, ", ")
		}
		return set(map[string]any{"error": said, "step": "", "clean": 0, "lease_until": time.Time{}, "next_at": r.now().Add(r.settle())})
	}
	if row.Clean+1 < looks {
		return set(map[string]any{"error": "", "step": "", "clean": row.Clean + 1, "lease_until": time.Time{}, "next_at": r.now().Add(r.settle())})
	}
	done := r.now()
	err = set(map[string]any{"state": identity.RemovalDone, "state_at": done, "done_at": done, "name": "", "error": "", "step": "", "clean": looks, "lease_until": time.Time{}})
	if err == nil {
		log.With(row.Kind+"Id", row.Subject).Info(ctx, "nothing is left of deleted %s %d", row.Kind, row.Subject)
	}
	return err
}

func (r *Remover) run(ctx context.Context, jobs []job, set func(map[string]any) error) (left []string, err error) {
	for _, j := range jobs {
		if j.remove == nil {
			continue
		}
		if err := set(map[string]any{"step": j.title, "lease_until": r.now().Add(r.lease())}); err != nil {
			return nil, err
		}
		if err := j.remove(ctx); err != nil {
			return nil, fmt.Errorf("%s: %w", j.title, err)
		}
	}
	for _, j := range jobs {
		if j.left == nil {
			continue
		}
		some, err := j.left(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", j.title, err)
		}
		left = append(left, some...)
	}
	return left, nil
}
