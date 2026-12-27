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
// author or anybody else.
type Place struct {
	Page  int       `json:"page"`
	Block int       `json:"block"`
	At    time.Time `json:"at"`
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
		return js.CreateOrUpdateKeyValue(ctx, natsd.KV(jetstream.KeyValueConfig{Bucket: name, Description: "Where each person is in the books they read, and how they have them drawn (forge 81n-1)"}))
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
	if tokenRE.MatchString(v.Reader) {
		s.load(ctx, features.GlobalTenantID, "look."+v.Reader, &l)
	}
	return l.clean()
}

func (s *Server) keepLook(ctx context.Context, v Visit, l Look) error {
	if !tokenRE.MatchString(v.Reader) {
		return nil
	}
	return s.store(ctx, features.GlobalTenantID, "look."+v.Reader, l)
}

func (s *Server) place(ctx context.Context, v Visit, b *opened) (Place, bool) {
	var p Place
	if !tokenRE.MatchString(v.Reader) || !s.load(ctx, v.Tenant, "place."+v.Reader+"."+b.Key, &p) || p.Page < 0 || p.Page >= len(b.Pages) {
		return Place{}, false
	}
	return p, true
}

func (s *Server) keepPlace(ctx context.Context, v Visit, b *opened, page, block int) error {
	if !tokenRE.MatchString(v.Reader) || page < 0 || page >= len(b.Pages) {
		return nil
	}
	return s.store(ctx, v.Tenant, "place."+v.Reader+"."+b.Key, Place{Page: page, Block: min(max(block, 0), max(len(b.Pages[page].Blocks)-1, 0)), At: s.now()})
}
