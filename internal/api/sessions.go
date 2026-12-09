// SPDX-License-Identifier: BUSL-1.1

package api

// Sessions are foundation pkg/session's: a 15-minute access token and a
// rotating refresh token in HttpOnly cookies, bound to the account epoch,
// held in memory so a restart ends every one (owner decision 2026-12-08,
// msn-owner-decisions §26). The signing key is random per start for the
// same reason, which is why STEM_JWT_SECRET is gone.

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/MustardSeedNetworks/foundation/pkg/csrf"
	"github.com/MustardSeedNetworks/foundation/pkg/session"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const (
	// sessionLifetime is the absolute life of a browser session from login.
	// Refreshing never extends it.
	sessionLifetime = 12 * time.Hour

	sessionIssuer = "stem"
	cookiePrefix  = "stem"

	retiredSessionEnv = "STEM_JWT_SECRET"
)

// errJWTSecretSet refuses to start a daemon whose environment still sets the
// removed signing secret: it no longer does anything, and an operator who set
// it expected sessions to survive a restart, which they no longer do.
var errJWTSecretSet = errors.New(retiredSessionEnv + " is no longer used: sessions end when the daemon " +
	"restarts and the signing key is generated at every start. Remove " + retiredSessionEnv +
	" from the service environment, then start stem again")

func rejectRemovedJWTSecret() error {
	if _, set := os.LookupEnv(retiredSessionEnv); set {
		return errJWTSecretSet
	}
	return nil
}

// newSessions builds the session manager over the account's epoch, so a
// recovery or password change ends every session and the CLI credential.
func newSessions(account *auth.Manager, csrfMgr *csrf.Manager) (*session.Manager, error) {
	key, err := session.NewKey()
	if err != nil {
		return nil, fmt.Errorf("session signing key: %w", err)
	}
	sessions, err := session.New(session.Config{
		Key:          key,
		Issuer:       sessionIssuer,
		CookiePrefix: cookiePrefix,
		Lifetime:     sessionLifetime,
		Epoch:        account.Epoch,
		CSRF:         csrfMgr,
	})
	if err != nil {
		return nil, fmt.Errorf("session manager: %w", err)
	}
	return sessions, nil
}
