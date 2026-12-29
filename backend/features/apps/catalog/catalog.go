// Package catalog is the applications the deployment has and the tenants
// each is offered to (forge 88a, documentation/Apps.md › Built in forge
// 88a). What there is comes from code, on the apps.package point; what is
// offered is the system's data, in the application database: an app is
// offered to no tenant until a Super Administrator offers it to all of
// them or to some. What a tenant has installed stays in its own stream
// (apps/installs). appcatalogservice is the only code that writes here.
package catalog

import (
	"encoding/json"

	"github.com/SgtFlame/foundation/backend/features"
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// The kinds of package.
const (
	KindApp  = "app"
	KindDemo = "demo" // a sample or a test server, offered like any app but marked
	// KindBundle is several apps installed together: an app with no
	// parts of its own that requires them (apps.Manifest.Bundle), so it
	// has no page and no icon. Offering it offers its apps.
	KindBundle = "bundle"
	// KindLibrary is installed with the apps that need it, never offered.
	KindLibrary = "library"
	// KindRoot runs only in the root tenant, where the server installs it.
	KindRoot = "root"
)

// PersonalPlan is the id of the bundle the Personal plan holds: what a
// person's own tenant has while the plan is paid for, by them or by a
// business that pays for their seat (forge 79b-2). Which applications those
// are is the bundle's to say; a deployment without it offers none.
const PersonalPlan = "personalbundle"

// Package is an application the deployment can put into a tenant. Its id
// is the app's.
type Package struct {
	extensions.Descriptor
	Title       string
	Description string
	Icon        string
	Kind        string
	Requires    []string // the apps it needs, installed before it
	// Digest changes when the package's definitions do, so a tenant with an
	// older one is offered the update.
	Digest string
	// Install imports, publishes and installs the app into the tenant, or
	// takes the tenant's copy to the package's definitions. The apps it
	// requires are installed already, and the caller has checked access.
	Install func(args features.ServiceArgs, tenant uint64) error
	// Shared puts in what the app uses that is no app's own, as Install
	// does first. Without Shipped it is not asked for.
	Shared func(args features.ServiceArgs, tenant uint64) error
	// Shipped is the package's parts as the tenant's drafts of them would
	// be, for an update that keeps what the tenant changed (forge 97a-1):
	// worked out over base, the parts by type and id as the tenant last
	// took them, null for one it has and never took, in the dry run args'
	// context carries. Nil for a package that can only be put in anew,
	// whose update replaces the tenant's changes.
	Shipped func(args features.ServiceArgs, tenant uint64, base map[string]json.RawMessage) ([]Part, error)
	// Took runs each time the tenant's copy has come to this package, put in
	// anew or merged with what the tenant changed (forge 97b-1): what comes
	// with the application but is none of its parts. It must be safe to run
	// again, since an update that fails here is made again. May be nil.
	Took func(args features.ServiceArgs, tenant uint64) error
}

// Part is one part of a package as a draft: its type (app, prefab, graph
// or entity), id and state.
type Part struct {
	Type, ID string
	State    json.RawMessage
}

// Offerable tells whether a Super Administrator offers the package.
func (p Package) Offerable() bool {
	return p.Kind == KindApp || p.Kind == KindDemo || p.Kind == KindBundle
}

// Packages is the point packages are registered on.
var Packages = extensions.NewPoint[Package]("apps.package", "Applications the deployment can install into a tenant, offered to tenants by a Super Administrator")

// Find is the package with the app's id.
func Find(reg *extensions.Registry, app string) (Package, bool) {
	for _, p := range Packages.All(reg) {
		if p.ID == app {
			return p, true
		}
	}
	return Package{}, false
}

// Who an app is offered to.
const (
	OfferNone     = "none"
	OfferAll      = "all"
	OfferSelected = "selected"
)

// Offer is who an app is offered to; an app with no row is offered to none.
type Offer struct {
	db.Model
	AppID    string `gorm:"uniqueIndex;not null"`
	Audience string `gorm:"not null"` // none, all or selected
	SetBy    uint64
}

// TableName names the table after the feature.
func (Offer) TableName() string { return "app_offers" }

// OfferTenant is one tenant an app offered to selected tenants goes to.
type OfferTenant struct {
	db.Model
	AppID    string `gorm:"uniqueIndex:app_offer_tenant;not null"`
	TenantID uint64 `gorm:"uniqueIndex:app_offer_tenant;index;not null"`
}

// TableName names the table after the feature.
func (OfferTenant) TableName() string { return "app_offer_tenants" }

// Copy is the digest of the package a tenant's app was last taken to.
type Copy struct {
	db.Model
	AppID    string `gorm:"uniqueIndex:app_copy;not null"`
	TenantID uint64 `gorm:"uniqueIndex:app_copy;not null"`
	Digest   string
}

// TableName names the table after the feature.
func (Copy) TableName() string { return "app_copies" }

// Mark records one-time work done, such as offering each tenant the apps it
// had when offers came.
type Mark struct {
	db.Model
	Name string `gorm:"uniqueIndex;not null"`
}

// TableName names the table after the feature.
func (Mark) TableName() string { return "app_catalog_marks" }

// Models are the catalog's tables, for the application database.
func Models() []any {
	return []any{&Offer{}, &OfferTenant{}, &Copy{}, &Mark{}, &Seller{}, &Sale{}, &Entitlement{}, &Seat{}, &Purchase{}, &Left{}, &PersonalBill{}, &PersonalEnd{}}
}

// ChangedSubject is where a change to offers is announced to every process.
const ChangedSubject = "svc.appcatalog.changed"

// ContributeAccess declares offering apps, which only a Super
// Administrator holds.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "appCatalog", Source: "apps", Order: 93}, Title: "Application catalog", Parent: "app",
		Actions: []authz.Action{
			{Name: "offer", Title: "Choose which tenants each application is offered to, and which subscriptions pay for one", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
}
