package changes

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	"github.com/nats-io/nats.go/jetstream"
)

// kept is a preview as the tenant's KV holds it, under <userId>.<id>, so
// that no other account and no other tenant finds it.
type kept struct {
	User    uint64             `json:"user,string"`
	Title   string             `json:"title,omitempty"`
	Actor   string             `json:"actor,omitempty"`
	Summary string             `json:"summary"`
	Ops     []live.Op          `json:"ops"`
	Events  []bus.PlannedEvent `json:"events"`
	Read    map[string]uint64  `json:"read"`
	// Loose are the paths of texts that differ each time the ops are
	// decided, such as a random token's.
	Loose []string  `json:"loose,omitempty"`
	At    time.Time `json:"at"`    // before it was decided
	Until time.Time `json:"until"` // after
	// Applied is its commit's sequence, once applied.
	Applied uint64 `json:"applied,omitempty"`
	// Final are the commands in it that nothing takes back, and Outside
	// what may send something out once it is applied.
	Final   []string `json:"final,omitempty"`
	Outside []string `json:"outside,omitempty"`
	// TakesBack is the request it takes back; App and Branch what that
	// one's definitions were changed for.
	TakesBack string `json:"takesBack,omitempty"`
	App       string `json:"app,omitempty"`
	Branch    string `json:"branch,omitempty"`
}

// request is the bus's request of the preview, the same in its trials and
// when it is applied.
func (k kept) request(args features.ServiceArgs, id string) bus.Request {
	return bus.Request{ServiceArgs: args, ID: id, RequestID: id, Actor: k.Actor, App: k.App, Branch: k.Branch, Undoes: k.TakesBack}
}

// maxKept is the most a kept preview may take, compressed: a message past
// it belongs in the object store.
const maxKept = 512 << 10

var errTooLarge = errors.New("the preview is too large to keep")

func newID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (d Deps) kv(ctx context.Context, tenant uint64) (jetstream.KeyValue, error) {
	js, err := d.JetStream(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return connectors.KV(ctx, js, natsd.KV(jetstream.KeyValueConfig{Bucket: fmt.Sprintf("change_previews_%d", tenant), History: 1, TTL: Keep,
		Description: "Previews of changes not yet applied: <account>.<preview> → the commands and what they would commit, for 30 minutes"}))
}

func key(args features.ServiceArgs, id string) string {
	return fmt.Sprintf("%d.%s", args.Principal.UserID, id)
}

func (d Deps) put(args features.ServiceArgs, id string, k kept) error {
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	_, _ = z.Write(raw)
	if err := z.Close(); err != nil {
		return err
	}
	if buf.Len() > maxKept {
		return errTooLarge
	}
	kv, err := d.kv(args.Context(), args.Principal.TenantID)
	if err != nil {
		return err
	}
	_, err = kv.Put(args.Context(), key(args, id), buf.Bytes())
	return err
}

func (d Deps) get(args features.ServiceArgs, id string) (k kept, ok bool, err error) {
	if !live.ValidToken(id) {
		return k, false, nil
	}
	kv, err := d.kv(args.Context(), args.Principal.TenantID)
	if err != nil {
		return k, false, err
	}
	e, err := kv.Get(args.Context(), key(args, id))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return k, false, nil
	}
	if err != nil {
		return k, false, err
	}
	z, err := gzip.NewReader(bytes.NewReader(e.Value()))
	if err != nil {
		return k, false, err
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		return k, false, err
	}
	if err := json.Unmarshal(raw, &k); err != nil {
		return k, false, err
	}
	return k, k.User == args.Principal.UserID && len(k.Events) > 0, nil
}

// moved is the positions a comparison needs: what had a value.
func moved(read map[string]uint64) map[string]uint64 {
	out := maps.Clone(read)
	maps.DeleteFunc(out, func(_ string, seq uint64) bool { return seq == 0 })
	return out
}

// mark is a target the commit surely changes under the same id: a
// command's own, rather than one made while deciding.
func (k kept) mark() live.Target {
	for _, e := range k.Events {
		if slices.ContainsFunc(k.Ops, func(o live.Op) bool { return o.Target == e.Target.ID }) {
			return e.Target
		}
	}
	return k.Events[0].Target
}

// loosen compares a second trial's events: what differs must be texts,
// which are then not held to.
func (k kept) loosen(again []bus.PlannedEvent) ([]string, bool) {
	c := k.comparison(k.At, time.Now())
	paths := c.events(k.Events, again)
	return paths, !c.shape
}

// differs says why a plan is not the kept one, empty when it is.
func (k kept) differs(p bus.Plan, now time.Time) string {
	if !maps.Equal(k.Read, moved(p.Read)) {
		return "something it reads or changes has changed"
	}
	c := k.comparison(now, time.Now())
	for _, path := range c.events(k.Events, p.Events) {
		if !slices.Contains(k.Loose, path) {
			return "it would do something else now than it did"
		}
	}
	return ""
}

// comparison holds events decided at one time against the same decided at
// another. Ids and times made while deciding differ by themselves: an id
// made during the preview may stand for one made now, always the same one,
// and a time may have moved on by as long as has passed.
type comparison struct {
	was, till time.Time // when the first was decided
	is, end   time.Time // when the second was
	ids, back map[string]string
	shape     bool // something other than a text differs
	paths     []string
}

func (k kept) comparison(is, end time.Time) *comparison {
	return &comparison{was: k.At, till: k.Until, is: is, end: end, ids: map[string]string{}, back: map[string]string{}}
}

func (c *comparison) events(a, b []bus.PlannedEvent) []string {
	if len(a) != len(b) {
		c.shape = true
		return []string{""}
	}
	for i := range a {
		c.value(strconv.Itoa(i), plain(a[i]), plain(b[i]))
	}
	return c.paths
}

// plain is an event as values, without its op's inverse, which follows
// from the state both were decided against.
func plain(e bus.PlannedEvent) any {
	e.Logged = nil
	raw, _ := json.Marshal(e)
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	_ = d.Decode(&v)
	return v
}

func (c *comparison) differ(path string, text bool) {
	c.paths = append(c.paths, path)
	c.shape = c.shape || !text
}

func (c *comparison) value(path string, a, b any) {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			c.differ(path, false)
			return
		}
		for _, k := range slices.Sorted(maps.Keys(x)) {
			w, ok := y[k]
			if !ok {
				c.differ(path, false)
				return
			}
			c.value(path+"/"+k, x[k], w)
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			c.differ(path, false)
			return
		}
		for i := range x {
			c.value(path+"/"+strconv.Itoa(i), x[i], y[i])
		}
	case string:
		y, ok := b.(string)
		if !ok {
			c.differ(path, false)
		} else if x != y && !c.sameText(x, y) {
			c.differ(path, true)
		}
	case json.Number:
		y, ok := b.(json.Number)
		if !ok || (x != y && !c.sameID(x.String(), y.String()) && !c.sameMillis(x, y)) {
			c.differ(path, false)
		}
	default:
		if a != b {
			c.differ(path, false)
		}
	}
}

var made = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)|\d{15,20}`)

// sameText holds two texts equal but for ids and times made meanwhile.
func (c *comparison) sameText(a, b string) bool {
	if made.ReplaceAllString(a, "\x00") != made.ReplaceAllString(b, "\x00") {
		return false
	}
	x, y := made.FindAllString(a, -1), made.FindAllString(b, -1)
	for i := range x {
		if x[i] != y[i] && !c.sameID(x[i], y[i]) && !c.sameTime(x[i], y[i]) {
			return false
		}
	}
	return true
}

func (c *comparison) sameID(a, b string) bool {
	if known, ok := c.ids[a]; ok {
		return known == b
	}
	if _, taken := c.back[b]; taken || !madeBetween(a, c.was, c.till) || !madeBetween(b, c.is, c.end) {
		return false
	}
	c.ids[a], c.back[b] = b, a
	return true
}

// slack is how far apart the clocks and the deciding itself may put times
// that say the same.
const slack = 30 * time.Second

func (c *comparison) sameTime(a, b string) bool {
	x, err1 := time.Parse(time.RFC3339Nano, a)
	y, err2 := time.Parse(time.RFC3339Nano, b)
	return err1 == nil && err2 == nil && (y.Sub(x)-c.is.Sub(c.was)).Abs() <= slack
}

func (c *comparison) sameMillis(a, b json.Number) bool {
	x, err1 := a.Float64()
	y, err2 := b.Float64()
	return err1 == nil && err2 == nil && x > 1.7e12 && x < 1e13 && math.Abs(y-x-float64(c.is.Sub(c.was).Milliseconds())) <= float64(slack.Milliseconds())
}

// madeBetween reports whether a TSID was made in the time.
func madeBetween(s string, from, to time.Time) bool {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return false
	}
	t := features.TSIDTime(n)
	return !t.Before(from.Add(-2*time.Second)) && !t.After(to.Add(2*time.Second))
}
