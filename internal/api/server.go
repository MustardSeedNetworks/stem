// SPDX-License-Identifier: BUSL-1.1

// Package api provides the unified HTTP server for Stem's web UI.
//
// # Architecture Overview
//
// This is the single web server for Stem, serving both the embedded React
// frontend and the REST API. There are no separate web servers for reflector
// or testmaster modes - all functionality is consolidated here.
//
// The server supports two operating modes:
//   - "reflector" - Packet reflection mode (Tier 1 license)
//   - "test_master" - Test execution mode (Tier 2 license)
//
// Mode is selected via the API (/api/v1/mode) and determines which features
// are active. Both modes share the same server instance and API surface.
//
// # API Endpoints (v1)
//
// All API endpoints are versioned under /api/v1/.
// API responses include the X-API-Version header.
//
// Kubernetes Health Probes (not versioned):
//   - GET /health/live      - Liveness probe (returns 200 if server is running)
//   - GET /health/ready     - Readiness probe (returns 200 if ready to accept traffic)
//
// Mode Management:
//   - GET  /api/v1/mode        - Get current operating mode
//   - POST /api/v1/mode        - Set operating mode (reflector/test_master)
//
// Interface Management:
//   - GET  /api/v1/interfaces  - List available network interfaces
//   - GET  /api/v1/settings    - Get current settings (interface, mode)
//   - POST /api/v1/settings    - Update settings (validates interface exists)
//
// Automatic Updates (ADR-0012):
//   - GET  /api/v1/update - Update mode, newest release, last attempt, rollback point
//   - PUT  /api/v1/update/settings - Set the update mode: off, check, or automatic
//   - POST /api/v1/update/check - Look for a newer release now
//   - GET  /api/v1/update/changelog - Release notes of the newer release found
//   - GET  /api/v1/update/undone/log - What a release whose update was undone logged last (never an API token)
//   - POST /api/v1/update/install - Install the newest release (password step-up)
//   - POST /api/v1/update/rollback - Restore the release and state from before the last update (password step-up)
//
// Reflector Mode:
//   - GET  /api/v1/reflector/config - Get reflector configuration
//   - POST /api/v1/reflector/config - Update reflector configuration
//   - GET  /api/v1/reflector/stats  - Get reflector statistics
//
// Test Execution:
//   - POST /api/v1/test/start  - Start a test (requires test_type parameter)
//   - POST /api/v1/test/stop   - Stop running test
//   - GET  /api/v1/test/status - Get test execution status
//
// Module Information:
//   - GET /api/v1/modules      - List all test modules
//   - GET /api/v1/modules/{n}  - Get specific module details
//
// License Management:
//   - GET  /api/v1/license     - Get license status
//   - POST /api/v1/license/activate - Activate a license key
//
// # Security
//
// CORS is restricted to localhost origins only (127.0.0.1, localhost, ::1).
// HTTP timeouts are configured to prevent slowloris and similar attacks.
// Interface names are validated before acceptance.
//
// # Static Files
//
// The React frontend is embedded via go:embed and served from the root path.
// If the embedded UI is not built, a simple HTML fallback is served.
package api

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/fleet"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	"github.com/MustardSeedNetworks/roots/pkg/passkey"
	"github.com/MustardSeedNetworks/roots/pkg/password"
	fndratelimit "github.com/MustardSeedNetworks/roots/pkg/ratelimit"
	"github.com/MustardSeedNetworks/roots/pkg/recovery"
	"github.com/MustardSeedNetworks/roots/pkg/reexec"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/session"
	"github.com/MustardSeedNetworks/roots/pkg/setupcode"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/api/ratelimit"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/reflector"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
	"github.com/MustardSeedNetworks/stem/internal/version"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// HTTP server timeout constants.
const (
	HTTPReadHeaderTimeout = 10 * time.Second
	HTTPReadTimeout       = 30 * time.Second
	HTTPWriteTimeout      = 30 * time.Second
	HTTPIdleTimeout       = 120 * time.Second
)

// APIVersion is the current API version.
const APIVersion = "v1"

// APIVersionHeader is the header name for the API version.
const APIVersionHeader = "X-Api-Version"

const (
	maxRequestBodySize = 1024 * 1024 // 1 MB max request body
	shutdownTimeout    = 30 * time.Second
)

//go:embed ui/*
var staticFiles embed.FS

// Server represents the web server.
type Server struct {
	ui              fs.FS        // The pages; nil when they are not built in.
	handler         http.Handler // every route through the Registrar, inside the global headers (setupRoutes)
	serving         *httpserver.Serving
	stats           *Stats
	statsMu         sync.RWMutex
	testRunMu       sync.Mutex
	reflectorMu     sync.Mutex
	testStatus      string
	testRunID       uint64
	endRun          context.CancelFunc // Stops the plan in progress wherever it is; guarded by statsMu
	currentTest     string
	currentRunID    string    // ID naming the run in flight, for runs with no plan (#1193)
	runOrigin       runOrigin // What the run in flight is recorded with; guarded by statsMu
	runStartedAt    time.Time // When the run in flight began; the daemon's own clock (#1333)
	testResult      *TestResultResponse
	stateUnreadable bool       // reflector.json could not be loaded at start; guarded by statsMu
	testError       runFailure // classified cause of the failed run, reported on /api/v1/stats
	runPlan         *runPlan
	startTime       time.Time
	selectedIface   string
	interfaces      ifapproval.Store // interfaces an administrator approved (D-STEM-95)
	mode            string           // "reflector" or "test_master"
	reflectorConfig ReflectorConfig
	// bootMode is the role an operator chose and the daemon starts in, empty
	// until one has.
	bootMode          string
	reflectorExec     *reflector.Executor // Active reflector executor (nil when not in reflector mode)
	reflectorRelease  func()              // Releases the running reflector's run-lock hold; nil when none is held
	reflectorRun      ReflectorConfig     // What the running reflector started with
	licenseManager    *license.Manager
	authManager       *auth.Manager
	currentModule     string
	authLimiter       *ratelimit.RateLimiter              // Rate limiter for auth endpoints (5/min)
	refreshLimiter    *ratelimit.RateLimiter              // Rate limiter for session renewal (30/min)
	auditor           *logging.Auditor                    // Owns the failed-login tracker and its cleanup loop
	apiLimiter        *ratelimit.RateLimiter              // Rate limiter for standard API endpoints (100/min)
	listenConfig      httpserver.Config                   // the one HTTPS listener: port fallback, TLS, same-port redirect
	sessions          *session.Manager                    // browser sessions, the pending second-factor step and the CLI credential
	publicOrigin      string                              // STEM_PUBLIC_ORIGIN; empty means https://localhost:<port>
	corsAllowPrivate  bool                                // STEM_CORS_ALLOW_PRIVATE: reflect RFC1918 cross-origins (default off)
	trustedProxies    fndratelimit.TrustedProxies         // STEM_TRUSTED_PROXIES: hops whose X-Forwarded-For may key security counters (default none)
	csrfManager       *csrf.Manager                       // per-session CSRF tokens, enforced per route by the Registrar
	passkeys          *passkey.Service                    // nil when the WebAuthn origin is not a valid relying party
	passkeyCeremonies *passkey.Store                      // pending passkey ceremonies, each bound to its browser
	pairings          *pairing.Store                      // Both halves of pairing with a reflector, under <dataDir>/session (ADR-0017)
	unreadablePairing sync.Map                            // IDs of the devices whose pairing was logged as unreadable
	devicePairingMu   sync.Mutex                          // held while a device is paired or removed, so no pairing outlives its device
	refSessions       *refsession.Host                    // This reflector's paired session listener
	sessionAddr       string                              // where the session port listens, for tests; empty for every address on sessionPort
	setupCodes        *setupcode.Manager                  // one-time first-run setup code under <dataDir>/setup
	recovery          *recovery.Manager                   // password recovery trigger and token under <dataDir>/recovery
	passkeyGrants     *recovery.Grants                    // passkey recovery proofs, each spendable once from its browser
	hashPassword      func(string) (string, error)        // password.Hash; a field so tests can count hashes
	fleet             *fleet.Directory                    // Sibling-product discovery behind the header switcher
	dataDir           string                              // Application data directory
	instanceLock      *instance.Lock                      // Single-instance lock on dataDir, held from NewServer to Shutdown (#1336)
	runGuard          *update.RunGuard                    // Run lock on dataDir, held while a run is active so `stem update` waits (ADR-0012)
	runHoldsMu        sync.Mutex                          // Guards runHolds and runsFreeSince
	campaign          string                              // The campaign that holds the runs, "" for none (holdRuns); statsMu guards it
	runWaiters        []chan<- runstore.Record            // Who waits for the run in progress to end (awaitRun); statsMu guards it
	lastRun           runstore.Record                     // The run that ended last, also one the history does not keep; statsMu guards it
	runHolds          int                                 // Holds on runGuard taken by holdRunLock; 0 means no run is active
	runsFreeSince     time.Time                           // When the last hold was released, or Stem started
	updateMu          sync.Mutex                          // Serializes writes of the update opt-in and install request, which share temp files
	noticed           noticedRequest                      // The waiting update request, since when Stem has seen it; updateMu guards it
	updates           *update.Checker                     // Looks for a newer release while checking is on (ADR-0012)
	pauser            reflectorPauser                     // Pauses an idle reflector for a pending install; its worker's alone
	reflectorHooks    reflectorHooks                      // Test stand-ins for the dataplane reflector; zero in production
	startUpdate       func(context.Context) error         // Starts the updater on a saved request, where nothing watches the file
	linkSpeeds        *linkspeed.Store                    // the speeds the operator entered
	vlanTags          *vlantags.Keeper                    // turns the cards' VLAN tag stripping off while XDP answers frames
	stateTrust        securedir.Options                   // Who may own dataDir, for the files the daemon keeps there privately
	changelogMu       sync.Mutex                          // Serializes changelog fetches, so one target is fetched once
	changelog         UpdateChangelog                     // The last fetched changelog, kept per target (handleUpdateChangelog)
	publishedURL      atomic.Pointer[string]              // base URL this daemon published for the local CLI (#1166), nil when none
	runInstanceID     string                              // per-daemon segment of every run ID (#1166)
	listener          atomic.Pointer[httpserver.Listener] // the bound HTTPS listener, nil until RunContext binds; serves (and fingerprints) the certificate in force now
	publishedPin      atomic.Pointer[string]              // fingerprint in the descriptor last published, so a reloaded certificate is republished
	restartRequests   chan struct{}                       // an administrator's restart (handleServiceRestart), taken by RunContext
	runs              *runstore.Store                     // Ended runs, kept on disk
	reports           reportMaker                         // Makes run reports and holds the key that signs them
	runWrites         sync.WaitGroup                      // Writes to runs still going to disk; Shutdown waits for them
	apiTokens         *apitoken.Store                     // API tokens, kept as hashes
	devices           *device.Store                       // The reflectors an operator saved
	probeTimeout      time.Duration                       // Ends a probe that hangs; a field so tests need not wait for it
	campaigns         *campaign.Store                     // Campaigns, kept on disk
	// unattendedMu is shared while an API token or a campaign is made, and held
	// alone while a new password ends them all. A password change already holds the
	// credential store when it takes it, so nothing under the shared lock may read
	// or write that store.
	unattendedMu   sync.RWMutex
	campaignMu     sync.Mutex                     // Held while a scheduled campaign is started, cancelled or deleted
	activeCampaign atomic.Pointer[activeCampaign] // The campaign in progress, nil when there is none
	background     *BackgroundComponents          // Run-scoped long-lived goroutines (connection refresher, campaign scheduler); ordered Start/Stop (background.go)

	// checkReflector asks a paired reflector how it is, over iface.
	checkReflector func(ctx context.Context, iface string, code pairing.Code) (refsession.State, error)
	// dialFrom makes a paired reflector's connections leave by the port that the test
	// frames leave by: at the same address on another port there may be another machine.
	dialFrom func(iface, reflector string) (*net.Dialer, error)
	// vlanInterface is a port's interface on a VLAN.
	vlanInterface func(port string, id uint16) (vlanInterface, error)
	// reflectorSession opens a session with the paired reflector.
	reflectorSession func(
		ctx context.Context, target runDevice, testType string, cfg *modtypes.TestConfig,
	) (pairedSession, error)

	// executorResolver maps a module name to a factory producing a
	// testExecutor. If nil, defaultExecutorFactory is used. Tests inject
	// an override here to swap in a mock executor without touching the
	// real cgo dataplane.
	executorResolver func(moduleName string) (executorFactory, bool)

	// dataplaneAvailability reports whether this binary carries the
	// packet dataplane. If nil, [defaultDataplaneAvailability] is used.
	// Tests set it via [Server.UseDataplaneAvailabilityForTest]: the
	// main CI job builds with CGO_ENABLED=0, so availability is a test
	// input, not a property of the host running the tests.
	dataplaneAvailability func() (available bool, reason string)

	// readLink says what an interface's link carries. If nil, the system is asked;
	// tests set it.
	readLink func(iface string) linkspeed.Link
	// lastLinks has what each interface's link was when it was last seen up.
	lastLinks sync.Map
}

var (
	errMissingAuthToken  = errors.New("missing authorization token")
	errInvalidAuthHeader = errors.New("invalid authorization header")
)

// serveFallbackUIPage handles "/" when the embedded UI sub-FS failed to
// load. Hoisted out of the registration site to keep that block flat.
func serveFallbackUIPage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	_, _ = w.Write([]byte(`<!DOCTYPE html>
<html>
<head><title>Stem</title></head>
<body>
<h1>Stem</h1>
<p>WebUI not built. Run 'cd ui && npm install && npm run build' first.</p>
<p>API available under <code>/api/v1/</code></p>
</body>
</html>`))
}

// ListenAddr is where the daemon's one HTTPS listener binds.
type ListenAddr struct {
	// Host is the address to bind; empty binds every address.
	Host string
	Port int
	// Explicit marks Port as the operator's choice: a busy port is then
	// refused instead of walked past to a neighbour (httpserver.BindExact).
	Explicit bool
}

// NewServer builds a Server that will listen on listen: it loads the license manager,
// auto-selects a network interface, and resolves the administrator
// credential (see newAuthManager). It takes the single-instance lock on the
// data directory first, and returns an error when another daemon holds it or
// the credential store is damaged. The returned Server holds the lock until
// Shutdown and has not started listening yet; call Run to bind the TLS
// listener and serve. interfaces is where it reads and records the
// administrator's interface approvals: ifapproval.Installed for the service,
// ifapproval.Own for a daemon run with --interface-policy-file.
func NewServer(listen ListenAddr, interfaces ifapproval.Store) (*Server, error) {
	dataDir, err := daemonconn.DataDir()
	if err != nil {
		return nil, fmt.Errorf("find the data directory: %w", err)
	}
	// One daemon per data directory (#1336), and the lock comes before
	// anything under it is touched: the port is not the guard, since the
	// +1..+9 fallback lets a second `stem web` bind a neighbour, and opening
	// the setup-code directory removes a code file a live daemon left there.
	lock, err := instance.Acquire(dataDir)
	if err != nil {
		return nil, err
	}
	s, err := newLockedServer(listen, dataDir)
	if err != nil {
		_ = lock.Release()
		return nil, err
	}
	s.instanceLock = lock
	s.interfaces = interfaces
	return s, nil
}

// newLockedServer builds the Server once the instance lock on dataDir is held. An
// updater that is about to replace the data makes CheckState refuse and then looks for
// a holder of the lock, so a daemon that asked without it could still open them.
func newLockedServer(listen ListenAddr, dataDir string) (*Server, error) {
	// Before anything under the data directory is opened or created: an update
	// that was cut off can leave it with entries missing, which would read as a
	// new install.
	if err := update.CheckState(updatepolicy.Product(), dataDir); err != nil {
		return nil, err
	}

	// Initialize license manager. A state Stem cannot use is reported once
	// here rather than on every gated request; the entitlement consequence is
	// hasFeature's, which grants only the Free features without a manager.
	licMgr, err := loadLicense()
	if err != nil {
		logging.Error("license manager unavailable; entitlements limited to Free",
			"event", "license.unusable", "error", err)
	} else if licStatus := licMgr.LoadStatus(); !licStatus.Usable() {
		logging.Error("license file unusable; entitlements limited to Free",
			"event", "license.unusable", "status", licStatus.String(),
			"path", license.DefaultLicensePath(), "error", licMgr.LoadError())
	}

	// Auto-select best interface if available.
	var defaultIface string
	best, ifaceErr := netif.GetBestInterface()
	if ifaceErr == nil {
		defaultIface = best.Name
		logging.Info("Auto-selected network interface", "interface", best.Name, "score", best.Score)
	} else {
		logging.Warn("No suitable interface found for auto-selection", "error", ifaceErr)
	}

	trustedProxies, err := trustedProxiesFromEnv()
	if err != nil {
		return nil, err
	}
	publicOrigin, err := publicOriginFromEnv()
	if err != nil {
		return nil, err
	}

	return buildServer(listen, dataDir, licMgr, defaultIface, trustedProxies, publicOrigin)
}

// credentials is the administrator account and its one-time-code flows.
type credentials struct {
	manager    *auth.Manager
	setupCodes *setupcode.Manager
	recovery   *recovery.Manager
	trust      securedir.Options
}

// openCredentials opens the credential store and the setup-code and recovery
// directories under dataDir, each its own private directory (auth.Paths).
func openCredentials(dataDir string) (credentials, error) {
	paths, err := auth.PathsFor(dataDir)
	if err != nil {
		return credentials{}, err
	}
	trust, err := auth.Trust(dataDir)
	if err != nil {
		return credentials{}, err
	}
	store, err := auth.OpenStore(paths, trust)
	if err != nil {
		return credentials{}, fmt.Errorf("authentication setup failed: %w", err)
	}
	manager, err := newAuthManager(paths, store)
	if err != nil {
		return credentials{}, fmt.Errorf("authentication setup failed: %w", err)
	}
	recoveryMgr, err := recovery.New(paths.Recovery, recovery.DefaultTTL, recovery.Options{Trust: trust})
	if err != nil {
		return credentials{}, fmt.Errorf("prepare the recovery directory: %w", err)
	}
	setupCodes, err := setupcode.New(paths.Setup, setupcode.DefaultTTL,
		setupcode.Options{Trust: trust, FileName: ""})
	if err != nil {
		return credentials{}, err
	}
	return credentials{manager: manager, setupCodes: setupCodes, recovery: recoveryMgr, trust: trust}, nil
}

// buildServer builds the Server from what newLockedServer has read.
func buildServer(
	listen ListenAddr,
	dataDir string,
	licMgr *license.Manager,
	defaultIface string,
	trustedProxies fndratelimit.TrustedProxies,
	publicOrigin string,
) (*Server, error) {
	creds, err := openCredentials(dataDir)
	if err != nil {
		return nil, err
	}

	// HTTPS is required, unconditionally. Auth cookies hardcode Secure=true
	// and browsers refuse them over plain HTTP. The one listener answers a
	// plaintext request with a 308 to https on the same port and serves it
	// nothing else (httpserver.Listen).

	s := &Server{
		ui:            embeddedUI(),
		publicOrigin:  publicOrigin,
		passkeyGrants: recovery.NewGrants(),
		probeTimeout:  probeTimeout,
		vlanTags:      vlantags.New(dataDir, creds.trust),
	}
	s.statsMu = sync.RWMutex{}
	s.stats = &Stats{
		PacketsReceived: 0,
		PacketsSent:     0,
		BytesReceived:   0,
		BytesSent:       0,
		CurrentPPS:      0,
		CurrentMbps:     0,
		Uptime:          0,
		TestStatus:      "",
		CurrentTest:     nil,
	}
	s.testStatus = statusIdle
	s.testError = runFailure{}
	s.currentTest = ""
	s.currentRunID = ""
	s.testResult = nil
	s.startTime = time.Now()
	s.restartRequests = make(chan struct{}, 1)
	s.selectedIface = defaultIface
	s.mode = modeTestMaster
	s.reflectorConfig = ReflectorConfig{
		Profile:         DefaultProfile,
		SignatureFilter: nil,
		OUIFilter:       DefaultOUIFilter,
		PortFilter:      DefaultPortFilter,
	}
	s.licenseManager = licMgr
	s.authManager = creds.manager
	s.currentModule = ""
	s.trustedProxies = trustedProxies
	s.authLimiter = ratelimit.NewAuthRateLimiter(trustedProxies)
	s.refreshLimiter = ratelimit.NewRefreshRateLimiter(trustedProxies)
	s.auditor = logging.NewAuditor(trustedProxies)
	s.apiLimiter = ratelimit.NewAPIRateLimiter(trustedProxies)
	s.initTransport(listen, dataDir)
	s.fleet, err = fleet.NewDirectory(fleet.Stem)
	if err != nil {
		return nil, err
	}
	s.csrfManager = csrf.NewManager()
	s.sessions, err = newSessions(creds.manager, s.csrfManager)
	if err != nil {
		s.csrfManager.Stop()
		return nil, err
	}
	s.initPasskeys(listen.Port)
	s.dataDir = dataDir
	s.vlanTags.Restore()
	if err = s.initUpdates(creds); err != nil {
		s.csrfManager.Stop()
		return nil, err
	}
	s.setupCodes = creds.setupCodes
	s.recovery = creds.recovery
	s.hashPassword = password.Hash

	if stateErr := s.initStateFromDataDir(); stateErr != nil {
		return nil, stateErr
	}
	if s.needsInitialSetup() {
		// Without the file setup cannot complete, but the rest of the daemon
		// runs, and setup/status tries again.
		_, _ = s.setupCode()
	}
	if err = s.setupRoutes(); err != nil {
		return nil, err
	}
	return s, nil
}

// corsAllowPrivateEnabled reports whether the operator opted into admitting
// loopback and private-network origins via STEM_CORS_ALLOW_PRIVATE. Off by
// default: pairing Allow-Credentials with an arbitrary LAN or local page is a
// cross-origin CSRF-bypass vector, so cross-origin access is opt-in.
func corsAllowPrivateEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("STEM_CORS_ALLOW_PRIVATE"))) {
	case "1", "true", "yes", "on":
		logging.Warn("CORS: STEM_CORS_ALLOW_PRIVATE enabled — admitting loopback and " +
			"private-network origins with credentials; any local or LAN page may make " +
			"credentialed cross-origin requests")
		return true
	default:
		return false
	}
}

// contentSecurityPolicy admits only the daemon's own origin; the UI has no
// inline script or style.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// setupRoutes registers every route on one Registrar and wraps it in the
// headers every response carries.
func (s *Server) setupRoutes() error {
	reg := s.newRegistrar()
	reg.RegisterAll(withScopes(s.routes(reg)))
	h, err := s.wrapTransport(reg.Handler())
	if err != nil {
		return err
	}
	s.handler = h
	return nil
}

// wrapTransport puts stem's browser policy around next: the hardening headers,
// the cross-origin gate (private-network pages only when the operator opted
// in) and the API version header.
func (s *Server) wrapTransport(next http.Handler) (http.Handler, error) {
	headers, err := route.SecurityHeaders(contentSecurityPolicy)
	if err != nil {
		return nil, err
	}
	cors, err := route.CORS{
		Private: s.corsAllowPrivate,
		Headers: []string{StepUpHeader},
		Expose:  []string{APIVersionHeader, csrf.HeaderName},
	}.Middleware(apierr.ErrorFunc(logging.Get()))
	if err != nil {
		return nil, err
	}
	return headers(cors(apiVersionMiddleware(next))), nil
}

// spaFallbackHandler returns an HTTP handler that serves static files from
// the embedded FS, falling back to index.html for unknown paths so client-
// side routes survive a refresh.
func spaFallbackHandler(staticFS fs.FS) http.HandlerFunc {
	fileServer := http.FileServer(http.FS(staticFS))
	return func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(r.URL.Path, "/")
		if cleanPath != "" {
			if _, statErr := fs.Stat(staticFS, cleanPath); statErr == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		indexBytes, readErr := fs.ReadFile(staticFS, "index.html")
		if readErr != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(indexBytes)
	}
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if value, present := presentedAPIToken(r); present {
			s.admitAPIToken(w, r, value, next)
			return
		}
		authErr := s.requireAuth(r)
		if authErr != nil {
			// Audit log the authentication failure.
			s.auditAuthFailure(r, authErr)
			writeError(w, r, mapAuthError(authErr))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(r *http.Request) error {
	_, err := s.extractClaims(r)
	return err
}

// extractClaims verifies the request's session: the access-token cookie
// first, then a bearer header (the local CLI credential, or an API client
// holding an access token). The local CLI credential is a bearer only; a copy
// in the cookie is refused. A request with an API token has no session here,
// whatever cookies came with it.
func (s *Server) extractClaims(r *http.Request) (session.Claims, error) {
	if _, present := presentedAPIToken(r); present {
		return session.Claims{}, errTokenIsNoSession
	}
	claims, err := s.sessions.AuthenticateRequest(r)
	switch {
	case errors.Is(err, session.ErrNoToken):
		return session.Claims{}, errMissingAuthToken
	case err != nil:
		return session.Claims{}, fmt.Errorf("validate token: %w", err)
	}
	return claims, nil
}

func extractBearerToken(header string) (string, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", errMissingAuthToken
	}
	parts := strings.Fields(header)
	if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
		return "", errInvalidAuthHeader
	}
	return parts[1], nil
}

// auditAuthFailure logs authentication failures with appropriate event types.
func (s *Server) auditAuthFailure(r *http.Request, err error) {
	logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
	switch {
	case errors.Is(err, session.ErrInvalidToken):
		logging.AuditTokenInvalid(r.Context(), r, err.Error())
	case errors.Is(err, errMissingAuthToken):
		logging.AuditTokenInvalid(r.Context(), r, "missing authorization token")
	case errors.Is(err, errInvalidAuthHeader):
		logging.AuditTokenInvalid(r.Context(), r, "invalid authorization header format")
	default:
		logging.AuditTokenInvalid(r.Context(), r, err.Error())
	}
}

// apiVersionMiddleware adds the API version header to all API responses.
func apiVersionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Add API version header to all API responses.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set(APIVersionHeader, APIVersion)
		}
		next.ServeHTTP(w, r)
	})
}

// Run starts the web server with graceful shutdown support.
// Listens for SIGTERM and SIGINT signals to initiate shutdown.
func (s *Server) Run() error {
	return s.RunContext(context.Background())
}

// RunContext is Run with a second way to stop: cancelling ctx shuts the server
// down exactly as a signal does. The Windows service uses it, because the
// service control manager stops a service by calling its handler, not by
// sending a signal.
//
// The listener is roots': a busy canonical port (8444) falls back to
// port+1..+9 instead of refusing to start (see #69), and a plaintext request
// on it is answered with a 308 to https.
func (s *Server) RunContext(parent context.Context) error {
	// NewServer took the instance lock; a server already shut down has
	// handed it back and cannot run again.
	lock := s.instanceLock
	if lock == nil {
		return instance.ErrReleased
	}

	// Bind first so the actual bound port is known before we announce it.
	ln, listenErr := httpserver.Listen(context.Background(), s.listenConfig)
	if listenErr != nil {
		return fmt.Errorf("start HTTPS listener: %w", listenErr)
	}
	tcpAddr, isTCP := ln.Addr().(*net.TCPAddr)
	if !isTCP {
		_ = ln.Close()
		return fmt.Errorf("HTTPS listener bound a non-TCP address %s", ln.Addr())
	}
	s.listener.Store(ln)
	actualPort := tcpAddr.Port
	addr := tcpAddr.String()
	// The descriptor and the log name an address a local client can reach:
	// localhost when every address is bound, otherwise the one that was.
	urlHost := "localhost"
	if !tcpAddr.IP.IsUnspecified() {
		urlHost = tcpAddr.IP.String()
	}
	baseURL := "https://" + net.JoinHostPort(urlHost, strconv.Itoa(actualPort))
	// Fallback may have bound a neighbour of the requested port, and a
	// passkey is scoped to the exact origin the browser shows.
	s.initPasskeys(actualPort)

	// Record the address in the lock so the next `stem web` can name where the
	// holder actually ended up rather than where it was asked to go, and an
	// update asks the new release there, for the certificate it serves.
	if publishErr := lock.Publish(tcpAddr.AddrPort(), ln.Fingerprint()); publishErr != nil {
		logging.Warn("could not record the listen address in the instance lock",
			"error", publishErr.Error())
	}

	logging.Info("Starting Stem web server",
		"address", baseURL,
		"version", version.GetVersion(),
	)

	// Set up signal handling for graceful shutdown.
	ctx, stop := signal.NotifyContext(parent, syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// The local CLI is a client of this daemon (#1166); publish how to
	// reach it before the listener accepts, and withdraw it in Shutdown.
	// This is after the bind so the URL names the port actually bound
	// rather than the one that was asked for.
	if connErr := s.publishConnection(baseURL); connErr != nil {
		return fmt.Errorf("publish daemon descriptor: %w", connErr)
	}

	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	defer signal.Stop(hangup)
	go s.reloadCertificateOnHangup(ctx, ln, hangup)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           s.handler,
		ReadHeaderTimeout: HTTPReadHeaderTimeout,
		ReadTimeout:       HTTPReadTimeout,
		WriteTimeout:      HTTPWriteTimeout,
		IdleTimeout:       HTTPIdleTimeout,
	}

	logging.Info("Starting HTTPS server", "addr", addr, "cert_file", s.activeCertPath())

	serving, startErr := httpserver.Start(httpServer, ln)
	if startErr != nil {
		s.withdrawConnection()
		return fmt.Errorf("start serving: %w", startErr)
	}
	s.serving = serving
	s.startWork(ctx)

	// Wait for shutdown signal or server error.
	select {
	case err := <-s.serving.Err():
		if err != nil {
			return fmt.Errorf("server failed: %w", err)
		}
		return nil
	case <-ctx.Done():
		logging.Info("Shutdown signal received, initiating graceful shutdown...")
		return s.Shutdown()
	case <-s.restartRequests:
		logging.Info("Restarting: shutting down gracefully, then starting again", "event", "service.restarting")
		if err := s.Shutdown(); err != nil {
			return err
		}
		return reexec.ErrRestart
	}
}

// startWork starts everything that works without a request: the background
// goroutines (#296), the session port of a pairing, the update check and the
// reflector. All of them save things, so it runs only once the server serves. Until
// then an updater may take the data for data that nobody has worked with, and put the
// older data back without a copy. ctx is the server's, so that they end with it;
// Shutdown also stops the background goroutines and waits for them.
func (s *Server) startWork(ctx context.Context) {
	s.background = newBackgroundComponents(s)
	s.background.Start(ctx)
	s.resumePairing(ctx)
	go s.updates.Run(ctx)
	s.startReflectorAtBoot(ctx)
}

// Shutdown gracefully shuts down the server.
// Stops running tests and drains HTTP connections.
func (s *Server) Shutdown() error {
	// Create shutdown context with timeout.
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	// Stop Run-scoped background goroutines first and wait for them to exit,
	// so none of them touches the reflector executor or starts a test while
	// both are torn down below. No-op when Run was never called.
	if s.background != nil {
		s.background.Stop()
	}

	// End a campaign before its test is stopped: it would start the next device.
	// The scheduler, which could start another, has just been stopped.
	s.endCampaign(ctx, "", errCampaignShutdown)

	// Withdraw the local CLI credential before anything else: a descriptor
	// that outlives the daemon points a CLI at whatever binds the port next.
	s.withdrawConnection()

	// Hand the data directory back after the descriptor is gone, so the next
	// daemon never finds the lock free and a stale credential still present.
	if s.instanceLock != nil {
		if err := s.instanceLock.Release(); err != nil {
			logging.Warn("failed to release the instance lock", "error", err.Error())
		}
		s.instanceLock = nil
	}

	// Stop the failed-login tracker cleanup goroutine.
	if s.auditor != nil {
		s.auditor.Stop()
	}

	// Stop CSRF manager cleanup goroutine.
	if s.csrfManager != nil {
		s.csrfManager.Stop()
	}

	if s.refSessions != nil {
		s.refSessions.Close()
	}

	// Stop any running reflector.
	if s.reflectorExec != nil {
		logging.Info("Stopping reflector...")
		s.reflectorExec.Stop()
	}
	s.statsMu.Lock()
	s.takeReflectorReleaseLocked()()
	s.statsMu.Unlock()

	// Stop any running test by updating status.
	s.statsMu.Lock()
	if s.testStatus == statusRunning {
		s.markStoppedLocked()
		logging.Info("Stopped running test due to shutdown")
	}
	s.statsMu.Unlock()
	s.runWrites.Wait()

	// Shutdown HTTP server with timeout for draining connections.
	if s.serving != nil {
		logging.Info("Shutting down HTTP server...")
		shutdownErr := s.serving.Drain(ctx)
		if shutdownErr != nil {
			logging.Error("HTTP server shutdown error", "error", shutdownErr)
			return fmt.Errorf("shutdown failed: %w", shutdownErr)
		}
	}

	logging.Info("Server shutdown complete")
	return nil
}

// UpdateStats updates the runtime statistics (called by test runner).
func (s *Server) UpdateStats(packetsRx, packetsTx, bytesRx, bytesTx uint64, pps, mbps float64) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	s.stats.PacketsReceived = packetsRx
	s.stats.PacketsSent = packetsTx
	s.stats.BytesReceived = bytesRx
	s.stats.BytesSent = bytesTx
	s.stats.CurrentPPS = pps
	s.stats.CurrentMbps = mbps
}

// ServeHTTP implements [http.Handler] with the exact handler Run serves, so
// tests exercise the production composition.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}
