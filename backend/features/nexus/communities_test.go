package nexus_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/nexus"
)

// Communities and cohorts (forge 68j-1): a tenant administrator makes a
// community and gives it spaces (each in one community at most); an
// invite to one of them places the joiner in more of its spaces; Move to
// cohort moves a person between two of them in one commit, keeping what
// they wrote; nexus.channels groups the caller's spaces by community.
func TestCommunities(t *testing.T) {
	s := newStack(t)
	if _, err := s.pol.Grant(context.Background(), nil, authz.GrantArgs{UserID: ana, RoleID: authz.RoleAdmin, Resource: "tenant:1"}); err != nil {
		t.Fatal(err)
	}
	s.pol.Changed()
	for id, name := range map[string]string{"ann": "Announcements", "beta": "Beta", "early": "Early adopters"} {
		s.ok(ana, "space.create", id, map[string]any{"name": name})
	}
	s.ok(bo, "space.create", "bos", map[string]any{"name": "Bo's"})

	// Making and changing it
	s.refused(bo, "community.create", "ax", map[string]any{"name": "Axiom"}, "only a tenant administrator makes communities")
	s.refused(ana, "community.create", "ax", map[string]any{"name": " "}, "1 to 60 characters")
	s.ok(ana, "community.create", "ax", map[string]any{"name": "Axiom", "icon": "🚀"})
	s.refused(ana, "community.create", "ax", map[string]any{"name": "Again"}, "there is already a community")
	s.refused(bo, "community.update", "ax", map[string]any{"name": "Mine"}, "only the community's owner or a tenant administrator")
	s.ok(ana, "community.update", "ax", map[string]any{"description": "Everyone building with Axiom"})

	// Its spaces
	s.refused(bo, "community.setSpaces", "ax", map[string]any{"spaces": []string{"bos"}}, "only a tenant administrator, or the community's owner")
	s.refused(ana, "community.setSpaces", "ax", map[string]any{"spaces": []string{"nope"}}, "there is no space nope")
	s.refused(ana, "community.setSpaces", "ax", map[string]any{"spaces": []string{"ann", "ann"}}, "listed twice")
	s.ok(ana, "community.setSpaces", "ax", map[string]any{"spaces": []string{"ann", "beta", "early"}})
	until(t, "the spaces name their community", func() bool {
		return str(s.get(ana, nexus.EntitySpace, "beta"), "community") == "ax" && str(s.get(ana, nexus.EntitySpace, "ann"), "community") == "ax"
	})
	s.ok(ana, "community.create", "c2", map[string]any{"name": "Other"})
	s.refused(ana, "community.setSpaces", "c2", map[string]any{"spaces": []string{"beta"}}, "is in another community")
	c := s.get(ana, nexus.EntityCommunity, "ax")
	if str(c, "description") != "Everyone building with Axiom" || !strings.Contains(string(c["spaces"]), `"ann","beta","early"`) {
		t.Fatalf("the community: %v", c)
	}

	// nexus.channels groups Ana's spaces
	until(t, "Ana's communities", func() bool {
		b, _ := json.Marshal(s.query(ana, "channels", map[string]any{})["communities"])
		return strings.Contains(string(b), `"id":"ax"`) && strings.Contains(string(b), `"spaces":["ann","beta","early"]`)
	})

	// An invite to Beta places the joiner in Announcements too
	s.refused(ana, "invite.create", "beta", map[string]any{"email": "dee@outside.org", "spaces": []any{map[string]any{"space": "bos"}}}, "every space of an invite is in its space's community")
	s.refused(ana, "invite.create", "beta", map[string]any{"email": "dee@outside.org", "spaces": []any{map[string]any{"space": "ann", "role": "moderator"}}}, "as viewer or writer")
	s.refused(ana, "invite.create", "bos", map[string]any{"email": "dee@outside.org", "spaces": []any{map[string]any{"space": "ann"}}}, "does not let you invite")
	s.ok(ana, "invite.create", "beta", map[string]any{"email": "dee@outside.org", "spaces": []any{map[string]any{"space": "ann", "role": "viewer"}}})
	var invite string
	until(t, "the invite", func() bool {
		for _, r := range s.find(ana, nexus.EntityInvite, map[string]any{"space": "beta"}) {
			invite = str(r, "_id")
		}
		return invite != ""
	})
	const dee = 50
	if res := s.asApp("invite.join", invite, map[string]any{"user": fmt.Sprint(dee), "email": "dee@outside.org"}); res.Common.Code >= 300 {
		t.Fatalf("join: %s %+v", res.Common.Message, res.Problems)
	}
	until(t, "Dee in Beta and Announcements", func() bool {
		return str(s.get(ana, nexus.EntitySpaceMember, fmt.Sprint("beta-", dee)), "role") == "writer" &&
			str(s.get(ana, nexus.EntitySpaceMember, fmt.Sprint("ann-", dee)), "role") == "viewer"
	})

	// Move to cohort: Beta to Early adopters, in one commit
	s.refused(bo, "community.move", "ax", map[string]any{"user": fmt.Sprint(dee), "from": "beta", "to": "early"}, "only someone who manages the people")
	s.refused(ana, "community.move", "ax", map[string]any{"user": fmt.Sprint(dee), "from": "beta", "to": "bos"}, "both cohorts must be spaces of the community")
	s.refused(ana, "community.move", "ax", map[string]any{"user": fmt.Sprint(ana), "from": "beta", "to": "early"}, "an owner stays in their space")
	s.refused(ana, "community.move", "ax", map[string]any{"user": "77", "from": "beta", "to": "early"}, "not in the space they leave")
	s.ok(ana, "community.move", "ax", map[string]any{"user": fmt.Sprint(dee), "from": "beta", "to": "early"})
	until(t, "Dee moved", func() bool {
		m := s.get(ana, nexus.EntitySpaceMember, fmt.Sprint("early-", dee))
		return s.get(ana, nexus.EntitySpaceMember, fmt.Sprint("beta-", dee)) == nil && str(m, "role") == "writer" && str(m, "via") == "community"
	})

	// Taking a space out of the community clears its mark
	s.ok(ana, "community.setSpaces", "ax", map[string]any{"spaces": []string{"ann", "early"}})
	until(t, "Beta leaves the community", func() bool { return str(s.get(ana, nexus.EntitySpace, "beta"), "community") == "" })
}
