package grouphandlers

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/authz/rest/groupdto"
	"github.com/SgtFlame/foundation/backend/features/authz/services/groupservice"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/live"
)

type params struct{ Tenant, Group, User, Agent uint64 }

// paramsOf reads a query's params, the caller's own tenant by default.
func paramsOf(p features.Principal, raw json.RawMessage) params {
	var in map[string]string
	_ = json.Unmarshal(raw, &in)
	id := func(name string) uint64 { n, _ := strconv.ParseUint(in[name], 10, 64); return n }
	out := params{Tenant: id("tenant"), Group: id("group"), User: id("user"), Agent: id("agent")}
	if out.Tenant == 0 {
		out.Tenant = p.TenantID
	}
	return out
}

// ContributeLive registers the groups' queries, each sent again whenever
// grants, roles or groups change in any process, as changes signals.
func ContributeLive(reg *extensions.Registry, service func() groupservice.Service, changes func(ctx context.Context) (<-chan struct{}, error)) {
	add := func(id, title, description, schema, example string, read func(args features.ServiceArgs, p params) (any, features.ServiceResponse)) {
		live.Queries.Register(reg, live.Query{
			Descriptor: extensions.Descriptor{ID: id, Source: "authz"}, Title: title, Description: description,
			Params: json.RawMessage(schema), Examples: []json.RawMessage{json.RawMessage(example)}, Action: "tenant.manageGroups",
			Resource: func(p features.Principal, raw json.RawMessage) string {
				return authz.Resource("tenant", paramsOf(p, raw).Tenant)
			},
			Model: live.ModelMay,
			Run: func(f live.Feed) error {
				var changed <-chan struct{}
				if changes != nil {
					ch, err := changes(f.Context())
					if err != nil {
						return err
					}
					changed = ch
				}
				for {
					data, common := read(f.Args(), paramsOf(f.Args().Principal, f.Params()))
					if common.Code >= 300 {
						return errors.New(common.Message)
					}
					f.Snapshot(data, live.Position{})
					select {
					case <-f.Context().Done():
						return nil
					case _, ok := <-changed:
						if !ok {
							return nil
						}
					}
				}
			},
		})
	}
	const tenant = `"tenant":{"type":"string","description":"The tenant's id; your own when left out"}`
	add("groups.list", "Groups",
		"A tenant's groups, by name: {groups: [{id, name, description, roles ([{id, name, people}]), joinRoleId (the role every new member of the tenant is given, 0 for none), access ([{roleId, app, appRole, tenantRoleId}], what each role gives), revision}]}.",
		`{"type":"object","properties":{`+tenant+`}}`, `{"tenant":"1"}`,
		func(args features.ServiceArgs, p params) (any, features.ServiceResponse) {
			r := service().List(groupservice.ListArgs{ServiceArgs: args, TenantID: p.Tenant})
			return map[string]any{"groups": groupdto.GroupsFrom(r.Groups)}, r.Common
		})
	add("groups.members", "A group's members",
		"Who is in a group: {members: [{userId, agentId, roleId, name (an agent's)}]}, with agentId 0 for a person.",
		`{"type":"object","properties":{`+tenant+`,"group":{"type":"string","description":"The group's id"}},"required":["group"]}`, `{"tenant":"1","group":"42"}`,
		func(args features.ServiceArgs, p params) (any, features.ServiceResponse) {
			r := service().Members(groupservice.MembersArgs{ServiceArgs: args, TenantID: p.Tenant, GroupID: p.Group})
			return map[string]any{"members": groupdto.MembersFrom(r.Members)}, r.Common
		})
	add("groups.choices", "Roles a group may give",
		"The roles a tenant's groups may give, those of its installed apps and the tenant's own: {choices: [{app, appRole, tenantRoleId, name, description, everyone (every member holds it already)}]}.",
		`{"type":"object","properties":{`+tenant+`}}`, `{"tenant":"1"}`,
		func(args features.ServiceArgs, p params) (any, features.ServiceResponse) {
			r := service().Choices(groupservice.ChoicesArgs{ServiceArgs: args, TenantID: p.Tenant})
			return map[string]any{"choices": groupdto.ChoicesFrom(r.Choices)}, r.Common
		})
	add("groups.person", "A person's groups and roles",
		"The groups a person (or an agent) is in and every role they hold on the tenant with what gives it: {groups: [{groupId, group, roleId, role}], holds: [{app, appRole, tenantRoleId, name, groupId, group, groupRole, grantId (a direct grant), everyone}]}.",
		`{"type":"object","properties":{`+tenant+`,"user":{"type":"string","description":"The person's user id"},"agent":{"type":"string","description":"An agent's id, in place of a person's"}}}`, `{"tenant":"1","user":"2"}`,
		func(args features.ServiceArgs, p params) (any, features.ServiceResponse) {
			r := service().Person(groupservice.PersonArgs{ServiceArgs: args, TenantID: p.Tenant, UserID: p.User, AgentID: p.Agent})
			return map[string]any{"groups": groupdto.InGroupsFrom(r.Groups), "holds": groupdto.HoldsFrom(r.Holds)}, r.Common
		})
}
