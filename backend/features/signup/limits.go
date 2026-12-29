package signup

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/nats-io/nats.go/jetstream"
)

// What a trial may do (forge 88k-5b). A stranger's card costs them nothing
// for thirty days, so what costs others something is bounded until the first
// payment, and never afterwards.

// Limits are what the settings leave a trial.
func (s Settings) Limits() trial.Limits {
	return trial.Limits{Members: s.Members, Guests: s.Guests, Invites: s.Invites, StorageMB: s.StorageGB << 10, Assignments: s.Assignments, Jobs: s.Jobs}
}

// Limit tells this process which tenants are in their trial. One whose
// subscription was paid once is let go for good, so a later failed payment
// brings no limit back.
func Limit(ctx context.Context, d Deps) error {
	st := d.Settings(ctx)
	if st == (Settings{}) {
		return errors.New("the settings cannot be read") // as they were
	}
	var rows []identity.SignUp
	if err := d.DB.WithContext(ctx).Select("id", "tenant_id").Where("trial = ? AND tenant_id <> 0 AND lifted_at IS NULL", true).Find(&rows).Error; err != nil {
		return err
	}
	in := make(map[uint64]trial.Limits, len(rows))
	for part := range slices.Chunk(rows, 500) {
		ids := make([]uint64, len(part))
		for i, r := range part {
			ids[i] = r.TenantID
		}
		var paid []uint64
		if err := d.DB.WithContext(ctx).Model(&catalog.Entitlement{}).Distinct().Where("tenant_id IN ? AND status = ?", ids, "active").Pluck("tenant_id", &paid).Error; err != nil {
			return err
		}
		if len(paid) > 0 {
			if err := d.Places.Paid(ctx, paid); err != nil { // before it is kept, so that a failure is tried again
				return err
			}
			if err := d.DB.WithContext(ctx).Model(&identity.SignUp{}).Where("trial = ? AND tenant_id IN ? AND lifted_at IS NULL", true, paid).Update("lifted_at", d.now()).Error; err != nil {
				return err
			}
		}
		for _, id := range ids {
			if !slices.Contains(paid, id) {
				in[id] = st.Limits()
			}
		}
	}
	trial.Set(in)
	return nil
}

// KeepLimits keeps Limit's list current until ctx ends: at once when what is
// paid for changed, and each minute.
func KeepLimits(ctx context.Context, d func() Deps, changed <-chan struct{}) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-tick.C:
		}
		if err := Limit(ctx, d()); err != nil && ctx.Err() == nil {
			log.Warn(ctx, "which tenants are in their trial cannot be read: %v", err)
		}
	}
}

const (
	invitesBucket = "signup_invites"
	invitesKept   = 48 * time.Hour
)

// Invite counts one mail to somebody outside that a tenant has Axiom send in
// its own name, and refuses it once a trial sent its day's.
func Invite(ctx context.Context, js jetstream.JetStream, tenant uint64, now time.Time) error {
	l, ok := trial.Of(tenant)
	if !ok || l.Invites <= 0 {
		return nil
	}
	kv, err := guest.KV(ctx, js, invitesBucket, "How many invitations each tenant in its free trial had mailed, by day (forge 88k-5)", invitesKept)
	if err != nil {
		return err
	}
	ok, err = count(ctx, kv, strconv.FormatUint(tenant, 10)+"."+now.UTC().Format("20060102"), l.Invites)
	if err == nil && !ok {
		return trial.Refuse("trial_invites", "A free trial sends up to %d invitations a day, and today's are sent.", l.Invites)
	}
	return err
}

// count adds one to key, unless it is at most already, in any number of
// processes.
func count(ctx context.Context, kv jetstream.KeyValue, key string, most int) (bool, error) {
	for range tries {
		n, rev := 0, uint64(0)
		switch e, err := kv.Get(ctx, key); {
		case err == nil:
			n, _ = strconv.Atoi(string(e.Value()))
			rev = e.Revision()
		case !errors.Is(err, jetstream.ErrKeyNotFound):
			return false, err
		}
		if n >= most {
			return false, nil
		}
		var err error
		v := []byte(strconv.Itoa(n + 1))
		if rev == 0 {
			_, err = kv.Create(ctx, key, v)
		} else {
			_, err = kv.Update(ctx, key, v, rev)
		}
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) {
			return false, err
		}
	}
	return false, errBusy
}
