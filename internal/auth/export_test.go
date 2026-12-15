// SPDX-License-Identifier: BUSL-1.1

package auth

import (
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
	"github.com/MustardSeedNetworks/foundation/pkg/stepup"
)

// export_test.go exposes unexported seams to the external `auth_test`
// package. The `_test.go` suffix keeps them out of production builds.

// HibpPrefixLen re-exports hibpPrefixLen for tests that need to slice
// SHA-1 hex strings the same way HIBPChecker.Count does.
const HibpPrefixLen = hibpPrefixLen

// HibpUserAgent re-exports hibpUserAgent for tests that assert the
// outgoing User-Agent header.
const HibpUserAgent = hibpUserAgent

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
	m.stepUps = stepup.New(guard, cfg.Now)
}

// SetClockForTest replaces the login guard's clock so lockout expiry can be
// exercised without waiting.
func SetClockForTest(m *Manager, now func() time.Time) {
	SetLockoutForTest(m, func(c *lockout.Config) { c.Now = now })
}
