package rest

import (
	"net/netip"

	"github.com/gin-gonic/gin"
)

// proxies are where a server's own proxy may be: this machine and private
// networks, as nginx on the host is beside its containers.
var proxies = []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10"}

// NewRouter makes the router a server answers on. It believes who a request
// is for (X-Forwarded-For) only as far as its own proxy wrote it (forge
// 74f-1): gin believes everybody by default, so anyone could write a new
// address into each request and never meet a limit on the public pages.
// Read a visitor's address only with c.ClientIP, and count what they do by
// Visitor.
func NewRouter() *gin.Engine {
	r := gin.New()
	if err := r.SetTrustedProxies(proxies); err != nil {
		panic(err) // the list above is wrong
	}
	return r
}

// Visitor is who a request counts against in a public page's rate limits:
// its address, or for IPv6 the network of it, since whoever has one address
// there has the other 2^64 of its network too.
func Visitor(c *gin.Context) string {
	ip := c.ClientIP()
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	net, _ := a.WithZone("").Prefix(64)
	return net.Addr().String()
}
