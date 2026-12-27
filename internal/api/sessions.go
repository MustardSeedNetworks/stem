// SPDX-License-Identifier: BUSL-1.1

package api

// Sessions are roots pkg/session's: a 15-minute access token and a
// rotating refresh token in HttpOnly cookies, bound to the account epoch,
// held in memory so a restart ends every one (owner decision 2026-12-08,
// msn-owner-decisions §26). The signing key is random per start for the
// same reason.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/authlog"
	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/csrf"
	"github.com/MustardSeedNetworks/roots/pkg/session"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

const (
	// sessionLifetime is the absolute life of a browser session from login.
	// Refreshing never extends it.
	sessionLifetime = 12 * time.Hour

	sessionIssuer = "stem"
	cookiePrefix  = "stem"
)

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
		Epoch: func(_ context.Context, name string) (uint64, error) {
			return account.Epoch(name), nil
		},
		CSRF: csrfMgr,
	})
	if err != nil {
		return nil, fmt.Errorf("session manager: %w", err)
	}
	return sessions, nil
}

// refuseEndedSession answers 401 when err is the account store refusing a change
// because the session that asked for it has ended, and reports whether it did.
func (s *Server) refuseEndedSession(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, credstore.ErrSessionEnded) {
		return false
	}
	logging.AuditAuthForbidden(r.Context(), r, authlog.ReasonCredentials, "")
	writeError(w, r, mapAuthError(session.ErrInvalidToken))
	return true
}
