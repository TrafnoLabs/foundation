// Package appcatalogservice is the deployment's application catalog (forge
// 88a, documentation/Apps.md › Built in forge 88a): which applications
// there are, which tenants a Super Administrator offers each to, and
// installing and uninstalling them in a tenant the caller administers,
// whether or not they are signed in to it.
package appcatalogservice

import (
	"encoding/json"
	"github.com/SgtFlame/foundation/backend/features/tenancy/trial"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/apps/updates"
)

type Service interface {
	// List is the applications of a tenant: those installed, those offered
	// to it and those it published itself. It needs app.install on the
	// tenant. Who may offer apps sees the ones not offered too.
	List(args ListArgs) ListResponse
	// Offers is every application that can be offered and to whom it is. It
	// needs appCatalog.offer on the application, as SetOffer and
	// OfferTenant do.
	Offers(args OffersArgs) OffersResponse
	// SetOffer offers an application to none, all or selected tenants.
	// Withdrawing an offer uninstalls nothing.
	SetOffer(args SetOfferArgs) SetOfferResponse
	// OfferTenant offers an application to one tenant, or no longer. One
	// offered to all tenants cannot be withdrawn from one of them: 409
	// offered_to_all.
	OfferTenant(args OfferTenantArgs) OfferTenantResponse
	// Install installs an application in a tenant, after the ones it
	// requires, or with Update takes an installed one to the deployment's
	// definitions, keeping what the tenant changed (forge 97a-1). 403 app_not_offered when it is not offered there. The
	// caller is given the app's installer role if they are a member.
	Install(args InstallArgs) InstallResponse
	// ReviewUpdate is what updating an installed application would do, in
	// words, writing nothing (forge 97a-1): what the tenant changed, which
	// an update keeps, what is new, and where both changed one thing, which
	// Install with Update refuses (409 update_clashes) until Picks says
	// which stays. Access as Install's.
	//svc:idempotent
	ReviewUpdate(args ReviewUpdateArgs) ReviewUpdateResponse
	// Uninstall takes an application out of a tenant, keeping its records;
	// 409 app_needed while an installed app requires it. A bundle
	// leaves its apps installed unless WithApps, which takes out those no
	// other installed app requires.
	Uninstall(args UninstallArgs) UninstallResponse
	// Offered tells whether a tenant's people may install an app: one
	// offered to it, or one that is not the catalog's.
	//svc:idempotent
	Offered(args OfferedArgs) OfferedResponse
	// Seeded records that a tenant has the deployment's copies of apps and,
	// with Offer, offers them to it, as when a Super Administrator seeds
	// it. Only service principals may call it.
	Seeded(args SeededArgs) SeededResponse
	// Includes tells whether a tenant has the use of an app, and by what:
	// a person's offer, a subscription, or neither. It is what a feature
	// asks that is there only for those who were given or pay for an app
	// (forge 88j-2); what is installed is another question. Access as
	// Offered's.
	//svc:idempotent
	Includes(args IncludesArgs) IncludesResponse
	// Sales is who sells the deployment's applications by subscription,
	// what each of its subscription items pays for, and its subscriptions
	// with the tenants they were joined to (forge 88j-2). It needs
	// appCatalog.offer on the application, as SetSeller, SetSale and
	// JoinSubscription do.
	Sales(args SalesArgs) SalesResponse
	// SubscribeLink makes a link where a customer that has a subscription
	// for the tenant subscribes to another of the seller's items, with the
	// discount new subscribers get (forge 88m-1). It needs appCatalog.offer
	// on the application, as the next three do.
	SubscribeLink(args SubscribeLinkArgs) SubscribeLinkResponse
	// ChangeSubscription changes one of the seller's subscriptions in
	// Stripe: how many it is for, whether it ends when it is paid until, or
	// its discount, one that has not begun being given when it does. Sales shows it once Stripe's event reaches Billing. The
	// same change asked again changes nothing.
	//svc:idempotent
	ChangeSubscription(args ChangeSubscriptionArgs) ChangeSubscriptionResponse
	// SaveDiscount makes a discount in the seller's Billing (forge 88m-2):
	// a percentage off monthly bills, given between two times and lasting as
	// Lasts says (forge 88m-3). It cannot be changed afterwards, only stopped.
	SaveDiscount(args SaveDiscountArgs) SaveDiscountResponse
	// StopDiscount stops one from being given. Subscriptions that have it
	// keep it for as long as it lasts.
	//svc:idempotent
	StopDiscount(args StopDiscountArgs) StopDiscountResponse
	// PersonalPlans is who pays for the Personal plan in each of the
	// caller's personal tenants, as the caller may know it, and what it
	// costs (forge 79b-3). What was paid for on Stripe's page since is seen
	// to first. It needs no grant, as the next two do: each speaks only for
	// the caller.
	PersonalPlans(args PersonalPlansArgs) PersonalPlansResponse
	// PayPersonal gives the page where the caller pays for the plan: for
	// themselves and whoever said yes to their offer, or, with no tenant,
	// for a personal tenant that is made once it is paid.
	PayPersonal(args PayPersonalArgs) PayPersonalResponse
	// SetPersonalBill says who pays for whom: the caller offers to pay for
	// everybody or takes that back, answers an offer, or ends or keeps
	// their own subscription.
	SetPersonalBill(args SetPersonalBillArgs) SetPersonalBillResponse
	// KeepPersonal finishes what was paid for and keeps every payer's
	// subscription at the people it is for. Only service principals may
	// call it.
	//svc:idempotent
	KeepPersonal(args KeepPersonalArgs) KeepPersonalResponse
	// SetSeller names the one tenant whose Billing sells applications, or
	// nobody. Subscriptions of a former seller count for nothing.
	SetSeller(args SetSellerArgs) SetSellerResponse
	// SetSale joins one of the seller's subscription items to the
	// application it pays for, or to none.
	SetSale(args SetSaleArgs) SetSaleResponse
	// SignUpOffers is what the public sign-up page offers, for service
	// principals alone: nobody's subscription is in it (forge 88k-2).
	SignUpOffers(args SignUpOffersArgs) SignUpOffersResponse
	// SeatPrice is what one more seat for a member costs the tenant, before
	// anybody is asked to add it (forge 79b-1). It needs app.install on the
	// tenant, as PayLink does.
	SeatPrice(args SeatPriceArgs) SeatPriceResponse
	// AddSeat adds a seat to the tenant's subscription, the rest of the
	// period going on its next bill, or answers with a link where the first
	// such subscription is paid. It needs app.install on the tenant. 409
	// seats_changed when it has another number than the caller saw, so that
	// one press adds one.
	AddSeat(args AddSeatArgs) AddSeatResponse
	// SetSeat names a member of a tenant as a user of an application that
	// has named users, or no longer (forge 88j-5). It needs app.install on
	// the tenant; 409 no_seat_left when its subscription includes no more
	// people.
	SetSeat(args SetSeatArgs) SetSeatResponse
	// JoinSubscription says which tenant a subscription is for, or none.
	// The customer's other subscriptions joined to none go with it, and so
	// do those it makes later.
	JoinSubscription(args JoinSubscriptionArgs) JoinSubscriptionResponse
	// Reserve keeps what somebody is about to pay for, for JoinPurchase to
	// join the subscription they then have to its tenant with nobody's
	// help (forge 88k-3). Asked again with the key, it keeps it until the
	// later time; 409 purchase_differs for something else. Only service
	// principals may call it and JoinPurchase, once they have checked who
	// is buying for what.
	//svc:idempotent
	Reserve(args ReserveArgs) ReserveResponse
	// JoinPurchase joins the subscription somebody paid for to the tenant
	// it was reserved for, or, reserved for none, to one made since. It
	// says the same when asked again, and refuses with 409 what is too late
	// (purchase_late), of another item or quantity (purchase_differs), a
	// second subscription for one purchase (purchase_used) and one that is
	// joined to another tenant (subscription_joined): those stay joined to
	// none, for a Super Administrator to see.
	//svc:idempotent
	JoinPurchase(args JoinPurchaseArgs) JoinPurchaseResponse
	// Subscribed applies one event of a seller's subscription, once and in
	// order: one no later than the last applied changes nothing. Only
	// service principals may call it, as Holds and Told.
	//svc:idempotent
	Subscribed(args SubscribedArgs) SubscribedResponse
	// Holds is what the server needs to know of every tenant at once: the
	// seller, who has a seat of what (forge 88j-5), the applications held because the subscription that included
	// them stopped (forge 88j-3), and what tenants are yet to be told.
	//svc:idempotent
	Holds(args HoldsArgs) HoldsResponse
	// Covers tells whether somebody has what the Personal plan holds in a
	// personal tenant: they are paid for there, or are in the free days after
	// (forge 79b-5).
	//svc:idempotent
	Covers(args CoversArgs) CoversResponse
	// Told records that a tenant was told of a step.
	//svc:idempotent
	Told(args ToldArgs) ToldResponse
	// Standing is a tenant's stopped subscriptions, for its members to see
	// why an application is, or soon will be, for reading only. It needs
	// app.read on the tenant.
	Standing(args StandingArgs) StandingResponse
	// PayLink makes a link where one of the tenant's subscriptions is paid:
	// the customer portal, or a new subscription where it ended. It needs
	// app.install on the tenant.
	PayLink(args PayLinkArgs) PayLinkResponse
	// CancelTrial has a tenant's free trial end without a charge, or, with
	// Keep, go on after all. It needs app.install on the tenant (forge
	// 88k-4a).
	CancelTrial(args CancelTrialArgs) CancelTrialResponse
	// StartNow ends a tenant's free trial before its day: the card is
	// charged for what was tried, the first period begins, and what limits a
	// trial goes with it (forge 88k-5b). It needs app.install on the tenant.
	StartNow(args StartNowArgs) StartNowResponse
	// Again tells what subscribing again to what ended costs, and which card
	// pays. It needs app.install on the tenant (forge 88k-4b).
	Again(args AgainArgs) AgainResponse
	// StartAgain subscribes to it again, everything that ended together, on
	// the card its customer gave. It needs app.install on the tenant.
	StartAgain(args StartAgainArgs) StartAgainResponse
	// Changes are the bundles one of the tenant's subscriptions can change
	// to. It needs app.install on the tenant (forge 88k-4c).
	Changes(args ChangesArgs) ChangesResponse
	// PreviewChange tells what changing to one does: what is charged today
	// and from when what, and what it opens and closes. It changes nothing
	// and needs app.install on the tenant.
	PreviewChange(args PreviewChangeArgs) PreviewChangeResponse
	// ChangeBundle changes to it as previewed, at once or when the paid
	// period ends; naming what the subscription is for now takes back a
	// change that waits. It needs app.install on the tenant.
	ChangeBundle(args ChangeBundleArgs) ChangeBundleResponse
	// EndSubscription has a subscription of the tenant's end with its paid
	// period, or, with Keep, go on after all; a tenant's last bundle takes
	// what is charged beside it along. It needs app.install on the tenant.
	EndSubscription(args EndSubscriptionArgs) EndSubscriptionResponse
}

// The states of an application in a tenant.
const (
	StateInstalled = "installed"
	StateAvailable = "available"
	// StateNotOffered is listed only to who may offer it.
	StateNotOffered = "notOffered"
)

// SourceTenant is the kind of an app the tenant made itself.
const SourceTenant = "tenant"

// Item is an application as one tenant has it.
type Item struct {
	App         string
	Name        string
	Description string
	Icon        string
	Kind        string // catalog.Kind…, or tenant for one the tenant made
	State       string
	Offered     bool
	OfferedAll  bool     // to every tenant
	OfferedWith string   // the offered bundle that holds it, by name, when it is not offered itself
	Contains    []string // a bundle's apps, by name
	Included    bool     // comes with the others or the server: neither installed nor uninstalled here
	Installs    []string // the apps installing it would install too, by name: not libraries, nor a bundle's own
	NeededBy    []string // the installed apps that require it, by name
	Update      bool     // the deployment has newer definitions
	Version     int
	Grants      int    // the role grants uninstalling it would remove
	ByHand      bool   // offered by a person, itself or with a bundle, whatever is paid for
	Personal    bool   // the Personal plan, or in it, and the tenant is covered (forge 79b-2)
	Paid        *Paid  // the subscription that includes it, or did
	Seats       *Seats // its named users, for an app that has them
}

// Seats are the people a tenant named for an application (forge 88j-5).
type Seats struct {
	Limit int // how many its subscriptions include; 0 is as many as there are
	Users []SeatUser
}

// SeatUser is a person named, the first named first.
type SeatUser struct {
	UserID  uint64
	Covered bool // false for one more than the subscriptions include
}

// Paid is a subscription as it includes an application in a tenant.
type Paid struct {
	With     string    // the bundle or app it pays for, by name
	Standing string    // catalog.Standing…
	Until    time.Time // the end of the paid period, or of the grace
	Ends     bool      // ends then rather than being paid again
	Trial    bool      // it is its free trial, or was canceled in it
}

// OfferItem is an application and who it is offered to.
type OfferItem struct {
	App         string
	Name        string
	Description string
	Icon        string
	Kind        string
	Audience    string // none, all or selected
	Tenants     []uint64
	Paying      []uint64 // the tenants that have it by a subscription
	Named       bool     // it, or an app it holds, is only for those a tenant names (forge 88j-5)
}

type ListArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type ListResponse struct {
	Common features.ServiceResponse
	Apps   []Item
}

type OffersArgs struct {
	features.ServiceArgs
}

type OffersResponse struct {
	Common features.ServiceResponse
	Apps   []OfferItem
}

// SetOfferArgs: Tenants count only with the audience selected.
type SetOfferArgs struct {
	features.ServiceArgs
	App      string
	Audience string
	Tenants  []uint64
}

type SetOfferResponse struct {
	Common features.ServiceResponse
}

type OfferTenantArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
	Offered  bool
}

type OfferTenantResponse struct {
	Common features.ServiceResponse
}

type InstallArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
	Update   bool
	Picks    []updates.Pick // for an update: what stays where both changed one thing
	Reset    bool           // for an update: back to the deployment's definitions, whatever the tenant changed
	Choice   updates.Choice // for an update: which of its changes are left out, or that the last update is taken back (forge 97d-1)
}

// ReviewUpdateArgs: with Picks, the clashes that are left.
type ReviewUpdateArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
	Picks    []updates.Pick
	Choice   updates.Choice
	Mine     []updates.Mine // the tenant's changes in use, for the review to name (forge 97d-1)
	// Stage puts the application as the update would leave it on this
	// branch of it, for a preview; what was there before is replaced.
	Stage string
	// Work makes Stage a new branch that a change is made on over the
	// update, instead (forge 97d-2).
	Work bool
}

// ReviewUpdateResponse has the application and then the libraries that are
// updated with it and that the tenant changed.
type ReviewUpdateResponse struct {
	Common features.ServiceResponse
	Apps   []updates.Review
	Update bool // the deployment has newer definitions than the tenant took
}

type InstallResponse struct {
	Common    features.ServiceResponse
	Installed []string // app ids, in the order they were installed
}

type UninstallArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
	WithApps bool // a bundle's apps too
}

type UninstallResponse struct {
	Common      features.ServiceResponse
	Uninstalled []string // app ids, in the order they were taken out
}

type OfferedArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
}

type OfferedResponse struct {
	Common  features.ServiceResponse
	Offered bool
}

type SeededArgs struct {
	features.ServiceArgs
	TenantID uint64
	Apps     []string
	Offer    bool
}

type SeededResponse struct {
	Common features.ServiceResponse
}

type IncludesArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
}

// What includes an app in a tenant.
const (
	ByOffer        = "offer"
	ByPersonal     = "personal" // the Personal plan of a covered personal tenant (forge 79b-2)
	BySubscription = "subscription"
	ByTenant       = "tenant" // it is no package of the deployment: the tenant's own
)

type IncludesResponse struct {
	Common   features.ServiceResponse
	Included bool
	By       string // ByOffer first, "" when it is not included
	Paid     *Paid  // the subscription, when one includes it, or did
}

type SalesArgs struct {
	features.ServiceArgs
}

// SaleItem is a subscription item of the seller's.
type SaleItem struct {
	Item  string
	Name  string
	Price string // as people read it, such as 12.00 USD a month
	App   string // what it pays for, or ""
	Seats int    // the people it includes; 0 is as many as there are
	Extra bool   // it only adds people to another subscription to App
	// Members is one whose people are the tenant's members (forge 79b-1)
	Members bool
	// Interval is month or year; a discount is for monthly ones
	Interval string
	Rate     string // what it costs each time, as Billing has it, such as 12.00
	Ended    bool   // no longer sold
	// What the public sign-up page does with it (forge 88k-2)
	Plan   bool   // each person's own plan, charged beside a bundle
	SignUp bool   // on the page
	Trial  bool   // can be tried there first
	Preset string // the invitation preset its workspace is made as
}

// Subscription is one of the seller's subscriptions.
type Subscription struct {
	Subscription string
	Customer     string // the company's name
	Item         string // the item's name
	App          string // what the item pays for, or ""
	TenantID     uint64 // 0 until joined
	Status       string
	Paid         Paid
	// What is billed (forge 88m-1)
	ItemID     string
	CustomerID string
	Quantity   int
	Extra      bool   // it only adds people, Quantity of them, to another subscription
	People     int    // the people it includes; 0 is as many as there are, or for one that only adds
	Rate       string // for one of it, such as 29.00
	Interval   string // month or year
	// Monthly is what it brings a month now, in cents, its discount taken
	// off and a year divided by twelve: 0 in a trial and while it is not paid.
	Monthly       int64
	Discount      string // the discount's id, while it has one
	DiscountName  string
	DiscountOff   int       // percent
	DiscountUntil time.Time // zero while it has one: kept as long as it is subscribed
	NextDiscount  string    // the id of one that has not begun, given when it does
	Next          string    // the name of the item it changes to when its period ends
}

// How long whoever has a discount has it (forge 88m-3).
const (
	LastsMonths   = "months"   // its months, from when each was given it
	LastsUntilEnd = "untilEnd" // it ends for everyone at Until
	LastsForever  = "forever"  // they keep it as long as they subscribe
)

// Discount is a percentage off monthly bills, given between From and Until.
type Discount struct {
	ID      string
	Name    string
	Percent int
	Lasts   string    // Lasts…
	Months  int       // for LastsMonths
	Items   []string  // the ids of the items it is for; empty for every monthly one
	Offered bool      // taken off by itself for whoever is new to the item
	From    time.Time // when it begins and is over; zero for no bound
	Until   time.Time
	Active  bool
}

// NamedOf is how many people a tenant named for an application that has
// named users.
type NamedOf struct {
	TenantID uint64
	App      string
	Name     string // the application's
	Named    int
	Limit    int // how many its subscriptions include; 0 is as many as there are
}

// Shop is what a seller's Billing says of what it sells.
type Shop struct {
	Items     []SaleItem
	Customers map[string]string // names by id
	Bills     map[string]Bill   // by subscription
	Discounts []Discount
	Currency  string
	Manages   bool // its Billing can change subscriptions and give discounts
}

// Bill is what a subscription is billed.
type Bill struct {
	Rate          string
	Interval      string
	Discount      string
	DiscountName  string
	DiscountOff   int
	DiscountUntil time.Time
	NextDiscount  string
}

type SalesResponse struct {
	Common        features.ServiceResponse
	Seller        uint64 // 0: nobody
	Problem       string // why its items cannot be read, such as no Billing there
	Items         []SaleItem
	Subscriptions []Subscription
	Discounts     []Discount
	Named         []NamedOf
	Currency      string // such as usd
	Manages       bool   // false until the seller's Billing is updated to one that can (forge 88m)
}

type SubscribeLinkArgs struct {
	features.ServiceArgs
	TenantID uint64
	Item     string
	Quantity int // 0 is one
}

type SubscribeLinkResponse struct {
	Common   features.ServiceResponse
	URL      string
	Discount string // what is taken off, in words, or ""
}

// What ChangeSubscriptionArgs.Ends says.
const (
	EndsYes = "yes" // when it is paid until
	EndsNo  = "no"  // not after all
)

// NoDiscount takes away the discount a subscription has.
const NoDiscount = "none"

type ChangeSubscriptionArgs struct {
	features.ServiceArgs
	Subscription string
	Quantity     int    // 0 leaves it
	Ends         string // Ends…, "" leaves it
	Discount     string // a discount's id or NoDiscount, "" leaves it
}

type ChangeSubscriptionResponse struct {
	Common  features.ServiceResponse
	Changed bool // false when it was so already
}

type SaveDiscountArgs struct {
	features.ServiceArgs
	Name    string
	Percent int
	Lasts   string // Lasts…, "" is LastsMonths
	Months  int
	Items   []string
	Offered bool
	From    time.Time
	Until   time.Time
}

type SaveDiscountResponse struct {
	Common features.ServiceResponse
	ID     string
}

type StopDiscountArgs struct {
	features.ServiceArgs
	ID string
}

type StopDiscountResponse struct {
	Common features.ServiceResponse
}

type SetSellerArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type SetSellerResponse struct {
	Common features.ServiceResponse
}

type SetSaleArgs struct {
	features.ServiceArgs
	Item  string
	App   string // "" for none
	Seats int    // the people it includes; 0 is as many as there are
	Extra bool   // it only adds people, one for each it is taken for
	// Members is one whose people are the tenant's members, each taking a
	// seat (forge 79b-1); it may pay for no application.
	Members bool
	// For the sign-up page (forge 88k-2); an item that is a person's plan
	// may pay for no application.
	Plan   bool
	SignUp bool
	Trial  bool
	Preset string
}

// SignUpOffer is what somebody can choose on the public sign-up page: an
// application, most often a bundle, and how it can be paid for.
type SignUpOffer struct {
	App         string
	Name        string
	Description string
	Holds       []string // the names of the applications in it
	Items       []SaleItem
}

type SignUpOffersArgs struct {
	features.ServiceArgs
}

type SignUpOffersResponse struct {
	Common   features.ServiceResponse
	Seller   uint64 // 0 for nobody
	Currency string
	Offers   []SignUpOffer
	// Plans are how a person's own plan can be paid for.
	Plans []SaleItem
}

type SeatPriceArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type SeatPriceResponse struct {
	Common  features.ServiceResponse
	Limited bool // false: the tenant takes as many people as it likes
	Seats   int  // that it has now
	// Can is whether AddSeat may be asked; Why says why not.
	Can bool
	Why string
	// Unpaid is the subscription to pay first, for a PayLink, or "".
	Unpaid string
	Item   string // the name of what is added
	Link   bool   // it is a new subscription, which is paid on a page of its own
	// Rate is what one more costs each Interval (month or year), such as
	// 18.00, before DiscountOff percent until DiscountUntil (zero with a
	// discount: as long as it is subscribed).
	Rate          string
	Interval      string
	Currency      string
	DiscountOff   int
	DiscountUntil time.Time
	Trial         bool // nothing is paid until the trial ends
}

type AddSeatArgs struct {
	features.ServiceArgs
	TenantID uint64
	Seats    int // how many it had when the price was read
}

type AddSeatResponse struct {
	Common features.ServiceResponse
	Seats  int    // that it has now
	URL    string // where it is to be paid first, or ""
}

type SetSeatArgs struct {
	features.ServiceArgs
	App      string
	TenantID uint64
	UserID   uint64
	Given    bool
}

type SetSeatResponse struct {
	Common features.ServiceResponse
}

type SetSaleResponse struct {
	Common features.ServiceResponse
}

type JoinSubscriptionArgs struct {
	features.ServiceArgs
	Subscription string
	TenantID     uint64 // 0 for none
}

type JoinSubscriptionResponse struct {
	Common features.ServiceResponse
}

// ReserveArgs are what is about to be paid for.
type ReserveArgs struct {
	features.ServiceArgs
	Key      string // the caller's own, such as signup-<id>-bundle
	Item     string // one of the seller's subscription items
	Quantity int    // 0 is 1
	TenantID uint64 // 0 for one that is made once it is paid
	// Personal is for one person, UserID, who may be named only when it is
	// joined; otherwise it is for everybody in the tenant.
	Personal bool
	UserID   uint64
	By       uint64 // who began it, 0 for somebody without an account
	Customer string // the CRM company that pays
	Until    time.Time
}

type ReserveResponse struct {
	Common features.ServiceResponse
}

// JoinPurchaseArgs are a reserved purchase and the subscription that paid
// for it, as Stripe says it is.
type JoinPurchaseArgs struct {
	features.ServiceArgs
	Key          string
	Subscription string
	Item         string
	Quantity     int // 0 is 1
	Status       string
	PaidUntil    time.Time
	TenantID     uint64
	UserID       uint64 // the person, for a personal one that named none
}

type JoinPurchaseResponse struct {
	Common features.ServiceResponse
}

// SubscribedArgs is one event: the values of billingSubscription it set.
type SubscribedArgs struct {
	features.ServiceArgs
	SellerID     uint64
	Subscription string
	Values       map[string]json.RawMessage
	Deleted      bool
	At           time.Time
	Seq          uint64
}

type SubscribedResponse struct {
	Common features.ServiceResponse
}

type CoversArgs struct {
	features.ServiceArgs
	TenantID uint64
	UserID   uint64
}

type CoversResponse struct {
	Common  features.ServiceResponse
	Covered bool // false in every tenant that is not a personal one
}

type HoldsArgs struct {
	features.ServiceArgs
}

// Hold is an application held in a tenant.
type Hold struct {
	TenantID uint64
	App      string
	Name     string
	With     string    // what its subscription was for, by name
	Since    time.Time // the end of the grace
	Left     bool      // its subscription is for something else now (forge 88k-4c)
	// Personal is one in a personal tenant that is not paid for any more, for
	// UserID alone, or for everybody when that is 0 (forge 79b-4).
	Personal bool
	UserID   uint64
}

// Tell is a step a tenant's administrators are to be told of.
type Tell struct {
	TenantID     uint64
	Subscription string
	With         string
	Step         string // catalog.Tell…
	Members      bool   // it holds seats and no application
	Trial        bool   // canceled in its free trial, which is over
	Stopped      time.Time
	Until        time.Time // the end of the grace
}

type HoldsResponse struct {
	Common features.ServiceResponse
	Seller uint64
	Holds  []Hold
	Tell   []Tell
	Seats  []SeatsOf
}

// SeatsOf are the people who have the use of an application that has named
// users in a tenant.
type SeatsOf struct {
	TenantID uint64
	App      string
	Users    []uint64
}

type ToldArgs struct {
	features.ServiceArgs
	SellerID     uint64
	Subscription string
	Step         string
	Stopped      time.Time // which stopping it was
}

type ToldResponse struct {
	Common features.ServiceResponse
}

type StandingArgs struct {
	features.ServiceArgs
	TenantID uint64
}

// Stopped is a subscription of a tenant's that is not paid.
type Stopped struct {
	Subscription string
	Paid         Paid
	Apps         []string // the ids of the applications it alone includes
	Ended        bool     // it is over: it is subscribed to Again rather than paid
}

type StandingResponse struct {
	Common  features.ServiceResponse
	Stopped []Stopped
	MayPay  bool   // whether the caller may make a PayLink
	Trial   *Trial // its free trial, nil when it is in none
	// Goes is the day it is deleted, as its payers were told, since its
	// trial ended unpaid; zero otherwise (forge 88k-4b)
	Goes time.Time
	// Left are the ids of the applications held since the tenant changed to
	// a bundle without them (forge 88k-4c)
	Left []string
	// Has is what the tenant subscribes to, for who may pay, in Currency.
	Has      []Subscribed
	Currency string
}

// Subscribed is a subscription as its tenant reads it.
type Subscribed struct {
	Subscription string
	Name         string
	Item, App    string
	Bundle       bool   // it opens applications, rather than being charged beside one that does
	Amount       string // what it is billed each Interval, its quantity and discount in it
	Interval     string
	Quantity     int
	Until        time.Time // when it is billed next, or ends
	Ends         bool
	Trial        bool
	Unpaid       bool    // its last bill is not paid
	Next         *Charge // what it changes to at Until
	Change       bool    // it can change to another now
	End          bool    // it can be ended, or kept, by itself
}

type ChangesArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
}

// Bundle is something a subscription can change to.
type Bundle struct {
	Item        string
	App         string
	Name        string
	Description string
	Holds       []string // the names of the applications in it
	Amount      string
	Interval    string
	Now         bool // it begins at once, rather than when the paid period ends
}

type ChangesResponse struct {
	Common   features.ServiceResponse
	Currency string
	Bundles  []Bundle
}

type PreviewChangeArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
	Item         string
}

// Change is what changing a subscription does.
type Change struct {
	Name     string
	Now      bool   // it begins at once
	Trial    bool   // and is not paid until the free trial ends
	Today    string // what is charged now
	Currency string
	// Then is what it is billed each time from At on.
	Then     Charge
	At       time.Time
	Loses    []string // the names of applications that can then only be read and exported
	Gains    []string
	Discount string // the name of the discount that goes with it, if one does
	Card     *Card
	// Prorate is the moment this was worked out for: ChangeBundle is given
	// it, so that the same is charged.
	Prorate string
}

type PreviewChangeResponse struct {
	Common features.ServiceResponse
	Change Change
}

// ChangeBundleArgs change to it; Today and Prorate are of the Change the
// person saw.
type ChangeBundleArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
	Item         string
	Today        string
	Prorate      string
}

type ChangeBundleResponse struct {
	Common features.ServiceResponse
}

// EndSubscriptionArgs end one, or with Keep take that back. Reason and Text
// are as in CancelTrialArgs.
type EndSubscriptionArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
	Keep         bool
	Reason       string
	Text         string
}

type EndSubscriptionResponse struct {
	Common features.ServiceResponse
}

// Trial is a tenant's free trial, whatever it subscribes to as one.
type Trial struct {
	Subscription string    // the bundle's, whose card is the plan's too
	Until        time.Time // when it ends and the card is charged
	Ends         bool      // it was canceled: nothing is charged then
	// Stops names what of it was canceled by itself, on Stripe's page, while
	// the rest goes on; for who may pay.
	Stops []string
	// Charges are what is paid first, for who may pay; Total is their sum in
	// Currency, such as usd. Both are empty when they cannot be read.
	Charges         []Charge
	Total, Currency string
	Limits          *trial.Limits // what it may do until then, nil for no limits
}

// Charge is one subscription's first charge.
type Charge struct {
	Name     string
	Amount   string // with its quantity, and its discount taken off
	Interval string // month or year
}

// CancelTrialArgs cancel a tenant's trial, or with Keep take that back.
// Reason is one of gtmsignups.Reasons and Text what they wrote, both
// possibly empty.
type CancelTrialArgs struct {
	features.ServiceArgs
	TenantID uint64
	Keep     bool
	Reason   string
	Text     string
}

type CancelTrialResponse struct {
	Common features.ServiceResponse
}

type StartNowArgs struct {
	features.ServiceArgs
	TenantID uint64
}

type StartNowResponse struct {
	Common features.ServiceResponse
}

type PayLinkArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
	Card         bool // it is another card that is wanted, though it ended
}

// AgainArgs name the subscription that ended.
type AgainArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
}

// Again is what subscribing again to what ended together costs: Total today,
// and each charge again when its month or year is over.
type Again struct {
	Charges         []Charge
	Total, Currency string
	Card            *Card // nil when there is none to charge
}

// Card is one as its owner knows it.
type Card struct{ Brand, Last4 string }

type AgainResponse struct {
	Common features.ServiceResponse
	Again  Again
}

// StartAgainArgs subscribe to it again; Total is the one the person saw.
type StartAgainArgs struct {
	features.ServiceArgs
	TenantID     uint64
	Subscription string
	Total        string
}

type StartAgainResponse struct {
	Common features.ServiceResponse
}

type PayLinkResponse struct {
	Common features.ServiceResponse
	URL    string
}
