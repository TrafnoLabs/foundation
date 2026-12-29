package guest

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/nats-io/nats.go/jetstream"
)

// digestsBucket holds which guest got which day's digest (forge 68d-2), in
// the services account: <user>.<period> (an hour, a date or a week in their
// zone), created once.
const digestsBucket = "identity_guest_digests"

// DigestHour is the hour, in the guest's own zone, from which their day's
// digest goes out.
const DigestHour = 8

// Unseen is one thing a guest has not seen in a tenant: an unread
// notification (a mention or a reply).
type Unseen struct {
	Title, Body, Link string
	At                time.Time
}

// DigestDeps are what the daily mention digest needs (forge 68d-2).
type DigestDeps struct {
	Deps
	// Unseen lists a guest's unread notifications in one tenant made since
	// a time, read as the guest there.
	Unseen func(ctx context.Context, user, tenant uint64, since time.Time) ([]Unseen, error)
	// Link makes the guest client's address of a notification's link in a
	// tenant; empty leaves links out.
	Link func(ctx context.Context, tenant uint64, link string) string
	// Host is the guest host the digest's settings link points at; empty
	// leaves the link out.
	Host func(ctx context.Context) string
}

// SendDigests sends each guest whose digest is not off (Q11: daily unless
// they change it), once its period is due in their zone, one email through
// the deployment's sender with what they have not seen in that period
// across their tenants: hourly every hour, daily from DigestHour, weekly
// from DigestHour on their day. Every process may run it: the period's key
// in identity_guest_digests is created by one only, so a guest gets one
// digest a period however many sweep. It gives how many it sent.
func SendDigests(ctx context.Context, d DigestDeps) (int, error) {
	if d.Send == nil || d.Unseen == nil || d.JetStream == nil {
		return 0, nil
	}
	var users []identity.User
	guests := d.DB.Model(&identity.Membership{}).Select("user_id").Where("kind = ?", identity.KindGuest)
	if err := d.DB.WithContext(ctx).Where("digest <> ? AND disabled = ? AND id IN (?)", identity.DigestOff, false, guests).Find(&users).Error; err != nil {
		return 0, err
	}
	if len(users) == 0 {
		return 0, nil
	}
	kv, err := kvOf(ctx, d.JetStream, digestsBucket, "Which guest got which period's mention digest", 9*24*time.Hour)
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, u := range users {
		ok, err := digestOne(ctx, d, kv, u)
		if err != nil {
			errs = append(errs, fmt.Errorf("guest %d: %w", u.ID, err))
		}
		if ok {
			sent++
		}
	}
	return sent, errors.Join(errs...)
}

// digestOne sends u's digest for their day, if it is due and not sent.
func digestOne(ctx context.Context, d DigestDeps, kv jetstream.KeyValue, u identity.User) (bool, error) {
	if u.Email == "" {
		return false, nil
	}
	loc := time.UTC
	if u.Zone != "" {
		if l, err := time.LoadLocation(u.Zone); err == nil {
			loc = l
		}
	}
	now := d.now()
	period, window, due := digestPeriod(u, now.In(loc))
	if !due {
		return false, nil
	}
	tenants, err := identity.GuestTenants(ctx, d.DB, u.ID)
	if err != nil || len(tenants) == 0 {
		return false, err
	}
	key := fmt.Sprintf("%d.%s", u.ID, period)
	if _, err := kv.Create(ctx, key, []byte(now.UTC().Format(time.RFC3339))); err != nil {
		if errors.Is(err, jetstream.ErrKeyExists) {
			return false, nil // sent this period, here or in another process
		}
		return false, err
	}
	since := now.Add(-window)
	var b strings.Builder
	total := 0
	for _, t := range tenants {
		items, err := d.Unseen(ctx, u.ID, t.ID, since)
		if err != nil || len(items) == 0 {
			continue
		}
		sort.Slice(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
		name := t.Name
		if name == "" {
			name = "Everyone"
		}
		fmt.Fprintf(&b, "%s\n", name)
		for _, it := range items {
			total++
			fmt.Fprintf(&b, "- %s", it.Title)
			if it.Body != "" {
				fmt.Fprintf(&b, ": %s", oneLine(it.Body, 140))
			}
			if d.Link != nil && it.Link != "" {
				if l := d.Link(ctx, t.ID, it.Link); l != "" {
					fmt.Fprintf(&b, "\n  %s", l)
				}
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if total == 0 {
		return false, nil // nothing new: the day's key stays, so nothing is sent today
	}
	subject := fmt.Sprintf("%d new mention", total)
	if total != 1 {
		subject += "s"
	}
	body := b.String() + "You get this " + everyWord(identity.DigestOf(u)) + " as a guest of these spaces."
	if d.Host != nil {
		if host := d.Host(ctx); host != "" {
			if tok, err := DigestToken(ctx, d.JetStream, u.ID); err == nil {
				body += "\nClick here to disable or change the frequency of these digests: https://" + host + "/digest/" + tok
			}
		}
	}
	body += "\n"
	if err := d.Send(ctx, Message{To: u.Email, Subject: subject, Body: body}); err != nil {
		// let a later sweep try again
		_ = kv.Delete(ctx, key)
		return false, err
	}
	return true, nil
}

// oneLine is s on one line, cut to at most n runes.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// digestPeriod names the period a digest at local time covers, how long it
// is, and whether its digest is due now.
func digestPeriod(u identity.User, local time.Time) (string, time.Duration, bool) {
	switch identity.DigestOf(u) {
	case identity.DigestHourly:
		return local.Format("2006-01-02T15"), time.Hour, true
	case identity.DigestWeekly:
		y, w := local.ISOWeek()
		return fmt.Sprintf("%d-W%02d", y, w), 7 * 24 * time.Hour, int(local.Weekday()) == u.DigestDay && local.Hour() >= DigestHour
	case identity.DigestOff:
		return "", 0, false
	}
	return local.Format("2006-01-02"), 24 * time.Hour, local.Hour() >= DigestHour
}

func everyWord(freq string) string {
	switch freq {
	case identity.DigestHourly:
		return "every hour"
	case identity.DigestWeekly:
		return "once a week"
	}
	return "once a day"
}
