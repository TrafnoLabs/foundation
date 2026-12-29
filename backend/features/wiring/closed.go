package wiring

import (
	"net/http"
	"regexp"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features/tenancy"
	"github.com/gin-gonic/gin"
)

var numbers = regexp.MustCompile(`[0-9]+`)

// notClosed stops the public pages of a deleted tenant (forge 88k-10) or a
// suspended one (forge 88k-5): its
// forms, booking pages, shops, shared books and links. What they show is
// read as the server itself, so no check of access stops them; but every
// address a visitor is given names its tenant, alone or in its token
// (f<tenant>_…), and no other thing's id is the same number.
func notClosed(c *gin.Context) {
	if !tenancy.AnyClosed() {
		return
	}
	for _, n := range numbers.FindAllString(c.Request.URL.Path, -1) {
		if id, err := strconv.ParseUint(n, 10, 64); err == nil && tenancy.Closed(id) {
			c.Header("Cache-Control", "no-store")
			said := "This page is not here any more."
			if tenancy.Suspended(id) {
				said = "This page is not available."
			}
			c.String(http.StatusNotFound, said)
			c.Abort()
			return
		}
	}
}
