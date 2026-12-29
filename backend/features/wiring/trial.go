package wiring

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	gamefiles "github.com/SgtFlame/foundation/backend/features/game/files"
	"github.com/SgtFlame/foundation/backend/features/identity/guest"
	"github.com/SgtFlame/foundation/backend/features/records/files"
	"github.com/SgtFlame/foundation/backend/features/signup"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"github.com/nats-io/nats.go/jetstream"
)

// limitTrials keeps what this process knows of the tenants in their free
// trial (forge 88k-5b), from before it serves anybody.
func (e *Env) limitTrials(ctx context.Context) error {
	trial.SetStored(e.stored)
	if err := signup.Limit(ctx, e.SignUp()); err != nil {
		signUpLog.Error(ctx, err, "which tenants are in their trial cannot be read; trying again")
	}
	changed, err := e.appsChanged(ctx)
	if err != nil {
		return err
	}
	go signup.KeepLimits(ctx, e.SignUp, changed)
	return nil
}

// stored is what a tenant keeps of its own: uploads, a game's files and its
// Volumes. What Axiom makes of them, such as the index, is not counted.
func (e *Env) stored(ctx context.Context, tenant uint64) (int64, error) {
	var n int64
	if e.JetStreamFor != nil {
		js, err := e.JetStreamFor(ctx, tenant)
		if err != nil {
			return 0, err
		}
		for _, name := range []string{files.Bucket(tenant), files.UploadsBucket(tenant), gamefiles.Bucket(tenant)} {
			b, err := js.ObjectStore(ctx, name)
			if errors.Is(err, jetstream.ErrBucketNotFound) {
				continue
			}
			if err != nil {
				return 0, err
			}
			st, err := b.Status(ctx)
			if err != nil {
				return 0, err
			}
			n += int64(st.Size())
		}
	}
	if e.Storage == nil || e.Storage.Volumes == nil {
		return n, nil
	}
	err := filepath.WalkDir(e.Storage.Volumes(tenant), func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // gone since, or never made
		}
		if err != nil || d.IsDir() {
			return err
		}
		if i, err := d.Info(); err == nil {
			n += i.Size()
		}
		return ctx.Err()
	})
	return n, err
}

// sendForTenant mails somebody outside through the deployment's sender on a
// tenant's behalf; one in its trial has so many a day.
func sendForTenant(ctx context.Context, env *Env, tenant uint64, m guest.Message) error {
	if err := signup.Invite(ctx, env.Identity.JetStream(), tenant, time.Now()); err != nil {
		return err
	}
	return sendDeploymentMail(ctx, env, m)
}
