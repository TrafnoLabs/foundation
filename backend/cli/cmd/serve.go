/*
Copyright © 2026 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SgtFlame/foundation/backend/features/activity"
	chatproxy "github.com/SgtFlame/foundation/backend/features/ai/services/chatservice/proxy"
	embedproxy "github.com/SgtFlame/foundation/backend/features/ai/services/embedservice/proxy"
	appproxy "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/assignments"
	"github.com/SgtFlame/foundation/backend/features/authz/services/authzservice"
	authzproxy "github.com/SgtFlame/foundation/backend/features/authz/services/authzservice/proxy"
	chronicleproxy "github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/cognition/services/cognitionservice"
	cognitionproxy "github.com/SgtFlame/foundation/backend/features/cognition/services/cognitionservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/cognition/traces"
	configproxy "github.com/SgtFlame/foundation/backend/features/config/services/configservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/connectors/services/connectorsservice"
	connectorsproxy "github.com/SgtFlame/foundation/backend/features/connectors/services/connectorsservice/proxy"
	conversationproxy "github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/events"
	"github.com/SgtFlame/foundation/backend/features/events/durable"
	"github.com/SgtFlame/foundation/backend/features/extensions/services/extensionsservice"
	extensionsproxy "github.com/SgtFlame/foundation/backend/features/extensions/services/extensionsservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/hold"
	"github.com/SgtFlame/foundation/backend/features/identity/services/identityservice"
	identityproxy "github.com/SgtFlame/foundation/backend/features/identity/services/identityservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice"
	tenantproxy "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/proxy"
	userproxy "github.com/SgtFlame/foundation/backend/features/identity/services/userservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/index/services/indexservice"
	indexproxy "github.com/SgtFlame/foundation/backend/features/index/services/indexservice/proxy"
	kbnodes "github.com/SgtFlame/foundation/backend/features/kb/nodes"
	collabproxy "github.com/SgtFlame/foundation/backend/features/kb/services/collabservice/proxy"
	kbproxy "github.com/SgtFlame/foundation/backend/features/kb/services/kbservice/proxy"
	volumeproxy "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/live/services/liveservice"
	liveproxy "github.com/SgtFlame/foundation/backend/features/live/services/liveservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/logs/services/logsservice"
	logsproxy "github.com/SgtFlame/foundation/backend/features/logs/services/logsservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/monitoring/steps"
	"github.com/SgtFlame/foundation/backend/features/notifications"
	"github.com/SgtFlame/foundation/backend/features/records/services/entityservice"
	entityproxy "github.com/SgtFlame/foundation/backend/features/records/services/entityservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/records/services/filesservice"
	filesproxy "github.com/SgtFlame/foundation/backend/features/records/services/filesservice/proxy"
	recordproxy "github.com/SgtFlame/foundation/backend/features/records/services/recordservice/proxy"
	retrievalproxy "github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/secrets/services/bootstrapservice"
	bootstrapproxy "github.com/SgtFlame/foundation/backend/features/secrets/services/bootstrapservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/secrets/services/secretsservice"
	secretsproxy "github.com/SgtFlame/foundation/backend/features/secrets/services/secretsservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/services"
	"github.com/SgtFlame/foundation/backend/features/services/catalog"
	"github.com/SgtFlame/foundation/backend/features/services/instance"
	"github.com/SgtFlame/foundation/backend/features/services/rest/serviceshandlers"
	"github.com/SgtFlame/foundation/backend/features/services/routes"
	"github.com/SgtFlame/foundation/backend/features/services/servers"
	"github.com/SgtFlame/foundation/backend/features/services/services/servicesservice"
	servicesimpl "github.com/SgtFlame/foundation/backend/features/services/services/servicesservice/impl"
	servicesproxy "github.com/SgtFlame/foundation/backend/features/services/services/servicesservice/proxy"
	prefabproxy "github.com/SgtFlame/foundation/backend/features/ui/services/prefabservice/proxy"
	uiproxy "github.com/SgtFlame/foundation/backend/features/ui/services/uiservice/proxy"
	"github.com/SgtFlame/foundation/backend/features/usage/services/usageservice"
	usageproxy "github.com/SgtFlame/foundation/backend/features/usage/services/usageservice/proxy"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/SgtFlame/foundation/backend/features"
	activitycontext "github.com/SgtFlame/foundation/backend/features/activity/context"
	"github.com/SgtFlame/foundation/backend/features/ai/providers"
	"github.com/SgtFlame/foundation/backend/features/ai/providers/gemini"
	airoute "github.com/SgtFlame/foundation/backend/features/ai/providers/route"
	"github.com/SgtFlame/foundation/backend/features/ai/rest/chathandlers"
	"github.com/SgtFlame/foundation/backend/features/ai/rest/embedhandlers"
	"github.com/SgtFlame/foundation/backend/features/ai/services/chatservice"
	chatimpl "github.com/SgtFlame/foundation/backend/features/ai/services/chatservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ai/services/embedservice"
	embedimpl "github.com/SgtFlame/foundation/backend/features/ai/services/embedservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ai/settings"
	"github.com/SgtFlame/foundation/backend/features/apps"
	"github.com/SgtFlame/foundation/backend/features/apps/branches"
	appcatalog "github.com/SgtFlame/foundation/backend/features/apps/catalog"
	appdiff "github.com/SgtFlame/foundation/backend/features/apps/diff"
	"github.com/SgtFlame/foundation/backend/features/apps/installs"
	"github.com/SgtFlame/foundation/backend/features/apps/manifests"
	"github.com/SgtFlame/foundation/backend/features/apps/ops"
	"github.com/SgtFlame/foundation/backend/features/apps/rest/appcataloghandlers"
	apphandlers "github.com/SgtFlame/foundation/backend/features/apps/rest/apphandlers"
	"github.com/SgtFlame/foundation/backend/features/apps/services/appservice"
	appimpl "github.com/SgtFlame/foundation/backend/features/apps/services/appservice/impl"
	apptools "github.com/SgtFlame/foundation/backend/features/apps/tools"
	"github.com/SgtFlame/foundation/backend/features/authz"
	authznodes "github.com/SgtFlame/foundation/backend/features/authz/nodes"
	"github.com/SgtFlame/foundation/backend/features/authz/rest/authzhandlers"
	"github.com/SgtFlame/foundation/backend/features/authz/rest/grouphandlers"
	authzimpl "github.com/SgtFlame/foundation/backend/features/authz/services/authzservice/impl"
	"github.com/SgtFlame/foundation/backend/features/chronicle"
	chroniclecontext "github.com/SgtFlame/foundation/backend/features/chronicle/context"
	chroniclenodes "github.com/SgtFlame/foundation/backend/features/chronicle/nodes"
	"github.com/SgtFlame/foundation/backend/features/chronicle/rest/chroniclehandlers"
	"github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice"
	chronicleimpl "github.com/SgtFlame/foundation/backend/features/chronicle/services/chronicleservice/impl"
	chroniclesource "github.com/SgtFlame/foundation/backend/features/chronicle/source"
	chroniclesteps "github.com/SgtFlame/foundation/backend/features/chronicle/steps"
	"github.com/SgtFlame/foundation/backend/features/chronicle/store/entrystore"
	chronicletools "github.com/SgtFlame/foundation/backend/features/chronicle/tools"
	"github.com/SgtFlame/foundation/backend/features/cognition"
	"github.com/SgtFlame/foundation/backend/features/cognition/drafts"
	"github.com/SgtFlame/foundation/backend/features/cognition/engine"
	cognitionnodes "github.com/SgtFlame/foundation/backend/features/cognition/nodes"
	"github.com/SgtFlame/foundation/backend/features/cognition/rest/cognitionhandlers"
	cognitionimpl "github.com/SgtFlame/foundation/backend/features/cognition/services/cognitionservice/impl"
	cognitionsettings "github.com/SgtFlame/foundation/backend/features/cognition/settings"
	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/config/rest/confighandlers"
	"github.com/SgtFlame/foundation/backend/features/config/services/configservice"
	configimpl "github.com/SgtFlame/foundation/backend/features/config/services/configservice/impl"
	"github.com/SgtFlame/foundation/backend/features/connectors"
	"github.com/SgtFlame/foundation/backend/features/connectors/adapter"
	"github.com/SgtFlame/foundation/backend/features/connectors/connections"
	gitconnector "github.com/SgtFlame/foundation/backend/features/connectors/git"
	"github.com/SgtFlame/foundation/backend/features/connectors/git/gittest"
	"github.com/SgtFlame/foundation/backend/features/connectors/hooks"
	connectorsnodes "github.com/SgtFlame/foundation/backend/features/connectors/nodes"
	"github.com/SgtFlame/foundation/backend/features/connectors/oauth"
	"github.com/SgtFlame/foundation/backend/features/connectors/scripted"
	connectorsimpl "github.com/SgtFlame/foundation/backend/features/connectors/services/connectorsservice/impl"
	"github.com/SgtFlame/foundation/backend/features/controlplane"
	"github.com/SgtFlame/foundation/backend/features/controlplane/ctl"
	"github.com/SgtFlame/foundation/backend/features/controlplane/gate"
	"github.com/SgtFlame/foundation/backend/features/controlplane/issuer"
	"github.com/SgtFlame/foundation/backend/features/controlplane/natsauth"
	"github.com/SgtFlame/foundation/backend/features/conversation"
	"github.com/SgtFlame/foundation/backend/features/conversation/made"
	conversationnodes "github.com/SgtFlame/foundation/backend/features/conversation/nodes"
	"github.com/SgtFlame/foundation/backend/features/conversation/rest/conversationhandlers"
	"github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice"
	conversationimpl "github.com/SgtFlame/foundation/backend/features/conversation/services/conversationservice/impl"
	conversationsettings "github.com/SgtFlame/foundation/backend/features/conversation/settings"
	"github.com/SgtFlame/foundation/backend/features/db"
	"github.com/SgtFlame/foundation/backend/features/db/lancetable"
	"github.com/SgtFlame/foundation/backend/features/extensions"
	"github.com/SgtFlame/foundation/backend/features/extensions/rest/extensionshandlers"
	extensionsimpl "github.com/SgtFlame/foundation/backend/features/extensions/services/extensionsservice/impl"
	"github.com/SgtFlame/foundation/backend/features/game"
	"github.com/SgtFlame/foundation/backend/features/identity"
	"github.com/SgtFlame/foundation/backend/features/identity/removal"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/identityhandlers"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/invitationhandlers"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/tenanthandlers"
	"github.com/SgtFlame/foundation/backend/features/identity/rest/userhandlers"
	identityimpl "github.com/SgtFlame/foundation/backend/features/identity/services/identityservice/impl"
	tenantimpl "github.com/SgtFlame/foundation/backend/features/identity/services/tenantservice/impl"
	"github.com/SgtFlame/foundation/backend/features/identity/services/userservice"
	userimpl "github.com/SgtFlame/foundation/backend/features/identity/services/userservice/impl"
	"github.com/SgtFlame/foundation/backend/features/index/rest/indexhandlers"
	indeximpl "github.com/SgtFlame/foundation/backend/features/index/services/indexservice/impl"
	indexsource "github.com/SgtFlame/foundation/backend/features/index/source"
	"github.com/SgtFlame/foundation/backend/features/index/store/lancestore"
	"github.com/SgtFlame/foundation/backend/features/infra"
	infraapply "github.com/SgtFlame/foundation/backend/features/infra/apply"
	"github.com/SgtFlame/foundation/backend/features/infra/infratest"
	infranodes "github.com/SgtFlame/foundation/backend/features/infra/nodes"
	infraproviders "github.com/SgtFlame/foundation/backend/features/infra/providers/builtin"
	"github.com/SgtFlame/foundation/backend/features/jobs"
	jobsnodes "github.com/SgtFlame/foundation/backend/features/jobs/nodes"
	kblive "github.com/SgtFlame/foundation/backend/features/kb/live"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/collabhandlers"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/kbhandlers"
	"github.com/SgtFlame/foundation/backend/features/kb/rest/volumehandlers"
	"github.com/SgtFlame/foundation/backend/features/kb/services/collabservice"
	collabimpl "github.com/SgtFlame/foundation/backend/features/kb/services/collabservice/impl"
	"github.com/SgtFlame/foundation/backend/features/kb/services/kbservice"
	kbimpl "github.com/SgtFlame/foundation/backend/features/kb/services/kbservice/impl"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
	volumeimpl "github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice/impl"
	kbtools "github.com/SgtFlame/foundation/backend/features/kb/tools"
	"github.com/SgtFlame/foundation/backend/features/live"
	"github.com/SgtFlame/foundation/backend/features/live/bus"
	"github.com/SgtFlame/foundation/backend/features/live/natsd"
	livenodes "github.com/SgtFlame/foundation/backend/features/live/nodes"
	"github.com/SgtFlame/foundation/backend/features/live/presence"
	"github.com/SgtFlame/foundation/backend/features/live/project"
	"github.com/SgtFlame/foundation/backend/features/live/rest/livehandlers"
	liveimpl "github.com/SgtFlame/foundation/backend/features/live/services/liveservice/impl"
	livesettings "github.com/SgtFlame/foundation/backend/features/live/settings"
	"github.com/SgtFlame/foundation/backend/features/live/subscribe"
	livetools "github.com/SgtFlame/foundation/backend/features/live/tools"
	"github.com/SgtFlame/foundation/backend/features/logging"
	"github.com/SgtFlame/foundation/backend/features/logs"
	"github.com/SgtFlame/foundation/backend/features/logs/rest/logshandlers"
	logsimpl "github.com/SgtFlame/foundation/backend/features/logs/services/logsservice/impl"
	logssettings "github.com/SgtFlame/foundation/backend/features/logs/settings"
	"github.com/SgtFlame/foundation/backend/features/monitoring"
	"github.com/SgtFlame/foundation/backend/features/monitoring/figures"
	"github.com/SgtFlame/foundation/backend/features/records"
	recordsdata "github.com/SgtFlame/foundation/backend/features/records/data"
	"github.com/SgtFlame/foundation/backend/features/records/entities"
	recordsfiles "github.com/SgtFlame/foundation/backend/features/records/files"
	recordsnodes "github.com/SgtFlame/foundation/backend/features/records/nodes"
	"github.com/SgtFlame/foundation/backend/features/records/rest/entityhandlers"
	"github.com/SgtFlame/foundation/backend/features/records/rest/recordhandlers"
	recordssearch "github.com/SgtFlame/foundation/backend/features/records/search"
	entityimpl "github.com/SgtFlame/foundation/backend/features/records/services/entityservice/impl"
	filesimpl "github.com/SgtFlame/foundation/backend/features/records/services/filesservice/impl"
	"github.com/SgtFlame/foundation/backend/features/records/services/recordservice"
	recordimpl "github.com/SgtFlame/foundation/backend/features/records/services/recordservice/impl"
	recordssettings "github.com/SgtFlame/foundation/backend/features/records/settings"
	recordstools "github.com/SgtFlame/foundation/backend/features/records/tools"
	"github.com/SgtFlame/foundation/backend/features/rest"
	"github.com/SgtFlame/foundation/backend/features/retrieval"
	retrievalcontext "github.com/SgtFlame/foundation/backend/features/retrieval/context"
	"github.com/SgtFlame/foundation/backend/features/retrieval/rest/retrievalhandlers"
	"github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice"
	retrievalimpl "github.com/SgtFlame/foundation/backend/features/retrieval/services/retrievalservice/impl"
	retrievalsettings "github.com/SgtFlame/foundation/backend/features/retrieval/settings"
	retrievaltools "github.com/SgtFlame/foundation/backend/features/retrieval/tools"
	"github.com/SgtFlame/foundation/backend/features/secrets"
	"github.com/SgtFlame/foundation/backend/features/secrets/rest/bootstraphandlers"
	"github.com/SgtFlame/foundation/backend/features/secrets/rest/secretshandlers"
	bootstrapimpl "github.com/SgtFlame/foundation/backend/features/secrets/services/bootstrapservice/impl"
	secretsimpl "github.com/SgtFlame/foundation/backend/features/secrets/services/secretsservice/impl"
	"github.com/SgtFlame/foundation/backend/features/secrets/vaultstore"
	"github.com/SgtFlame/foundation/backend/features/text"
	textnodes "github.com/SgtFlame/foundation/backend/features/text/nodes"
	"github.com/SgtFlame/foundation/backend/features/tools"
	toolsbuiltin "github.com/SgtFlame/foundation/backend/features/tools/builtin"
	toolscontext "github.com/SgtFlame/foundation/backend/features/tools/context"
	toolsnodes "github.com/SgtFlame/foundation/backend/features/tools/nodes"
	toolssettings "github.com/SgtFlame/foundation/backend/features/tools/settings"
	"github.com/SgtFlame/foundation/backend/features/ui"
	uicomponents "github.com/SgtFlame/foundation/backend/features/ui/components"
	uinodes "github.com/SgtFlame/foundation/backend/features/ui/nodes"
	"github.com/SgtFlame/foundation/backend/features/ui/prefabs"
	"github.com/SgtFlame/foundation/backend/features/ui/rest/prefabhandlers"
	"github.com/SgtFlame/foundation/backend/features/ui/rest/uihandlers"
	"github.com/SgtFlame/foundation/backend/features/ui/services/prefabservice"
	prefabimpl "github.com/SgtFlame/foundation/backend/features/ui/services/prefabservice/impl"
	"github.com/SgtFlame/foundation/backend/features/ui/services/uiservice"
	uiimpl "github.com/SgtFlame/foundation/backend/features/ui/services/uiservice/impl"
	uisettings "github.com/SgtFlame/foundation/backend/features/ui/settings"
	uitools "github.com/SgtFlame/foundation/backend/features/ui/tools"
	"github.com/SgtFlame/foundation/backend/features/usage"
	"github.com/SgtFlame/foundation/backend/features/usage/rest/usagehandlers"
	usageimpl "github.com/SgtFlame/foundation/backend/features/usage/services/usageservice/impl"
	usagesettings "github.com/SgtFlame/foundation/backend/features/usage/settings"
	"github.com/SgtFlame/foundation/backend/features/wiring"
	workbenchcontext "github.com/SgtFlame/foundation/backend/features/workbench/context"
	"github.com/SgtFlame/foundation/backend/features/workspace"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
)

var (
	serveAddr         string
	serveJobQueues    []string
	servePublicURL    string
	serveKBRoot       string
	serveDataDir      string
	serveDB           string
	serveAppDB        string
	serveGeminiKey    string
	serveEmbedModel   string
	serveEmbedDims    int
	serveChatModel    string
	serveLogFormat    string
	serveLogLevel     string
	serveVLogsURL     string
	serveMonitor      bool
	serveVMetricsURL  string
	serveVaultAddr    string
	serveVaultMount   string
	serveVaultRole    string
	serveNatsURL      string
	serveNatsCreds    string
	serveNatsCA       string
	serveNatsReps     int
	serveNatsKeys     string
	serveNatsPlaces   string
	serveControlPlane bool
	serveHoldWork     string
	serveInfraScripts string
	serveLoopback     bool
	serveServices     string
	serveCheck        bool
	serveDrain        time.Duration
	serveProcess      string
	serveCallKey      string
	serveNatsListen   string
	serveInstance     string
	serveInstanceCfg  string
)

// serveCmd represents the serve command
var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Serve the REST API",
	Long: `Serve the REST API under /api/v1.

On startup serve migrates the relational database, opens the LanceDB index
and queues every volume file changed since it was last indexed. AI calls use
Gemini, with the API key from Settings (AI › Providers); --gemini-api-key or
$GEMINI_API_KEY wins over the stored key. Without a key AI calls fail with 503
and nothing is indexed, but everything else works. A key a user or tenant
sets in Settings is used for their own calls.

Without Vault, secret settings are encrypted with $FOUNDATION_SECRET_KEY, or
<data-dir>/secret.key, created on first use. With --vault-addr serve starts
sealed: it listens, but answers only /api/v1/bootstrap until an operator
runs backend/scripts/secrets/unseal.sh, then reads its database key and
provider keys from Vault and keeps secret settings there. See
documentation/Secrets.md and "cli secrets".

Until accounts are set up (the /setup page) serve runs in single-user mode,
with no sign-in. Afterwards every request needs a session. Tenants, users
and sessions live in the application database (--app-db); everything else
lives in the tenant database (--db). Each tenant has its own LanceDB
directory, <data-dir>/lancedb/<tenantId>.

The live core (commands, their events, projections, presence and UI
sessions) runs on NATS JetStream, embedded in <data-dir>/nats with no
network listener; --nats-url uses an external server instead. Browsers
hold one WebSocket each at /api/v1/live.

Logs go to stderr, and to VictoriaLogs when Settings (System › Logging)
turns it on; --vlogs-url or $FOUNDATION_VLOGS_URL wins over the setting.
backend/scripts/victorialogs.sh runs VictoriaLogs for development.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// forge 21g-2: a unit the instance agent starts reads its set and
		// flags from desired state and its credentials from systemd
		inst, err := applyInstance(cmd)
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		// The locator hands each service out (forge 21f-1): every service real
		// as before, or with --services-loopback real, served and reached
		// through its proxy once NATS is up
		loc := &services.Locator{}
		// forge 21g-1: the services this process runs
		serviceSet, err := services.ParseSet(serveServices, serviceGroups(), knownServices())
		if err != nil {
			return err
		}
		if serveCheck {
			if serviceSet == nil {
				fmt.Println("this process runs every service")
			} else {
				fmt.Printf("other processes must run: %s\n", strings.Join(services.Elsewhere(serviceSet, knownServices()), ", "))
			}
			return nil
		}
		started := time.Now().UTC()

		level, err := logging.ParseLevel(serveLogLevel)
		if err != nil {
			return err
		}
		// Records are stored in VictoriaLogs once the logging settings give it a target
		victoria := logging.NewVictoria(logging.VictoriaOptions{})
		defer func() {
			closing, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			victoria.Close(closing)
		}()
		if err := logging.Setup(os.Stderr, serveLogFormat, level, victoria.Handler()); err != nil {
			return err
		}
		log := logging.In("serve")
		vlogsURL := serveVLogsURL
		if vlogsURL == "" {
			vlogsURL = os.Getenv("FOUNDATION_VLOGS_URL")
		}
		vlogsTarget, err := targetFrom(vlogsURL)
		if err != nil {
			return err
		}
		// forge 72a-1: the deployment's store is reached over NATS, from
		// when that is connected; until then records wait
		var monitor *gate.Transport
		if serveMonitor || os.Getenv("FOUNDATION_MONITOR") == "1" {
			monitor = &gate.Transport{}
			vlogsTarget = logging.Target{URL: gate.URL, Via: monitor}
		}
		// forge 72b-1: this process's own figures go to the same store, or
		// in development to a VictoriaMetrics in reach
		metricsTarget := vlogsTarget
		if monitor == nil {
			if metricsTarget, err = targetFrom(cmp.Or(serveVMetricsURL, os.Getenv("FOUNDATION_VMETRICS_URL"))); err != nil {
				return err
			}
		}
		monitoring.Push(ctx, metricsTarget, serveProcess)
		victoria.SetTarget(vlogsTarget) // early, so startup is stored too

		// The server listens at once, behind a gate that serves only the
		// bootstrap routes until startup is done. With Vault it first waits
		// to be unsealed (documentation/Secrets.md › Sealed start)
		vaultAddr := serveVaultAddr
		if vaultAddr == "" {
			vaultAddr = os.Getenv("FOUNDATION_VAULT_ADDR")
		}
		roleID := serveVaultRole
		if roleID == "" {
			roleID = os.Getenv("FOUNDATION_VAULT_ROLE_ID")
		}
		if inst.VaultRoleID != "" {
			roleID = inst.VaultRoleID
		}
		boot, err := secrets.NewBootstrap(secrets.VaultOptions{Addr: vaultAddr, Mount: serveVaultMount, RoleID: roleID})
		if err != nil {
			return err
		}
		if inst.VaultWrappedSecretID != "" && boot.Vault() {
			// forge 21h: unseal with the unit's single-use SecretID, as
			// POST /bootstrap/unseal does, with no person
			if err := boot.Unseal(ctx, inst.VaultWrappedSecretID, roleID); err != nil {
				return log.Wrapf(err, "unsealing with the unit's SecretID")
			}
		}
		var work atomic.Pointer[hold.Hold] // whether a restored server's work is held (forge 23d-7d)
		bootstrapService := bootstrapproxy.Use(loc, func() bootstrapservice.Service {
			return bootstrapimpl.CreateService(bootstrapimpl.WithBootstrap(boot), bootstrapimpl.WithWorkHeld(func() bool { return work.Load().Held() }))
		})
		bootstrapHandler := &bootstraphandlers.BootstrapHandler{}
		sealed := rest.NewRouter()
		sealed.Use(rest.Middleware(rest.WithAuthenticate(func(*http.Request) (features.Principal, error) { return features.AnonymousPrincipal(), nil })), rest.Recovery())
		bootstrapHandler.Register(sealed.Group("/api/v1"), bootstrapService)
		sealed.NoRoute(gin.WrapF(secrets.NotReady(boot)))
		gate := secrets.NewGate(boot, sealed)
		srv := &http.Server{Addr: serveAddr, Handler: gate}
		served := make(chan error, 1)
		go func() { served <- srv.ListenAndServe() }()
		if boot.Vault() {
			log.Info(ctx, "sealed: waiting for backend/scripts/secrets/unseal.sh to unseal the server (Vault at %s)", vaultAddr)
		}
		type unsealed struct {
			bundle map[string]string
			err    error
		}
		unsealing := make(chan unsealed, 1)
		go func() {
			bundle, err := boot.Wait(ctx)
			unsealing <- unsealed{bundle, err}
		}()
		var bundle map[string]string
		select {
		case err := <-served:
			return err
		case u := <-unsealing:
			if u.err != nil {
				return nil // stopped while sealed
			}
			bundle = u.bundle
		}

		dataDir := serveDataDir
		if dataDir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			dataDir = filepath.Join(home, ".foundation")
		}
		dbPath := serveDB
		if dbPath == "" {
			dbPath = filepath.Join(dataDir, "foundation.db")
		}

		appDBPath := serveAppDB
		if appDBPath == "" {
			appDBPath = filepath.Join(dataDir, "app.db")
		}

		// The application database spans tenants (tenants, users, sessions);
		// the tenant database holds every tenant's rows, by TenantID
		// PostgreSQL (forge 23d-5): --db and --app-db may be postgres:// URLs
		// without a password, which comes from Vault's bootstrap bundle
		// (server/postgres-password), else $FOUNDATION_DB_PASSWORD
		dbPassword := bundle["postgres-password"]
		if dbPassword == "" {
			dbPassword = os.Getenv("FOUNDATION_DB_PASSWORD")
		}
		appDB, err := db.Open(db.WithPath(appDBPath), db.WithPassword(dbPassword))
		if err != nil {
			return err
		}
		if err := db.Migrate(appDB, slices.Concat(identity.Models(), logs.Models(), authz.Models(), secrets.Models(), appcatalog.Models())...); err != nil {
			return err
		}
		gdb, err := db.Open(db.WithPath(dbPath), db.WithPassword(dbPassword))
		if err != nil {
			return err
		}
		if err := db.Migrate(gdb, slices.Concat(config.Models(), usage.Models(), conversation.Models(), retrieval.Models(), chronicle.Models(), cognition.Models(), tools.Models(), records.Models(), ui.Models(), apps.Models())...); err != nil { // features add their models here
			return err
		}

		// The live core's event streams, projections, presence and UI
		// sessions live in NATS JetStream, embedded with no listener unless
		// --nats-url names an external server (documentation/Live.md)
		// (forge 20a-1: a deployed cluster is several URLs, with a creds
		// file, a CA and every stream made with --nats-replicas)
		natsd.SetDefault(natsd.Placement{Replicas: natsd.ReplicasOr(serveNatsReps)})
		// forge 20a-4: tenants placed in a cluster of the supercluster
		if places, err := natsd.ParsePlacements(natsd.PlacementsOr(serveNatsPlaces)); err != nil {
			return err
		} else if len(places) > 0 {
			natsd.SetTenantPlacements(func(t uint64) (natsd.Placement, bool) { p, ok := places[t]; return p, ok })
		}
		natsOptions := natsd.Options{Dir: filepath.Join(dataDir, "nats"), URL: serveNatsURL, Creds: serveNatsCreds, CA: serveNatsCA, Listen: serveNatsListen}.WithEnv()
		// forge 23e-3a: the deployment's NATS keys may be in Vault
		// (--nats-keys vault:<path>), read with the server's own token, so
		// no seed is on a disk; serve then connects as the serve.creds kept
		// there unless --nats-creds names a file
		if boot.Vault() {
			natsauth.UseVault(boot.KV())
		}
		natsKeys, err := natsauth.OpenKeys(natsauth.KeysDir(serveNatsKeys))
		if err != nil {
			return err
		}
		if natsauth.InVault(natsauth.KeysDir(serveNatsKeys)) && natsOptions.Creds == "" && len(natsOptions.CredsData) == 0 {
			if natsOptions.CredsData, err = natsKeys.Get("serve.creds"); err != nil {
				return log.Wrapf(err, "read serve's NATS creds from Vault")
			}
		}
		if monitor != nil {
			conn, err := natsauth.AccountConn(natsOptions, serveNatsKeys, natsauth.Control, "serve-monitor")
			if err != nil {
				return err
			}
			if conn == nil {
				return log.Code("no_keys").Errorf("--monitor needs --nats-keys and --nats-url: the monitoring gate is in the control account")
			}
			monitor.Use(conn.Conn()) // never closed: the last records leave after everything else has stopped
		}
		nats, err := natsd.Start(ctx, natsOptions)
		if err != nil {
			return err
		}
		defer nats.Close() // drained after the HTTP server has shut down
		// forge 23d-7d: a restored server runs none of the backup's work,
		// such as mail it sent hours ago, until an administrator lets it
		held, err := hold.Open(ctx, nats.JS(), cmp.Or(serveHoldWork, os.Getenv("FOUNDATION_HOLD_WORK")), func(ctx context.Context) error {
			return connectors.ClearSources(ctx, nats.JS())
		})
		if err != nil {
			return err
		}
		work.Store(held)
		process := serveProcess
		if process == "" {
			host, _ := os.Hostname()
			process = fmt.Sprintf("%s-%d", host, os.Getpid())
		}
		if serveLoopback {
			keys, err := services.NewKeys()
			if err != nil {
				return err
			}
			loc.Client = &services.Client{NC: nats.Conn(), Caller: process, Keys: keys}
			loc.Loopback, loc.ServerOptions = true, []services.ServerOption{services.VerifyWith(keys.Public())}
			defer loc.Stop()
			log.Info(ctx, "every service call crosses NATS (--services-loopback)")
		} else if serviceSet != nil {
			// forge 21g-1: run the set, serve it to other processes and
			// reach the rest through their proxies; every process signs
			// and checks call tokens with the same key
			keyPath := serveCallKey
			if keyPath == "" {
				keyPath = filepath.Join(dataDir, "call.key")
			}
			var keys *services.Keys
			if k := bundle["call-key"]; k != "" {
				// forge 21h: the deployment's call key, from Vault's bundle
				keys, err = services.ParseKeys([]byte(k))
			} else {
				keys, err = services.LoadOrCreateKeys(keyPath)
			}
			if err != nil {
				return err
			}
			loc.Client = &services.Client{NC: nats.Conn(), Caller: process, Keys: keys}
			loc.Set, loc.Serve, loc.ServerOptions = serviceSet, true, []services.ServerOption{services.VerifyWith(keys.Public())}
			defer loc.Stop()
			log.Info(ctx, "running the services %s; other processes run %s", serveServices, strings.Join(services.Elsewhere(serviceSet, knownServices()), ", "))
		}
		if loc.Client != nil {
			// A routed tenant's calls go to its dedicated servers (forge 21f-2)
			table := services.NewRoutes()
			stopRoutes, err := routes.Watch(ctx, nats.JS(), table)
			if err != nil {
				return err
			}
			defer stopRoutes()
			loc.Client.Routes = table
			loc.ServerOptions = append(loc.ServerOptions, services.WithRoutes(table))
		}
		// forge 20a-3: with --nats-keys each tenant's streams and buckets
		// are in its own account; connectors' state stays in APP
		perTenant, err := natsauth.TenantAccounts(natsOptions, serveNatsKeys)
		if err != nil {
			return err
		}
		var natsAccounts natsd.Accounts
		if perTenant != nil {
			natsAccounts = perTenant
			defer perTenant.Close()
		}

		// The index's and Chronicle's stores are opened first: retrieval's
		// library and chronicle sources search them
		kbRoot := serveKBRoot
		if kbRoot == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			kbRoot = filepath.Join(home, ".foundation", "kb")
		}
		// Each tenant has its own knowledge base root (forge 68s-1); the
		// single-tenant layout moves into the default tenant's once
		if err := kbservice.MoveToTenants(kbRoot); err != nil {
			return err
		}
		// Each tenant has its own LanceDB directory; tables from before
		// tenants move into the default tenant's once. Each tenant's index
		// of its Volumes is there too
		lanceRoot := filepath.Join(dataDir, "lancedb")
		if err := db.MoveToTenantDir(lanceRoot, features.LocalTenantID); err != nil {
			return err
		}
		// Every embedding model has tables of its own (forge 099-073); which
		// one is in use is known once the embed service exists
		var embedService embedservice.Service
		embedServiceNow := func() embedservice.Service { return embedService }
		embedModel := lancetable.InUse(embedServiceNow)
		indexStores := lancestore.OpenTenants(lanceRoot, embedModel)
		defer indexStores.Close()
		entries := entrystore.OpenTenants(lanceRoot, embedModel)
		defer entries.Close()
		// Searchable records are kept beside them, embedded once the embed
		// service exists (and a key lets it)
		var recordDeps recordsdata.Deps
		recordSearch := recordssearch.New(lanceRoot, embedModel, recordssearch.EmbedWith(embedServiceNow), func() recordsdata.Deps { return recordDeps })
		defer recordSearch.Close()

		// Features contribute to each other's extension points here, in order.
		// The RAG Search and Chronicle providers need services that need
		// configuration, which needs the finished registry: they get them
		// once they exist.
		var retrievalService retrievalservice.Service
		var chronicleDeps chroniclecontext.Deps
		var chronicleNodeDeps chroniclenodes.Deps
		var kbToolDeps kbtools.Deps
		var chronicleToolDeps chronicletools.Deps
		var agentDeps toolsnodes.Deps
		var liveToolDeps livetools.Deps
		var forgeToolDeps apptools.ForgeDeps
		var draftDeps drafts.Deps
		var entityDeps entities.Deps
		var prefabDeps prefabs.Deps
		var appDeps manifests.Deps
		var branchDeps branches.Deps
		var installDeps installs.Deps
		var opsDeps ops.Deps
		var activityDeps activity.Deps
		activityRecorder := activity.NewRecorder(func() activity.Deps { return activityDeps })
		var appService appservice.Service
		var recordService recordservice.Service
		var liveSubscriptions *subscribe.Subscriptions
		var liveNodeDeps livenodes.Deps
		var uiNodeDeps uinodes.Deps
		var livePresence *presence.Presence
		var jobDeps jobs.Deps
		var jobNodeDeps jobsnodes.Deps
		var connectorDeps connectors.Deps
		var connectionDeps connections.Deps
		var oauthDeps oauth.Deps
		var scriptedDeps scripted.Deps
		var uiService uiservice.Service
		var madeDeps made.Deps
		var workspaceDeps workspace.Deps
		var gameDeps game.Deps
		var infraDeps infra.Deps
		var configLive configservice.Service
		var chatLive chatservice.Service
		var conversationLive conversationservice.Service
		var collabLive collabservice.Service
		var transcriptFiles recordsfiles.Files // Parse transcript's files, once the store is made (forge 18e)
		var wiringEnv *wiring.Env              // what features/wiring reads from the server
		registry := extensions.NewRegistry()
		registry.Declare(config.Sections, config.SectionSources, conversation.ContextProviders, conversation.Modes, conversation.RoundFollowers, conversation.RoundEnds, indexsource.Files, retrieval.Sources, cognition.Nodes, cognition.Graphs, cognition.Types, cognition.Kinds, cognition.Conversions, tools.Tools, tools.Sources, authz.ResourceTypes,
			live.Commands, live.Projectors, live.Queries, live.Calls, live.Extensions, ui.Components, ui.Apps, ui.Pages, ui.EditorKinds, ui.AppSources, livenodes.TriggerEvents, connectors.Contracts, connectors.Types, connections.Validators, authz.ContributedRoles, infra.ResourceKinds)
		// Each feature declares its resource types and their actions
		authz.Contribute(registry)
		authz.ContributeAgents(registry) // agent (forge 07j)
		identity.ContributeAccess(registry)
		controlplane.ContributeAccess(registry) // infra, pinned to the root tenant (forge 20b-1)
		config.ContributeAccess(registry)
		logs.ContributeAccess(registry)
		usage.ContributeAccess(registry)
		conversation.ContributeAccess(registry)
		chronicle.ContributeAccess(registry)
		retrieval.ContributeAccess(registry)
		activity.ContributeAccess(registry)  // a person's own recent activity (forge 15c)
		workspace.ContributeAccess(registry) // a person's own workspaces (forge 16a)
		game.ContributeAccess(registry)      // games, their worlds and play (forge 360 V1)
		cognition.ContributeAccess(registry)
		kbservice.ContributeAccess(registry)
		ui.ContributeAccess(registry)
		records.ContributeAccess(registry)
		ui.ContributePrefabAccess(registry)
		apps.ContributeAccess(registry)
		jobs.ContributeAccess(registry)
		connectors.ContributeAccess(registry)
		connections.ContributeAccess(registry)
		aisettings.Contribute(registry)
		logssettings.Contribute(registry)
		usagesettings.Contribute(registry)
		retrievalsettings.Contribute(registry)
		indexsource.Contribute(registry, indexStores.For, kbRoot, wiring.DocumentationGuides(func() *wiring.Env { return wiringEnv })) // the guides of installed applications (forge 170j-12)
		chroniclesource.Contribute(registry, entries)
		recordssearch.Contribute(registry, func() *recordssearch.Index { return recordSearch })
		chroniclecontext.Contribute(registry, func() chroniclecontext.Deps { return chronicleDeps })
		retrievalcontext.Contribute(registry, func() retrievalservice.Service { return retrievalService })
		workbenchcontext.Contribute(registry)
		activitycontext.Contribute(registry) // the person's recent activity in the chat (forge 15d)
		cognitionsettings.Contribute(registry)
		cognitionnodes.Contribute(registry)
		conversationnodes.Contribute(registry)
		chroniclenodes.Contribute(registry, func() chroniclenodes.Deps { return chronicleNodeDeps })
		toolssettings.Contribute(registry)
		toolsbuiltin.Contribute(registry)
		kbtools.Contribute(registry, func() kbtools.Deps { return kbToolDeps })
		kblive.Contribute(registry, func() string { return kbToolDeps.Root })
		chronicletools.Contribute(registry, func() chronicletools.Deps { return chronicleToolDeps })
		toolscontext.Contribute(registry)
		toolsnodes.Contribute(registry, func() toolsnodes.Deps { return agentDeps })
		// Run mode and votes on segments (forge 15b)
		conversationnodes.ContributeRunMode(registry, func() toolsnodes.Deps { return agentDeps })
		retrievaltools.Contribute(registry, func() retrievalservice.Service { return retrievalService })
		// The live core and server-driven UI; a command is
		// also a tool, so livetools runs after every feature's commands
		livesettings.Contribute(registry)
		recordssettings.Contribute(registry)
		jobs.ContributeSettings(registry)
		activity.ContributeSettings(registry)
		uisettings.Contribute(registry)
		if err := uicomponents.Contribute(registry); err != nil {
			return err
		}
		// Blueprints: the graph kinds and nodes of the live core and the UI
		drafts.Contribute(registry, func() drafts.Deps { return draftDeps })
		livenodes.Contribute(registry, func() livenodes.Deps { return liveNodeDeps })
		uinodes.Contribute(registry)
		ui.ContributeOverlays(registry)
		// Entity types: edited by entity.* commands, published into the
		// tenant database
		entities.Contribute(registry, func() entities.Deps { return entityDeps })
		recordstools.Contribute(registry, func() *subscribe.Subscriptions { return liveSubscriptions })
		// Records: changed by record.* commands, converted when a field's
		// type changes
		recordsdata.Contribute(registry, func() recordsdata.Deps { return recordDeps })
		recordsdata.ContributeCollab(registry, func() recordsdata.Deps { return recordDeps })
		recordsnodes.Contribute(registry, func() recordsdata.Deps { return recordDeps })
		recordstools.ContributeRecords(registry, func() recordservice.Service { return recordService })
		// Prefabs: edited by prefab.* commands, published into the tenant
		// database
		prefabs.Contribute(registry, func() prefabs.Deps { return prefabDeps })
		uitools.ContributePrefabs(registry, func() *subscribe.Subscriptions { return liveSubscriptions })
		// Apps: manifests edited by app.* commands, after the prefabs and
		// records they name
		manifests.Contribute(registry, func() manifests.Deps { return appDeps })
		branches.Contribute(registry, func() branches.Deps { return branchDeps }) // app branches and commits (forge 19a, 19c)
		installs.Contribute(registry, func() installs.Deps { return installDeps })
		installs.ContributeTools(registry, func() installs.Deps { return installDeps }) // apps' manifest tools (forge 07j)
		// Background jobs and the apps' triggers (forge 07a), after the
		// installs whose triggers they run
		jobs.Contribute(registry, func() jobs.Deps { return jobDeps })
		jobsnodes.Contribute(registry, func() jobsnodes.Deps { return jobNodeDeps })
		authznodes.Contribute(registry)                                                  // Grant role, Revoke role (forge 07j)
		textnodes.Contribute(registry)                                                   // Text diff, Anchor resolve (forge 18b)
		appdiff.Contribute(registry)                                                     // Structured diff (forge 19d)
		branches.ContributeTrigger(registry)                                             // On app branch merged (forge 19f)
		kbnodes.Contribute(registry, func() collabservice.Service { return collabLive }) // Edit text together (forge 18c)
		// Parse transcript (forge 18e): parsed in a limited child process
		textnodes.ContributeTranscripts(registry, func() textnodes.TranscriptDeps {
			d := textnodes.TranscriptDeps{}
			if exe, err := os.Executable(); err == nil {
				d.Read = text.ChildTranscripts(exe)
			}
			if transcriptFiles != nil {
				d.Open = transcriptFiles.Open
			}
			return d
		})
		// Connectors (forge 07b): the registry's queries and the connector
		// nodes; builtin contracts and types are contributed beside them
		connectors.Contribute(registry, func() connectors.Deps { return connectorDeps })
		connectorsnodes.Contribute(registry, func() connectors.Deps { return connectorDeps })
		// Connections (forge 07c): connection.* commands, their queries,
		// connection.test and On connector event as a trigger event
		connections.Contribute(registry, func() connections.Deps { return connectionDeps })
		connections.ContributeTrigger(registry, func() connections.Deps { return connectionDeps })
		scripted.Contribute(registry, func() scripted.Deps { return scriptedDeps })
		ops.Contribute(registry)                                         // the operation log: ops.log and ops.list
		ops.ContributeUndo(registry, func() ops.Deps { return opsDeps }) // ops.undo, ops.redo and ops.stack (forge 06b)
		activity.Contribute(registry, activityRecorder)                  // activity.mine and its calls (forge 15c)
		apptools.Contribute(registry, func() *subscribe.Subscriptions { return liveSubscriptions })
		apptools.ContributeTransfer(registry, func() appservice.Service { return appService })
		apptools.ContributeForge(registry, func() apptools.ForgeDeps { return forgeToolDeps })   // forge.catalog|describe|app|read (forge 06d)
		apptools.ContributeApply(registry, func() apptools.ForgeDeps { return forgeToolDeps })   // forge.apply|changes|check|preview|undo (forge 06e)
		apptools.ContributeTest(registry, func() apptools.ForgeDeps { return forgeToolDeps })    // forge.test (forge 06f)
		apptools.ContributeSandbox(registry, func() apptools.ForgeDeps { return forgeToolDeps }) // sandbox.run (forge 07j)
		presence.Contribute(registry, func() *presence.Presence { return livePresence })
		uitools.Contribute(registry, func() *subscribe.Subscriptions { return liveSubscriptions })
		made.Contribute(registry, func() made.Deps { return madeDeps })                // chat.mode.*, chat.modes.made, chat.mode.create|options (forge 15h)
		workspace.Contribute(registry, func() workspace.Deps { return workspaceDeps }) // workspace.*, workspace.list (forge 16a)
		game.Contribute(registry, func() game.Deps { return gameDeps })                // game.* worlds, game.editTerrain, game.describeWorld (forge 360 V1)
		infra.Contribute(registry, func() infra.Deps { return infraDeps })             // infra.config.* configurations and versions (forge 22a)
		infraproviders.Contribute(registry)                                            // the provider types: infra.lxd (forge 22g)
		infratest.Contribute(registry)                                                 // the Infrastructure test server connector type (forge 22c)
		// Features wired from their own files in features/wiring (calendar,
		// tasks, …): a new feature adds a file there, not lines here
		var gitMirrors volumeservice.Mirrors       // the mirrored Volumes (forge 24e), set once the file events exist
		var imageProvider providers.Images         // set once the AI provider is made (forge 35f-7)
		var soundListener providers.Listener       // and the one that listens to sound (forge 63c-5b)
		var usageRecorder *usage.Recorder          // set once it is made (forge 62k-2)
		chronicleChanges := chronicle.NewChanges() // tells who has a story bible open that it changed (forge 81b-1)
		wiringEnv = &wiring.Env{Chronicle: func() chronicleservice.Service { return chronicleToolDeps.Entries }, ChronicleChanges: chronicleChanges, ConnectorDeps: &connectorDeps, ConnectionDeps: &connectionDeps, OAuth: &oauthDeps, Files: &transcriptFiles, Images: &imageProvider, Sounds: &soundListener, Embeddings: embedServiceNow, Usage: &usageRecorder, Locator: loc, Records: &recordDeps, Mirrors: &gitMirrors, KB: &kbToolDeps, Infra: &infraDeps}
		if err := wiring.ContributeAll(registry, wiringEnv); err != nil {
			return err
		}
		// OAuth for connections (forge 26a-1): its settings list the OAuth
		// providers, so it comes after every feature has contributed them
		oauth.ContributeSettings(registry)
		oauth.Contribute(registry, func() oauth.Deps { return oauthDeps }) // connection.signIn
		var infraNodeDeps infranodes.Deps
		infranodes.Contribute(registry, func() infranodes.Deps { return infraNodeDeps }) // Ensure host, instance, unit, packages, Wait healthy, Remove (forge 22e)
		var infraOutbox func(features.ServiceArgs, live.Area) error
		infraapply.Contribute(registry, func() infraapply.Deps {
			return infraapply.Deps{Infra: infraDeps, Nodes: infraNodeDeps, Outbox: infraOutbox}
		}) // infra.apply, its step jobs, infra.drift (forge 22f)
		livetools.Contribute(registry, func() livetools.Deps { return liveToolDeps })
		uihandlers.ContributeLive(registry, func() uiservice.Service { return uiService })
		confighandlers.ContributeLive(registry, func() configservice.Service { return configLive })
		chathandlers.ContributeLive(registry, func() chatservice.Service { return chatLive })
		conversationhandlers.ContributeLive(registry, func() conversationservice.Service { return conversationLive })
		conversationChanges := conversation.NewChanges() // tells a person's browsers which chats changed (forge 15m)
		conversationhandlers.ContributeChanges(registry, conversationChanges)
		collabhandlers.ContributeLive(registry, func() collabservice.Service { return collabLive })
		conversationsettings.Contribute(registry) // after every chat.contextProvider: it adds their defaults sections
		extensionsService := extensionsproxy.Use(loc, func() extensionsservice.Service {
			return extensionsimpl.CreateService(extensionsimpl.WithRegistry(registry))
		})

		// Access is checked against the grants from here on; slice 10's
		// administrator flag becomes grants once
		policy := authz.NewPolicy(appDB, registry)
		authz.SetGuests(identity.GuestFinder(appDB))              // who is a guest where (forge 26j-4a)
		authz.SetTenantGuard(identity.PersonalGuard(appDB))       // who holds roles in a personal side (forge 79a-1)
		authz.SetOwnTenants(identity.OwnTenants(appDB))           // where nothing held on the whole server reaches (forge 79a-2)
		authz.SetMembersAnywhere(identity.MembersAnywhere(appDB)) // every Axiom member, in the global tenant (forge 68e-1)
		if err := identity.MigrateRoles(ctx, appDB, policy); err != nil {
			return err
		}
		// Every process's policy drops its caches when any changes a grant
		// (forge 21d-1).
		policy.Broadcast(nats.Conn())
		if _, err := policy.Follow(nats.Conn()); err != nil {
			return err
		}
		authz.Install(policy)
		if serveControlPlane {
			// forge 20b-1: the root tenant, its Owner user 1 when it exists
			owner := uint64(0)
			var firsts int64
			if err := appDB.Model(&identity.User{}).Where("id = ?", features.LocalUserID).Count(&firsts).Error; err != nil {
				return err
			}
			if firsts > 0 {
				owner = features.LocalUserID
			}
			if _, err := controlplane.EnsureRootTenant(ctx, appDB, owner); err != nil {
				return err
			}
		}
		authzService := authzproxy.Use(loc, func() authzservice.Service {
			return authzimpl.CreateService(authzimpl.WithPolicy(policy), authzimpl.WithMembers(func(tenant, user uint64) (bool, error) {
				var n int64
				err := appDB.Model(&identity.Membership{}).Where("tenant_id = ? AND user_id = ?", tenant, user).Count(&n).Error
				return n > 0, err
			}))
		})

		// The database key seals the signing key (and, without Vault, the
		// secret settings): from Vault's bootstrap bundle, or the key file
		var cipher *config.Cipher
		if boot.Vault() {
			if bundle["db-key"] == "" {
				return log.Errorf("Vault has no server/db-key: run backend/scripts/secrets/init.sh")
			}
			cipher, err = config.CipherFrom(bundle["db-key"])
		} else {
			cipher, err = config.LoadCipher(dataDir)
		}
		if err != nil {
			return err
		}
		signer, err := identity.LoadSigner(appDB, cipher)
		if err != nil {
			return err
		}
		auth, err := identity.NewAuthenticator(appDB, signer)
		if err != nil {
			return err
		}
		if auth.SingleUser() {
			log.Info(ctx, "single-user mode: no sign-in until accounts are set up")
		}
		identityService := identityproxy.Use(loc, func() identityservice.Service {
			return identityimpl.CreateService(identityimpl.WithDB(appDB), identityimpl.WithAuthenticator(auth))
		})
		tenantService := tenantproxy.Use(loc, func() tenantservice.Service { return tenantimpl.CreateService(tenantimpl.WithDB(appDB)) })
		userService := userproxy.Use(loc, func() userservice.Service { return userimpl.CreateService(userimpl.WithDB(appDB)) })
		configChanges := config.NewChanges()
		if loc.Client != nil {
			// Buses whose publishers and followers may be in other
			// processes travel over NATS (forge 21f-2)
			stopBus, err := events.Over(configChanges, nats.Conn(), "config.changes")
			if err != nil {
				return err
			}
			defer stopBus()
		}
		geminiKey := serveGeminiKey
		if geminiKey == "" {
			geminiKey = os.Getenv("GEMINI_API_KEY")
		}
		// With Vault, secret settings live there (old sealed values still
		// open with the database key until "cli secrets migrate" moves them)
		secretStore := config.SecretStore(config.CipherStore{Cipher: cipher})
		if boot.Vault() {
			secretStore = vaultstore.New(boot.KV(), cipher, boot.Lost)
		}
		configService := configproxy.Use(loc, func() configservice.Service {
			return configimpl.CreateService(
				configimpl.WithDB(gdb), configimpl.WithRegistry(registry), configimpl.WithSecrets(secretStore), configimpl.WithChanges(configChanges),
				configimpl.WithServerSecret(aisettings.ProvidersID, "gemini.apiKey", bundle["gemini-api-key"]), // under every stored key
				configimpl.WithEnv(aisettings.ProvidersID, "gemini.apiKey", geminiKey),                         // flags and env win for secrets
				configimpl.WithEnv(aisettings.ProvidersID, "anthropic.apiKey", os.Getenv("ANTHROPIC_API_KEY")), // forge 64f-1
				configimpl.WithEnv(aisettings.ProvidersID, "openai.apiKey", os.Getenv("OPENAI_API_KEY")),
			)
		})
		wiringEnv.Figures = figures.NewStore(metricsTarget)                                // the monitoring pages (forge 72c-1)
		wiringEnv.Logs = victoria.Target                                                   // the alerts' rules over logs (forge 72d-1)
		wiringEnv.Config = configService                                                   // features read settings (features/wiring: forms)
		wiringEnv.ConfigChanges = configChanges                                            // features tell that settings changed (AI credits)
		notifications.SetSettings(func(args features.ServiceArgs) notifications.Settings { // keepDays and muted kinds (forge 26e)
			s, err := config.Read[notifications.Settings](configService, args, notifications.SectionID)
			if err != nil {
				return notifications.Defaults
			}
			return s
		})
		userName := func(id uint64) string {
			var u identity.User
			if appDB.Select("username", "display_name").First(&u, id).Error != nil {
				return ""
			}
			if u.DisplayName != "" {
				return u.DisplayName
			}
			return u.Username
		}
		secretsService := secretsproxy.Use(loc, func() secretsservice.Service {
			return secretsimpl.CreateService(secretsimpl.WithDB(appDB), secretsimpl.WithBootstrap(boot), secretsimpl.WithConfig(configService), secretsimpl.WithUserName(userName))
		})

		// Logs are stored where the logging settings say (or the flag, which
		// wins), and follow them when they change
		stepKeeper, err := steps.New(victoria, nats.Conn())
		if err != nil {
			return err
		}
		defer stepKeeper.Close()
		applyLogging := func() {
			settings, err := config.Read[logssettings.Logging](configService, features.BackgroundArgs(ctx), logssettings.ID)
			if err != nil {
				log.Error(ctx, err, "cannot read the logging settings")
				return
			}
			target := settings.Target()
			if vlogsTarget.Configured() {
				target = vlogsTarget
			}
			victoria.SetLevel(settings.Stored())
			victoria.SetTarget(target)
			// Slow requests are kept step by step where logs are (forge 72e-1)
			slow, err := config.Read[steps.Settings](configService, features.BackgroundArgs(ctx), steps.SettingsID)
			if err != nil {
				log.Error(ctx, err, "cannot read which requests to keep")
				return
			}
			stepKeeper.Set(slow)
		}
		applyLogging()
		configChanges.Subscribe(func(c config.Changed) {
			if c.Section == logssettings.ID || c.Section == steps.SettingsID {
				go applyLogging()
			}
		})
		if t := victoria.Target(); t.Configured() {
			log.Info(ctx, "storing logs in VictoriaLogs at %s", t.URL)
		}
		logsService := logsproxy.Use(loc, func() logsservice.Service {
			return logsimpl.CreateService(logsimpl.WithVictoria(victoria), logsimpl.WithConfig(configService), logsimpl.WithDB(appDB))
		})
		wiringEnv.LogReader = func() logsservice.Service { return logsService }

		fileEvents := volumeservice.NewFileEvents()
		wiringEnv.FileEvents = &fileEvents
		gitMirrors = volumeservice.Mirrors{Root: kbservice.TenantRoot(kbRoot, features.LocalTenantID), Events: fileEvents} // forge 24e
		if loc.Client != nil {
			// The index must not miss a file: a durable bus, followed only
			// where the index runs (forge 21f-2)
			stopFiles, err := durable.Link(ctx, nats.JS(), fileEvents, "kb.files", "bus_kb_files_index", loc.Runs("index"))
			if err != nil {
				return err
			}
			defer stopFiles()
		}
		var kbOpts []kbimpl.Option
		volumeOpts := []volumeimpl.Option{volumeimpl.WithFileEvents(fileEvents)}
		collabOpts := []collabimpl.Option{collabimpl.WithFileEvents(fileEvents), collabimpl.WithDocumentKinds(func(kind string) (collabservice.DocumentKind, bool) {
			for _, k := range collabservice.DocumentKinds.All(registry) {
				if k.ID == kind {
					return k, true
				}
			}
			return collabservice.DocumentKind{}, false
		})}
		indexOpts := []indeximpl.Option{indeximpl.WithFileEvents(fileEvents)}
		if serveKBRoot != "" {
			kbOpts = append(kbOpts, kbimpl.WithRoot(serveKBRoot))
			volumeOpts = append(volumeOpts, volumeimpl.WithRoot(serveKBRoot))
			collabOpts = append(collabOpts, collabimpl.WithRoot(serveKBRoot))
			indexOpts = append(indexOpts, indeximpl.WithRoot(serveKBRoot))
		}
		kbService := kbproxy.Use(loc, func() kbservice.Service { return kbimpl.CreateService(kbOpts...) })
		volumeService := volumeproxy.Use(loc, func() volumeservice.Service { return volumeimpl.CreateService(volumeOpts...) })
		collabService := collabproxy.Use(loc, func() collabservice.Service { return collabimpl.CreateService(collabOpts...) })

		geminiOpts := []gemini.Option{gemini.WithEmbedDimensions(serveEmbedDims)}
		if serveEmbedModel != "" {
			geminiOpts = append(geminiOpts, gemini.WithEmbedModel(serveEmbedModel))
		}
		if serveChatModel != "" {
			geminiOpts = append(geminiOpts, gemini.WithChatModel(serveChatModel))
		}
		// Each call's key is the ai.providers setting as its principal sees
		// it: their own, their tenant's, the server's (or the flag and env
		// var, which win). Calls with no principal, such as indexing, use
		// the default tenant's
		readProviders := func(ctx context.Context) aisettings.Providers {
			args := features.BackgroundArgs(ctx)
			if p, _, ok := features.CallFrom(ctx); ok {
				args.Principal = p
			}
			providers, err := config.Read[aisettings.Providers](configService, args, aisettings.ProvidersID)
			if err != nil {
				log.Error(ctx, err, "cannot read the AI provider settings")
			}
			return providers
		}
		geminiOpts = append(geminiOpts, gemini.WithKeyFor(func(ctx context.Context) string {
			return readProviders(ctx).Gemini.APIKey
		}))
		provider := gemini.New(geminiOpts...)
		if !provider.Configured() {
			log.Warn(ctx, "no Gemini API key for the server; AI calls fail with 503 and nothing is indexed until one is set in Settings (users may still set their own)")
		}

		// Every AI call is recorded and priced from the model catalog
		usageEvents := usage.NewEvents()
		if loc.Client != nil {
			stopUsage, err := events.Over(usageEvents, nats.Conn(), "usage.records")
			if err != nil {
				return err
			}
			defer stopUsage()
		}
		recorder := usage.NewRecorder(usage.StoreIn(gdb), func(ctx context.Context) (aisettings.Models, error) {
			return config.Read[aisettings.Models](configService, features.BackgroundArgs(ctx), aisettings.ModelsID)
		}, usageEvents, func(ctx context.Context) (usagesettings.Capture, error) {
			return config.Read[usagesettings.Capture](configService, features.BackgroundArgs(ctx), usagesettings.CaptureID)
		})
		defer recorder.Close()
		imageProvider = usage.ImageProvider(provider, "gemini", recorder)
		soundListener = usage.Listener(provider, "gemini", recorder)
		usageRecorder = recorder
		usageService := usageproxy.Use(loc, func() usageservice.Service { return usageimpl.CreateService(usageimpl.WithDB(gdb)) })
		embedService = embedproxy.Use(loc, func() embedservice.Service {
			// The embedding model is ai.embedding's from the catalog, of any
			// provider with embeddings (forge 64f-3), else Gemini's default
			embedders := airoute.Embedders(provider, readProviders, airoute.Chosen(func(ctx context.Context) (aisettings.Embedding, aisettings.Models, error) {
				args := features.BackgroundArgs(ctx)
				e, err := config.Read[aisettings.Embedding](configService, args, aisettings.EmbeddingID)
				if err != nil || e.Model == "" {
					return e, aisettings.Models{}, err
				}
				models, err := config.Read[aisettings.Models](configService, args, aisettings.ModelsID)
				return e, models, err
			}), serveEmbedDims, func(p embedservice.Provider, name string) embedservice.Provider {
				return usage.EmbedProvider(p, name, recorder)
			})
			return embedimpl.CreateService(embedimpl.WithProvider(embedders), embedimpl.WithConfig(configService, aisettings.ProviderGemini))
		})
		chatService := chatproxy.Use(loc, func() chatservice.Service {
			// Each call goes to the provider the model catalog names for its
			// model (forge 64f-1), recorded under that provider
			chatProviders := airoute.Providers(provider, readProviders, func(p chatservice.Provider, name string) chatservice.Provider {
				return usage.ChatProvider(p, name, recorder)
			})
			return chatimpl.CreateService(chatimpl.WithProvider(chatProviders), chatimpl.WithConfig(configService))
		})
		// The Cognition Engine runs the graphs, such as each chat round's
		// mode graph (Default, unless changed)
		cognitionEngine := engine.New(traces.In(gdb), registry, configService)
		wiringEnv.Engine = cognitionEngine // a proposed theme (forge 82g-2)
		for _, g := range cognitionEngine.Graphs() {
			for _, p := range cognitionEngine.Resolve(g).Problems {
				log.With("graphId", g.ID, "nodeId", p.NodeID).Warn(ctx, "Cognition graph %s: %s %s", g.ID, p.Severity, p.Message)
			}
		}
		if loc.Client != nil {
			// A chat may run in another process than the browser's connection
			stopChats, err := events.Over(conversationChanges, nats.Conn(), "conversation.changes")
			if err != nil {
				return err
			}
			defer stopChats()
			// And so may whoever changes a story bible (forge 81b-1)
			stopBibles, err := events.Over(chronicleChanges, nats.Conn(), "chronicle.changes")
			if err != nil {
				return err
			}
			defer stopBibles()
		}
		conversationService := conversationproxy.Use(loc, func() conversationservice.Service {
			return conversationimpl.CreateService(
				conversationimpl.WithDB(gdb), conversationimpl.WithChat(chatService), conversationimpl.WithConfig(configService), conversationimpl.WithRegistry(registry),
				conversationimpl.WithEngine(cognitionEngine),
				conversationimpl.WithChanges(conversationChanges),
				conversationimpl.WithSweep(ctx), // chats deleted a month ago (forge 15n)
				conversationimpl.WithActivity(activitycontext.Reader(func() activity.Deps { return activityDeps })),
				conversationimpl.WithDisplayName(func(user uint64) string { return identity.DisplayName(context.Background(), appDB, user) }), // whom it talks to (forge 15j)
				conversationimpl.WithWorkspaces(workspace.KnowledgeReader(func() workspace.Deps { return workspaceDeps })),                    // the round's workspace (forge 16c)
				conversationimpl.WithWorkspaceList(workspace.IDLister(func() workspace.Deps { return workspaceDeps })),                        // chats per workspace (forge 16d)
			)
		})

		retrievalService = retrievalproxy.Use(loc, func() retrievalservice.Service {
			return retrievalimpl.CreateService(
				retrievalimpl.WithDB(gdb), retrievalimpl.WithEmbedder(embedService), retrievalimpl.WithConfig(configService), retrievalimpl.WithRegistry(registry),
			)
		})
		chronicleService := chronicleproxy.Use(loc, func() chronicleservice.Service {
			return chronicleimpl.CreateService(chronicleimpl.WithDB(gdb), chronicleimpl.WithStore(entries), chronicleimpl.WithEmbedder(embedService),
				chronicleimpl.WithUserName(userName), chronicleimpl.WithChanges(chronicleChanges))
		})
		cognitionService := cognitionproxy.Use(loc, func() cognitionservice.Service {
			return cognitionimpl.CreateService(cognitionimpl.WithDB(gdb), cognitionimpl.WithEngine(cognitionEngine))
		})
		kbToolDeps = kbtools.Deps{Root: kbRoot, Retrieval: retrievalService, Volumes: volumeService, Collab: collabService}
		chronicleToolDeps = chronicletools.Deps{Retrieval: retrievalService, Entries: chronicleService}
		agentDeps = toolsnodes.Deps{Calls: conversation.CallsIn(gdb), Chat: chatService, Config: configService, Registry: registry}
		chronicleDeps = chroniclecontext.Deps{
			Steps: chroniclesteps.Steps{Memory: chronicle.MemoryIn(gdb, chronicleChanges), Chat: chatService, Config: configService, Retriever: func() retrievalservice.Service { return retrievalService }},
		}
		chronicleNodeDeps = chroniclenodes.Deps{Steps: chronicleDeps.Steps, Entries: chronicleService}
		configLive, chatLive, conversationLive, collabLive = configService, chatService, conversationService, collabService
		wiringEnv.Conversations = func() conversationservice.Service { return conversationService } // what the person said, for the shop helper (forge 74e-2)

		// Commands decide on the projections; queries are subscriptions
		projections := project.New(nats.JS(), registry)
		wiringEnv.JetStreamFor = projections.JetStreamFor                                                  // features' per-tenant buckets (features/wiring: forms)
		wiringEnv.Work = held                                                                              // features' own work waits
		wiringEnv.Identity = &wiring.Identity{DB: appDB, Signer: signer, JetStream: projections.JetStream} // guests' sign-in (forge 68b-1)
		projections.SetAccounts(natsAccounts)
		// Where removing a deleted tenant looks (forge 88k-10)
		stores := &removal.Stores{App: appDB, Tenant: gdb, Entries: entries, JetStream: nats.JS(), Accounts: natsAccounts,
			Dirs:  func(t uint64) []string { return []string{db.TenantDir(lanceRoot, t), kbservice.TenantRoot(kbRoot, t)} },
			Roots: func() ([]uint64, error) { return db.TenantDirs(lanceRoot) }, Volumes: func(t uint64) string { return kbservice.TenantRoot(kbRoot, t) }}
		if boot.Vault() {
			kv := boot.KV()
			stores.Vault = &kv
		}
		wiringEnv.Storage, wiringEnv.Forget = stores, projections.Forget
		// Installed apps' projectors are read as app.<appId>.<name> (forge 26d-1)
		projections.SetResolver(installs.ProjectorResolver(func() installs.Deps { return installDeps }))
		defer projections.Close()
		liveBus := bus.New(projections)
		subscriptions := subscribe.New(projections, registry)
		wiringEnv.Subscriptions = subscriptions // guest.home (forge 68d-2)
		livePresence = presence.New(nats.JS(), userName)
		livePresence.SetAccounts(natsAccounts)
		// Graph drafts are edited by bp.* commands; the engine runs their
		// published versions
		cognitionEngine.SetSource(drafts.Source{Store: projections})
		draftDeps = drafts.Deps{Engine: cognitionEngine, Projections: projections}
		// Published command and query graphs are commands and queries like
		// any other; handlers that are graphs run in the UI sessions
		liveNodeDeps = livenodes.Deps{Engine: cognitionEngine, Bus: liveBus, Subscriptions: subscriptions, Store: projections, Presence: livePresence}
		uiNodeDeps = uinodes.Deps{Engine: cognitionEngine, Presence: livePresence, Bus: liveBus}
		// An installed app's commands and queries are <appId>.<name>, run by
		// the graphs its version pinned; a manifest app's own graphs are
		// live only through its install
		liveBus.Resolve = installs.CommandFor(func() installs.Deps { return installDeps }, livenodes.CommandFor(func() livenodes.Deps { return liveNodeDeps }))
		subscriptions.Resolve = installs.QueryFor(func() installs.Deps { return installDeps }, livenodes.QueryFor(func() livenodes.Deps { return liveNodeDeps }))
		liveToolDeps = livetools.Deps{Bus: liveBus, Subscriptions: subscriptions}
		// The connector registry and bus (forge 07b): calls go over NATS to an
		// adapter in this process or another; connections come with 07c
		connectorRegistry := connectors.NewRegistry(registry, nats.JS())
		defer connectorRegistry.Close()
		// A call names a connection its principal may use (forge 07c); an
		// auth reply marks the connection errored
		connectionAccess := connections.Connections{Deps: func() connections.Deps { return connectionDeps }}
		connectorDispatcher := &connectors.Dispatcher{NC: nats.Conn(), Registry: connectorRegistry, Connections: connectionAccess, Failed: connectionAccess.Failed}
		// Files held by records the caller may read are vouched for (forge 07n)
		connectorDispatcher.Held = held.Held // nothing is sent outside while work is held
		connectorDispatcher.Files = func(args features.ServiceArgs, callArgs json.RawMessage) ([]string, error) {
			return recordsdata.HeldFiles(recordDeps)(args, callArgs)
		}
		connectorDeps = connectors.Deps{Registry: connectorRegistry, Dispatcher: connectorDispatcher}
		connectionDeps = connections.Deps{Projections: projections, Bus: liveBus, Registry: connectorRegistry, Secrets: secretStore, Dispatcher: connectorDispatcher, Config: configService, Extensions: registry}
		oauthDeps = oauth.Deps{Connections: func() connections.Deps { return connectionDeps }, PublicBase: publicURL()}
		connectionDeps.Tokens = oauth.Tokens{Deps: oauthDeps} // forge 26a-1
		connectionDeps.PublicBase = publicURL()               // hooks' base URL (forge 26b-2)
		connectionDeps.Correlate = func(args features.ServiceArgs, entity, field string, key any) (map[string]any, bool, error) {
			return recordsdata.FindBy(args, recordDeps, entity, field, key) // correlated callbacks (forge 26b-2)
		}
		scriptedDeps = scripted.Deps{Store: projections, Engine: cognitionEngine, Books: connectors.InJetStream(connectorRegistry.JetStream()), Reg: registry}
		// The connectors' data service (forge 21e-1), served over NATS for
		// adapters without a JetStream handle by serve --services (21g-1)
		_ = connectorsproxy.Use(loc, func() connectorsservice.Service {
			return connectorsimpl.CreateService(connectorsimpl.WithJetStream(connectorRegistry.JetStream()))
		})
		// Adapters' settings on cx.resolve and their sources' status on
		// cx.status, in a queue group in every process
		if err := connections.Serve(ctx, nats.Conn(), func() connections.Deps { return connectionDeps }); err != nil {
			return err
		}
		// Features' background work (features/wiring: docs' page.saved)
		if err := wiring.StartAll(ctx, wiringEnv); err != nil {
			return err
		}
		// This process's adapter serves the builtin types implemented here
		// (none yet; the mail types with 07e), on the server's own connection
		if impls := connectorImpls(); len(impls.Impls) > 0 {
			go func() {
				if err := adapter.Serve(ctx, nats.Conn(), impls); err != nil {
					logging.In("connectors").Error(ctx, err, "the in-process connector adapter stopped")
				}
			}()
		}
		forgeToolDeps = apptools.ForgeDeps{Subscriptions: subscriptions, Store: projections, Bus: liveBus, Engine: cognitionEngine, Presence: livePresence, Connectors: connectorRegistry}
		liveSubscriptions = subscriptions
		recordFiles := recordsfiles.New(nats.JS())
		recordFiles.SetAccounts(natsAccounts)
		gittest.Default.SetFiles(recordFiles)     // the Git test server keeps large files there (forge 24a)
		gitconnector.ServerFiles.Set(recordFiles) // and the git types (forge 24b)
		// The record files' data service (forge 21d-4), served over NATS by
		// serve --services (21g-1)
		_ = filesproxy.Use(loc, func() filesservice.Service { return filesimpl.CreateService(filesimpl.WithStore(recordFiles)) })
		wiring.ServicesAll(wiringEnv) // features' own services (features/wiring: parse), after the files service
		transcriptFiles = recordFiles
		recordTables, err := recordsdata.NewTables(gdb, projections) // large tables in the tenant database (forge 07k)
		if err != nil {
			return err
		}
		recordDeps = recordsdata.Deps{Projections: projections, Bus: liveBus, Files: recordFiles, Search: recordSearch, Tables: recordTables,
			// An app may use the connections its own records hold (forge 07n), so
			// setting one checks its setter may use it
			UseConnection: connections.UseConnection(func() connections.Deps { return connectionDeps }), Settings: func(args features.ServiceArgs) recordssettings.Records {
				settings, err := config.Read[recordssettings.Records](configService, args, recordssettings.ID)
				if err != nil {
					return recordssettings.Defaults
				}
				return settings
			}, Users: func(tenant uint64, ids []uint64) map[uint64]recordsdata.User {
				// Through identity's data service (forge 21d-1), not its database.
				resp := userService.Names(userservice.NamesArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipalFor(tenant, "record")}, IDs: ids})
				out := map[uint64]recordsdata.User{}
				for id, u := range resp.Users {
					if n, err := strconv.ParseUint(id, 10, 64); err == nil {
						out[n] = recordsdata.User{Username: u.Username, DisplayName: u.DisplayName}
					}
				}
				return out
			}, Members: func(tenant uint64) []recordsdata.Member {
				// Find people (forge 26l-3d): the tenant's enabled members
				resp := tenantService.Members(tenantservice.MembersArgs{ServiceArgs: features.ServiceArgs{Ctx: context.Background(), Principal: features.ServicePrincipalFor(tenant, "record")}, TenantID: tenant})
				out := make([]recordsdata.Member, 0, len(resp.Users))
				for _, u := range resp.Users {
					if !u.Disabled {
						out = append(out, recordsdata.Member{ID: u.ID, User: recordsdata.User{Username: u.Username, DisplayName: u.DisplayName}, Guest: resp.Guests[u.ID]})
					}
				}
				return out
			}}
		entityDeps = entities.Deps{Projections: projections, DB: gdb, OnPublish: func(args features.ServiceArgs) error { return recordsdata.Follow(args, recordDeps) },
			Sees: func(args features.ServiceArgs, entity, id string) bool {
				return recordsdata.Sees(args, recordDeps, entity, id)
			}}
		recordService = recordproxy.Use(loc, func() recordservice.Service {
			return recordimpl.CreateService(recordimpl.WithRecords(liveBus, subscriptions, recordDeps), recordimpl.WithFiles(recordFiles))
		})
		entityService := entityproxy.Use(loc, func() entityservice.Service { return entityimpl.CreateService(entityimpl.WithEntities(entityDeps)) })
		prefabDeps = prefabs.Deps{Projections: projections, DB: gdb}
		var prefabService prefabservice.Service
		appDeps = manifests.Deps{Projections: projections, DB: gdb, Prefabs: func() prefabservice.Service { return prefabService }}
		branchDeps = branches.Deps{Projections: projections}
		installDeps = installs.Deps{Projections: projections, DB: gdb, Nodes: liveNodeDeps, Roles: policy, Config: configService, Offered: wiring.AppOffered, // only offered catalog apps (forge 88a)
			Documentation: func(args features.ServiceArgs, app string) (string, bool) { // forge 170j-8
				return volumeservice.DocumentOf(args, kbRoot, app)
			}}
		opsDeps = ops.Deps{Bus: liveBus, Store: projections}
		appService = appproxy.Use(loc, func() appservice.Service {
			return appimpl.CreateService(appimpl.WithDeps(func() appimpl.Deps {
				return appimpl.Deps{Projections: projections, DB: gdb, Bus: liveBus, Subscriptions: subscriptions, Registry: registry}
			}))
		})
		// An installed app's own entity types are under its path (forge 05c)
		records.SetPlacement(installs.Placement(func() installs.Deps { return installDeps }))
		authz.SetAgents(recordsdata.Agents{Deps: func() recordsdata.Deps { return recordDeps }}) // agents are records (forge 07j)
		// Modes people made are listed after the chat.modes settings (forge 15h)
		workspaceDeps = workspace.Deps{Store: projections, Bus: liveBus, Tenants: identity.TenantLister(appDB)} // every tenant of a person (forge 89j)
		gameDeps = game.Deps{Store: projections}
		infraDeps = infra.Deps{Bus: liveBus, Store: projections, Compute: infra.DispatcherCompute{D: connectorDispatcher}, Services: func() infra.Services { return infra.Services{Specs: catalog.Services, Groups: serviceGroups()} }} // plans read the providers through infra.compute (forge 22d)
		infraNodeDeps = infranodes.Deps{Bus: liveBus, Data: recordDeps, Compute: infraDeps.Compute}
		infraDeps.Actual = infraapply.RecordsActual(registry, func() infranodes.Deps { return infraNodeDeps })
		workbenchcontext.SetWorkspaceNames(func(args features.ServiceArgs, id string) (string, bool) {
			return workspace.Name(args, projections, id)
		})
		madeDeps = made.Deps{Store: projections, Bus: liveBus, Engine: cognitionEngine, Config: configService,
			Apps: func(args features.ServiceArgs) []made.App {
				resp := uiService.EditorKinds(uiservice.EditorKindsArgs{ServiceArgs: args})
				return made.AppsOf(resp.Apps, resp.Kinds)
			}}
		conversationsettings.SetMadeModes(made.Source{Deps: func() made.Deps { return madeDeps }})
		authz.SetSeatFree(made.OwnGraphs(func() made.Deps { return madeDeps }))
		// This process runs its share of every tenant's jobs; other
		// processes on the same JetStream share the queues (forge 07a)
		jobDeps = jobs.Deps{Projections: projections, Bus: liveBus, Engine: cognitionEngine, Config: configService}
		// With --jobs-queues it is a worker taking only those queues' jobs,
		// placed ones included (forge 49i-1)
		jobRunner := jobs.New(jobDeps, jobs.Options{Queues: serveJobQueues})
		defer jobRunner.Close() // before the projections close
		jobNodeDeps = jobsnodes.Deps{Runner: jobRunner, Store: projections}
		branchDeps.Outbox = jobRunner.Outbox   // a commit's semantic diff job (forge 19d)
		wiringEnv.FireTrigger = jobRunner.Fire // a changed group's audience sweep (forge 88e)
		gameDeps.Outbox = jobRunner.Outbox     // a linked game's commits are written by jobs (forge 393g)
		wiringEnv.Presence = livePresence      // the Game Builder in a game (forge 393i)
		wiringEnv.Here = livePresence.Here     // a linked game somebody has open is looked at often (forge 393g)
		wiringEnv.Outbox = jobRunner.Outbox    // jobs a feature's Go commands enqueue (forge 170k-5: narration)
		infraOutbox = jobRunner.Outbox         // an apply's step jobs (forge 22f)
		tenantIDs := func() ([]uint64, error) {
			ids := []uint64{features.LocalTenantID}
			var rows []uint64
			if err := appDB.Model(&identity.Tenant{}).Pluck("id", &rows).Error; err != nil {
				return ids, err
			}
			for _, id := range rows {
				if id != features.LocalTenantID {
					ids = append(ids, id)
				}
			}
			return ids, nil
		}
		go func() {
			if held.Wait(ctx) {
				jobRunner.Start(tenantIDs)
			}
		}()
		// What people do by hand, followed in every tenant: each process
		// shares the followers' consumers (forge 15c)
		activityStore := activity.NewStore(nats.JS())
		activityStore.SetAccounts(natsAccounts)
		activityDeps = activity.Deps{Projections: projections, Store: activityStore, Config: configService, Bus: liveBus}
		go activityRecorder.Start(ctx, tenantIDs)
		activity.WatchSettings(ctx, configChanges, func() activity.Deps { return activityDeps })
		// What ran in a tenant before this process goes on without waiting
		// for somebody to need it (forge 099-178)
		go func() {
			if held.Wait(ctx) {
				wiring.Resume(ctx, projections, tenantIDs,
					func(args features.ServiceArgs) error { return manifests.Follow(args, appDeps) },
					func(args features.ServiceArgs) error { return manifests.FollowVersions(args, appDeps) },
					func(args features.ServiceArgs) error { return installs.Follow(args, installDeps) },
					func(args features.ServiceArgs) error { return entities.Follow(args, entityDeps) },
					func(args features.ServiceArgs) error { return prefabs.Follow(args, prefabDeps) },
					func(args features.ServiceArgs) error { return recordsdata.Follow(args, recordDeps) })
			}
		}()
		// Every process keeps cx_sources, the connections a trigger listens
		// to, which adapters' instances lease and run (forge 07c)
		go func() {
			if held.Wait(ctx) {
				connections.Start(ctx, func() connections.Deps { return connectionDeps }, tenantIDs)
			}
		}()
		if serveControlPlane {
			// forge 20b-2: the infrastructure app in the root tenant, and
			// the followers between its records and the control account
			// (its own account with --nats-keys)
			control := &ctl.Control{NC: nats.Conn(), JS: nats.JS()}
			var natsDesired controlplane.Deps // forge 20e: NATS accounts and nodes from records
			ctlConn, err := natsauth.AccountConn(natsOptions, serveNatsKeys, natsauth.Control, "serve-ctl")
			if err != nil {
				return err
			}
			if ctlConn != nil {
				defer ctlConn.Close()
				control = &ctl.Control{NC: ctlConn.Conn(), JS: ctlConn.JS()}
				// forge 20c-1: daemons enroll here, their users signed
				// by the control account's key
				keys, err := natsauth.Load(natsKeys)
				if err != nil {
					return err
				}
				if err := control.Ensure(ctx); err != nil {
					return err
				}
				if _, err := ctl.ServeEnroll(ctx, control, keys.Account(natsauth.Control)); err != nil {
					return err
				}
				// a system user pushes accounts: tenant accounts from their
				// records (forge 20e) and the issuer's revocations (20h)
				sys, err := natsauth.SysConn(natsOptions, serveNatsKeys, "serve-ctl-sys")
				if err != nil {
					return err
				}
				defer sys.Close()
				natsDesired = controlplane.Deps{NatsKeys: natsKeys, NatsSys: sys, NatsTrust: keys.Trust}
				// forge 20h: the credential issuer, with Vault for the
				// units' SecretIDs
				if boot.Vault() {
					iss := &issuer.Issuer{C: control, D: keys, Sys: sys, Vault: boot.Client(), SetOf: unitSet}
					if err := iss.Serve(ctx); err != nil {
						return err
					}
				}
			}
			// forge 72b-1: one process of these reads NATS's own figures
			wiringEnv.Control = control.JS
			monitoring.WatchNATS(ctx, nats, natsDesired.NatsSys, control.JS, process, metricsTarget)
			if err := controlplane.SeedApp(features.BackgroundArgs(ctx), projections, appService, liveBus); err != nil {
				return err
			}
			wiring.StartAlerts(ctx, wiringEnv, process) // forge 72d-1
			wiring.StartMail(ctx, wiringEnv)            // forge 23h-1
			// forge 20c-3: the root tenant's script signing key, kept with
			// the deployment's keys (else in the data directory)
			var scriptStore ctl.KeyStore = natsauth.DirKeys(dataDir)
			if natsKeys != nil {
				scriptStore = natsKeys
			}
			scriptKey, err := ctl.LoadOrMakeSigningKeyIn(scriptStore, "script-signing.key")
			if err != nil {
				return err
			}
			// forge 23e-4a: the release's built-in scripts, kept as records
			var builtins []controlplane.Builtin
			if dir := cmp.Or(serveInfraScripts, os.Getenv("FOUNDATION_INFRA_SCRIPTS")); dir != "" {
				if builtins, err = controlplane.LoadBuiltins(dir); err != nil {
					return err
				}
			}
			controlDeps := controlplane.Deps{Projections: projections, Data: recordDeps, Bus: liveBus, Control: control, ScriptKey: scriptKey, Builtins: builtins,
				NatsKeys: natsDesired.NatsKeys, NatsSys: natsDesired.NatsSys, NatsTrust: natsDesired.NatsTrust,
				RepoKey: controlplane.RepoKey(natsKeys)}
			startControl := func() error {
				if err := controlplane.Start(ctx, func() controlplane.Deps { return controlDeps }); err != nil {
					return err
				}
				// forge 49i-2: placed sub-assignments' workers as containers on
				// the worker pools that serve their tenants
				workerDeps := assignments.WorkerDeps{Projections: projections, Data: recordDeps, Bus: liveBus}
				return assignments.StartWorkers(ctx, func() assignments.WorkerDeps { return workerDeps }, tenantIDs, 0)
			}
			if held.Held() { // a restored run would be sent to the machines again (forge 23d-7d)
				go func() {
					if held.Wait(ctx) {
						if err := startControl(); err != nil {
							log.Error(ctx, err, "cannot start the control plane after the work was released")
						}
					}
				}()
			} else if err := startControl(); err != nil {
				return err
			}
		}
		// features' own start work, such as seeding library apps (features/wiring)
		if err := wiring.SeedAll(ctx, wiring.Started{Store: projections, Apps: appService, Bus: liveBus, Tenants: tenantIDs, Changed: wiring.GrantChanges(nats.Conn())}); err != nil {
			return err
		}
		// Scripted connector types (forge 07d), served in this process too
		go scripted.Serve(ctx, nats.Conn(), func() scripted.Deps { return scriptedDeps }, tenantIDs, scripted.Options{})
		uiSessions := ui.NewKVSessions(nats.JS())
		uiSessions.SetAccounts(natsAccounts)
		prefabService = prefabproxy.Use(loc, func() prefabservice.Service {
			return prefabimpl.CreateService(prefabimpl.WithPrefabs(prefabDeps), prefabimpl.WithRegistry(registry), prefabimpl.WithSubscriptions(liveSubscriptions))
		})
		uiService = uiproxy.Use(loc, func() uiservice.Service {
			return uiimpl.CreateService(uiimpl.WithRegistry(registry), uiimpl.WithBus(liveBus), uiimpl.WithSubscriptions(subscriptions), uiimpl.WithStore(uiSessions), uiimpl.WithRecorder(activityRecorder),
				uiimpl.WithGraphs(uinodes.Runner{Deps: func() uinodes.Deps { return uiNodeDeps }}))
		})
		liveService := liveproxy.Use(loc, func() liveservice.Service {
			return liveimpl.CreateService(liveimpl.WithBus(liveBus), liveimpl.WithSubscriptions(subscriptions), liveimpl.WithStore(projections), liveimpl.WithPresence(livePresence), liveimpl.WithRegistry(registry),
				liveimpl.WithMaxSubscriptions(func() int {
					settings, err := config.Read[livesettings.Live](configService, features.BackgroundArgs(ctx), livesettings.ID)
					if err != nil || settings.MaxSubscriptions <= 0 {
						return livesettings.Defaults.MaxSubscriptions
					}
					return settings.MaxSubscriptions
				}))
		})

		indexOpts = append(indexOpts, indeximpl.WithEmbedder(embedService), indeximpl.WithStores(indexStores.For), indeximpl.WithSettle(indexStores.Settle),
			// Chronicle entries and records are reindexed with the Volumes,
			// at the start and whenever Reindex is called (forge 099-073)
			indeximpl.WithPart(indexservice.PartChronicles, func(ctx context.Context, force bool) error {
				return chronicleservice.ReindexAll(ctx, chronicleService, force)
			}),
			indeximpl.WithPart(indexservice.PartRecords, func(ctx context.Context, force bool) error {
				return recordSearch.ReindexAll(ctx, tenantIDs, force)
			}))
		indexService := indexproxy.Use(loc, func() indexservice.Service { return indeximpl.CreateService(indexOpts...) })
		// A new embedding model, or a policy that may now allow a keyword-only
		// Volume's class, reindexes everything (forge 64f-3), and a key set
		// since the start what had none to be embedded with (170j-8)
		configChanges.Subscribe(func(c config.Changed) {
			switch c.Section {
			case aisettings.ProvidersID, aisettings.ModelsID, aisettings.EmbeddingID, aisettings.PolicyID:
				go indexService.Reindex(indexservice.ReindexArgs{ServiceArgs: features.BackgroundArgs(ctx)})
			}
		})

		// rest.Middleware finds each request's principal and logs it in place
		// of gin's logger. Only the identity routes work signed out
		router := rest.NewRouter()
		router.Use(rest.Middleware(rest.WithAuthenticate(auth.Authenticate)), rest.Recovery())
		public := router.Group("/api/v1")
		api := public.Group("", rest.RequireUser())
		volumes := api.Group("")

		// Connector hooks (forge 26b-1) are outside /api/v1 and its session:
		// a service proves itself by the signature its connection's type checks
		hookServer := &hooks.Server{NC: nats.Conn(), JS: connectorRegistry.JetStream(), Limits: func(ctx context.Context) hooks.Limits {
			l, _ := config.Read[hooks.Limits](configService, features.BackgroundArgs(ctx), hooks.SectionID)
			return l
		}}
		router.POST(hooks.Path+":id", gin.WrapH(hookServer))
		wiring.RoutesAll(router, wiringEnv)                            // features' public routes, outside /api/v1 (features/wiring: forms at /f/)
		oauth.Register(public, func() oauth.Deps { return oauthDeps }) // the OAuth callback (forge 26a-1), public since 66d-4a

		identityHandler := &identityhandlers.IdentityHandler{}
		identityHandler.Register(public, identityService)

		bootstrapHandler.Register(public, bootstrapService)

		secretsHandler := &secretshandlers.SecretsHandler{}
		secretsHandler.Register(api, secretsService)

		tenantHandler := &tenanthandlers.TenantHandler{}
		tenantHandler.Register(api, tenantService)

		userHandler := &userhandlers.UserHandler{}
		userHandler.Register(api, userService)

		authzHandler := &authzhandlers.AuthzHandler{}
		authzHandler.Register(api, authzService)

		extensionsHandler := &extensionshandlers.ExtensionsHandler{}
		extensionsHandler.Register(api, extensionsService)

		configHandler := &confighandlers.ConfigHandler{}
		configHandler.Register(api, configService)

		logsHandler := &logshandlers.LogsHandler{}
		logsHandler.Register(api, logsService)

		usageHandler := &usagehandlers.UsageHandler{}
		usageHandler.Register(api, usageService)

		kbHandler := &kbhandlers.KnowledgeBaseHandler{}
		kbHandler.Register(volumes, kbService)

		volumeHandler := &volumehandlers.VolumeHandler{}
		volumeHandler.Register(volumes, volumeService)

		collabHandler := &collabhandlers.CollabHandler{}
		collabHandler.Register(volumes, collabService)
		collabHandler.RegisterDocs(api, collabService)

		embedHandler := &embedhandlers.EmbedHandler{}
		embedHandler.Register(api, embedService)

		chatHandler := &chathandlers.ChatHandler{}
		chatHandler.Register(api, chatService)

		conversationHandler := &conversationhandlers.ConversationHandler{}
		conversationHandler.Register(api, conversationService)

		chronicleHandler := &chroniclehandlers.ChronicleHandler{}
		chronicleHandler.Register(api, chronicleService)

		cognitionHandler := &cognitionhandlers.CognitionHandler{}
		cognitionHandler.Register(api, cognitionService)

		retrievalHandler := &retrievalhandlers.RetrievalHandler{}
		retrievalHandler.Register(api, retrievalService)

		liveHandler := &livehandlers.LiveHandler{}
		liveHandler.Register(api, liveService)

		entityHandler := &entityhandlers.EntityHandler{}
		entityHandler.Register(api, entityService)

		recordHandler := &recordhandlers.RecordHandler{}
		recordHandler.Register(api, recordService)

		uiHandler := &uihandlers.UiHandler{}
		uiHandler.Register(api, uiService)

		prefabHandler := &prefabhandlers.PrefabHandler{}
		prefabHandler.Register(api, prefabService)
		appHandler := &apphandlers.AppHandler{}
		appHandler.Register(api, appService)
		groupHandler := &grouphandlers.GroupHandler{}
		groupHandler.Register(api, wiring.Groups())
		invitationHandler := &invitationhandlers.InvitationHandler{} // inviting people to a tenant of their own (forge 88g)
		invitationHandler.Register(api, wiring.Invitations())
		invitationHandler.RegisterPublic(public, wiring.Invitations())
		appCatalogHandler := &appcataloghandlers.AppCatalogHandler{}
		appCatalogHandler.Register(api, wiring.AppCatalog())

		indexHandler := &indexhandlers.IndexHandler{}
		indexHandler.Register(volumes, indexService)

		// forge 21g-1: what this process runs, for every process to read,
		// and readiness: the gate stays closed until every service this
		// process reaches in others answers
		servicesService := servicesproxy.Use(loc, func() servicesservice.Service {
			return servicesimpl.CreateService(servicesimpl.WithKnown(knownServices()), servicesimpl.WithProcesses(func(ctx context.Context) ([]servicesservice.Process, error) {
				list, err := servers.List(ctx, nats.JS())
				out := make([]servicesservice.Process, len(list))
				for i, a := range list {
					out[i] = servicesservice.Process{Process: a.Process, Host: a.Host, Version: a.Version, Set: a.Set, Services: a.Services, Calls: a.Calls, Started: a.Started, Heartbeat: a.Heartbeat, Draining: a.Draining}
				}
				return out, err
			}))
		})
		(&serviceshandlers.ServicesHandler{}).Register(api, servicesService)
		var announcer *servers.Announcer
		if loc.Client != nil {
			host, _ := os.Hostname()
			announcer, err = servers.Announce(ctx, nats.JS(), func() servers.Announcement {
				set := serveServices
				if serveLoopback {
					set = "all (loopback)"
				}
				return servers.Announcement{Process: process, Host: host, Version: serveVersion(), Set: set, Services: loc.Served(), Calls: loc.Proxied(), Started: started}
			})
			if err != nil {
				return err
			}
			defer announcer.Stop(context.Background())
			if err := services.WaitReady(ctx, nats.Conn(), loc.Proxied(), 10*time.Second, func(missing []string) {
				log.Info(ctx, "waiting for the services %s, which other processes run", strings.Join(missing, ", "))
			}); err != nil {
				return nil // stopped while waiting
			}
		}

		// Shut down cleanly on SIGTERM, so serve.sh restarts close LanceDB
		gate.Open(router)
		if err := instance.Notify("READY=1"); err != nil {
			log.Warn(ctx, "telling systemd this unit is ready: %v", err)
		}
		log.Info(ctx, "ready on %s", serveAddr)
		select {
		case err := <-served:
			if !errors.Is(err, http.ErrServerClosed) {
				return err
			}
		case <-ctx.Done():
			// forge 21g-1: drain: leave the queue groups so new calls go to
			// other processes, and give the calls in flight --drain-timeout
			if announcer != nil {
				announcer.Draining(context.Background())
			}
			if !loc.StopWithin(serveDrain) {
				log.Warn(context.Background(), "calls still running after --drain-timeout %s", serveDrain)
			}
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(shutdown); err != nil {
				return log.Wrapf(err, "shutdown")
			}
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(serveCmd)

	// Here you will define your flags and configuration settings.

	// Cobra supports Persistent Flags which will work for this command
	// and all subcommands, e.g.:
	// serveCmd.PersistentFlags().String("foo", "", "A help for foo")

	// Cobra supports local flags which will only run when this command
	// is called directly, e.g.:
	// serveCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")
	serveCmd.Flags().StringVar(&serveAddr, "addr", ":8080", "address to listen on")
	serveCmd.Flags().StringSliceVar(&serveJobQueues, "jobs-queues", nil, "run only these job queues' jobs, placed ones (placed-…) included, as a worker beside the processes that run the rest (cli assignments worker)")
	serveCmd.Flags().StringVar(&servePublicURL, "public-url", "", "the server's public URL, such as https://axiom.example.com, where OAuth providers send people back (default $FOUNDATION_PUBLIC_URL; an OAuth app registration's redirect base wins)")
	serveCmd.Flags().StringVar(&serveKBRoot, "kb-root", "", "absolute knowledge base root directory (default ~/.foundation/kb)")
	serveCmd.Flags().StringVar(&serveDataDir, "data-dir", "", "directory of the database, the LanceDB index and (without Vault) secret.key (default ~/.foundation)")
	serveCmd.Flags().StringVar(&serveDB, "db", "", "the tenant database: a SQLite file (default <data-dir>/foundation.db), or a postgres:// URL whose password is Vault's server/postgres-password or $FOUNDATION_DB_PASSWORD")
	serveCmd.Flags().StringVar(&serveAppDB, "app-db", "", "the application database (tenants, users and sessions): a SQLite file (default <data-dir>/app.db), or a postgres:// URL as for --db")
	serveCmd.Flags().StringVar(&serveGeminiKey, "gemini-api-key", "", "Gemini API key (default $GEMINI_API_KEY); wins over the key stored in Settings")
	serveCmd.Flags().StringVar(&serveEmbedModel, "embed-model", gemini.DefaultEmbedModel, "Gemini embedding model")
	serveCmd.Flags().IntVar(&serveEmbedDims, "embed-dims", gemini.DefaultEmbedDimensions, "dimensions asked of an embedding model whose catalog entry names none; changing it reindexes everything")
	serveCmd.Flags().StringVar(&serveChatModel, "chat-model", gemini.DefaultChatModel, "Gemini chat model for calls that name no level; Chat uses the levels in Settings")
	serveCmd.Flags().StringVar(&serveLogFormat, "log-format", "text", "log output on stderr: text or json")
	serveCmd.Flags().StringVar(&serveLogLevel, "log-level", "info", "lowest level logged on stderr: debug, info, warn or error")
	serveCmd.Flags().StringVar(&serveVaultAddr, "vault-addr", "", "HashiCorp Vault holding the server's secrets, e.g. http://127.0.0.1:8200 (default $FOUNDATION_VAULT_ADDR); serve then starts sealed")
	serveCmd.Flags().StringVar(&serveVaultMount, "vault-mount", "foundation", "Vault KV v2 mount of the server's secrets")
	serveCmd.Flags().StringVar(&serveVaultRole, "vault-role-id", "", "the only AppRole role ID an unseal may use (default $FOUNDATION_VAULT_ROLE_ID); without it unseal.sh sends it")
	serveCmd.Flags().StringVar(&serveNatsURL, "nats-url", "", "an external NATS server with JetStream for the live core, e.g. nats://127.0.0.1:4222, or a cluster's URLs comma separated (default $FOUNDATION_NATS_URL); without it NATS runs embedded in <data-dir>/nats")
	serveCmd.Flags().StringVar(&serveNatsCreds, "nats-creds", "", "a NATS credentials file for --nats-url (default $FOUNDATION_NATS_CREDS)")
	serveCmd.Flags().StringVar(&serveNatsCA, "nats-ca", "", "the deployment's CA certificate for TLS to --nats-url (default $FOUNDATION_NATS_CA)")
	serveCmd.Flags().StringVar(&serveNatsKeys, "nats-keys", "", "the deployment's NATS keys (cli nats init): each tenant's streams and buckets then live in its own account, made with cli nats tenant add (default $FOUNDATION_NATS_KEYS)")
	serveCmd.Flags().StringVar(&serveServices, "services", "all", "the services and groups this process runs, comma-separated (web, data, runner, connectors:<type>, or service names); others run the rest")
	serveCmd.Flags().StringVar(&serveNatsListen, "nats-listen", "", "let other processes on this machine reach the embedded NATS server at this address (e.g. 127.0.0.1:4222), for running several serve processes in development")
	serveCmd.Flags().StringVar(&serveInstance, "instance", "", "run as this unit of the instance's desired state: its service set and flags from --instance-config, its NATS user and Vault SecretID from $CREDENTIALS_DIRECTORY")
	serveCmd.Flags().StringVar(&serveInstanceCfg, "instance-config", "", "the unit's config the instance agent renders (default /etc/axiom/units/<unit>.json)")
	serveCmd.Flags().BoolVar(&serveCheck, "check", false, "print which services other processes must run for --services, and exit")
	serveCmd.Flags().DurationVar(&serveDrain, "drain-timeout", 30*time.Second, "how long calls in flight may finish when the process stops")
	serveCmd.Flags().StringVar(&serveProcess, "process", "", "this process's name in svc_servers (default <host>-<pid>)")
	serveCmd.Flags().StringVar(&serveCallKey, "call-key", "", "the call token key every process of a deployment shares (default <data-dir>/call.key; or Vault's server/call-key)")
	serveCmd.Flags().BoolVar(&serveLoopback, "services-loopback", false, "run every service through its proxy and server in this process, so every call crosses NATS")
	serveCmd.Flags().StringVar(&serveHoldWork, "hold-work", "", "start with work held (no jobs, triggers, event sources or outside changes) until an administrator releases it, for a server restored from a backup: when that backup was taken, RFC 3339 (default $FOUNDATION_HOLD_WORK); once released, the same time holds nothing")
	serveCmd.Flags().BoolVar(&serveControlPlane, "control-plane", false, "make the root tenant (id 3, Infrastructure), the only tenant that holds infrastructure, with user 1 its Owner")
	serveCmd.Flags().StringVar(&serveInfraScripts, "infra-scripts", "", "with --control-plane, a folder of built-in scripts (scripts.json and the files it names) kept as the root tenant's infraScript records (default $FOUNDATION_INFRA_SCRIPTS)")
	serveCmd.Flags().StringVar(&serveNatsPlaces, "nats-placements", "", "tenants placed in clusters of the supercluster, as <tenant>=<cluster>,… (default $FOUNDATION_NATS_PLACEMENTS)")
	serveCmd.Flags().IntVar(&serveNatsReps, "nats-replicas", 0, "replicas of every stream, bucket and object store this server makes: 3 on a cluster (default $FOUNDATION_NATS_REPLICAS, else 1)")
	serveCmd.Flags().StringVar(&serveVLogsURL, "vlogs-url", "", "VictoriaLogs to store logs in, e.g. http://localhost:9428 (default $FOUNDATION_VLOGS_URL); wins over Settings")
	serveCmd.Flags().StringVar(&serveVMetricsURL, "vmetrics-url", "", "VictoriaMetrics to store this server's figures in, e.g. http://localhost:8428 (default $FOUNDATION_VMETRICS_URL); --monitor uses the deployment's own")
	serveCmd.Flags().BoolVar(&serveMonitor, "monitor", false, "store and read logs in the deployment's own store, over NATS through its monitoring gate, in place of --vlogs-url; needs --nats-keys (default $FOUNDATION_MONITOR=1)")
}

// targetFrom reads a VictoriaLogs URL, whose user info becomes its
// credentials; the empty URL is no target.
func targetFrom(raw string) (logging.Target, error) {
	if raw == "" {
		return logging.Target{}, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return logging.Target{}, logging.In("serve").Errorf("the address %q (--vlogs-url, --vmetrics-url) is not an http(s) URL", raw)
	}
	t := logging.Target{Username: u.User.Username()}
	t.Password, _ = u.User.Password()
	u.User = nil
	t.URL = u.String()
	return t, nil
}

// connectorImpls are the connector types this server's in-process adapter
// serves, with their metadata (forge 07b); an external adapter binary
// serves its own with adapter.Serve.
func connectorImpls() adapter.Options {
	o := adapter.Options{Name: "server", Types: append(infraproviders.Types(), infratest.Type()), Contracts: []connectors.Contract{infra.ComputeContract(), infratest.ControlContract()},
		Impls: append(infraproviders.Impls(), infratest.Default.Impl())} // the Infrastructure test server (forge 22c)
	wiring.Adapters(&o) // features' own types (features/wiring)
	return o
}

// knownServices are every service's wire name (forge 21g-1).
func knownServices() []string {
	var out []string
	for _, s := range catalog.Services {
		if s.Name == "bootstrap" {
			continue // every process serves the bootstrap routes itself, before NATS
		}
		out = append(out, s.Name)
	}
	return out
}

// serviceGroups are the groups --services takes.
func serviceGroups() services.Groups {
	return services.FoundationGroups().With(services.Groups{"web": {"services"}})
}

// serveVersion is the build's module version, for svc_servers.
func serveVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		return bi.Main.Version
	}
	return ""
}

// applyInstance sets serve's flags from the unit's config and
// credentials (forge 21g-2, 21h): its service set, its flags (a flag on
// the command line wins), its NATS user and servers, its data directory
// ($STATE_DIRECTORY) and its process name. Without --instance it does
// nothing.
func applyInstance(cmd *cobra.Command) (instance.Credentials, error) {
	if serveInstance == "" {
		return instance.Credentials{}, nil
	}
	path := serveInstanceCfg
	if path == "" {
		path = "/etc/axiom/units/" + serveInstance + ".json"
	}
	c, err := instance.Read(path)
	if err != nil {
		return instance.Credentials{}, err
	}
	for _, name := range c.Names() {
		f := cmd.Flags().Lookup(name)
		if f == nil {
			return instance.Credentials{}, fmt.Errorf("the unit's config names %q, which is not a serve flag", name)
		}
		if f.Changed {
			continue
		}
		if err := cmd.Flags().Set(name, c.Flags[name]); err != nil {
			return instance.Credentials{}, fmt.Errorf("the unit's config sets %s: %v", name, err)
		}
	}
	if !cmd.Flags().Changed("services") && c.ServiceSet != "" {
		serveServices = c.ServiceSet
	}
	if serveProcess == "" {
		serveProcess = serveInstance
	}
	if serveDataDir == "" {
		serveDataDir = os.Getenv("STATE_DIRECTORY")
	}
	creds := instance.ReadCredentials(os.Getenv("CREDENTIALS_DIRECTORY"))
	if creds.NatsCreds != "" && serveNatsCreds == "" {
		serveNatsCreds = creds.NatsCreds
	}
	if creds.NatsURLs != "" && serveNatsURL == "" {
		serveNatsURL = creds.NatsURLs
	}
	return creds, nil
}

// unitSet is what a serve unit naming a service set may do (forge 21h):
// any set --services takes; only a set running the config or secrets
// service reads configuration secrets in Vault. Its NATS user may still
// do everything: every process opens the live core's streams until
// projections, followers and runners start only in the groups that need
// them.
func unitSet(set string) (issuer.Set, bool) {
	names, err := services.ParseSet(set, serviceGroups(), knownServices())
	if err != nil {
		return issuer.Set{}, false
	}
	pol := issuer.ServerPolicy
	if names == nil || names["config"] || names["secrets"] {
		pol += issuer.ConfigPolicy
	}
	return issuer.Set{Permissions: natsauth.Everything, Policy: pol}, true
}

// publicURL is --public-url, else $FOUNDATION_PUBLIC_URL (forge 26a-1).
func publicURL() string {
	if servePublicURL != "" {
		return servePublicURL
	}
	return os.Getenv("FOUNDATION_PUBLIC_URL")
}
