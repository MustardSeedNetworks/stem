// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"io/fs"
	"net/http"
	"slices"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/fleet"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"

	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// routes is the capability registry: every route stem serves and its policy.
// The Registrar composes each one in the canonical order, so a route cannot
// ship without the policy declared here, and the manifest (/__capabilities)
// and docs/openapi.yaml are generated from it. CSRF is declared on every route
// that takes a state-changing method, except the pre-session sign-in steps,
// which cannot carry a token; a request with no session passes CSRF and meets
// Auth instead.
//
// Scope says what an API token may use. A route without one refuses tokens
// (withScopes): opening a route to them is a decision, made here.
func (s *Server) routes(reg *route.Registrar) []route.Route {
	get := []string{http.MethodGet}
	return slices.Concat(
		[]route.Route{
			// Infrastructure: unversioned deployment and audit introspection.
			{Path: "/__version", Handler: s.buildVersionHandler().ServeHTTP, Methods: get, Scope: ScopePublic},
			{Path: "/health/live", Handler: s.handleHealthLive, Methods: get, Scope: ScopePublic},
			{Path: "/health/ready", Handler: s.handleHealthReady, Methods: get, Scope: ScopePublic},
			{Path: "/__capabilities", Handler: reg.ServeManifest, Methods: get, Scope: ScopePublic},
		},
		s.apiRoutes(),
		s.measurementRoutes(),
		s.runRoutes(),
		s.deviceRoutes(),
		s.campaignRoutes(),
		s.tokenRoutes(),
		s.pairingRoutes(),
		s.updateRoutes(),
		s.maintenanceRoutes(),
		s.authRoutes(),
		s.firstRunRoutes(),
		[]route.Route{
			// The embedded UI, falling back to index.html so client-side
			// routes survive a refresh. Hidden: a catch-all is not an API
			// operation.
			{Path: "/", Handler: s.uiHandler(), Hidden: true},
			// An address without a route is not a page: a script or a
			// monitor with a typo must not be told 200.
			{Path: "/api/", Handler: handleUnknownAddress, Scope: ScopePublic, Hidden: true},
			{Path: "/health/", Handler: handleUnknownAddress, Scope: ScopePublic, Hidden: true},
		},
	)
}

// measurementRoutes start, stop and read tests and the reflector.
func (s *Server) measurementRoutes() []route.Route {
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	return []route.Route{
		// Test execution.
		{
			Path:    "/api/v1/test/start",
			Handler: s.handleTestStart,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
			Scope:   ScopeRun,
		},
		{
			Path:    "/api/v1/test/stop",
			Handler: s.handleTestStop,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
			Scope:   ScopeRun,
		},
		{
			Path:    "/api/v1/test/result",
			Handler: s.handleTestResult,
			Methods: get,
			Auth:    true,
			Limiter: limitAPI,
			Scope:   ScopeRead,
		},
		// Reflector — reconfigures/inspects the dataplane, requires auth (#398).
		{
			Path:    "/api/v1/reflector/config",
			Handler: s.handleReflectorConfig,
			Methods: []string{http.MethodGet, http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/reflector/autostart",
			Handler: s.handleReflectorAutostart,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/reflector/stats",
			Handler: s.handleReflectorStats,
			Methods: get,
			Auth:    true,
			Limiter: limitAPI,
			Scope:   ScopeRead,
		},
	}
}

// pairingRoutes are both halves of pairing with a reflector (ADR-0017).
func (s *Server) pairingRoutes() []route.Route {
	return []route.Route{
		// Making a code opens a port, so the handler asks a
		// browser session for the password again (requireStepUp). Neither route has a
		// Scope: no token may pair, or choose the reflector.
		{
			Path:    "/api/v1/reflector/pairing",
			Handler: s.handleReflectorPairing,
			Methods: []string{http.MethodGet, http.MethodPost, http.MethodDelete},
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/devices/{id}/pairing",
			Handler: s.handleDevicePairing,
			Methods: []string{http.MethodPut, http.MethodDelete},
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
	}
}

// apiRoutes are the other product routes: status, settings, licensing and the
// module catalogue.
func (s *Server) apiRoutes() []route.Route {
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	getPost := []string{http.MethodGet, http.MethodPost}
	return []route.Route{
		// Health & status.
		{Path: "/api/v1/health", Handler: s.handleHealth, Methods: get, Scope: ScopePublic},
		// Trust this certificate: public, like /__version, because the warning
		// it clears comes before sign-in.
		{
			Path:    "/api/v1/certificate",
			Handler: s.handleCertificateDownload,
			Methods: get,
			Limiter: limitAPI,
			Scope:   ScopePublic,
		},
		// Telemetry (#340).
		{Path: "/api/v1/stats", Handler: s.handleStats, Methods: get, Auth: true, Limiter: limitAPI, Scope: ScopeRead},
		// Platform capabilities — UI calls this pre-login to gate CGO-less builds.
		{Path: "/api/v1/capabilities", Handler: s.handleCapabilities, Methods: get, Scope: ScopePublic},
		// Host readiness (ADR-0014): what about the host limits latency.
		{Path: "/api/v1/host/readiness", Handler: s.handleHostReadiness, Methods: get, Auth: true, Limiter: limitAPI},
		// Interfaces — discloses the host NIC inventory (#340).
		{
			Path:    "/api/v1/interfaces",
			Handler: s.handleInterfaces,
			Methods: get,
			Auth:    true,
			Limiter: limitAPI,
			Scope:   ScopeRead,
		},
		// Interface approval (D-STEM-95, ADR-0013): lets Stem send test
		// traffic on a host interface, so a browser session confirms it with
		// the password (requireStepUp).
		{
			Path:    "/api/v1/interfaces/approvals",
			Handler: s.requireStepUp(s.handleInterfaceApproval),
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		// The speed of a link whose driver does not report one. It decides what
		// every test on the interface may send.
		{
			Path:    "/api/v1/interfaces/speed",
			Handler: s.handleInterfaceSpeed,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		// Settings + mode — POST writes config / flips the operating role.
		{
			Path:    "/api/v1/settings",
			Handler: s.handleSettings,
			Methods: getPost,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{Path: "/api/v1/mode", Handler: s.handleMode, Methods: getPost, Auth: true, CSRF: true, Limiter: limitAPI},
		// License — entitlement state, so every route requires a session (#1317).
		// ADR-0009's amendment records why the trial route's pre-session
		// exemption was withdrawn.
		{
			Path:    "/api/v1/license",
			Handler: s.handleLicense,
			Methods: []string{http.MethodGet, http.MethodDelete}, Auth: true, CSRF: true, Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/license/activate",
			Handler: s.handleLicenseActivate,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/license/trial",
			Handler: s.handleLicenseTrial,
			Methods: getPost,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		// Restart (ADR-0013): changes the host, so a browser session confirms
		// it with the password (requireStepUp); the local CLI credential
		// passes without one.
		{
			Path:    "/api/v1/service/restart",
			Handler: s.requireStepUp(s.handleServiceRestart),
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		// Sibling Mustard Seed apps on this host, for the header switcher.
		{Path: fleet.SiblingsPath, Handler: s.fleet.Handler().ServeHTTP, Methods: get, Auth: true, Limiter: limitAPI},
		// Modules (public catalog).
		{Path: "/api/v1/modules", Handler: s.handleModules, Methods: get, Limiter: limitAPI, Scope: ScopePublic},
		{Path: "/api/v1/modules/", Handler: s.handleModuleByName, Methods: get, Limiter: limitAPI, Scope: ScopePublic},
	}
}

// authRoutes are sign-in, session and second-factor management.
func (s *Server) authRoutes() []route.Route {
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	return []route.Route{
		// Authentication (strict authLimiter). Login is pre-session: the
		// credential is the proof of intent and there is no token to carry.
		{Path: "/api/v1/auth/login", Handler: s.loginWithMFAGate, Methods: post, Limiter: limitAuth},
		{Path: "/api/v1/auth/logout", Handler: s.handleAuthLogout, Methods: post, CSRF: true, Limiter: limitAPI},
		// refresh is checked only while the access token is still presented;
		// its normal case has none, and SameSite=Strict cookies block the
		// browser CSRF vector — accepted defense-in-depth edge, see ADR-0009.
		// Every signed-out page load calls it, so it spends its own budget.
		{Path: "/api/v1/auth/refresh", Handler: s.handleAuthRefresh, Methods: post, CSRF: true, Limiter: limitRefresh},
		// Password step-up (ADR-0013): the password again, for one action
		// that changes the host. Counted by the sign-in lockout.
		{
			Path:    "/api/v1/auth/step-up",
			Handler: s.handleStepUp,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAuth,
		},
		// Password change: the current password is the proof, checked by the
		// sign-in guard, so a wrong one counts toward the lock.
		{
			Path:    "/api/v1/auth/password",
			Handler: s.handleChangePassword,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAuth,
		},
		{Path: "/api/v1/auth/csrf-token", Handler: s.handleAuthCSRF, Methods: get, Auth: true, Limiter: limitAPI},
		// MFA — TOTP management requires auth; the login finisher does not (it
		// presents an mfa_token from the password stage as proof of intent, and
		// is pre-session in the same way login is). Beginning a factor change
		// asks for the password again (requireStepUp); its confirm is bound to
		// the session that began it.
		{
			Path:    "/api/v1/auth/totp/setup",
			Handler: s.requireStepUp(s.handleTOTPSetup),
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/auth/totp/verify",
			Handler: s.handleTOTPVerify,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/auth/totp/disable",
			Handler: s.handleTOTPDisable,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAuth,
		},
		{Path: "/api/v1/auth/login/totp", Handler: s.handleLoginTOTP, Methods: post, Limiter: limitAuth},
		{Path: "/api/v1/auth/mfa/status", Handler: s.handleMFAStatus, Methods: get, Auth: true, Limiter: limitAPI},
		// WebAuthn — register requires auth; login does not (the assertion
		// proves identity, and the caller has no session yet).
		{
			Path:    "/api/v1/auth/webauthn/register/begin",
			Handler: s.requireStepUp(s.handleWebAuthnRegisterBegin),
			Methods: post, Auth: true, CSRF: true, Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/auth/webauthn/register/finish",
			Handler: s.handleWebAuthnRegisterFinish,
			Methods: post, Auth: true, CSRF: true, Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/auth/webauthn/credentials",
			Handler: s.handlePasskeyList,
			Methods: get, Auth: true, Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/auth/webauthn/credentials/{id}/rename",
			Handler: s.handlePasskeyRename,
			Methods: post, Auth: true, CSRF: true, Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/auth/webauthn/credentials/{id}",
			Handler: s.requireStepUp(s.handlePasskeyRemove),
			Methods: []string{http.MethodDelete}, Auth: true, CSRF: true, Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/auth/webauthn/login/begin",
			Handler: s.handleWebAuthnLoginBegin,
			Methods: post,
			Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/auth/webauthn/login/finish",
			Handler: s.handleWebAuthnLoginFinish,
			Methods: post,
			Limiter: limitAuth,
		},
	}
}

// firstRunRoutes are first-run setup and password recovery, all pre-session.
func (s *Server) firstRunRoutes() []route.Route {
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	return []route.Route{
		// First-time setup (pre-session, no auth).
		{Path: "/api/v1/setup/status", Handler: s.handleSetupStatus, Methods: get, Limiter: limitAPI},
		{Path: "/api/v1/setup/complete", Handler: s.handleSetupComplete, Methods: post, CSRF: true, Limiter: limitAuth},
		// Password recovery (pre-session, no auth).
		{Path: "/api/v1/recovery/status", Handler: s.handleRecoveryStatus, Methods: get, Limiter: limitAPI},
		{
			Path:    "/api/v1/recovery/complete",
			Handler: s.handleRecoveryComplete,
			Methods: post,
			CSRF:    true,
			Limiter: limitAuth,
		},
		// Passkey recovery (pre-session, no auth). Like passkey sign-in it
		// takes no CSRF token: "Forgot password" runs from a browser whose
		// leftover session would otherwise draw a 403. The assertion, then the
		// grant with its browser-bound cookie, is the proof of intent.
		{
			Path:    "/api/v1/recovery/passkey/begin",
			Handler: s.handleRecoveryPasskeyBegin,
			Methods: post,
			Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/recovery/passkey/finish",
			Handler: s.handleRecoveryPasskeyFinish,
			Methods: post,
			Limiter: limitAuth,
		},
		{
			Path:    "/api/v1/recovery/passkey/complete",
			Handler: s.handleRecoveryPasskeyComplete,
			Methods: post,
			Limiter: limitAuth,
		},
	}
}

// embeddedUI is the UI built into the binary, or nil.
func embeddedUI() fs.FS {
	staticFS, err := fs.Sub(staticFiles, "ui")
	if err != nil {
		logging.Warn("Could not load embedded UI", "error", err)
		return nil
	}
	return staticFS
}

// uiHandler serves the UI, or a page saying it was not built.
func (s *Server) uiHandler() http.HandlerFunc {
	if s.ui == nil {
		return serveFallbackUIPage
	}
	return spaFallbackHandler(s.ui)
}

func handleUnknownAddress(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, apierr.New(apierr.NotFound, "Stem has nothing at this address.",
		"Check the address for a typo. `/__capabilities` lists every address."))
}

// updateRoutes is the in-place update (ADR-0012): the mode, a check now, the
// changelog, Install and Roll back.
func (s *Server) updateRoutes() []route.Route {
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	put := []string{http.MethodPut}
	return []route.Route{
		{Path: "/api/v1/update", Handler: s.handleUpdateState, Methods: get, Auth: true, Limiter: limitAPI},
		{
			Path:    "/api/v1/update/settings",
			Handler: s.handleUpdateSettings,
			Methods: put,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/update/check",
			Handler: s.handleUpdateCheck,
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/update/changelog",
			Handler: s.handleUpdateChangelog,
			Methods: get,
			Auth:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/update/undone/log",
			Handler: s.handleUpdateUndoneLog,
			Methods: get,
			Auth:    true,
			Limiter: limitAPI,
			Scope:   ScopeBrowser,
		},
		// Installing and rolling back change the host, so a browser session
		// confirms them with the password (requireStepUp, ADR-0013).
		{
			Path:    "/api/v1/update/install",
			Handler: s.requireStepUp(s.handleUpdateInstall),
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/update/rollback",
			Handler: s.requireStepUp(s.handleUpdateRollback),
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
	}
}

// maintenanceRoutes are the settings backup, its restore and the support
// bundle (FR-STEM-4).
func (s *Server) maintenanceRoutes() []route.Route {
	get := []string{http.MethodGet}
	post := []string{http.MethodPost}
	return []route.Route{
		{Path: "/api/v1/settings/backup", Handler: s.handleSettingsBackup, Methods: get, Auth: true, Limiter: limitAPI},
		// A restore can make the reflector start at boot, so a browser session
		// confirms it with the password, like a restart.
		{
			Path:    "/api/v1/settings/restore",
			Handler: s.requireStepUp(s.handleSettingsRestore),
			Methods: post,
			Auth:    true,
			CSRF:    true,
			Limiter: limitAPI,
		},
		// Diagnostics with every credential removed, for support.
		{Path: "/api/v1/support-bundle", Handler: s.handleSupportBundle, Methods: get, Auth: true, Limiter: limitAPI},
	}
}
