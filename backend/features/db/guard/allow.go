package guard

const (
	gormImp = "gorm.io/gorm"
	jsImp   = "github.com/nats-io/nats.go/jetstream"
)

// Allow is Foundation's allow list (documentation/DataServices.md). Rows
// with an Until are removed by that sub-part; the list only shrinks.
var Allow = []Row{
	// Wiring and infrastructure: they open the stores and hand them to
	// their owners, or run NATS itself.
	{Package: "cli/cmd", Owner: "serve (wiring)", Storage: "opens every store"},
	{Package: "features/db", Owner: "db", Storage: "the databases' handle provider", Imports: []string{gormImp}},
	{Package: "features/live/natsd", Owner: "natsd", Storage: "NATS itself", Imports: []string{jsImp}},

	// The application database (21d-1).
	{Package: "features/identity", Owner: "identity", Storage: "application DB: users, tenants, memberships, refresh tokens, signing keys", Imports: []string{gormImp}},
	{Package: "features/identity/services/identityservice/impl", Owner: "identity", Storage: "application DB", Imports: []string{gormImp}},
	{Package: "features/identity/services/invitationservice/impl", Owner: "identity", Storage: "application DB", Imports: []string{gormImp}},
	{Package: "features/identity/removal", Owner: "removal", Storage: "removes a deleted tenant from every store, by its id", Imports: []string{gormImp, jsImp}},
	{Package: "features/identity/leaving", Owner: "identity", Storage: "application DB: accounts that were deleted, and coming back", Imports: []string{gormImp}},
	{Package: "features/apps/catalog", Owner: "apps", Storage: "application DB: what a tenant still pays for, read when its owner leaves", Imports: []string{gormImp}},
	{Package: "features/records/personal", Owner: "removal", Storage: "application DB: grants on a deleted person's own records", Imports: []string{gormImp}},
	{Package: "features/busytimes", Owner: "identity", Storage: "application DB: who shows when they are busy where", Imports: []string{gormImp}},
	{Package: "features/copyto", Owner: "identity", Storage: "application DB: which tenants a person is in, and whether one lets things be copied out", Imports: []string{gormImp}},
	{Package: "features/takeout", Owner: "takeout", Storage: "application DB: exports; EXPORTS_<tenant>", Imports: []string{gormImp, jsImp}},
	{Package: "features/identity/services/tenantservice/impl", Owner: "identity", Storage: "application DB", Imports: []string{gormImp}},
	{Package: "features/identity/services/userservice/impl", Owner: "identity", Storage: "application DB", Imports: []string{gormImp}},
	{Package: "features/signup", Owner: "signup", Storage: "application DB: sign-ups under way; the trial's places (KV signup_places, services account)", Imports: []string{gormImp, jsImp}},
	{Package: "features/authz", Owner: "authz", Storage: "application DB: grants, custom roles, access audit", Imports: []string{gormImp}},
	{Package: "features/authz/services/authzservice/impl", Owner: "authz", Storage: "application DB", Imports: []string{gormImp}},
	{Package: "features/authz/services/groupservice/impl", Owner: "group", Storage: "application DB: groups", Imports: []string{gormImp}},
	{Package: "features/secrets", Owner: "secrets", Storage: "application DB: secret audit", Imports: []string{gormImp}},
	{Package: "features/secrets/services/secretsservice/impl", Owner: "secrets", Storage: "application DB", Imports: []string{gormImp}},
	{Package: "features/logs/services/logsservice/impl", Owner: "logs", Storage: "application DB: user log levels", Imports: []string{gormImp}},

	// Runtime tables of the tenant database (21d-2).
	{Package: "features/config/services/configservice/impl", Owner: "config", Storage: "tenant DB: settings", Imports: []string{gormImp}},
	{Package: "features/usage", Owner: "usage", Storage: "tenant DB: usage records and captures", Imports: []string{gormImp}},
	{Package: "features/usage/services/usageservice/impl", Owner: "usage", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/conversation", Owner: "conversation", Storage: "tenant DB: conversations, rounds, segments, feedback", Imports: []string{gormImp}},
	{Package: "features/conversation/services/conversationservice/impl", Owner: "conversation", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/chronicle", Owner: "chronicle", Storage: "tenant DB: Chronicle entries, links, rounds, shares", Imports: []string{gormImp}},
	{Package: "features/chronicle/services/chronicleservice/impl", Owner: "chronicle", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/retrieval", Owner: "retrieval", Storage: "tenant DB: segment feedback and votes", Imports: []string{gormImp}},
	{Package: "features/retrieval/services/retrievalservice/impl", Owner: "retrieval", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/retrieval/retrievaltest", Owner: "retrieval", Storage: "test fixture", Imports: []string{gormImp}},
	{Package: "features/cognition/traces", Owner: "cognition", Storage: "tenant DB: Cognition runs and steps", Imports: []string{gormImp}},
	{Package: "features/cognition/services/cognitionservice/impl", Owner: "cognition", Storage: "tenant DB", Imports: []string{gormImp}},

	// Definition copies and large tables (21d-3): the followers that write
	// them are the owner's, named per database instance (db.Named).
	{Package: "features/records/entities", Owner: "entity", Storage: "tenant DB: entity versions", Imports: []string{gormImp}},
	{Package: "features/records/services/entityservice/impl", Owner: "entity", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/ui/prefabs", Owner: "prefab", Storage: "tenant DB: prefab copies", Imports: []string{gormImp}},
	{Package: "features/ui/services/prefabservice/impl", Owner: "prefab", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/apps/manifests", Owner: "app", Storage: "tenant DB: app rows, versions", Imports: []string{gormImp}},
	{Package: "features/apps/installs", Owner: "app", Storage: "tenant DB: installs", Imports: []string{gormImp}},
	{Package: "features/apps/services/appcatalogservice/impl", Owner: "appcatalog", Storage: "application DB: app offers", Imports: []string{gormImp}},
	{Package: "features/apps/services/appservice/impl", Owner: "app", Storage: "tenant DB", Imports: []string{gormImp}},
	{Package: "features/records/data", Owner: "record", Storage: "tenant DB: large tables rec_*; record projections"},

	// The live core's streams and buckets (21d-4): held by the data and
	// runner processes; everyone else calls svc.live and svc.files.
	{Package: "features/live/project", Owner: "live", Storage: "tenant streams, projections, side buckets", Imports: []string{jsImp}},
	{Package: "features/live/bus", Owner: "live", Storage: "tenant streams", Imports: []string{jsImp}},
	{Package: "features/live/keywatch", Owner: "live", Storage: "no bucket of its own: shares one watch of a bucket its owner opens", Imports: []string{jsImp}},
	{Package: "features/live/presence", Owner: "live", Storage: "presence buckets (the live core's, set through svc.live elsewhere later)", Imports: []string{jsImp}},
	{Package: "features/live/nodes", Owner: "live", Storage: "trigger events' streams, read by the runners' trigger consumers", Imports: []string{jsImp}},
	{Package: "features/activity", Owner: "live", Storage: "activity streams, written by the live core's followers", Imports: []string{jsImp}},
	{Package: "features/ui", Owner: "ui (web)", Storage: "UI session buckets, held by the process holding the browser's socket", Imports: []string{jsImp}},
	{Package: "features/records/files", Owner: "files", Storage: "record files' object stores (filesservice's store)", Imports: []string{jsImp}},
	{Package: "features/apps/branches", Owner: "live", Storage: "branch histories read from the def streams", Imports: []string{jsImp}},
	{Package: "features/jobs", Owner: "jobs", Storage: "job work queues and schedules", Imports: []string{jsImp}},

	// Connectors (21e-1): the adapter runtime and scripted connectors keep
	// their books through connectors.Books, held by these alone.
	{Package: "features/connectors", Owner: "connectors", Storage: "connector KV (cx_*)", Imports: []string{jsImp}},
	{Package: "features/connectors/services/connectorsservice/impl", Owner: "connectors", Storage: "connector KV and CX streams, for adapters without a handle", Imports: []string{jsImp}},
	{Package: "features/connectors/connections", Owner: "connectors", Storage: "connector KV", Imports: []string{jsImp}},
	{Package: "features/connectors/hooks", Owner: "connectors", Storage: "connector KV (cx_hooks, cx_hook_rates)", Imports: []string{jsImp}},
	{Package: "features/connectors/oauth", Owner: "connectors", Storage: "connector KV (cx_oauth_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/mailstore", Owner: "mailstore", Storage: "mailboxes Axiom keeps (KV and object store mailstore_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/web", Owner: "web", Storage: "fetched pages, robots.txt and per-site turns (KV web_<tenant>)", Imports: []string{jsImp}},

	// Buses and routing across processes (21f-2): a durable bus's stream,
	// and the routes of tenants' calls to dedicated servers.
	{Package: "features/events/durable", Owner: "events", Storage: "durable buses' streams (BUS_*)", Imports: []string{jsImp}},
	{Package: "features/services/routes", Owner: "services", Storage: "service routes (KV svc_routes)", Imports: []string{jsImp}},
	{Package: "features/services/servers", Owner: "services", Storage: "processes' announcements (KV svc_servers)", Imports: []string{jsImp}},

	// The Control Plane's own account and its database rows (iteration 20):
	// not tenant storage.
	{Package: "features/controlplane", Owner: "controlplane", Storage: "control account and desired state"},
	{Package: "features/controlplane/agent", Owner: "controlplane", Storage: "control account", Imports: []string{jsImp}},
	{Package: "features/controlplane/ctl", Owner: "controlplane", Storage: "control account", Imports: []string{jsImp}},
	{Package: "features/controlplane/daemon", Owner: "controlplane", Storage: "control account", Imports: []string{jsImp}},
	{Package: "features/controlplane/issuer", Owner: "controlplane", Storage: "control account", Imports: []string{jsImp}},
	{Package: "features/controlplane/packages", Owner: "controlplane", Storage: "control account object store", Imports: []string{jsImp}},

	// Features' own small state in JetStream: public routes' codes, sessions
	// and rate limits (forms 45b, approvals 66c-2, guests 68b), keys and
	// paces, and invite codes (forge 68c-1). Wiring hands guests' sign-in
	// the application database and the services account (68b-1).
	{Package: "features/ai/credits", Owner: "ai", Storage: "what each tenant used of its AI credits, and what calls under way hold (root tenant KV ai_credits_3)", Imports: []string{jsImp}},
	{Package: "features/approvals/public", Owner: "approvals", Storage: "review codes, sessions and rates (tenant KV)", Imports: []string{jsImp}},
	{Package: "features/assignments", Owner: "assignments", Storage: "standing assignments' wake consumers on the event streams", Imports: []string{jsImp}},
	{Package: "features/forms/public", Owner: "forms", Storage: "form keys, nonces and rates (tenant KV)", Imports: []string{jsImp}},
	{Package: "features/calendar/book", Owner: "calendar", Storage: "booking pages' signing key and rate limits (tenant KV)", Imports: []string{jsImp}},
	{Package: "features/gtm/prefs", Owner: "gtm", Storage: "preference links' signing key (tenant KV)", Imports: []string{jsImp}},
	{Package: "features/hold", Owner: "hold", Storage: "whether a restored deployment's work is held (services KV work_hold)", Imports: []string{jsImp}},
	{Package: "features/identity/guest", Owner: "identity", Storage: "application DB; guests' codes, keys and rates (services KV)", Imports: []string{gormImp, jsImp}},
	{Package: "features/identity/factors", Owner: "identity", Storage: "application DB: second steps and recovery codes", Imports: []string{gormImp}},
	{Package: "features/identity/limits", Owner: "identity", Storage: "the sign-in limits' counts and familiar addresses (services KV)", Imports: []string{jsImp}},
	{Package: "features/identity/once", Owner: "identity", Storage: "one-use addresses, 10 minutes (services KV one_use_addresses)", Imports: []string{jsImp}},
	{Package: "features/mailbulk/pace", Owner: "mailbulk", Storage: "daily caps and pace per connection (tenant KV)", Imports: []string{jsImp}},
	{Package: "features/live/changes", Owner: "live", Storage: "previews of changes, 30 minutes (tenant KV change_previews_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/mailbulk/shared", Owner: "mailbulk", Storage: "what each tenant sent through Axiom's bulk mail, and its bounces and complaints (root tenant KV mailbulk_shared_3)", Imports: []string{jsImp}},
	{Package: "features/mailmove", Owner: "mailmove", Storage: "mail accounts on their way to another tenant (services KV mail_moves), and purges their events in the tenant they left", Imports: []string{jsImp}},
	{Package: "features/game/move", Owner: "game", Storage: "games on their way to another tenant (services KV game_moves), and copies their events to it and purges them in the one they left", Imports: []string{jsImp}},
	{Package: "features/mailservice", Owner: "mailservice", Storage: "messages sent in the last hour, by domain (root tenant KV mailservice_shares_3)", Imports: []string{jsImp}},
	{Package: "features/maintenance", Owner: "maintenance", Storage: "the deployment's maintenance notice (services KV maintenance_notice)", Imports: []string{jsImp}},
	{Package: "features/monitoring", Owner: "monitoring", Storage: "passes the control account's JetStream to natsmon", Imports: []string{jsImp}},
	{Package: "features/monitoring/alerts", Owner: "monitoring", Storage: "the evaluator's lease (control account)", Imports: []string{jsImp}},
	{Package: "features/monitoring/natsmon", Owner: "monitoring", Storage: "NATS's own figures (control account KV mon_nats)", Imports: []string{jsImp}},
	{Package: "features/kb/pages", Owner: "volume", Storage: "pictures of the pages of PDFs somebody looked at, for a day (tenant object store PAGES_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/game/files", Owner: "game", Storage: "the models, pictures and sounds of games (tenant object store GAMEFILES_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/nexus/files", Owner: "nexus", Storage: "message uploads and guests' file allowances (tenant KV nexus_files_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/nexus/invites", Owner: "nexus", Storage: "open invites' codes (services KV nexus_invite_codes)", Imports: []string{jsImp}},
	{Package: "features/notifications/push", Owner: "notifications", Storage: "people's push browsers, settings and sent keys (services KV push_*), the PUSH work queue", Imports: []string{jsImp}},
	{Package: "features/reader", Owner: "reader", Storage: "each person's place in a book and how they have books drawn (tenant KV reader_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/store/public", Owner: "store", Storage: "a shop's pictures made small (tenant object store store_pictures_<tenant>)", Imports: []string{jsImp}},
	{Package: "features/web/search", Owner: "web", Storage: "search cache (tenant KV)", Imports: []string{jsImp}},
	{Package: "features/wiring", Owner: "serve (wiring)", Storage: "hands features their stores", Imports: []string{gormImp, jsImp}},
	{Package: "features/workflows/hooks", Owner: "workflows", Storage: "workflow webhooks' rate limits (tenant KV)", Imports: []string{jsImp}},
}
