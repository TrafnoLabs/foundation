package credits

import (
	"context"
	"sync"

	"github.com/nats-io/nats.go/jetstream"
)

// everybody stands for every tenant's key.
const everybody = "*"

// Counts shares one watch of the bucket among a process's queries, however
// many people look at their credits at once.
type Counts struct {
	mu   sync.Mutex
	subs map[chan string]bool
	stop context.CancelFunc
}

// follow gives the key of each tenant whose count changes, until ctx ends.
// A reader that lags gets everybody instead of the keys it missed.
func (c *Counts) follow(ctx context.Context, d Deps) (<-chan string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.subs) == 0 {
		kv, err := d.bucket(ctx)
		if err != nil {
			return nil, err
		}
		wctx, stop := context.WithCancel(context.WithoutCancel(ctx))
		w, err := kv.Watch(wctx, everybody, jetstream.UpdatesOnly())
		if err != nil {
			stop()
			return nil, err
		}
		c.subs, c.stop = map[chan string]bool{}, stop
		go func() {
			defer w.Stop()
			for {
				select {
				case <-wctx.Done():
					return
				case e, ok := <-w.Updates():
					if !ok {
						return
					}
					if e != nil {
						c.tell(e.Key())
					}
				}
			}
		}()
	}
	ch := make(chan string, 16)
	c.subs[ch] = true
	context.AfterFunc(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if delete(c.subs, ch); len(c.subs) == 0 {
			c.stop()
		}
	})
	return ch, nil
}

func (c *Counts) tell(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subs {
		select {
		case ch <- key:
		default:
			// Full: the reader has much to do anyway, and must not miss its own
			for len(ch) > 0 {
				select {
				case <-ch:
				default:
				}
			}
			ch <- everybody
		}
	}
}
