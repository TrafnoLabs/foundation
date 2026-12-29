package tenantservice

import (
	"context"
	"io"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/identity"
)

// Service manages tenants and their members, for administrators
// (the Tenant editor; documentation/MultiTenant.md › Built in slice 10).
type Service interface {
	List(args ListArgs) ListResponse
	Create(args CreateArgs) CreateResponse
	Rename(args RenameArgs) RenameResponse
	// Delete closes a tenant at once: nobody is in it, nothing of it runs or
	// can be read (forge 88k-10). All of it is still there, and Restore
	// brings it back, for identity.KeepDeleted; then its data may be removed
	// for good. The deployment's own tenants cannot be deleted, nor one that
	// is still paid for.
	Delete(args DeleteArgs) DeleteResponse
	// Removals lists the deleted tenants: a Super Administrator's all of
	// them, anybody else's those they owned or deleted.
	Removals(args RemovalsArgs) RemovalsResponse
	// Restore brings a deleted tenant back as it was, for one of those who
	// may see it in Removals.
	Restore(args RestoreArgs) RestoreResponse
	// RemoveNow removes a deleted tenant's data for good without waiting.
	// The caller has just confirmed who they are.
	RemoveNow(args RemoveNowArgs) RemoveNowResponse
	// Suspend closes a tenant until Lift, with all in it left as it is
	// (forge 88k-5), and its Owners are written to. The deployment's own
	// tenants cannot be, nor the one that sells its applications, nor the
	// caller's.
	Suspend(args SuspendArgs) SuspendResponse
	// Lift opens a suspended tenant again.
	Lift(args LiftArgs) LiftResponse
	// Export asks for the caller's own copy of what is in one of their
	// tenants (forge 88k-11): what they made or, for its Owner, everything
	// they may read. It is made in the background. The caller has just
	// confirmed who they are.
	Export(args ExportArgs) ExportResponse
	// Exports lists the copies the caller asked for, the last first.
	Exports(args ExportsArgs) ExportsResponse
	// OpenExport opens one's file, which only who asked for it gets.
	//svc:local
	OpenExport(args OpenExportArgs) OpenExportResponse
	Members(args MembersArgs) MembersResponse
	// SecondFactor reads whom the tenant asks for two-factor sign-in, and sets
	// it for its Owner, who must have it themselves (forge 88l-6).
	SecondFactor(args SecondFactorArgs) SecondFactorResponse
	// AddMember adds a member, or makes a guest a member (forge 26j-4a:
	// keeping their grants), with identity.DefaultMemberRole.
	AddMember(args AddMemberArgs) AddMemberResponse
	// AddGuest adds a guest by email (forge 26j-4a): a person who never
	// signs in to the tenant, with no role until one is granted. A user
	// with that email is reused (a member elsewhere stays one there), else
	// one is made with no password. At most the service's guest cap
	// (WithMaxGuests) per tenant.
	AddGuest(args AddGuestArgs) AddGuestResponse
	// RemoveMember ends the user's sessions in the tenant.
	RemoveMember(args RemoveMemberArgs) RemoveMemberResponse
	// Help lets an account into a tenant for a while to find the cause of a
	// defect (forge 77b-4), with the Support role and the tenant's app roles
	// named. The caller needs tenant.help and to be allowed to grant each
	// role. It ends by itself; the Owners are told. For a personal tenant it
	// asks whose it is, and nothing begins before their yes (forge 79a-2).
	Help(args HelpArgs) HelpResponse
	// EndHelp ends an account's help now. Whoever may remove members may, and
	// in a personal tenant everybody in it.
	EndHelp(args EndHelpArgs) EndHelpResponse
	// Helping is who helps a tenant now, and for someone who may start help
	// the app roles there are to give.
	Helping(args HelpingArgs) HelpingResponse
	// SweepHelp ends what is over and tells the Owners of what is new; every
	// process asks for it now and then, and doing it twice is harmless.
	//svc:local
	SweepHelp(args SweepHelpArgs) SweepHelpResponse
	// MySides is the caller's tenants, what each may become, and what the
	// caller is asked (forge 79a-1).
	MySides(args MySidesArgs) MySidesResponse
	// MakePersonal makes the caller a personal side, or makes one of a tenant
	// they own where it stands, once everybody in it has said yes.
	MakePersonal(args MakePersonalArgs) MakePersonalResponse
	// AskPersonal asks somebody into the caller's personal side. It answers
	// the same whether or not anybody has the username.
	AskPersonal(args AskPersonalArgs) AskPersonalResponse
	// HandOver asks somebody in the caller's personal side to take it over.
	// An ordinary tenant is handed over by giving the Owner role.
	HandOver(args HandOverArgs) HandOverResponse
	// AnswerPersonal answers a question the caller was asked; a yes does what
	// was asked.
	AnswerPersonal(args AnswerPersonalArgs) AnswerPersonalResponse
	// WithdrawPersonal takes a question back that the caller asked.
	WithdrawPersonal(args WithdrawPersonalArgs) WithdrawPersonalResponse
	// Leave takes the caller out of a tenant: not its only Owner, nor the
	// person whose personal side it is.
	// Out of a personal side, what they made there is put together for them
	// (identity.Part), as it is for whoever is taken out of one.
	Leave(args LeaveArgs) LeaveResponse
	// ClosePersonal closes the caller's own personal side (forge 79a-4): at
	// once when nobody else is in it; else the others are told, and it closes
	// identity.CloseNotice later. Closed, it is as any deleted tenant.
	ClosePersonal(args ClosePersonalArgs) ClosePersonalResponse
	// KeepPersonal takes a closing back that is still to come.
	KeepPersonal(args KeepPersonalArgs) KeepPersonalResponse
	// LaterPersonal answers *Not now* to being told, once, that a business's
	// seat includes a personal side (forge 79b-2).
	LaterPersonal(args LaterPersonalArgs) LaterPersonalResponse
	// Sponsor gives a tenant's members what a paid seat includes without a
	// subscription, or stops it (tenant.sponsor on app).
	Sponsor(args SponsorArgs) SponsorResponse
	// SweepPersonal closes those whose day has come, once everybody's copy of
	// what they made is there; every process asks for it now and then.
	//svc:local
	SweepPersonal(args SweepPersonalArgs) SweepPersonalResponse
}

// Summary is a tenant with its member count.
type Summary struct {
	identity.Tenant
	Members int64
	// Suspensions are the tenant's, the last first, for whoever may suspend
	// it (forge 88k-5).
	Suspensions []Suspension `gorm:"-"`
}

// Suspension is one with the names of who suspended and lifted it.
type Suspension struct {
	identity.Suspension
	ByName, LiftedByName string
}

type SuspendArgs struct {
	features.ServiceArgs
	TenantID uint64
	// Why is kept, and its Owners read it.
	Why string
}

type SuspendResponse struct {
	Common features.ServiceResponse
}

type LiftArgs struct {
	features.ServiceArgs
	TenantID uint64
	// Why may be empty, and is kept for whoever may suspend.
	Why string
}

type LiftResponse struct {
	Common features.ServiceResponse
}

type ListArgs struct {
	features.ServiceArgs
}

type ListResponse struct {
	Common  features.ServiceResponse
	Tenants []Summary
}

type CreateArgs struct {
	features.ServiceArgs
	Name string
}

type CreateResponse struct {
	Common features.ServiceResponse
	Tenant identity.Tenant
}

type RenameArgs struct {
	features.ServiceArgs
	TenantID uint64
	Name     string
}

type RenameResponse struct {
	Common features.ServiceResponse
	Tenant identity.Tenant
}

type DeleteArgs struct {
	features.ServiceArgs
	TenantID uint64
	// RemoveAt is from when its data may be removed, for one that has had
	// its time already; only the server says so. Zero is 60 days from now.
	RemoveAt time.Time
	// Unpaid is, for the server's own use, a personal tenant nobody has paid
	// for in a long time (forge 79b-4): the others in it get what they made
	// first, and until it is ready the deletion is refused.
	Unpaid bool
}

type DeleteResponse struct {
	Common features.ServiceResponse
}

type RemovalsArgs struct {
	features.ServiceArgs
}

// Removal is a deleted tenant as listed.
type Removal struct {
	identity.Removal
	// People is how many were in it; -1 is not known.
	People int
	// CanRestore and CanRemove say that the caller may bring it back, and
	// have its data removed now.
	CanRestore, CanRemove bool
	// Own says that the caller owned or deleted it, and Personal that it is
	// a person's own (forge 79a-1): only they bring it back.
	Own, Personal bool
}

type RemovalsResponse struct {
	Common   features.ServiceResponse
	Removals []Removal
	// All says that the caller sees everybody's.
	All bool
}

type RestoreArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type RestoreResponse struct {
	Common features.ServiceResponse
	Tenant identity.Tenant
}

type RemoveNowArgs struct {
	features.ServiceArgs
	TenantID uint64
	// Session is the caller's refresh token, in whose session they confirmed
	// who they are.
	Session string
}

type RemoveNowResponse struct {
	Common features.ServiceResponse
}

type ExportArgs struct {
	features.ServiceArgs
	TenantID uint64
	// Mine is what the caller made; without it, everything they may read.
	Mine bool
	// Session is the caller's refresh token, in whose session they confirmed
	// who they are.
	Session string
}

type ExportResponse struct {
	Common features.ServiceResponse
	Export identity.Export
}

type ExportsArgs struct {
	features.ServiceArgs
}

// Export is one with its tenant's name.
type Export struct {
	identity.Export
	Tenant string
}

type ExportsResponse struct {
	Common  features.ServiceResponse
	Exports []Export
}

type OpenExportArgs struct {
	features.ServiceArgs
	ID uint64
}

type OpenExportResponse struct {
	Common features.ServiceResponse
	Name   string // the file's
	Size   int64
	// Content is the caller's to close.
	Content io.ReadCloser
}

type MembersArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type MembersResponse struct {
	Common features.ServiceResponse
	Users  []identity.User
	Roles  map[uint64][]string  // the role names each member holds on the tenant
	Guests map[uint64]bool      // the users who are guests there (forge 26j-4a)
	Until  map[uint64]time.Time // the users who help there, and until when (forge 77b-4)
	// Seats are what the tenant's subscriptions hold for its members, Taken
	// how many members there are, and Unseated those past the last seat, who
	// stay (forge 79b-1).
	Seats    identity.Seats
	Taken    int
	Unseated map[uint64]bool
	// Personal tells that a paid seat includes a personal side: that they
	// include one, and never who has it (forge 79b-2).
	Personal bool
}

type SecondFactorArgs struct {
	features.ServiceArgs
	TenantID uint64
	For      *string // identity.AsksNobody and so on; nil only reads
}

type SecondFactorResponse struct {
	Common features.ServiceResponse
	For    string
	From   *time.Time // when signing in begins to ask
	Owner  bool       // the caller may change it
	// Without are those who sign in to the tenant without a second step, for
	// its Owner.
	Without []uint64
}

type AddMemberArgs struct {
	features.ServiceArgs
	TenantID uint64
	UserID   uint64
}

type AddMemberResponse struct {
	Common features.ServiceResponse
}

type AddGuestArgs struct {
	features.ServiceArgs
	TenantID uint64
	Email    string
	Name     string
	// Space adds a guest who only joins spaces (forge 68c-2): counted
	// against Allowance, the tenant's space guests allowance, apart from
	// the cap on other guests; 0 is no limit (global spaces).
	Space     bool
	Allowance int
	// Share adds a guest something is being shared with (forge 83d-1), who
	// is one for as long as anything is; they count against the cap on
	// guests. As with Space, a member is no error but given back.
	Share bool
}

type AddGuestResponse struct {
	Common features.ServiceResponse
	UserID uint64
	// Member is true when the address is already a member's of the tenant
	// and Space or Share was asked (forge 68c-2, 83d-1): nothing was added, and UserID is
	// the member's.
	Member bool
}

type RemoveMemberArgs struct {
	features.ServiceArgs
	TenantID uint64
	UserID   uint64
}

type RemoveMemberResponse struct {
	Common features.ServiceResponse
}

type HelpArgs struct {
	features.ServiceArgs
	TenantID uint64
	UserID   uint64
	RoleIDs  []uint64      // the tenant's app roles to give beside Support
	For      time.Duration // identity.HelpDefault when 0
	Note     string        // why, for whose personal tenant it is
}

type HelpResponse struct {
	Common features.ServiceResponse
	Help   identity.Help
	// Asked: it is a personal tenant, and begins when whose it is says yes.
	Asked bool
}

type EndHelpArgs struct {
	features.ServiceArgs
	TenantID uint64
	UserID   uint64
}

type EndHelpResponse struct {
	Common features.ServiceResponse
}

type HelpingArgs struct {
	features.ServiceArgs
	TenantID uint64
}

// HelpRole is an app role that may be given with help.
type HelpRole struct {
	ID          uint64
	App         string
	Name        string
	Description string
}

type HelpingResponse struct {
	Common features.ServiceResponse
	Helps  []identity.Help
	Roles  []HelpRole
	// Asked are the questions to help that wait for an answer.
	Asked []identity.PersonalAsk
}

type SweepHelpArgs struct {
	features.ServiceArgs
	// Tell gives the tenant's Owners the news of a help that began; it is
	// asked again while it fails.
	Tell func(ctx context.Context, h identity.Help, account string, owners []uint64) error
	// TellAsked tells whose personal tenant it is that somebody asks to help.
	TellAsked func(ctx context.Context, a identity.PersonalAsk, account string) error
}

type SweepHelpResponse struct {
	Common features.ServiceResponse
	Ended  int
	Told   int
}

// Personal sides (forge 79a-1, identity/Personal.go).

// PersonalPerson is somebody in a personal side, or in a tenant its Owner may
// make one of.
type PersonalPerson struct {
	UserID uint64
	Name   string
	Owner  bool
	Mine   bool // whose side it is
}

// PersonalHelp is somebody let into a personal side to help (forge 79a-2):
// now, or before.
type PersonalHelp struct {
	UserID uint64
	Name   string
	Since  time.Time
	Until  time.Time // when it ended, once Over
	Over   bool
}

// PersonalQuestion is a question somebody was asked, as its asker sees it:
// waiting, yes or no. A username nobody has waits as any other does.
type PersonalQuestion struct {
	ID      uint64
	Kind    string // identity.AskTurn and so on
	Name    string
	State   string
	Expires time.Time
}

// MySide is one of the caller's tenants as Account › Tenants shows it.
type MySide struct {
	Tenant identity.Tenant
	Owner  bool
	// People and Questions are there for a personal side, and for the Owner
	// of a small tenant.
	People    []PersonalPerson
	Questions []PersonalQuestion
	// Helps is for a personal side, those helping now first, then who did.
	Helps []PersonalHelp
	// Problems is what stops it from becoming the caller's personal side, for
	// its Owner; CannotLeave why the caller may not leave it.
	Problems    []identity.PersonalProblem
	CannotLeave string
}

// MyQuestion is one the caller is asked.
type MyQuestion struct {
	ID       uint64
	Kind     string
	TenantID uint64
	Tenant   string
	From     string
	People   []string // who is there
	Expires  time.Time
	// Helper would be let in for Hours, because of Note (identity.AskHelp).
	Helper string
	Hours  int
	Note   string
}

type MySidesArgs struct {
	features.ServiceArgs
}

type MySidesResponse struct {
	Common    features.ServiceResponse
	Sides     []MySide
	Questions []MyQuestion
	MayMake   bool // the caller may make a new personal side
	// Sponsored tells that a business pays for the caller, who has none yet,
	// so making one costs nothing (forge 79b-2), and Offer that they have not
	// been told, or not answered.
	Sponsored bool
	Offer     bool
	Off       bool // no more are made on this server (identity.PersonalOn)
	Most      int  // how many people one has at most
}

type MakePersonalArgs struct {
	features.ServiceArgs
	TenantID uint64 // 0 makes a new tenant
	Name     string // the new one's; the person's own name when empty
}

type MakePersonalResponse struct {
	Common features.ServiceResponse
	Tenant identity.Tenant
	// Waiting are those who were asked and have not answered; it is personal
	// once the last says yes.
	Waiting []string
	// Covered tells that what the Personal plan holds may be installed in the
	// new one (forge 79b-2).
	Covered bool
}

type LaterPersonalArgs struct {
	features.ServiceArgs
}

type LaterPersonalResponse struct {
	Common features.ServiceResponse
}

type SponsorArgs struct {
	features.ServiceArgs
	TenantID uint64
	On       bool
}

type SponsorResponse struct {
	Common features.ServiceResponse
}

// AskPersonalArgs asks an account by its Username, or whoever reads Email,
// who gets a link that lets them in once (forge 79a-3).
type AskPersonalArgs struct {
	features.ServiceArgs
	TenantID uint64
	Username string
	Email    string
}

type AskPersonalResponse struct {
	Common features.ServiceResponse
}

type HandOverArgs struct {
	features.ServiceArgs
	TenantID uint64
	UserID   uint64
}

type HandOverResponse struct {
	Common features.ServiceResponse
}

type AnswerPersonalArgs struct {
	features.ServiceArgs
	QuestionID uint64
	Yes        bool
}

type AnswerPersonalResponse struct {
	Common features.ServiceResponse
}

type WithdrawPersonalArgs struct {
	features.ServiceArgs
	QuestionID uint64
}

type WithdrawPersonalResponse struct {
	Common features.ServiceResponse
}

type LeaveArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type LeaveResponse struct {
	Common features.ServiceResponse
}

type ClosePersonalArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type ClosePersonalResponse struct {
	Common features.ServiceResponse
	// Closes is when it does; nil once it has.
	Closes *time.Time
}

type KeepPersonalArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type KeepPersonalResponse struct {
	Common features.ServiceResponse
}

type SweepPersonalArgs struct {
	features.ServiceArgs
}

type SweepPersonalResponse struct {
	Common features.ServiceResponse
	Closed int
}
