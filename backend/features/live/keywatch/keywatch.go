// Package keywatch shares one watch of a KV bucket among the readers of a
// process, such as a live query's: NATS refuses thousands of watches.
package keywatch

import (
	"context"
	"sync"

	"github.com/nats-io/nats.go/jetstream"
)

// All stands for every key.
const All = "*"

// Watch is a process's one watch of a bucket, kept while anybody follows it.
type Watch struct {
	mu   sync.Mutex
	subs map[chan string]bool
	stop context.CancelFunc
}

// Follow gives each key that changes in the bucket open gives, until ctx
// ends. A reader that lags gets All instead of the keys it missed.
func (c *Watch) Follow(ctx context.Context, open func(context.Context) (jetstream.KeyValue, error)) (<-chan string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.subs) == 0 {
		kv, err := open(ctx)
		if err != nil {
			return nil, err
		}
		wctx, stop := context.WithCancel(context.WithoutCancel(ctx))
		w, err := kv.Watch(wctx, All, jetstream.UpdatesOnly())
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

func (c *Watch) tell(key string) {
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
			ch <- All
		}
	}
}
