// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// LicenseStatusOf renders a manager's entitlement state in the one shape
// every reader sees. The CLI renders the same struct whether it read it from
// a running daemon or, with no daemon on the host, built it here from its own
// manager — two renderers would be two descriptions of one licence.
func LicenseStatusOf(mgr *license.Manager) LicenseStatus {
	if mgr == nil {
		return LicenseStatus{Message: "License manager not initialized"}
	}

	state := mgr.GetState()
	fp := mgr.GetFingerprint()

	switch {
	case state == nil:
		return LicenseStatus{
			DeviceHash: fp.Hash(),
			Platform:   fp.Platform,
			Message:    "No license. Start a trial or enter a license key.",
		}
	case state.IsTrialMode:
		return LicenseStatus{
			Activated:     true,
			IsTrialMode:   true,
			Tier:          int(license.TierProfessional),
			TierName:      "Trial",
			DaysRemaining: mgr.TrialDaysRemaining(),
			Features:      state.Features,
			DeviceHash:    fp.Hash(),
			Platform:      fp.Platform,
			Message:       fmt.Sprintf("Trial mode: %d days remaining", mgr.TrialDaysRemaining()),
		}
	default:
		activated := mgr.IsActivated()
		message, hint := "The saved license is not in force.", activateHint
		if reject, ok := errors.AsType[*fndlicense.RejectError](mgr.LoadError()); ok {
			message, hint = reject.Message, reject.Hint()
		}
		if activated {
			message, hint = fmt.Sprintf("Licensed: %s", license.Tier(state.Tier)), ""
		}
		return LicenseStatus{
			Activated:  activated,
			Tier:       state.Tier,
			TierName:   license.Tier(state.Tier).String(),
			Features:   state.Features,
			DeviceHash: fp.Hash(),
			Platform:   fp.Platform,
			LicenseKey: maskedKey(state.LicenseKey),
			ExpiresAt:  state.ExpiresAt,
			Message:    message,
			Hint:       hint,
		}
	}
}

// shownKeyEnd is how much of the licence key stays readable: enough to tell
// which key is in use, and far too little to use it.
const shownKeyEnd = 4

// maskedKey is the licence key with all but its end hidden. The whole key is
// never needed again after activation, so nobody is given it back.
func maskedKey(key string) string {
	if len(key) <= 2*shownKeyEnd {
		return ""
	}
	return "…" + key[len(key)-shownKeyEnd:]
}

// handleLicense reports the current licence state, and on DELETE removes it.
// Deactivation lives on this route rather than the CLI's own file write: the
// daemon holds the manager, so a licence removed anywhere else would go on
// being served from memory until a restart (#1335).
func (s *Server) handleLicense(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, LicenseStatusOf(s.licenseManager))
	case http.MethodDelete:
		s.deactivateLicense(w, r)
	default:
		writeMethodNotAllowed(w, r)
	}
}

// activateHint is the way to a paid entitlement, for any refusal whose own
// reason has no better advice.
const activateHint = "Activate a Pro key in Settings > License, or with `stem license --activate <KEY>`."

// errLicensingUnavailable answers a licence request on a daemon whose licence
// manager could not be built: the host's device fingerprint could not be read
// at start-up, so there is nothing to bind a key to.
var errLicensingUnavailable = apierr.New(apierr.Unavailable,
	"Licensing is not available: the daemon could not read this host's device fingerprint at start-up.",
	"Check the service log (`stem logs`) for the licensing start-up error, fix it, then restart the service.")

// activationRefused is a refused activation or trial as the operator sees
// it: a rejected key carries its typed reason's message and next step.
func activationRefused(result *fndlicense.ActivationResult) error {
	if result.Reason != "" {
		return apierr.New(apierr.InvalidInput, result.Message, result.Hint).WithField("licenseKey")
	}
	return apierr.New(apierr.Precondition, result.Message, activateHint)
}

// deactivateLicense removes the activation the daemon is holding.
func (s *Server) deactivateLicense(w http.ResponseWriter, r *http.Request) {
	if s.licenseManager == nil {
		writeError(w, r, errLicensingUnavailable)
		return
	}
	if err := s.licenseManager.Deactivate(); err != nil {
		writeError(w, r, storageError(err, "The license removal"))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, StatusResponse{Status: "deactivated"})
}

// handleLicenseActivate activates a license key.
func (s *Server) handleLicenseActivate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if s.licenseManager == nil {
		writeError(w, r, errLicensingUnavailable)
		return
	}

	var req LicenseActivateRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if req.LicenseKey == "" {
		writeError(w, r, apierr.Invalid("licenseKey", "No license key was entered.",
			"Paste the whole key, which starts with MSN1., then activate."))
		return
	}

	result := s.licenseManager.Activate(req.LicenseKey)
	if !result.Success {
		writeError(w, r, activationRefused(result))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, result)
}

// handleLicenseTrial starts or checks trial status.
func (s *Server) handleLicenseTrial(w http.ResponseWriter, r *http.Request) {
	if s.licenseManager == nil {
		writeError(w, r, errLicensingUnavailable)
		return
	}

	switch r.Method {
	case http.MethodGet:
		if s.licenseManager.IsTrialValid() {
			apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, TrialStatusResponse{
				Active:        true,
				DaysRemaining: s.licenseManager.TrialDaysRemaining(),
			})
		} else {
			apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, TrialStatusResponse{Active: false, DaysRemaining: 0})
		}

	case http.MethodPost:
		result := s.licenseManager.StartTrial()
		if !result.Success {
			writeError(w, r, activationRefused(result))
			return
		}
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, result)

	default:
		writeMethodNotAllowed(w, r)
	}
}
