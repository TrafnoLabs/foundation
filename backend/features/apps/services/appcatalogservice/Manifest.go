package appcatalogservice

import "github.com/SgtFlame/foundation/backend/features/services"

// Manifest is the service's declaration (forge 21f-1).
var Manifest = services.Manifest{
	Owns:      []string{"application DB: app_offers, app_offer_tenants, app_copies, app_catalog_marks, app_seller, app_sales, app_entitlements"},
	Publishes: []string{"svc.appcatalog.changed"},
}
