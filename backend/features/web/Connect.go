package web

import (
	"context"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// A connection whose settings name the server (a mail server, a git host, a
// calendar, a Jira site) connects as the page fetcher does: to public
// addresses, and to the hosts the server's operator names. A type with such
// a setting uses ConnectionClient or ConnectionDial, and RefusedError for
// what they refuse; one whose address is the service's own needs neither.

// ConnectionsAllowEnv names the servers on the operator's own network that
// connections may use, a comma-separated list of host names or addresses,
// each with its port or without.
const ConnectionsAllowEnv = "FOUNDATION_CONNECTIONS_ALLOW_HOSTS"

// ConnectionDial opens a TCP connection for a connection's server.
func ConnectionDial(ctx context.Context, timeout time.Duration, network, address string) (net.Conn, error) {
	d := newDialer(ParseHosts(os.Getenv(ConnectionsAllowEnv)))
	d.net.Timeout = timeout
	ctx, cancel := context.WithTimeout(ctx, timeout) // looking the name up too
	defer cancel()
	return d.DialContext(ctx, network, address)
}

// connections is the transport every connection's HTTP client shares.
var connections = func() *http.Transport {
	t := Transport(nil)
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return ConnectionDial(ctx, 10*time.Second, network, address)
	}
	return t
}()

// ConnectionClient is the HTTP client of a connection whose settings name
// the server; its transport is an *http.Transport.
func ConnectionClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: connections}
}

// RefusedError is the connector error of a request or a dial Refused tells
// of, nil for any other: trying again does not help. what, when not empty,
// leads the message.
func RefusedError(what string, err error) *connectors.Error {
	if !Refused(err) {
		return nil
	}
	if what != "" {
		what += ": "
	}
	return connectors.Errorf(connectors.CodeRefused, "%sthe address is on a private network, which connections reach only when the server's operator allows it", what)
}
