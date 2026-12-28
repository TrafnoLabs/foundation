// Package calendarbook serves booking pages at /book/<token> (forge 28n-1,
// moved from Go to market's, 62g-2): a visitor opens a page's link without
// an account, sees the free times in their own time zone, answers the
// page's questions and books one; /book/<token>/c/<booking>.<secret> cancels
// it, moves it where the page allows, and gives its calendar file. Whose
// page it is, is its Kind's to say: the letter a token starts with names it.
// A person's own booking pages (Personal, forge 28n-2) are here; Go to
// market's are features/gtm/book.
package calendarbook

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // every process agrees on the visitor's zone

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/tools"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go/jetstream"
)

// Path is where booking pages are served; a page's link is Path + token.
const Path = "/book/"

// JetStreamFor gives a tenant's JetStream.
type JetStreamFor func(ctx context.Context, tenant uint64) (jetstream.JetStream, error)

// ValidID is whether s is a record id a token may name: letters, digits, -
// and _.
func ValidID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// Split reads a token's parts: <letter><tenant>.<page>.<mac>. It says
// nothing of its signature.
func Split(token string) (letter string, tenant uint64, page, mac string, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(parts[0]) < 2 || !ValidID(parts[1]) {
		return "", 0, "", "", false
	}
	t, err := strconv.ParseUint(parts[0][1:], 10, 64)
	return parts[0][:1], t, parts[1], parts[2], err == nil && t > 0
}

// Secret is a new booking's secret, 24 random bytes.
func Secret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Zone is a zone by its IANA name, or nil.
func Zone(name string) *time.Location {
	if name == "" || len(name) > 64 || name == "Local" {
		return nil
	}
	l, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return l
}

// ZoneOr is the zone named, UTC when it is not one.
func ZoneOr(name string) *time.Location {
	if l := Zone(strings.TrimSpace(name)); l != nil {
		return l
	}
	return time.UTC
}

// Embed gives the iframe snippet for a booking page's link.
func Embed(url string) string {
	return fmt.Sprintf(`<iframe src="%s?embed=1" title="Book a meeting" style="width:100%%;min-height:720px;border:0" loading="lazy"></iframe>`, url)
}

// Str is a record's text field.
func Str(r data.Record, field string) string {
	var s string
	_ = json.Unmarshal(r[field], &s)
	return s
}

// Num is a record's number field, or otherwise.
func Num(r data.Record, field string, otherwise int) int {
	var n float64
	if json.Unmarshal(r[field], &n) == nil && n > 0 {
		return int(n)
	}
	return otherwise
}

// Get reads one record as the caller, nil when there is none they may read.
func Get(args features.ServiceArgs, d data.Deps, entity, id string) data.Record {
	raw, _ := json.Marshal(id)
	res, err := data.Find(args, d, data.Query{Entity: entity, Where: map[string]json.RawMessage{"_id": raw}, Limit: 1})
	if err != nil || len(res.Records) == 0 {
		return nil
	}
	return res.Records[0]
}

// CallTool runs one of the caller's tools and gives its content.
func CallTool(all func(features.ServiceArgs) []tools.Tool, args features.ServiceArgs, name string, in any) (map[string]any, error) {
	if all == nil {
		return nil, errors.New("no tools")
	}
	raw, _ := json.Marshal(in)
	for _, t := range all(args) {
		if t.ID == name {
			res, err := t.Run(tools.Call{ServiceArgs: args, ID: "book", Name: name, Args: raw})
			if err != nil {
				return nil, err
			}
			out, _ := json.Marshal(res.Content)
			var m map[string]any
			_ = json.Unmarshal(out, &m)
			return m, nil
		}
	}
	return nil, fmt.Errorf("the tool %s is not installed", name)
}

// Free is a time a page offers, and whose it is.
type Free struct {
	Start  time.Time
	Person string
}

// FreeFrom reads {slots: [{start, person}], problem} as an app's tool gives
// it.
func FreeFrom(out map[string]any) ([]Free, string, error) {
	if e, _ := out["error"].(string); e != "" {
		return nil, "", errors.New(e)
	}
	problem, _ := out["problem"].(string)
	var l []Free
	raw, _ := out["slots"].([]any)
	for _, x := range raw {
		m, _ := x.(map[string]any)
		start, _ := m["start"].(string)
		person := fmt.Sprint(m["person"])
		if at, err := time.Parse(time.RFC3339, start); err == nil && person != "" {
			l = append(l, Free{at.UTC(), person})
		}
	}
	return l, problem, nil
}

// Instant is t as a tool takes it, empty for the zero time.
func Instant(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

type tokens struct {
	Tokens float64   `json:"tokens"`
	At     time.Time `json:"at"`
}

// Take takes one token from the bucket id in kv, refilled at rate a second
// up to burst, by compare-and-set; other public pages share it (forge
// 62f-1).
func Take(ctx context.Context, kv jetstream.KeyValue, id string, rate, burst float64, now time.Time) (bool, time.Duration, error) {
	for try := 0; try < 5; try++ {
		b := tokens{Tokens: burst, At: now}
		var rev uint64
		e, err := kv.Get(ctx, id)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
		case err != nil:
			return false, 0, err
		default:
			rev = e.Revision()
			if json.Unmarshal(e.Value(), &b) != nil {
				b = tokens{Tokens: burst, At: now}
			}
		}
		if dt := now.Sub(b.At).Seconds(); dt > 0 {
			b.Tokens = math.Min(burst, b.Tokens+dt*rate)
		}
		b.At = now
		allowed := b.Tokens >= 1
		if allowed {
			b.Tokens--
		}
		raw, _ := json.Marshal(b)
		if rev == 0 {
			_, err = kv.Create(ctx, id, raw)
		} else {
			_, err = kv.Update(ctx, id, raw, rev)
		}
		if err == nil {
			if allowed {
				return true, 0, nil
			}
			return false, time.Duration((1 - b.Tokens) / rate * float64(time.Second)), nil
		}
	}
	return true, 0, nil
}

// RateBucket opens (making it when missing) a public page's rate limit
// bucket in a tenant's JetStream, keys living an hour.
func RateBucket(ctx context.Context, js jetstream.JetStream, bucket, description string) (jetstream.KeyValue, error) {
	kv, err := js.KeyValue(ctx, bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		kv, err = js.CreateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: bucket, History: 1, TTL: time.Hour, Description: description}))
		if errors.Is(err, jetstream.ErrBucketExists) {
			kv, err = js.KeyValue(ctx, bucket)
		}
	}
	return kv, err
}

// ClientKey is a request's address as one KV key token.
func ClientKey(c *gin.Context) string {
	return strings.NewReplacer(".", "_", ":", "_").Replace(rest.Visitor(c))
}
