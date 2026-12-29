package logging

import "regexp"

// persons are the routes by which people see to their account and to a tenant
// of their own, wherever their session happens to be.
var persons = regexp.MustCompile(`/identity/(switch-tenant|private-address|tenants/(mine|make-personal|ask|hand-over|answer|withdraw|leave|close-personal|keep-personal|later-personal)|invitations/(look|accept))\b|/apps/catalog/(pay-)?personal`)

// OfPerson tells whether a route, or a text naming one, is about somebody's
// own account or personal tenant. A record of it belongs to no tenant: the
// session may be in a business, whose administrators read its log and must
// not learn there that somebody has a personal tenant (forge 79e-1).
func OfPerson(route string) bool { return persons.MatchString(route) }
