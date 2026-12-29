// Package trial is what this process knows about tenants in their free
// trial (forge 88k-5b, documentation/SignUp.md › What a trial may do): how
// much each may have of what costs others something. A tenant that pays,
// was invited or was made by hand has no such limit, and neither has any
// where nobody signs up. features/signup keeps the list current in every
// process; a feature asks here before it gives, and answers with the
// refusal as it is, since that says how to lift it.
package trial

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SgtFlame/foundation/backend/features/logging"
)

var log = logging.In("trial")

// Limits are what one tenant may have while it tries Axiom. 0 is no limit.
type Limits struct {
	Members     int
	Guests      int
	Invites     int // mailed from Axiom's own servers, a day
	StorageMB   int
	Assignments int // working at once
	Jobs        int // running at once, those of assignments among them
}

// ErrLimit is what every refusal here is.
var ErrLimit = errors.New("a limit of the free trial")

// Lift is how a limit is lifted, said after every refusal.
const Lift = "An owner lifts this with Start now, in Administration › Tenants › Applications."

var known atomic.Pointer[map[uint64]Limits]

// TurnGraph is the graph of an agent assignment's turn, the job that counts
// as an assignment at work.
const TurnGraph = "assignments-turn"

// Set replaces what is known.
func Set(all map[uint64]Limits) { known.Store(&all) }

// Of gives a tenant's limits; ok is false for one that has none.
func Of(tenant uint64) (l Limits, ok bool) {
	if m := known.Load(); m != nil {
		l, ok = (*m)[tenant]
	}
	return l, ok
}

// In tells whether the tenant is in its free trial.
func In(tenant uint64) bool { _, ok := Of(tenant); return ok }

// Refuse is a refusal a person reads: what may not be done, then Lift.
func Refuse(code, format string, args ...any) error {
	return Again(code, fmt.Sprintf(format, args...)+" "+Lift)
}

// StorageCode is the code of Room's refusal.
const StorageCode = "trial_storage"

// Again is a refusal that came over the bus, as it was there.
func Again(code, text string) error {
	return log.Code(code).Public(text).Wrap(fmt.Errorf("%s (%w)", text, ErrLimit))
}

// Refused tells whether err is a refusal of this package's.
func Refused(err error) bool { return errors.Is(err, ErrLimit) }

// Mail refuses to send from Axiom's own servers for a tenant in its trial:
// one spammer would spoil their name for everybody.
func Mail(tenant uint64) error {
	if !In(tenant) {
		return nil
	}
	return Refuse("trial_mail", "Mail from Axiom's own servers begins when the free trial ends. A mailbox of your own that you connect works now.")
}

// JobsOf narrows how many jobs of a tenant run at once on a server.
func JobsOf(tenant uint64, n int) int {
	if l, ok := Of(tenant); ok && l.Jobs > 0 {
		return min(n, l.Jobs)
	}
	return n
}

// Stored measures the bytes a tenant keeps.
type Stored func(ctx context.Context, tenant uint64) (int64, error)

// fresh is how long a measurement is believed; what is added meanwhile
// here is added to it.
const fresh = 30 * time.Second

var storage struct {
	sync.Mutex
	stored Stored
	last   map[uint64]*measured
}

type measured struct {
	bytes int64
	at    time.Time
}

// SetStored gives the measure Room asks; nil limits nothing.
func SetStored(f Stored) {
	storage.Lock()
	defer storage.Unlock()
	storage.stored, storage.last = f, map[uint64]*measured{}
}

// Room refuses to keep more bytes for a tenant whose trial's space is full.
// What cannot be measured is let through: a fault must not stop anybody.
func Room(ctx context.Context, tenant uint64, more int64) error {
	l, ok := Of(tenant)
	if !ok || l.StorageMB <= 0 {
		return nil
	}
	storage.Lock()
	f, m := storage.stored, storage.last[tenant]
	storage.Unlock()
	if f == nil {
		return nil
	}
	if m == nil || time.Since(m.at) > fresh {
		n, err := f(ctx, tenant)
		if err != nil {
			log.With("tenant", tenant).Error(ctx, err, "what a trial keeps cannot be measured; it may keep more")
			return nil
		}
		m = &measured{bytes: n, at: time.Now()}
	}
	storage.Lock()
	defer storage.Unlock()
	if m.bytes+more > int64(l.StorageMB)<<20 {
		return Refuse(StorageCode, "A free trial keeps up to %s of files and Libraries, and this does not fit.", size(l.StorageMB))
	}
	kept := *m
	kept.bytes += more
	storage.last[tenant] = &kept
	return nil
}

// Kept counts what was kept without its size being known before.
func Kept(tenant uint64, bytes int64) {
	if !In(tenant) {
		return
	}
	storage.Lock()
	defer storage.Unlock()
	if m := storage.last[tenant]; m != nil {
		storage.last[tenant] = &measured{bytes: m.bytes + bytes, at: m.at}
	}
}

func size(mb int) string {
	if mb >= 1024 && mb%1024 == 0 {
		return fmt.Sprintf("%d GB", mb/1024)
	}
	return fmt.Sprintf("%d MB", mb)
}
