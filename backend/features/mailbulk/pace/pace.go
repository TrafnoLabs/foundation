// Package pace is bulk email's shared rate limiter (forge 62c-1c): a
// connection's daily cap and per-second pace, kept in the tenant's
// JetStream KV and taken by compare-and-set, so every process sending
// through one connection shares them and none exceeds them. A grant is
// reserved when it is given: send what was granted, at the wait given.
package pace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// MaxWait is the longest a grant waits; past it nothing is reserved and
// ResumeAt says when to ask again.
const MaxWait = 4 * time.Minute

// Bucket is a tenant's pace bucket.
func Bucket(tenant uint64) string { return fmt.Sprintf("mailbulk_pace_%d", tenant) }

// Limits are a connection's: Daily sends a UTC day (0 for none), PerSecond
// sends a second (0 for no pace).
type Limits struct {
	Daily     int
	PerSecond float64
}

// Grant is what a Take gave.
type Grant struct {
	Granted   int       `json:"granted"`   // send this many now (after Wait)
	Wait      int64     `json:"waitMs"`    // milliseconds to wait before sending
	UsedToday int       `json:"usedToday"` // sends counted today, this grant's included
	ResumeAt  time.Time `json:"resumeAt"`  // when Granted is 0: when to ask again
}

type state struct {
	Day  string `json:"day"`
	Used int    `json:"used"`
	Next int64  `json:"next"` // unix ms when the next send may go
}

// Open gives (making it) the tenant's pace bucket.
func Open(ctx context.Context, js jetstream.JetStream, tenant uint64) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, Bucket(tenant))
	if err == nil {
		return kv, nil
	}
	kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: Bucket(tenant), History: 1, Description: "Bulk email's daily caps and pace per connection"}))
	if errors.Is(err, jetstream.ErrBucketExists) {
		return js.KeyValue(ctx, Bucket(tenant))
	}
	return kv, err
}

func key(connection string) string {
	var b strings.Builder
	for _, c := range connection {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	return "c." + b.String()
}

// Take asks for n sends through connection at now.
func Take(ctx context.Context, kv jetstream.KeyValue, connection string, n int, l Limits, now time.Time) (Grant, error) {
	now = now.UTC()
	if n <= 0 {
		return Grant{}, nil
	}
	k := key(connection)
	today := now.Format("20060102")
	for try := 0; try < 50; try++ {
		var st state
		var rev uint64
		e, err := kv.Get(ctx, k)
		switch {
		case err == nil:
			_ = json.Unmarshal(e.Value(), &st)
			rev = e.Revision()
		case errors.Is(err, jetstream.ErrKeyNotFound):
		default:
			return Grant{}, err
		}
		if st.Day != today {
			st.Day, st.Used = today, 0
		}
		g := n
		if l.Daily > 0 && st.Used+g > l.Daily {
			g = l.Daily - st.Used
		}
		if g <= 0 {
			y, m, d := now.Date()
			return Grant{UsedToday: st.Used, ResumeAt: time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)}, nil
		}
		nowMs := now.UnixMilli()
		start := max(nowMs, st.Next)
		if time.Duration(start-nowMs)*time.Millisecond > MaxWait {
			return Grant{UsedToday: st.Used, ResumeAt: time.UnixMilli(start).UTC()}, nil
		}
		st.Used += g
		if l.PerSecond > 0 {
			st.Next = start + int64(float64(g)*1000/l.PerSecond)
		}
		raw, _ := json.Marshal(st)
		if rev == 0 {
			_, err = kv.Create(ctx, k, raw)
		} else {
			_, err = kv.Update(ctx, k, raw, rev)
		}
		if err == nil {
			return Grant{Granted: g, Wait: start - nowMs, UsedToday: st.Used}, nil
		}
		if !errors.Is(err, jetstream.ErrKeyExists) && !isWrongSeq(err) {
			return Grant{}, err
		}
	}
	return Grant{}, errors.New("the pace is too busy: try again")
}

func isWrongSeq(err error) bool {
	var ae *jetstream.APIError
	return (errors.As(err, &ae) && ae.ErrorCode == jetstream.JSErrCodeStreamWrongLastSequence) || strings.Contains(err.Error(), "wrong last sequence")
}
