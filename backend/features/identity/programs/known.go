package programs

import (
	"net"
	"net/url"
	"slices"
)

// Known is a program that may be connected. The list is in the code on
// purpose: anyone can write a program that calls itself Claude, so its id and
// the addresses a code is sent to are pinned here as its maker publishes
// them, and nothing is fetched from an address a stranger names.
type Known struct {
	// Client is its OAuth client id: the address of its published metadata
	// (a client id metadata document), read on 2026-12-28.
	Client string
	Name   string
	// Where says which of its maker's products it is, for the person asked.
	Where string
	// Redirects are the addresses a code may be sent to. One on this
	// computer matches whatever its port (RFC 8252, 7.3).
	Redirects []string
}

var known = []Known{
	{Client: "https://claude.ai/oauth/mcp-oauth-client-metadata", Name: "Claude",
		Where:     "Claude at claude.ai, with its apps and the threads of its projects",
		Redirects: []string{"https://claude.ai/api/mcp/auth_callback"}},
	{Client: "https://claude.ai/oauth/claude-code-client-metadata", Name: "Claude Code",
		Where:     "Claude Code on this computer",
		Redirects: []string{"http://localhost/callback", "http://127.0.0.1/callback"}},
}

func find(client string) (Known, bool) {
	i := slices.IndexFunc(known, func(k Known) bool { return k.Client == client })
	if i < 0 {
		return Known{}, false
	}
	return known[i], true
}

// sendsTo tells whether a code for the program may go to an address.
func (k Known) sendsTo(redirect string) bool {
	if slices.Contains(k.Redirects, redirect) {
		return true
	}
	u, err := url.Parse(redirect)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() == "" {
		return false
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return false
	}
	u.Host = host
	return slices.Contains(k.Redirects, u.String())
}
