// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"net"
	"syscall"

	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/session"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// TestExecutor is the public alias for the unexported testExecutor
// interface. Tests in api_test can implement this interface and inject
// instances via Server.UseTestExecutorResolver to swap out the real
// dataplane-backed executors.
type TestExecutor = testExecutor

// TestExecutorFactory creates a TestExecutor for the given interface name.
type TestExecutorFactory func(iface string) (TestExecutor, error)

// TestExecutorResolver maps a module name to a TestExecutorFactory.
type TestExecutorResolver func(moduleName string) (TestExecutorFactory, bool)

// UseTestExecutorResolver injects a custom executor resolver into the
// Server. Tests use this to substitute fake executors so the server's
// test-start path can be exercised end-to-end without invoking the real
// cgo dataplane (which requires raw-socket capabilities and is unsafe in
// CI runners).
//
// Passing nil restores the default factory.
func (s *Server) UseTestExecutorResolver(resolver TestExecutorResolver) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if resolver == nil {
		s.executorResolver = nil
		return
	}
	s.executorResolver = func(moduleName string) (executorFactory, bool) {
		factory, ok := resolver(moduleName)
		if !ok {
			return nil, false
		}
		return func(iface string) (testExecutor, error) {
			exec, err := factory(iface)
			if err != nil {
				return nil, err
			}
			return exec, nil
		}, true
	}
}

// ResetTestStateForTest clears the server's transient test execution
// state (status, current test, current module, last result). Tests that
// drive multiple sequential test-start requests against the same Server
// instance use this to return to a clean baseline between requests.
func (s *Server) ResetTestStateForTest() {
	s.statsMu.Lock()
	exec := s.activeTestExec
	s.activeTestExec = nil
	s.testRunID++
	s.testStatus = ""
	s.currentTest = ""
	s.currentRunID = ""
	s.currentModule = ""
	s.testResult = nil
	s.runPlan = nil
	s.statsMu.Unlock()
	if cancellable, ok := exec.(interface{ Cancel() }); ok {
		cancellable.Cancel()
	}
}

// CSRFManagerForTest exposes the server's CSRF manager for tests that
// need to assert directly on token-lifecycle state (e.g. rotation on
// login, expiry handling).
func (s *Server) CSRFManagerForTest() *csrf.Manager {
	return s.csrfManager
}

// AuthManagerForTest exposes the server's auth manager for tests that
// assert on state no endpoint reports, such as stored passkey records.
func (s *Server) AuthManagerForTest() *auth.Manager {
	return s.authManager
}

// SessionsForTest exposes the server's session manager, so a test can verify
// a token an endpoint returned.
func (s *Server) SessionsForTest() *session.Manager {
	return s.sessions
}

// SessionIDFromJWTForTest is the CSRF session key for an access token, so
// CSRF-rotation tests can compare session keys.
func SessionIDFromJWTForTest(token string) string {
	return csrf.SessionKey(token)
}

// UseLineRateForTest sets the line rate the server believes every interface
// has, in bits per second.
func (s *Server) UseLineRateForTest(bps uint64) {
	s.lineRateBps = func(string) uint64 { return bps }
}

// UseDataplaneAvailabilityForTest swaps the probe behind
// /api/v1/capabilities and the dataplane gate on mode, reflector-config
// and test-start requests. The fn returns (available, reason); reason is
// surfaced verbatim when available is false. Passing nil restores the
// probe of the binary under test.
func (s *Server) UseDataplaneAvailabilityForTest(fn func() (bool, string)) {
	s.dataplaneAvailability = fn
	if s.lineRateBps == nil {
		const gigabit = 1e9
		s.UseLineRateForTest(gigabit) // The dataplane that is pretended has a link too.
	}
}

// UseLicenseForTest swaps the server's license manager so a test can decide
// what the deployment is entitled to. Passing nil is the deployment whose
// manager could not be built at all, which grants the Free features and
// nothing else; a test exercising a paid capability installs a manager rather
// than depending on whatever activation state the developer's ~/.config/stem
// holds.
func (s *Server) UseLicenseForTest(mgr *license.Manager) {
	s.licenseManager = mgr
}

// FeatureForTestTypeForTest exposes the entitlement map so the catalog
// completeness test can assert, from outside the package, that every priced
// capability has a gate and every gate names a real catalog string.
func FeatureForTestTypeForTest(testType string) (string, bool) {
	return featureForTestType(testType)
}

// UsePairedReflectorForTest pairs the server with a reflector that grants every
// session and is not there.
func (s *Server) UsePairedReflectorForTest() error {
	_, code, err := s.pairings.Create("192.0.2.10:3842", 0)
	if err != nil {
		return err
	}
	s.reflectorSession = func(string, *modtypes.TestConfig) (pairedSession, error) { return grantedSession{}, nil }
	return s.pairings.SaveReflector(code)
}

type grantedSession struct{}

func (grantedSession) Key() refsession.FrameKey { return refsession.FrameKey{1} }
func (grantedSession) Done() <-chan struct{}    { return nil }
func (grantedSession) Why() refsession.Reason   { return "" }
func (grantedSession) Close() error             { return nil }
func (grantedSession) OpenStream(context.Context, func(syscall.RawConn) error) (net.Conn, error) {
	return nil, net.ErrClosed
}
