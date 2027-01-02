// Package connecttest checks where a connector type whose settings name the
// server connects, and lets its tests reach stand-ins on this machine.
package connecttest

import (
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/web"
)

// Local lets the connections of a package's tests reach its stand-ins on
// this machine, as an operator's list does. A test package calls it in an
// init.
func Local() {
	if err := os.Setenv(web.ConnectionsAllowEnv, local); err != nil {
		panic(err)
	}
}

const local = "127.0.0.1,localhost"

// Listed is Local for one test.
func Listed(t *testing.T) { t.Setenv(web.ConnectionsAllowEnv, local) }

// Connects checks where a connector type whose settings name the server
// connects: call, which makes a new session to address and calls it, is
// refused an address of this machine before anything arrives there, by
// number and by name, and reaches it once the operator lists it.
func Connects(t *testing.T, call func(address string) error) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var arrived atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			arrived.Add(1)
			_ = c.Close()
		}
	}()
	address := l.Addr().String()
	_, port, _ := net.SplitHostPort(address)
	t.Setenv(web.ConnectionsAllowEnv, "")
	for _, a := range []string{address, net.JoinHostPort("localhost", port)} {
		if ce := connectors.AsError(call(a)); ce == nil || ce.Code != connectors.CodeRefused || ce.Retry {
			t.Errorf("%s, not listed: %v", a, ce)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := arrived.Load(); n != 0 {
		t.Errorf("%d connections arrived unlisted", n)
	}
	t.Setenv(web.ConnectionsAllowEnv, address)
	if ce := connectors.AsError(call(address)); ce != nil && ce.Code == connectors.CodeRefused {
		t.Errorf("%s, listed: %v", address, ce)
	}
	for end := time.Now().Add(5 * time.Second); arrived.Load() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("nothing arrived once listed")
		}
	}
}
