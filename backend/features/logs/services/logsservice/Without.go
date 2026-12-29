package logsservice

import (
	"strconv"
	"strings"
)

// Without is the LogsQL filter that leaves out the records of tenants, ""
// for none.
func Without(tenants []uint64) string {
	if len(tenants) == 0 {
		return ""
	}
	ids := make([]string, len(tenants))
	for i, t := range tenants {
		ids[i] = strconv.Quote(strconv.FormatUint(t, 10))
	}
	return "!tenant.id:in(" + strings.Join(ids, ",") + ")"
}
