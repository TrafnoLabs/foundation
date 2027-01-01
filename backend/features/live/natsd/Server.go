// Package natsd runs the embedded NATS server with JetStream that the live
// core keeps its event streams and KV buckets in (documentation/Live.md ›
// Embedded NATS). serve starts it before the services, in-process and with
// no network listener, and drains it on shutdown.
package natsd

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nuid"
)

var log = logging.In("live").Tags("nats")

// Options configure Start.
type Options struct {
	// Dir holds JetStream's data, <data-dir>/nats in serve.
	Dir string
	// URL connects to an external NATS server instead of embedding one;
	// a deployed cluster is several URLs, comma separated (forge 20a-1).
	URL string
	// Creds is a NATS credentials file (a user JWT and its seed) for an
	// external server; CA is the deployment's CA certificate for TLS.
	Creds string
	// CredsData is a creds file's text, in place of Creds (a user minted
	// in memory, forge 20b-2).
	CredsData []byte
	CA        string
	// Listen, when set (e.g. "127.0.0.1:4222"), lets other processes
	// connect to the embedded server; empty listens nowhere.
	Listen string
	// Users, when set, make the embedded server ask every connection for
	// a user (forge 21e-2: an external adapter fenced by its permissions);
	// the server's own connections use a user allowed everything.
	Users []User
	own   []nats.Option // the server's own user's, when Users are set
}

// User is a user of the embedded server with the subjects it may publish
// and subscribe to (NATS wildcards); a user may always answer the
// requests it receives.
type User struct {
	Name, Password     string
	Publish, Subscribe []string
}

// ownUser is the embedded server's own user when Users are set.
const ownUser = "foundation"

// Server is a connection to NATS JetStream, embedded or external.
type Server struct {
	ns   *server.Server // nil for an external server
	nc   *nats.Conn
	js   jetstream.JetStream
	opts Options
}

// connectOptions are the options every connection to an external server
// uses: its credentials and CA, and reconnecting forever.
func (o Options) connectOptions(name string) []nats.Option {
	opts := []nats.Option{nats.Name(name), nats.MaxReconnects(-1)}
	if o.Creds != "" {
		opts = append(opts, nats.UserCredentials(o.Creds))
	}
	if len(o.CredsData) > 0 {
		opts = append(opts, nats.UserJWTAndSeed(splitCreds(o.CredsData)))
	}
	if o.CA != "" {
		opts = append(opts, nats.RootCAs(o.CA))
	}
	return opts
}

// Start starts the embedded server (or connects to opts.URL) and waits
// until JetStream is ready.
// MaxPayload is the largest message the live core sends (forge 170j-2):
// an app version's event carries copies of all its graphs, and the Nexus
// app's passed NATS's 1 MiB default. Every NATS server Foundation runs or
// configures (embedded, test, the control plane's nats-server.conf, the
// deploy scripts') sets max_payload to it; an external server with less is
// warned of at start.
const MaxPayload = 8 << 20

func Start(ctx context.Context, opts Options) (*Server, error) {
	if opts.URL != "" {
		nc, err := nats.Connect(opts.URL, opts.connectOptions("foundation")...)
		if err != nil {
			return nil, log.Wrapf(err, "connect to NATS at %s", opts.URL)
		}
		return connected(nil, nc, opts)
	}
	so := &server.Options{
		ServerName: "foundation",
		JetStream:  true,
		MaxPayload: MaxPayload,
		StoreDir:   filepath.Clean(opts.Dir),
		DontListen: opts.Listen == "",
		NoSigs:     true,
		NoLog:      true,
	}
	var own []nats.Option
	if len(opts.Users) > 0 {
		pass := nuid.Next()
		so.Users = append(so.Users, &server.User{Username: ownUser, Password: pass})
		for _, u := range opts.Users {
			so.Users = append(so.Users, &server.User{Username: u.Name, Password: u.Password, Permissions: &server.Permissions{
				Publish:   &server.SubjectPermission{Allow: u.Publish},
				Subscribe: &server.SubjectPermission{Allow: u.Subscribe},
				Response:  &server.ResponsePermission{MaxMsgs: 1},
			}})
		}
		own = []nats.Option{nats.UserInfo(ownUser, pass)}
		opts.own = own
	}
	if opts.Listen != "" {
		host, port, err := splitHostPort(opts.Listen)
		if err != nil {
			return nil, err
		}
		so.Host, so.Port = host, port
	}
	ns, err := server.NewServer(so)
	if err != nil {
		return nil, log.Wrapf(err, "make the embedded NATS server")
	}
	said := newStartLog()
	ns.SetLogger(said, false, false)
	go ns.Start()
	if err := awaitReady(ctx, ns, said, so.StoreDir, StartLimit); err != nil {
		ns.Shutdown()
		return nil, err
	}
	nc, err := nats.Connect("", append([]nats.Option{nats.InProcessServer(ns), nats.Name("foundation")}, own...)...)
	if err != nil {
		ns.Shutdown()
		return nil, log.Wrapf(err, "connect to the embedded NATS server")
	}
	s, err := connected(ns, nc, opts)
	if err != nil {
		return nil, err
	}
	log.Info(ctx, "embedded NATS JetStream in %s", so.StoreDir)
	return s, nil
}

func connected(ns *server.Server, nc *nats.Conn, opts Options) (*Server, error) {
	if ns == nil && nc.MaxPayload() < MaxPayload {
		log.With("maxPayload", nc.MaxPayload()).Warn(context.Background(), "the NATS server takes messages of at most %d bytes: set max_payload: 8MB in its configuration, or large apps fail to publish", nc.MaxPayload())
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		if ns != nil {
			ns.Shutdown()
		}
		return nil, log.Wrap(err)
	}
	return &Server{ns: ns, nc: nc, js: js, opts: opts}, nil
}

// Conn is the core NATS connection, for plain subjects.
func (s *Server) Conn() *nats.Conn { return s.nc }

// JS is the JetStream context.
func (s *Server) JS() jetstream.JetStream { return s.js }

// Connect opens another connection to the same server, as another
// process would (an external connector adapter, forge 07b): in-process to
// the embedded server, else to the external one's URL.
func (s *Server) Connect(name string) (*nats.Conn, error) {
	if s.ns != nil {
		return nats.Connect("", append([]nats.Option{nats.InProcessServer(s.ns), nats.Name(name)}, s.opts.own...)...)
	}
	url := s.opts.URL
	if url == "" {
		url = s.nc.ConnectedUrl()
	}
	return nats.Connect(url, s.opts.connectOptions(name)...)
}

// ConnectAs opens a connection to the embedded server as one of its
// Users, as an external process holding that user would.
func (s *Server) ConnectAs(name, user, password string, opts ...nats.Option) (*nats.Conn, error) {
	if s.ns == nil {
		return nil, log.Errorf("only the embedded server has users")
	}
	return nats.Connect("", append([]nats.Option{nats.InProcessServer(s.ns), nats.Name(name), nats.UserInfo(user, password)}, opts...)...)
}

// Embedded is the server itself when it runs in this process, whose
// figures can be read without a system user (forge 72b-1); nil for an
// external one.
func (s *Server) Embedded() *server.Server { return s.ns }

// ClientURL is where another process connects: the embedded server's
// listener (empty when it listens nowhere), or the external server's URL.
func (s *Server) ClientURL() string {
	if s.ns != nil {
		if s.ns.Addr() == nil {
			return ""
		}
		return s.ns.ClientURL()
	}
	return s.nc.ConnectedUrl()
}

// Close drains the connection and stops the embedded server.
func (s *Server) Close() {
	if err := s.nc.Drain(); err != nil {
		s.nc.Close()
	}
	for i := 0; i < 50 && !s.nc.IsClosed(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if s.ns != nil {
		s.ns.Shutdown()
		s.ns.WaitForShutdown()
	}
}

// StartTestListening is StartTest with a TCP listener on a free local
// port, for tests that connect from another process (ClientURL).
func StartTestListening(t testing.TB) *Server {
	t.Helper()
	s, err := Start(context.Background(), Options{Dir: t.TempDir(), Listen: "127.0.0.1:-1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// StartTest starts an embedded server in a temporary directory, closed
// when the test ends. With $FOUNDATION_TEST_NATS_CLUSTER set to a node
// count (3), it connects to a fresh cluster of that many nodes instead and
// makes everything with that many replicas, so any package's tests run
// against deployed NATS (forge 20a-1).
func StartTest(t testing.TB) *Server {
	t.Helper()
	if n, err := strconv.Atoi(os.Getenv("FOUNDATION_TEST_NATS_CLUSTER")); err == nil && n > 0 {
		SetDefault(Placement{Replicas: n})
		return StartTestCluster(t, n).Connect()
	}
	s, err := Start(context.Background(), Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// ConnectOptions are the options a connection to the deployment as o
// describes takes (its name, creds, CA and reconnects), for tools that
// connect without JetStream.
func ConnectOptions(o Options, name string) []nats.Option { return o.connectOptions(name) }

// StartTestUsers is StartTest with users the server asks connections
// for (forge 21e-2); Conn and Connect use a user allowed everything, and
// ConnectAs one of these.
func StartTestUsers(t testing.TB, users ...User) *Server {
	t.Helper()
	s, err := Start(context.Background(), Options{Dir: t.TempDir(), Users: users})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}
