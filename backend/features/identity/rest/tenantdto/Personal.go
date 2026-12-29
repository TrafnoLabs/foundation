package tenantdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identitydto"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Personal sides (forge 79a-1).

// PersonalPerson is somebody in a personal side.
type PersonalPerson struct {
	UserID uint64 `json:"userId,string"`
	Name   string `json:"name"`
	Owner  bool   `json:"owner,omitempty"`
	Mine   bool   `json:"mine,omitempty"` // whose side it is
}

// PersonalHelp is somebody let into a personal side to help, now or before.
type PersonalHelp struct {
	UserID uint64    `json:"userId,string"`
	Name   string    `json:"name"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"` // when it ended, once over
	Over   bool      `json:"over,omitempty"`
}

// PersonalQuestion is one somebody was asked, as its asker sees it.
type PersonalQuestion struct {
	ID      uint64    `json:"id,string"`
	Kind    string    `json:"kind"`
	Name    string    `json:"name"`
	State   string    `json:"state"`
	Expires time.Time `json:"expires"`
}

// PersonalProblem is something to settle before a tenant can be personal.
type PersonalProblem struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Side is one of the caller's tenants.
type Side struct {
	identitydto.Tenant
	Mine        bool               `json:"mine,omitempty"` // the caller's own personal side
	Owner       bool               `json:"owner,omitempty"`
	People      []PersonalPerson   `json:"people"`
	Questions   []PersonalQuestion `json:"questions"`
	Helps       []PersonalHelp     `json:"helps"`
	Problems    []PersonalProblem  `json:"problems"`
	CannotLeave string             `json:"cannotLeave,omitempty"`
	ClosesAt    *time.Time         `json:"closesAt,omitempty"` // forge 79a-4
}

// Question is one the caller is asked.
type Question struct {
	ID       uint64    `json:"id,string"`
	Kind     string    `json:"kind"`
	TenantID uint64    `json:"tenantId,string"`
	Tenant   string    `json:"tenant"`
	From     string    `json:"from"`
	People   []string  `json:"people"`
	Expires  time.Time `json:"expires"`
	Helper   string    `json:"helper,omitempty"` // who would be let in, for hours
	Hours    int       `json:"hours,omitempty"`
	Note     string    `json:"note,omitempty"`
}

type MySidesResponse struct {
	rest.Status
	Sides     []Side     `json:"sides"`
	Questions []Question `json:"questions"`
	MayMake   bool       `json:"mayMake,omitempty"`
	Off       bool       `json:"off,omitempty"` // no more are made here
	Most      int        `json:"most"`
	Sponsored bool       `json:"sponsored,omitempty"` // a business pays for the caller, so one costs nothing (forge 79b-2)
	Offer     bool       `json:"offer,omitempty"`     // and they have not answered that they may have one
}

func MySidesResponseFrom(resp tenantservice.MySidesResponse, me uint64) MySidesResponse {
	out := MySidesResponse{Status: rest.StatusFrom(resp.Common), Sides: make([]Side, len(resp.Sides)), Questions: make([]Question, len(resp.Questions)), MayMake: resp.MayMake, Off: resp.Off, Most: resp.Most, Sponsored: resp.Sponsored, Offer: resp.Offer}
	for i, s := range resp.Sides {
		side := Side{Tenant: identitydto.TenantFrom(s.Tenant), Mine: me != 0 && s.Tenant.PersonalOf == me, Owner: s.Owner, CannotLeave: s.CannotLeave, ClosesAt: s.Tenant.ClosesAt,
			People: []PersonalPerson{}, Questions: []PersonalQuestion{}, Helps: []PersonalHelp{}, Problems: []PersonalProblem{}}
		for _, p := range s.People {
			side.People = append(side.People, PersonalPerson(p))
		}
		for _, h := range s.Helps {
			side.Helps = append(side.Helps, PersonalHelp(h))
		}
		for _, q := range s.Questions {
			side.Questions = append(side.Questions, PersonalQuestion(q))
		}
		for _, p := range s.Problems {
			side.Problems = append(side.Problems, PersonalProblem(p))
		}
		out.Sides[i] = side
	}
	for i, q := range resp.Questions {
		out.Questions[i] = Question(q)
		if q.People == nil {
			out.Questions[i].People = []string{}
		}
	}
	return out
}

// MakePersonalRequest makes a personal side: a new one without a tenant.
type MakePersonalRequest struct {
	TenantID uint64 `json:"tenantId,string,omitempty"`
	Name     string `json:"name,omitempty"`
}

func (r MakePersonalRequest) ToArgs(args features.ServiceArgs) tenantservice.MakePersonalArgs {
	return tenantservice.MakePersonalArgs{ServiceArgs: args, TenantID: r.TenantID, Name: r.Name}
}

type MakePersonalResponse struct {
	rest.Status
	Tenant  *identitydto.Tenant `json:"tenant,omitempty"`
	Waiting []string            `json:"waiting,omitempty"` // who has still to say yes
	Covered bool                `json:"covered,omitempty"` // the Personal plan may be installed in it
}

func MakePersonalResponseFrom(resp tenantservice.MakePersonalResponse) MakePersonalResponse {
	out := MakePersonalResponse{Status: rest.StatusFrom(resp.Common), Waiting: resp.Waiting, Covered: resp.Covered}
	if resp.Common.Code < 300 {
		t := identitydto.TenantFrom(resp.Tenant)
		out.Tenant = &t
	}
	return out
}

type AskPersonalRequest struct {
	TenantID uint64 `json:"tenantId,string"`
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"` // in place of a username
}

func (r AskPersonalRequest) ToArgs(args features.ServiceArgs) tenantservice.AskPersonalArgs {
	return tenantservice.AskPersonalArgs{ServiceArgs: args, TenantID: r.TenantID, Username: r.Username, Email: r.Email}
}

func (r Member) ToHandOverArgs(args features.ServiceArgs) tenantservice.HandOverArgs {
	return tenantservice.HandOverArgs{ServiceArgs: args, TenantID: r.TenantID, UserID: r.UserID}
}

func (r TenantID) ToLeaveArgs(args features.ServiceArgs) tenantservice.LeaveArgs {
	return tenantservice.LeaveArgs{ServiceArgs: args, TenantID: r.TenantID}
}

func (r TenantID) ToClosePersonalArgs(args features.ServiceArgs) tenantservice.ClosePersonalArgs {
	return tenantservice.ClosePersonalArgs{ServiceArgs: args, TenantID: r.TenantID}
}

func (r TenantID) ToKeepPersonalArgs(args features.ServiceArgs) tenantservice.KeepPersonalArgs {
	return tenantservice.KeepPersonalArgs{ServiceArgs: args, TenantID: r.TenantID}
}

type ClosePersonalResponse struct {
	rest.Status
	ClosesAt *time.Time `json:"closesAt,omitempty"` // not there once it is closed
}

func ClosePersonalResponseFrom(resp tenantservice.ClosePersonalResponse) ClosePersonalResponse {
	return ClosePersonalResponse{Status: rest.StatusFrom(resp.Common), ClosesAt: resp.Closes}
}

// QuestionRequest answers a question, or takes one back (Yes unused).
type QuestionRequest struct {
	QuestionID uint64 `json:"questionId,string"`
	Yes        bool   `json:"yes,omitempty"`
}

func (r QuestionRequest) ToAnswerArgs(args features.ServiceArgs) tenantservice.AnswerPersonalArgs {
	return tenantservice.AnswerPersonalArgs{ServiceArgs: args, QuestionID: r.QuestionID, Yes: r.Yes}
}

func (r QuestionRequest) ToWithdrawArgs(args features.ServiceArgs) tenantservice.WithdrawPersonalArgs {
	return tenantservice.WithdrawPersonalArgs{ServiceArgs: args, QuestionID: r.QuestionID}
}
