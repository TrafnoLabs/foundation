package natsd

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/nats-io/nats-server/v2/server"
)

// StartLimit is how long the embedded server may take to read its streams
// back. After an unclean stop it builds their indexes again, which on a busy
// machine or a slow disk takes far longer than the few seconds it usually does.
const StartLimit = 5 * time.Minute

// startLog keeps what the embedded server says went wrong. It has no log of
// its own, so without this a full disk and a slow start look the same.
type startLog struct {
	mu    sync.Mutex
	last  string
	fatal chan string
}

func newStartLog() *startLog { return &startLog{fatal: make(chan string, 1)} }

func (l *startLog) Errorf(format string, v ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = fmt.Sprintf(format, v...)
}

// Fatalf is called where NATS's own logger would end the process.
func (l *startLog) Fatalf(format string, v ...any) {
	select {
	case l.fatal <- fmt.Sprintf(format, v...):
	default:
	}
}

func (l *startLog) Noticef(string, ...any) {}
func (l *startLog) Warnf(string, ...any)   {}
func (l *startLog) Debugf(string, ...any)  {}
func (l *startLog) Tracef(string, ...any)  {}

func (l *startLog) lastError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// awaitReady waits until ns has started, for at most limit, and says why it
// has not: at once when it gave up, and every few seconds while it is slow.
func awaitReady(ctx context.Context, ns *server.Server, l *startLog, dir string, limit time.Duration) error {
	began, told := time.Now(), time.Now()
	for {
		ready := ns.ReadyForConnections(min(time.Second, limit))
		select {
		case why := <-l.fatal:
			return log.With("dir", dir).Errorf("the embedded NATS server did not start: %s", why)
		default:
		}
		if ready {
			return nil
		}
		if time.Since(began) >= limit {
			why := "it was still reading its streams back"
			if last := l.lastError(); last != "" {
				why = last
			}
			return log.With("dir", dir).Errorf("the embedded NATS server did not start within %s: %s", limit, why)
		}
		if err := ctx.Err(); err != nil {
			return log.Wrap(err)
		}
		if time.Since(told) >= 10*time.Second {
			told = time.Now()
			log.Info(ctx, "the embedded NATS server is still reading its streams back (%ds)", int(time.Since(began).Seconds()))
		}
	}
}
