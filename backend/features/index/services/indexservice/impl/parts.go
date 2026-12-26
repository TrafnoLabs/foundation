package impl

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
)

// part is something else search covers (Chronicle entries, records), whose
// own feature reindexes it. One run goes at a time; asking during one has
// another follow it.
type part struct {
	id      string
	reindex func(ctx context.Context, force bool) error
	again   time.Duration // before the first retry; each later one waits twice as long
	wake    chan struct{}

	mu      sync.Mutex
	asked   bool
	force   bool
	running bool
	problem string
}

func newPart(id string, reindex func(ctx context.Context, force bool) error) *part {
	return &part{id: id, reindex: reindex, again: time.Minute, wake: make(chan struct{}, 1)}
}

func (p *part) ask(force bool) {
	p.mu.Lock()
	p.asked, p.force = true, p.force || force
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *part) status() indexservice.PartStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	return indexservice.PartStatus{ID: p.id, Running: p.running || p.asked, Problem: p.problem}
}

// run reindexes each time it is asked, until ctx ends. A run that fails is
// tried again after 1, 2, 4… minutes, up to maxTries in a row, only for what
// is still missing.
func (p *part) run(ctx context.Context) {
	tries := 0
	var retry <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
			tries = 0
		case <-retry:
		}
		retry = nil
		p.mu.Lock()
		force := p.force
		p.asked, p.force, p.running = false, false, true
		p.mu.Unlock()
		err := p.reindex(ctx, force)
		p.mu.Lock()
		p.running, p.problem = false, ""
		if err != nil {
			p.problem = err.Error()
		}
		p.mu.Unlock()
		if err != nil {
			log.Tags("reindex").Log(ctx, slog.LevelWarn, err, "%s are not all indexed", p.id)
			if tries < maxTries {
				retry = time.After(p.again << tries)
				tries++
			}
		}
	}
}

// settling is a reindex of the Volumes whose files are being worked
// through; once none is left, the chunks other models embedded are dropped.
type settling struct {
	mu         sync.Mutex
	tenants    []uint64
	model      string
	dimensions int
	pending    bool
	failures   map[string]string // file -> why it is not indexed whole
}

// after has the worker settle tenants once the queue is empty.
func (s *settling) after(tenants []uint64, model string, dimensions int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tenants, s.model, s.dimensions, s.pending = tenants, model, dimensions, true
}

// note keeps why file could not be indexed whole, until it can or is gone.
func (s *settling) note(file string, f *features.ServiceResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f == nil || f.Code == http.StatusNotFound {
		delete(s.failures, file)
		return
	}
	if s.failures == nil {
		s.failures = map[string]string{}
	}
	s.failures[file] = f.Message
}

func (s *settling) status() (running bool, problem string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch n := len(s.failures); n {
	case 0:
	case 1:
		for _, why := range s.failures {
			problem = "1 file is not embedded: " + why
		}
	default:
		for _, why := range s.failures {
			problem = fmt.Sprintf("%d files are not embedded, one because: %s", n, why)
			break
		}
	}
	return s.pending, problem
}

// settleNow drops the chunks of other embedding models, when a reindex has
// just gone through its files. A file that could not be embedded is in the
// new model's table for keywords, and is tried again.
func (s *service) settleNow(ctx context.Context) {
	w := &s.settling
	w.mu.Lock()
	tenants, model, dimensions, pending := w.tenants, w.model, w.dimensions, w.pending
	w.pending = false
	w.mu.Unlock()
	if !pending || s.settle == nil {
		return
	}
	for _, tenant := range tenants {
		if err := s.settle(ctx, tenant, model, dimensions); err != nil {
			log.Tags("reindex").Log(ctx, slog.LevelWarn, err, "cannot drop the chunks of other embedding models")
		}
	}
}
