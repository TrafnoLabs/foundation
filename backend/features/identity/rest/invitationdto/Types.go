// Package invitationdto is invitations' wire types (forge 88g).
package invitationdto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity/services/invitationservice"
	"github.com/SgtFlame/foundation/backend/features/rest"
)

// Plan is what an invitation sets up.
type Plan struct {
	Install []string                `json:"install"`
	Offer   []string                `json:"offer"`
	Pins    []invitationservice.Pin `json:"pins"`
}

// PlanFrom is a plan whose lists are never null.
func PlanFrom(p invitationservice.Plan) Plan {
	out := Plan{Install: p.Install, Offer: p.Offer, Pins: p.Pins}
	if out.Install == nil {
		out.Install = []string{}
	}
	if out.Offer == nil {
		out.Offer = []string{}
	}
	if out.Pins == nil {
		out.Pins = []invitationservice.Pin{}
	}
	return out
}

type Preset struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Plan
	FirstStep string `json:"firstStep,omitempty"`
}

type App struct {
	App         string   `json:"app"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Icon        string   `json:"icon,omitempty"`
	Kind        string   `json:"kind"`
	Requires    []string `json:"requires"`
	OfferedAll  bool     `json:"offeredAll"`
}

type OptionsResponse struct {
	rest.Status
	Presets []Preset `json:"presets"`
	Apps    []App    `json:"apps"`
	Mail    bool     `json:"mail"` // the deployment can send the email
}

func OptionsResponseFrom(r invitationservice.OptionsResponse) OptionsResponse {
	out := OptionsResponse{Status: rest.StatusFrom(r.Common), Presets: make([]Preset, len(r.Presets)), Apps: make([]App, len(r.Apps)), Mail: r.Mail}
	for i, p := range r.Presets {
		out.Presets[i] = Preset{ID: p.ID, Title: p.Title, Description: p.Description, Plan: PlanFrom(p.Plan), FirstStep: p.FirstStep}
	}
	for i, a := range r.Apps {
		out.Apps[i] = App(a)
		if a.Requires == nil {
			out.Apps[i].Requires = []string{}
		}
	}
	return out
}

type CreateRequest struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	TenantName string `json:"tenantName"`
	Preset     string `json:"preset"`
	Note       string `json:"note"`
	Mail       bool   `json:"mail"`
	Plan
}

func (r CreateRequest) ToArgs(args features.ServiceArgs, base string) invitationservice.CreateArgs {
	return invitationservice.CreateArgs{ServiceArgs: args, Email: r.Email, Name: r.Name, TenantName: r.TenantName, Preset: r.Preset, Note: r.Note,
		Mail: r.Mail, Plan: invitationservice.Plan{Install: r.Install, Offer: r.Offer, Pins: r.Pins}, Base: base}
}

type CreateResponse struct {
	rest.Status
	ID uint64 `json:"id,string"`
}

type Invitation struct {
	ID         uint64     `json:"id,string"`
	Email      string     `json:"email"`
	Name       string     `json:"name"`
	TenantID   uint64     `json:"tenantId,string"`
	TenantName string     `json:"tenantName"`
	UserID     uint64     `json:"userId,string"`
	Preset     string     `json:"preset,omitempty"`
	InvitedBy  string     `json:"invitedBy"`
	Status     string     `json:"status"`
	Step       string     `json:"step,omitempty"`
	Error      string     `json:"error,omitempty"`
	Plan       Plan       `json:"plan"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	MailedAt   *time.Time `json:"mailedAt,omitempty"`
	MailError  string     `json:"mailError,omitempty"`
	AcceptedAt *time.Time `json:"acceptedAt,omitempty"`
	Personal   bool       `json:"personal,omitempty"`
}

type ListResponse struct {
	rest.Status
	Invitations []Invitation `json:"invitations"`
}

func ListResponseFrom(r invitationservice.ListResponse) ListResponse {
	out := ListResponse{Status: rest.StatusFrom(r.Common), Invitations: make([]Invitation, len(r.Invitations))}
	for i, it := range r.Invitations {
		v := it.Invitation
		out.Invitations[i] = Invitation{ID: v.ID, Email: v.Email, Name: v.Name, TenantID: v.TenantID, TenantName: v.TenantName, UserID: v.UserID,
			Preset: v.Preset, InvitedBy: it.InvitedBy, Status: it.Status, Step: v.Step, Error: v.Error, Plan: PlanFrom(it.Plan),
			CreatedAt: v.CreatedAt, ExpiresAt: v.ExpiresAt, MailedAt: v.MailedAt, MailError: v.MailError, AcceptedAt: v.AcceptedAt, Personal: v.Personal}
	}
	return out
}

// IDRequest names an invitation.
type IDRequest struct {
	ID uint64 `json:"id,string"`
}

type LinkResponse struct {
	rest.Status
	URL string `json:"url,omitempty"`
}

type CancelResponse struct {
	rest.Status
	TenantKept bool `json:"tenantKept"`
}

type LookRequest struct {
	Token string `json:"token"`
}

type LookResponse struct {
	rest.Status
	Email      string `json:"email,omitempty"`
	Name       string `json:"name,omitempty"`
	TenantName string `json:"tenantName,omitempty"`
	InvitedBy  string `json:"invitedBy,omitempty"`
	FirstStep  string `json:"firstStep,omitempty"`
	Ready      bool   `json:"ready"`
	SignUp     bool   `json:"signUp,omitempty"`   // they signed up themselves (forge 88k-3)
	Username   string `json:"username,omitempty"` // they have an account: ask for its password
	// A link into a personal side (forge 79a-3)
	Personal    bool     `json:"personal,omitempty"`
	People      []string `json:"people,omitempty"`
	Me          string   `json:"me,omitempty"` // who is signed in here
	MyAddress   bool     `json:"myAddress,omitempty"`
	SameAddress bool     `json:"sameAddress,omitempty"`
}

func LookResponseFrom(r invitationservice.LookResponse) LookResponse {
	return LookResponse{Status: rest.StatusFrom(r.Common), Email: r.Email, Name: r.Name, TenantName: r.TenantName, InvitedBy: r.InvitedBy,
		FirstStep: r.FirstStep, Ready: r.Ready, SignUp: r.SignUp, Username: r.Username,
		Personal: r.Personal, People: r.People, Me: r.Me, MyAddress: r.MyAddress, SameAddress: r.SameAddress}
}

type AcceptRequest struct {
	Token       string `json:"token"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Password    string `json:"password"`
	// For a link into a personal side: join as who is signed in, or say no.
	AsMe bool `json:"asMe,omitempty"`
	No   bool `json:"no,omitempty"`
	Mine bool `json:"mine,omitempty"`
}

func (r AcceptRequest) ToArgs(args features.ServiceArgs) invitationservice.AcceptArgs {
	return invitationservice.AcceptArgs{ServiceArgs: args, Token: r.Token, Username: r.Username, DisplayName: r.DisplayName, Password: r.Password, AsMe: r.AsMe, No: r.No, Mine: r.Mine}
}
