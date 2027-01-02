package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/SgtFlame/foundation/backend/features/connectors"
)

// The fetcher reaches only the public internet: a URL naming a private,
// loopback, link-local or otherwise reserved address (a cloud's metadata
// endpoint, the server's own ports, the office network) is refused before
// a byte is sent, and every connection is checked again on the address it
// actually dials, so a name that resolves somewhere private, or a redirect
// there, is refused too. AllowHosts lets development reach a local test
// site; nothing else passes.

// reserved are the address ranges no fetch reaches, beside what netip's
// own predicates name.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64, which could map to anything
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), // 6to4, which embeds an IPv4 address
	netip.MustParsePrefix("100::/64"),
}

// Public tells whether a fetch may connect to an address.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() {
		return false
	}
	if a.Is4() && a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Hosts is a set of host names (or host:port) a fetch may reach whatever
// they resolve to: development's local test sites, and for calendars the
// servers an operator names.
type Hosts map[string]bool

// ParseHosts reads a comma-separated list, as FOUNDATION_WEB_ALLOW_HOSTS
// gives it.
func ParseHosts(s string) Hosts {
	h := Hosts{}
	for _, x := range strings.Split(s, ",") {
		if x = strings.ToLower(strings.TrimSpace(x)); x != "" {
			h[x] = true
		}
	}
	return h
}

// allows tells whether host:port is listed, by name or with its port.
func (h Hosts) allows(hostport string) bool {
	if len(h) == 0 {
		return false
	}
	hostport = strings.ToLower(hostport)
	if h[hostport] {
		return true
	}
	host, _, err := net.SplitHostPort(hostport)
	return err == nil && h[host]
}

// CheckURL refuses a URL the fetcher never fetches: not http or https,
// with credentials, on a port but 80 or 443, or naming a private address.
// It returns the URL normalized.
func CheckURL(raw string, allow Hosts) (*url.URL, *connectors.Error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, connectors.Errorf(connectors.CodeInvalid, "%q is not a web address", raw)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, connectors.Errorf(connectors.CodeRefused, "only http and https addresses are read, not %s", u.Scheme)
	}
	if u.User != nil {
		return nil, connectors.Errorf(connectors.CodeRefused, "addresses with a user name or password are not read")
	}
	if len(raw) > 2048 {
		return nil, connectors.Errorf(connectors.CodeInvalid, "the address is too long")
	}
	hostport := u.Host
	if u.Port() == "" {
		hostport = net.JoinHostPort(u.Hostname(), map[string]string{"http": "80", "https": "443"}[u.Scheme])
	}
	if allow.allows(hostport) {
		return u, nil
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" {
		return nil, connectors.Errorf(connectors.CodeRefused, "only ports 80 and 443 are read, not %s", p)
	}
	host := u.Hostname()
	if a, err := netip.ParseAddr(host); err == nil && !Public(a) {
		return nil, connectors.Errorf(connectors.CodeRefused, "%s is a private or reserved address", host)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return nil, connectors.Errorf(connectors.CodeRefused, "%s is not a public host name", host)
	}
	return u, nil
}

// refusedDial is the error a refused connection fails with.
type refusedDial struct{ addr string }

func (e refusedDial) Error() string { return e.addr + " is a private or reserved address" }

// Refused tells whether a request failed because its address, or one it was
// redirected to, is not public.
func Refused(err error) bool {
	var r refusedDial
	return errors.As(err, &r)
}

// Transport is an HTTP transport that connects only to public addresses, on
// any port, and to the hosts allow names: for a client that is no page
// fetcher but still goes where a person's settings say, such as a calendar
// server's. Each connection is checked as it is dialled, so a redirect is
// too. Refused tells its refusal from another failure.
func Transport(allow Hosts) *http.Transport {
	d := newDialer(allow)
	d.net.Timeout = 10 * time.Second
	return &http.Transport{
		Proxy:                  nil, // never through a proxy that could reach inside
		DialContext:            d.DialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		MaxIdleConns:           20,
		IdleConnTimeout:        30 * time.Second,
	}
}

// dialer connects only to public addresses: it resolves the name itself,
// refuses it when any of its addresses is not public (a name resolving to
// both is a rebinding trick), and checks the address again as the socket
// connects.
type dialer struct {
	allow    Hosts
	resolver *net.Resolver
	net      net.Dialer
}

func newDialer(allow Hosts) *dialer {
	d := &dialer{allow: allow, resolver: net.DefaultResolver}
	d.net.Control = func(network, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		a, err := netip.ParseAddr(host)
		if err != nil {
			return refusedDial{address}
		}
		if !Public(a) && !d.allow.allows(address) && !d.allow[host] {
			return refusedDial{address}
		}
		return nil
	}
	return d
}

func (d *dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if d.allow.allows(address) {
		plain := net.Dialer{Timeout: d.net.Timeout}
		return plain.DialContext(ctx, network, address)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addrs, err := d.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if !Public(a) {
			return nil, refusedDial{host}
		}
	}
	err = refusedDial{host} // no address at all
	each := d.net
	if each.Timeout > 0 && len(addrs) > 1 {
		// One address that never answers leaves time for the next
		each.Timeout = max(each.Timeout/time.Duration(len(addrs)), min(2*time.Second, each.Timeout))
	}
	for _, a := range addrs {
		var conn net.Conn
		if conn, err = each.DialContext(ctx, network, net.JoinHostPort(a.Unmap().String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, err
}
