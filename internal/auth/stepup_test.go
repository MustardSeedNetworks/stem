// SPDX-License-Identifier: BUSL-1.1

package auth_test

import (
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/lockout"
	"github.com/MustardSeedNetworks/foundation/pkg/session"
	"github.com/MustardSeedNetworks/foundation/pkg/stepup"

	"github.com/MustardSeedNetworks/stem/internal/auth"
)

const (
	stepUpPassword = "s3cret-pass"
	wrongPassword  = "not-the-password"
)

func browserSession(id string) session.Claims {
	return session.Claims{Username: "admin", SessionID: id, Kind: session.KindBrowser}
}

func TestStepUp_TokenIsSingleUseAndBoundToItsSession(t *testing.T) {
	t.Parallel()
	mgr := mustNewManager(t, "admin", stepUpPassword)

	token, _, err := mgr.StepUp(t.Context(), testClient, browserSession("a"), stepUpPassword)
	if err != nil {
		t.Fatalf("StepUp: %v", err)
	}
	if err = mgr.StepUps().Redeem(browserSession("b"), token); !errors.Is(err, stepup.ErrRequired) {
		t.Fatalf("another session: got %v, want ErrRequired", err)
	}
	if err = mgr.StepUps().Redeem(browserSession("a"), token); !errors.Is(err, stepup.ErrRequired) {
		t.Fatalf("a token another session tried must be spent: got %v", err)
	}

	token, _, err = mgr.StepUp(t.Context(), testClient, browserSession("a"), stepUpPassword)
	if err != nil {
		t.Fatalf("StepUp: %v", err)
	}
	if err = mgr.StepUps().Redeem(browserSession("a"), token); err != nil {
		t.Fatalf("first redemption: %v", err)
	}
	if err = mgr.StepUps().Redeem(browserSession("a"), token); !errors.Is(err, stepup.ErrRequired) {
		t.Fatalf("second redemption: got %v, want ErrRequired", err)
	}
}

func TestStepUp_Refusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		claims   session.Claims
		password string
		want     error
	}{
		{"wrong password", browserSession("a"), wrongPassword, lockout.ErrInvalidCredentials},
		{
			"local CLI credential",
			session.Claims{Username: "admin", SessionID: "local", Kind: session.KindLocal},
			stepUpPassword,
			stepup.ErrBrowserOnly,
		},
		{"browser claims without a session", session.Claims{Kind: session.KindBrowser}, stepUpPassword, stepup.ErrBrowserOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mgr := mustNewManager(t, "admin", stepUpPassword)
			if _, _, err := mgr.StepUp(t.Context(), testClient, tc.claims, tc.password); !errors.Is(err, tc.want) {
				t.Fatalf("StepUp: got %v, want %v", err, tc.want)
			}
		})
	}
}

// A step-up is not a completed sign-in: a correct password must neither clear
// the failures before it nor escape the lock they reach.
func TestStepUp_CountsTowardTheSignInLock(t *testing.T) {
	t.Parallel()
	mgr := mustNewManager(t, "admin", stepUpPassword)
	for range auth.MaxFailedLogins - 1 {
		_, _, _ = mgr.StepUp(t.Context(), testClient, browserSession("a"), wrongPassword)
	}
	if _, _, err := mgr.StepUp(t.Context(), testClient, browserSession("a"), stepUpPassword); err != nil {
		t.Fatalf("StepUp: %v", err)
	}
	_, _, _ = mgr.StepUp(t.Context(), testClient, browserSession("a"), wrongPassword)
	if _, _, err := mgr.StepUp(t.Context(), testClient, browserSession("a"), stepUpPassword); !errors.Is(
		err, lockout.ErrLocked) {
		t.Fatalf("after %d failures: got %v, want ErrLocked", auth.MaxFailedLogins, err)
	}
	if err := mgr.CheckPassword(t.Context(), testClient, "admin", stepUpPassword); !errors.Is(err, lockout.ErrLocked) {
		t.Fatalf("sign-in after step-up failures: got %v, want ErrLocked", err)
	}
}
