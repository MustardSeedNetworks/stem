// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"
	"github.com/MustardSeedNetworks/roots/pkg/lockout"
	"github.com/MustardSeedNetworks/roots/pkg/session"
	"github.com/MustardSeedNetworks/roots/pkg/totp"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// decodeFailureBody reads the fleet error body a handler wrote.
func decodeFailureBody(t *testing.T, rec *httptest.ResponseRecorder) apierr.Body {
	t.Helper()
	var body apierr.Body
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not the fleet error shape: %v; body %q", err, rec.Body.String())
	}
	return body
}

// requireActionable is the owner rule (2026-11-30) as an assertion: a failure
// carries a closed-set code, a message, a next step and a request ID.
func requireActionable(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode apierr.Code) apierr.Body {
	t.Helper()
	if rec.Code != wantStatus {
		t.Errorf("status = %d, want %d; body %q", rec.Code, wantStatus, rec.Body.String())
	}
	body := decodeFailureBody(t, rec)
	if body.Code != wantCode {
		t.Errorf("code = %q, want %q", body.Code, wantCode)
	}
	if body.Message == "" || body.Hint == "" || body.RequestID == "" {
		t.Errorf("body = %+v, want a message, a hint and a request ID", body)
	}
	return body
}

func TestMapAuthError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		err            error
		wantCode       apierr.Code
		wantInMessage  string
		wantRetryAfter bool
	}{
		{"wrong password", lockout.ErrInvalidCredentials, apierr.Unauthenticated, "not accepted", false},
		// A lockout answers exactly like a wrong password: only the real
		// account can lock, so a distinct answer would confirm the name.
		{
			"locked out",
			fmt.Errorf("check password: %w", lockout.ErrLocked),
			apierr.Unauthenticated,
			"not accepted",
			false,
		},
		{"hashing slots busy", lockout.ErrBusy, apierr.RateLimited, "at once", true},
		{"no session", errMissingAuthToken, apierr.Unauthenticated, "no session", false},
		{"malformed header", errInvalidAuthHeader, apierr.Unauthenticated, "Bearer", false},
		{"ended or invalid session", session.ErrInvalidToken, apierr.Unauthenticated, "has ended", false},
		{"anything else", errors.New("boom"), apierr.Unauthenticated, "not valid", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := mapAuthError(tt.err)
			if got.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", got.Code, tt.wantCode)
			}
			if !strings.Contains(got.Message, tt.wantInMessage) {
				t.Errorf("message = %q, want it to contain %q", got.Message, tt.wantInMessage)
			}
			if got.Hint == "" {
				t.Error("hint is empty")
			}
			if (got.RetryAfter > 0) != tt.wantRetryAfter {
				t.Errorf("retryAfter = %v, want set=%v", got.RetryAfter, tt.wantRetryAfter)
			}
			if !errors.Is(got, tt.err) {
				t.Error("the cause is not kept for the log")
			}
		})
	}
}

// The sign-in refusal names the lockout rule, so an operator who is locked
// out learns why without the response saying that they are.
func TestSignInRefusalNamesTheLockoutRule(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	writeError(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil), mapAuthError(lockout.ErrLocked))

	body := requireActionable(t, rec, http.StatusUnauthorized, apierr.Unauthenticated)
	if body.RetryAfter != 0 || rec.Header().Get("Retry-After") != "" {
		t.Errorf("a lockout carries retry advice (%d, %q), which marks the account as real",
			body.RetryAfter, rec.Header().Get("Retry-After"))
	}
	if !strings.Contains(body.Hint, "15 minutes") {
		t.Errorf("hint = %q, want the lockout rule", body.Hint)
	}
}

func TestMapStartError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode apierr.Code
	}{
		{"run in progress", errTestAlreadyRunning, apierr.SessionConflict},
		{"update installing", update.ErrRunLockHeld, apierr.Conflict},
		{"no dataplane", dataplane.ErrNotSupported, apierr.Precondition},
		// A reflector start without CAP_NET_RAW (stem#1231): the cause and
		// the setcap command reach the operator instead of a bare 500.
		{"raw socket denied", fmt.Errorf("start reflector: %w", syscall.EPERM), apierr.PermissionDenied},
		{"interface missing", errors.New("open eth9: no such device"), apierr.InterfaceNotFound},
		{"address in use", errors.New("bind: address already in use"), apierr.AddressConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e, ok := apierr.As(mapStartError(tt.err))
			if !ok {
				t.Fatalf("mapStartError(%v) is not an *apierr.Error", tt.err)
			}
			if e.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", e.Code, tt.wantCode)
			}
			if e.Message == "" || e.Hint == "" {
				t.Errorf("error = %+v, want a message and a next step", e)
			}
		})
	}
}

// An unrecognised start failure is the only internal fault, and its raw text
// never reaches the client: it is in the log under the request ID instead.
func TestUnrecognisedStartFailureIsInternalAndNotEchoed(t *testing.T) {
	t.Parallel()
	secret := "dataplane ring 0x7fff at /run/stem/ring"
	rec := httptest.NewRecorder()
	writeError(rec, httptest.NewRequest(http.MethodPost, "/api/v1/test/start", nil),
		mapStartError(errors.New(secret)))

	body := requireActionable(t, rec, http.StatusInternalServerError, apierr.Internal)
	if strings.Contains(rec.Body.String(), secret) {
		t.Errorf("body echoes the raw error: %s", rec.Body.String())
	}
	if !strings.Contains(body.Hint, body.RequestID) {
		t.Errorf("hint = %q, want it to name request ID %q", body.Hint, body.RequestID)
	}
}

func TestMapMFAError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		wantCode apierr.Code
	}{
		{"wrong code", totp.ErrInvalidCode, apierr.InvalidInput},
		{"no enrolment", totp.ErrNoEnrolment, apierr.Precondition},
		{"already enrolled", totp.ErrAlreadyEnrolled, apierr.Conflict},
		{"pending sign-in gone", session.ErrInvalidToken, apierr.Unauthenticated},
		{"no passkeys", auth.ErrWebAuthnNoCredentials, apierr.Precondition},
		{"passkeys off", auth.ErrWebAuthnNotConfigured, apierr.Unavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e, ok := apierr.As(mapMFAError(tt.err))
			if !ok || e.Code != tt.wantCode || e.Hint == "" {
				t.Errorf("mapMFAError(%v) = %+v, want code %q with a hint", tt.err, e, tt.wantCode)
			}
		})
	}
}

func TestActivationRefusedCarriesTheTypedReason(t *testing.T) {
	t.Parallel()

	rejected := &fndlicense.ActivationResult{
		Message: "This key is for another product.",
		Reason:  fndlicense.ReasonWrongProduct,
		Hint:    fndlicense.ReasonWrongProduct.Hint(),
	}
	rec := httptest.NewRecorder()
	writeError(
		rec,
		httptest.NewRequest(http.MethodPost, "/api/v1/license/activate", nil),
		activationRefused(rejected),
	)

	body := requireActionable(t, rec, http.StatusBadRequest, apierr.InvalidInput)
	if body.Message != rejected.Message || body.Hint != rejected.Hint || body.Field != "licenseKey" {
		t.Errorf("body = %+v, want the licence reason's message and hint on licenseKey", body)
	}
}

func TestStorageError(t *testing.T) {
	t.Parallel()

	denied := storageError(
		&fs.PathError{Op: "open", Path: "/var/lib/stem/update.json", Err: syscall.EACCES},
		"The setting",
	)
	if e, ok := apierr.As(denied); !ok || e.Code != apierr.PermissionDenied ||
		!strings.Contains(e.Message, "/var/lib/stem/update.json") {
		t.Errorf("permission failure = %+v, want permission_denied naming the path", e)
	}

	want := map[error]i18n.Refusal{errors.New("disk exploded"): i18n.RefusedNotSaved}
	full := []syscall.Errno{syscall.ENOSPC}
	if runtime.GOOS == "windows" {
		full = []syscall.Errno{39, 112} // ERROR_HANDLE_DISK_FULL, ERROR_DISK_FULL
	}
	for _, code := range full {
		want[&fs.PathError{Op: "write", Path: "/var/lib/stem/update.json", Err: code}] = i18n.RefusedNotSavedFull
	}
	for err, text := range want {
		code := apierr.Precondition
		if text == i18n.RefusedNotSaved {
			code = apierr.Internal
		}
		e, ok := apierr.As(storageError(err, "the setting"))
		if !ok || e.Code != code || e.Text == nil || e.Text.Code != string(text) {
			t.Fatalf("%v = %+v, want %s and %s", err, e, code, text)
		}
		if !errors.Is(e, err) || !strings.Contains(e.Cause().Error(), "save the setting") {
			t.Errorf("cause = %v, want %v and what was not saved, for the log", e.Cause(), err)
		}
	}
}

// A refused reflector configuration names the field at fault and what it
// accepts, rather than "Invalid configuration values".
func TestReflectorConfigRefusalNamesTheFieldAndRange(t *testing.T) {
	t.Parallel()
	s := &Server{}

	tests := []struct {
		name      string
		cfg       ReflectorConfig
		wantField string
		wantHint  string
	}{
		{"port out of range", ReflectorConfig{PortFilter: 70000}, "portFilter", "1 to 65535"},
		{
			"two signature filters",
			ReflectorConfig{SignatureFilter: []string{"all", "msn"}},
			"signatureFilter",
			"single",
		},
		{"unknown signature filter", ReflectorConfig{SignatureFilter: []string{"bogus"}}, "signatureFilter", "rfc2544"},
		{"malformed OUI", ReflectorConfig{OUIFilter: "00:c0:1g"}, "ouiFilter", "00:C0:17"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := tt.cfg
			_, _, invalid := s.buildReflectorConfigUpdate(&cfg)
			if invalid == nil {
				t.Fatal("configuration accepted")
			}
			if invalid.Code != apierr.InvalidInput || invalid.Field != tt.wantField ||
				!strings.Contains(invalid.Hint, tt.wantHint) {
				t.Errorf(
					"refusal = %+v, want invalid_input on %s with a hint naming %q",
					invalid,
					tt.wantField,
					tt.wantHint,
				)
			}
		})
	}
}
