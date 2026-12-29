package signup_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/apps/catalog"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/signup"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
)

// A trial has its limits until its first payment, and never again; whoever
// subscribed at once, was invited or had their trial's payment fail is told
// apart.
func TestLimits(t *testing.T) {
	s := newServer(t)
	s.st.Members, s.st.StorageGB, s.st.Invites = 3, 1, 5
	ctx := context.Background()
	limit := func() {
		t.Helper()
		if err := signup.Limit(ctx, s.deps); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range []identity.SignUp{{Email: "a", EmailKey: "a", Trial: true, TenantID: 11, State: identity.SignUpDone}, {Email: "b", EmailKey: "b", TenantID: 12, State: identity.SignUpDone},
		{Email: "c", EmailKey: "c", Trial: true, TenantID: 13, State: identity.SignUpDone}, {Email: "d", EmailKey: "d", Trial: true, State: identity.SignUpCard}} {
		if err := s.gdb.Create(&r).Error; err != nil {
			t.Fatal(i, err)
		}
	}
	entitle := func(tenant uint64, status string) {
		t.Helper()
		e := catalog.Entitlement{SellerID: 5, Subscription: fmt.Sprint("sub", tenant), TenantID: tenant}
		if err := s.gdb.Where(&e).Assign(catalog.Entitlement{Status: status}).FirstOrCreate(&e).Error; err != nil {
			t.Fatal(err)
		}
		limit()
	}
	for _, id := range []string{"11", "13"} {
		if err := s.deps.Places.Run(ctx, "s"+id, id+"@x.test", "", "", id, time.Now().AddDate(9, 0, 0)); err != nil {
			t.Fatal(err)
		}
	}
	entitle(11, "trialing")
	entitle(12, "active")
	entitle(13, "pastDue") // the first charge failed: still a trial
	if l, ok := trial.Of(11); !ok || l.Members != 3 || l.StorageMB != 1024 {
		t.Fatalf("a trial: %+v %v", l, ok)
	}
	if trial.In(12) || !trial.In(13) || trial.In(0) || trial.In(1) {
		t.Fatal("who else is in a trial")
	}
	s.st.Members = 4
	limit()
	if l, _ := trial.Of(11); l.Members != 4 {
		t.Error("a changed setting is not taken up")
	}
	was := s.st
	s.st = signup.Settings{}
	if signup.Limit(ctx, s.deps) == nil || !trial.In(11) {
		t.Error("settings that cannot be read lift the limits")
	}
	s.st = was
	entitle(11, "active")
	if trial.In(11) {
		t.Fatal("paid, and still limited")
	}
	if held, err := s.deps.Places.All(ctx); err != nil || len(held) != 1 || held[0].Tenant != "13" {
		t.Errorf("a trial paid for keeps its place: %+v %v", held, err)
	}
	entitle(11, "pastDue")
	if trial.In(11) {
		t.Error("a later payment that failed brings the limits back")
	}

	// Its invitations of a day are counted once, whichever process sends
	js := s.deps.Places.JetStream
	now := time.Date(2027, 2, 1, 23, 0, 0, 0, time.UTC)
	var sent atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			err := signup.Invite(ctx, js, 13, now)
			if err == nil {
				sent.Add(1)
			} else if !trial.Refused(err) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if sent.Load() != 5 {
		t.Errorf("sent %d", sent.Load())
	}
	if err := signup.Invite(ctx, js, 13, now.Add(2*time.Hour)); err != nil {
		t.Errorf("the next day: %v", err)
	}
	for range 7 {
		if err := signup.Invite(ctx, js, 12, now); err != nil {
			t.Fatalf("whoever pays: %v", err)
		}
	}
}
