package reader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
)

// Place is where somebody is in a book: theirs alone, never shown to its
// author or anybody else, but for a Visit with Moved, which tells its reader
// so.
type Place struct {
	Page  int       `json:"page"`
	Block int       `json:"block"`
	At    time.Time `json:"at"`
	// Of is the file it is a place in, Text how its paragraph begins and
	// Percent how far it is, kept for a book whose text may be replaced
	// (Visit.Book).
	Of      string `json:"of,omitempty"`
	Text    string `json:"text,omitempty"`
	Percent int    `json:"percent,omitempty"`
}

var tokenRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// bucket is where a tenant's places are kept, and the global tenant's
// where every person's look is, since it is the same in every tenant.
func (s *Server) bucket(ctx context.Context, tenant uint64) (jetstream.KeyValue, error) {
	if s.deps().JetStreamFor == nil {
		return nil, nil
	}
	js, err := s.deps().JetStreamFor(ctx, tenant)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("reader_%d", tenant)
	kv, err := js.KeyValue(ctx, name)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		return js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, Description: "Where each person is in the books they read, and how they have them drawn"}))
	}
	return kv, err
}

func (s *Server) load(ctx context.Context, tenant uint64, key string, v any) bool {
	kv, err := s.bucket(ctx, tenant)
	if err != nil || kv == nil {
		if err != nil {
			log.Warn(ctx, "cannot open a reader's settings: %v", err)
		}
		return false
	}
	e, err := kv.Get(ctx, key)
	if err != nil {
		if !errors.Is(err, jetstream.ErrKeyNotFound) {
			log.Warn(ctx, "cannot read a reader's settings: %v", err)
		}
		return false
	}
	return json.Unmarshal(e.Value(), v) == nil
}

func (s *Server) store(ctx context.Context, tenant uint64, key string, v any) error {
	kv, err := s.bucket(ctx, tenant)
	if err != nil || kv == nil {
		return err
	}
	raw, _ := json.Marshal(v)
	_, err = kv.Put(ctx, key, raw)
	return err
}

func (s *Server) look(ctx context.Context, v Visit) Look {
	l := firstLook()
	if v.Browser != nil {
		if !v.Browser.load(lookCookie, &l) {
			return firstLook()
		}
		return l.clean()
	}
	if tokenRE.MatchString(v.Reader) {
		s.load(ctx, features.GlobalTenantID, "look."+v.Reader, &l)
	}
	return l.clean()
}

func (s *Server) keepLook(ctx context.Context, v Visit, l Look) error {
	if v.Browser != nil {
		v.Browser.store(lookCookie, v.Browser.look, l)
		return nil
	}
	if !tokenRE.MatchString(v.Reader) {
		return nil
	}
	return s.store(ctx, features.GlobalTenantID, "look."+v.Reader, l)
}

// placeKey is where a place is kept: by the file, so the same book is at the
// same place wherever it is read, or by the name of a book whose file may be
// replaced.
func placeKey(v Visit, b *opened) (string, bool) {
	name := b.Key
	if v.Book != "" {
		name = v.Book
	}
	return "place." + v.Reader + "." + name, tokenRE.MatchString(v.Reader) && tokenRE.MatchString(name)
}

func (s *Server) place(ctx context.Context, v Visit, b *opened) (Place, bool) {
	var p Place
	if v.Browser != nil {
		if !v.Browser.load(placeCookie, &p) {
			return Place{}, false
		}
		p.Block, p.Percent = max(p.Block, 0), min(max(p.Percent, 0), 100)
	} else if key, ok := placeKey(v, b); !ok || !s.load(ctx, v.Tenant, key, &p) {
		return Place{}, false
	}
	if p.Of != "" && p.Of != b.Key {
		p = b.moved(p)
	}
	if p.Page < 0 || p.Page >= len(b.Pages) {
		return Place{}, false
	}
	return p, true
}

// quoted is how many letters of a paragraph tell it from the others.
const quoted = 120

func quote(text string) string {
	r := []rune(text)
	return string(r[:min(len(r), quoted)])
}

func (b *opened) text(page, block int) string {
	if page < 0 || page >= len(b.Pages) || block < 0 || block >= len(b.Pages[page].Blocks) {
		return ""
	}
	return quote(b.Pages[page].Blocks[block])
}

// moved finds a place of another text of this book in this one: the same
// paragraph, the nearest when several begin alike, else as far into the book
// as it was.
func (b *opened) moved(p Place) Place {
	if p.Page == 0 && p.Block == 0 {
		return p // still at the cover, which has no words to know it by
	}
	best, off := p, 101
	for n, page := range b.Pages {
		for k := range page.Blocks {
			if p.Text == "" || b.text(n, k) != p.Text {
				continue
			}
			d := b.percent(n, b.at(n, k)) - p.Percent
			if d = max(d, -d); d < off {
				best.Page, best.Block, off = n, k, d
			}
		}
	}
	if off <= 100 {
		return best
	}
	best.Page, best.Block = 0, 0
	for n, page := range b.Pages {
		for k := range page.Blocks {
			if b.percent(n, b.at(n, k)) > p.Percent {
				return best
			}
			best.Page, best.Block = n, k
		}
	}
	return best
}

// keepPlace keeps where a reader is; percent is how far that is as their
// page has it, or below zero.
func (s *Server) keepPlace(ctx context.Context, v Visit, b *opened, page, block, percent int) error {
	key, ok := placeKey(v, b)
	if !ok && v.Browser == nil || page < 0 || page >= len(b.Pages) {
		return nil
	}
	p := Place{Page: page, Block: min(max(block, 0), max(len(b.Pages[page].Blocks)-1, 0)), At: s.now()}
	p.Percent = b.percent(p.Page, b.at(p.Page, p.Block))
	if v.Book != "" {
		p.Of, p.Text = b.Key, b.text(p.Page, p.Block)
	}
	if v.Browser != nil {
		v.Browser.store(placeCookie, v.Browser.book, p)
	} else if err := s.store(ctx, v.Tenant, key, p); err != nil {
		return err
	}
	if v.Moved != nil {
		if percent < 0 {
			percent = p.Percent
		}
		v.Moved(ctx, percent)
	}
	return nil
}
