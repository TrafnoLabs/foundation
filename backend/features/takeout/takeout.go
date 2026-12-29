// Package takeout makes one person's copy of what is in a tenant (forge
// 88k-11, documentation/MultiTenant.md › Taking your things with you): a zip
// that anybody can read, written in the background as that person, so it
// never holds what they may not read. Whatever keeps something people would
// want to take contributes a Part.
package takeout

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/nats-io/nats.go/jetstream"
	"gorm.io/gorm"
)

// Part writes one kind of thing into the zip.
type Part struct {
	extensions.Descriptor
	// Title says what it writes, for whoever waits.
	Title string
	// About says in the zip's first page what is in its folder.
	About string
	// Whole parts are left out of what a person made themselves.
	Whole bool
	Write func(j *Job) error
}

// Parts are contributed by whatever keeps things people take with them.
var Parts = extensions.NewPoint[Part]("identity.takeout", "What a person can take with them from a tenant as one download")

// Job is one zip being written, as the person it is for.
type Job struct {
	features.ServiceArgs
	Mine  bool
	Items int // files written, and records in them

	zip      *zip.Writer
	names    map[string]int
	warnings []string
}

// Create begins a file; it is written until the next one begins. A name
// taken already gets a number.
func (j *Job) Create(name string, at time.Time) (io.Writer, error) {
	if err := j.Context().Err(); err != nil {
		return nil, err
	}
	parts := strings.Split(name, "/")
	for i, p := range parts {
		parts[i] = Safe(p)
	}
	name = strings.Join(parts, "/")
	key := strings.ToLower(name)
	n := j.names[key]
	j.names[key]++
	if n > 0 {
		ext := path.Ext(name)
		name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), n+1, ext)
	}
	return j.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: at})
}

// Warn says in the zip's first page what is missing.
func (j *Job) Warn(format string, a ...any) {
	if len(j.warnings) < 100 {
		j.warnings = append(j.warnings, fmt.Sprintf(format, a...))
	}
}

var unsafeName = regexp.MustCompile(`[\x00-\x1f<>:"/\\|?*]+`)

// Safe is a name every system takes as one file or folder.
func Safe(name string) string {
	ext := path.Ext(name)
	if len(ext) > 12 {
		ext = ""
	}
	base := strings.TrimLeft(unsafeName.ReplaceAllString(strings.TrimSuffix(name, ext), " "), ". ")
	if r := []rune(base); len(r) > 80 {
		base = string(r[:80])
	}
	if base = strings.TrimSpace(base); base == "" {
		base = "Untitled"
	}
	return base + strings.TrimRight(unsafeName.ReplaceAllString(ext, ""), ". ")
}

// tries is how often a zip is begun before the person is told it failed: of
// what somebody made who can no longer ask for it, many more, further and
// further apart.
func tries(e identity.Export) int {
	if e.Parting {
		return 30
	}
	return 3
}

// Maker is a process's part in making them. Processes share the work by a
// lease on each row.
type Maker struct {
	DB       *gorm.DB // the application database
	Registry *extensions.Registry
	// JetStream is the tenant's.
	JetStream func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)
	// Ready tells the person.
	Ready func(ctx context.Context, e identity.Export, ok bool)
	Lease time.Duration
	Now   func() time.Time
}

func (m *Maker) now() time.Time {
	if m.Now != nil {
		return m.Now().UTC()
	}
	return time.Now().UTC()
}

func (m *Maker) lease() time.Duration {
	if m.Lease > 0 {
		return m.Lease
	}
	return 5 * time.Minute
}

func bucket(tenant uint64) string { return removal.ExportsBucket(tenant) }

func (m *Maker) store(ctx context.Context, tenant uint64) (jetstream.ObjectStore, error) {
	js, err := m.JetStream(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return js.CreateOrUpdateObjectStore(ctx, natsd.Object(jetstream.ObjectStoreConfig{
		Bucket: bucket(tenant), Description: "What people take with them as a download, kept 7 days, or 14 once they left a personal tenant", Storage: jetstream.FileStorage, TTL: identity.KeepParting,
	}))
}

// Open opens a ready export's file (identity.SetExportFile).
func (m *Maker) Open(ctx context.Context, e identity.Export) (io.ReadCloser, bool, error) {
	b, err := m.store(ctx, e.TenantID)
	if err != nil {
		return nil, false, err
	}
	r, err := natsd.GetObject(ctx, b, strconv.FormatUint(e.ID, 10))
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, false, nil
	}
	return r, err == nil, err
}

// Sweep makes what waits, one after the other, and forgets old ones.
func (m *Maker) Sweep(ctx context.Context) error {
	now := m.now()
	if err := m.forget(ctx, now); err != nil {
		return err
	}
	var rows []identity.Export
	if err := m.DB.WithContext(ctx).Where("state IN ? AND lease_until < ?", []string{identity.ExportWaiting, identity.ExportRunning}, now).Order("asked_at").Find(&rows).Error; err != nil {
		return err
	}
	var errs []error
	for _, e := range rows {
		if ctx.Err() != nil {
			break
		}
		if !tenancy.Closed(e.TenantID) {
			errs = append(errs, m.make(ctx, e))
		}
	}
	return errors.Join(errs...)
}

// forget drops what nobody can fetch any more.
func (m *Maker) forget(ctx context.Context, now time.Time) error {
	var old []identity.Export
	err := m.DB.WithContext(ctx).Where("(parting = ? AND ready_at < ?) OR (parting = ? AND ready_at < ?) OR (state = ? AND asked_at < ?)",
		false, now.Add(-identity.KeepExport), true, now.Add(-identity.KeepParting), identity.ExportFailed, now.Add(-identity.KeepExport)).Find(&old).Error
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range old {
		if e.State == identity.ExportReady && !tenancy.Gone(e.TenantID) {
			b, err := m.store(ctx, e.TenantID)
			if err == nil {
				err = b.Delete(ctx, strconv.FormatUint(e.ID, 10))
			}
			if err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
				errs = append(errs, err) // the next look tries again
				continue
			}
		}
		errs = append(errs, m.DB.WithContext(ctx).Delete(&identity.Export{}, e.ID).Error)
	}
	return errors.Join(errs...)
}

func (m *Maker) make(ctx context.Context, e identity.Export) error {
	now := m.now()
	row := func() *gorm.DB { return m.DB.WithContext(ctx).Model(&identity.Export{}).Where("id = ?", e.ID) }
	res := row().Where("state = ? AND lease_until < ?", e.State, now).
		Updates(map[string]any{"state": identity.ExportRunning, "lease_until": now.Add(m.lease()), "attempts": gorm.Expr("attempts + 1")})
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error // another process is at it
	}
	e.Attempts++
	if e.Attempts > tries(e) { // it took the server down with it each time
		return m.failed(ctx, row(), e, errors.New("it never ended"))
	}
	work, stop := context.WithCancel(ctx)
	defer stop()
	go func() { // the lease holds while it is written, and it ends when the person is gone
		tick := time.NewTicker(m.lease() / 4)
		defer tick.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-tick.C:
				res := row().Where("state = ?", identity.ExportRunning).Update("lease_until", m.now().Add(m.lease()))
				if (res.Error == nil && res.RowsAffected == 0) || tenancy.Closed(e.TenantID) {
					stop()
					return
				}
			}
		}
	}()
	var size int64
	var items int
	in, err := identity.InTenant(m.DB.WithContext(ctx), e.TenantID, e.UserID)
	if err == nil && !in && !e.Parting { // they left, or were taken out, meanwhile
		stop()
		return row().Updates(map[string]any{"state": identity.ExportFailed, "step": "", "error": "You are no longer in this tenant."}).Error
	}
	if err == nil {
		size, items, err = m.write(work, e, func(step string) { _ = row().Update("step", step).Error })
	}
	stop()
	if ctx.Err() != nil {
		return nil // the server stops: its lease runs out and another begins again
	}
	done := m.now()
	if err != nil {
		if e.Attempts >= tries(e) {
			return m.failed(ctx, row(), e, err)
		}
		return errors.Join(fmt.Errorf("export %d: %w", e.ID, err),
			row().Updates(map[string]any{"step": "", "state": identity.ExportWaiting, "lease_until": done.Add(time.Duration(max(e.Attempts-2, 1)) * time.Minute)}).Error)
	}
	res = row().Where("state = ?", identity.ExportRunning).Updates(map[string]any{"step": "", "error": "", "state": identity.ExportReady, "ready_at": done, "size": size, "items": items})
	if res.Error == nil && res.RowsAffected > 0 && m.Ready != nil {
		e.State, e.ReadyAt = identity.ExportReady, &done
		m.Ready(ctx, e, true)
	}
	return res.Error
}

// failed gives up, and tells the person.
func (m *Maker) failed(ctx context.Context, row *gorm.DB, e identity.Export, why error) error {
	said := "It could not be made. Try again, and tell whoever runs Axiom if it fails again."
	if e.Parting {
		said = "It could not be made. Tell whoever runs Axiom: what you made is still there."
	}
	res := row.Updates(map[string]any{"step": "", "state": identity.ExportFailed, "error": said})
	if res.Error == nil && res.RowsAffected > 0 && m.Ready != nil {
		m.Ready(ctx, e, false)
	}
	return errors.Join(fmt.Errorf("export %d failed for good: %w", e.ID, why), res.Error)
}

// write streams the zip into the tenant's bucket.
func (m *Maker) write(ctx context.Context, e identity.Export, step func(string)) (size int64, items int, err error) {
	b, err := m.store(ctx, e.TenantID)
	if err != nil {
		return 0, 0, err
	}
	r, w := io.Pipe()
	if e.Parting {
		ctx = authz.WithKept(ctx, e.ReadAs())
	}
	j := &Job{Mine: e.Mine, zip: zip.NewWriter(w), names: map[string]int{},
		ServiceArgs: features.ServiceArgs{Ctx: ctx, Principal: features.Principal{Kind: features.PrincipalUser, UserID: e.UserID, TenantID: e.TenantID}}}
	written := make(chan error, 1)
	go func() {
		err := m.fill(j, step)
		_ = w.CloseWithError(err) // nil ends the file
		written <- err
	}()
	info, err := b.Put(ctx, jetstream.ObjectMeta{Name: strconv.FormatUint(e.ID, 10)}, r)
	_ = r.CloseWithError(errors.New("the file could not be kept"))
	if werr := <-written; werr != nil || err != nil {
		return 0, 0, errors.Join(werr, err)
	}
	return int64(info.Size), j.Items, nil
}

// person writes who it is for.
func (m *Maker) person(j *Job) error {
	var u identity.User
	if err := m.DB.WithContext(j.Context()).First(&u, j.Principal.UserID).Error; err != nil {
		return err
	}
	var t identity.Tenant
	if err := m.DB.WithContext(j.Context()).First(&t, j.Principal.TenantID).Error; err != nil {
		return err
	}
	w, err := j.Create("Your account.json", m.now())
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{"id": strconv.FormatUint(u.ID, 10), "username": u.Username, "name": u.DisplayName, "email": u.Email, "timeZone": u.Zone, "accountSince": u.CreatedAt.UTC(),
		"tenant": map[string]any{"id": strconv.FormatUint(t.ID, 10), "name": t.Name}})
}

func (m *Maker) fill(j *Job, step func(string)) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	if err := m.person(j); err != nil {
		return err
	}
	about := []string{"- **Your account.json**: your name and how you are reached."}
	for _, p := range Parts.All(m.Registry) {
		if p.Whole && j.Mine {
			continue
		}
		step(p.Title)
		before := j.Items
		if err := p.Write(j); err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
		if j.Items > before {
			about = append(about, "- "+p.About)
		}
	}
	w, err := j.Create("Read me first.md", m.now())
	if err != nil {
		return err
	}
	what := "everything you could read in this tenant"
	if j.Mine {
		what = "what you made in this tenant"
	}
	text := fmt.Sprintf("# Your things from Axiom\n\nThis is %s on %s.\n\n", what, m.now().Format("2 January 2006"))
	if j.Items == 0 {
		text += "There was nothing in it yet.\n\n"
	}
	text += strings.Join(about, "\n") + "\n"
	if len(j.warnings) > 0 {
		text += "\n## Not in it\n\n- " + strings.Join(j.warnings, "\n- ") + "\n"
	}
	if _, err := io.WriteString(w, text); err != nil {
		return err
	}
	return j.zip.Close()
}
