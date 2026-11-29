// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
)

// export_test.go exposes unexported seams to the external `auth_test`
// package. The `_test.go` suffix keeps them out of production builds.

// HibpPrefixLen re-exports hibpPrefixLen for tests that need to slice
// SHA-1 hex strings the same way HIBPChecker.Count does.
const HibpPrefixLen = hibpPrefixLen

// HibpUserAgent re-exports hibpUserAgent for tests that assert the
// outgoing User-Agent header.
const HibpUserAgent = hibpUserAgent

// ExportGenerateTokenWithType mints a token of an arbitrary kind so tests
// can present one this build does not recognise, which is otherwise
// unreachable through the public API.
func ExportGenerateTokenWithType(m *Manager, username, tokenType string) (string, error) {
	return m.generateTokenWithType(username, tokenType, m.sessionTimeout)
}

// SetLockoutForTest replaces the login guard with one built from stem's
// policy after tune has adjusted it, so a test can inject a clock or a
// password check, or shorten the wait for a hashing slot.
func SetLockoutForTest(m *Manager, tune func(*lockout.Config)) {
	cfg := lockoutConfig()
	tune(&cfg)
	guard, err := lockout.New(cfg)
	if err != nil {
		panic(err)
	}
	m.guard = guard
}

// SetClockForTest replaces the login guard's clock so lockout expiry can be
// exercised without waiting.
func SetClockForTest(m *Manager, now func() time.Time) {
	SetLockoutForTest(m, func(c *lockout.Config) { c.Now = now })
}
