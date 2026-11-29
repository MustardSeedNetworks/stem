// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

func TestAuthenticateConcurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr := mustNewManager(t, "test-secret", auth.AccessTokenDuration, "admin", "admin")

	// Each login is a 64 MiB Argon2id derivation; a handful of concurrent ones
	// exercise the manager's locking without exhausting test-host memory.
	// Attempts in flight count against the lockout limit, so stay within it.
	const numGoroutines = auth.MaxFailedLogins
	errChan := make(chan error, numGoroutines)

	// One client per goroutine: a single client may hold only
	// MaxVerifiesPerClient hashes at once.
	for i := range numGoroutines {
		go func() {
			token, err := mgr.Authenticate(context.Background(), fmt.Sprintf("192.0.2.%d", i+1), "admin", "admin")
			if err != nil {
				errChan <- err
				return
			}
			_, err = mgr.ValidateToken(ctx, token)
			errChan <- err
		}()
	}

	for range numGoroutines {
		err := <-errChan
		if err != nil {
			t.Errorf("concurrent operation failed: %v", err)
		}
	}
}

func TestAuthenticateWithRefresh_Concurrency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr := mustNewManager(t, "test-secret", auth.AccessTokenDuration, "admin", "admin")

	// Attempts in flight count against the lockout limit, so a burst larger
	// than the limit is refused by design; stay within it.
	const numGoroutines = auth.MaxFailedLogins
	errChan := make(chan error, numGoroutines)

	// One client per goroutine: a single client may hold only
	// MaxVerifiesPerClient hashes at once.
	for i := range numGoroutines {
		go func() {
			accessToken, refreshToken, err := mgr.AuthenticateWithRefresh(
				context.Background(),
				fmt.Sprintf("192.0.2.%d", i+1),
				"admin",
				"admin",
			)
			if err != nil {
				errChan <- err
				return
			}

			// Validate both tokens.
			_, err = mgr.ValidateToken(ctx, accessToken)
			if err != nil {
				errChan <- err
				return
			}

			_, err = mgr.ValidateRefreshToken(ctx, refreshToken)
			errChan <- err
		}()
	}

	for range numGoroutines {
		err := <-errChan
		if err != nil {
			t.Errorf("concurrent operation failed: %v", err)
		}
	}
}
