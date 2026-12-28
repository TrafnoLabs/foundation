package identityservice

import "github.com/SgtFlame/foundation/backend/features/services"

// Manifest is the service's declaration (forge 21f-1): the storage it
// owns, from documentation/DataServices.md's inventory.
var Manifest = services.Manifest{
	Owns:     []string{"application DB: users, tenants, memberships, refresh tokens, signing keys, second steps, recovery codes", "identity_signin_rates and identity_signin_familiar buckets (services account): the sign-in limits' counts"},
	Subjects: []string{"$JS.>", "$KV.identity_signin_>"}, // features/identity/limits
	Calls:    []string{"config"},
}
