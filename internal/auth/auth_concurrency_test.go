// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

func TestCheckPasswordConcurrency(t *testing.T) {
	t.Parallel()
	mgr := mustNewManager(t, "admin", "admin")

	// Each check is a 64 MiB Argon2id derivation; a handful of concurrent ones
	// exercise the manager's locking without exhausting test-host memory.
	// Attempts in flight count against the lockout limit, so stay within it.
	const numGoroutines = auth.MaxFailedLogins
	errChan := make(chan error, numGoroutines)

	// One client per goroutine: a single client may hold only
	// MaxVerifiesPerClient hashes at once.
	for i := range numGoroutines {
		go func() {
			errChan <- mgr.CheckPassword(context.Background(), fmt.Sprintf("192.0.2.%d", i+1), "admin", "admin")
		}()
	}

	for range numGoroutines {
		if err := <-errChan; err != nil {
			t.Errorf("concurrent check failed: %v", err)
		}
	}
}
