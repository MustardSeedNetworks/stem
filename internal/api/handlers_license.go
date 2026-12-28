// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// LicenseStatusOf renders a manager's entitlement state in the one shape
// every reader sees. The CLI renders the same struct whether it read it from
// a running daemon or, with no daemon on the host, built it here from its own
// manager — two renderers would be two descriptions of one licence.
func LicenseStatusOf(mgr *license.Manager) LicenseStatus {
	state := mgr.GetState()
	fp := mgr.GetFingerprint()

	status := LicenseStatus{
		TrialAvailable: mgr.TrialAvailable(),
		Features:       license.FreeFeatures(),
		DeviceHash:     fp.Hash(),
		Platform:       fp.Platform,
		Saved:          mgr.LoadStatus() != fndlicense.StatusMissing,
	}
	if state == nil {
		status.Message = "No license. Enter a license key."
		switch loadErr := mgr.LoadError(); {
		case loadErr != nil:
			status.Message, status.Hint, status.Reason = unusableFile(loadErr)
		case status.TrialAvailable:
			status.Message = "No license. Start a trial or enter a license key."
		}
		return status
	}

	if state.IsTrialMode {
		return trialStatus(mgr, state, status)
	}

	status.Tier = state.Tier
	status.TierName = license.Tier(state.Tier).String()
	status.LicenseKey = maskedKey(state.LicenseKey)
	status.ExpiresAt = state.ExpiresAt
	// One reading of the clock decides both what the license says and grants.
	term := mgr.Term()
	status.Activated = term.State != fndlicense.TermNone && term.State != fndlicense.TermExpired
	if status.Activated {
		status.Features = state.Features
	}
	status.DaysRemaining = term.DaysRemaining
	if term.State != fndlicense.TermNone {
		status.Term = string(term.State)
	}
	reject, rejected := errors.AsType[*fndlicense.RejectError](mgr.LoadError())
	switch {
	case term.State == fndlicense.TermExpired:
		status.Message, status.Hint, status.Reason = expiredMessage(term), renewHint, fndlicense.ReasonExpired
	case status.Activated && term.Message != "":
		status.Message, status.Hint = term.Message, renewHint
	case status.Activated:
		status.Message = "Licensed: " + status.TierName
	case rejected:
		status.Message, status.Hint, status.Reason = reject.Message, cmp.Or(reject.Hint(), activateHint), reject.Reason
	default:
		status.Message, status.Hint = "The saved license is not in force.", activateHint
		status.Reason = license.ReasonNotInForce
	}
	return status
}

// licensingUnavailable is the status of a host on which no license manager could
// be built, such as one without a machine ID.
func licensingUnavailable(cause error) LicenseStatus {
	status := LicenseStatus{
		Message: licensingUnavailableMessage, Hint: licensingUnavailableHint, Reason: license.ReasonUnavailable,
		Features: license.FreeFeatures(),
	}
	if reject, ok := errors.AsType[*fndlicense.RejectError](cause); ok {
		status.Message, status.Hint, status.Reason = reject.Message, reject.Hint(), reject.Reason
	}
	return status
}

// trialStatus fills in status for a trial, which grants Pro to its last hour.
func trialStatus(mgr *license.Manager, state *fndlicense.ActivationState, status LicenseStatus) LicenseStatus {
	status.Activated = mgr.IsActivated()
	status.IsTrialMode = true
	status.Tier = int(license.TierProfessional)
	status.TierName = "Trial"
	status.DaysRemaining = mgr.TrialDaysRemaining()
	if mgr.LoadStatus() != fndlicense.StatusLoaded {
		status.Message, status.Hint, status.Reason = "The trial has no valid start on this host, so it is not in force.",
			trialStartHint, license.ReasonTrialStart
		return status
	}
	status.ExpiresAt = state.TrialStartedAt.Add(license.TrialDays * 24 * time.Hour)
	switch {
	case !status.Activated:
		status.Message, status.Hint, status.Reason = "The trial has ended.", activateHint, license.ReasonTrialEnded
		return status
	case status.DaysRemaining == 1:
		status.Message = "Trial mode: less than a day remaining"
	default:
		status.Message = fmt.Sprintf("Trial mode: %d days remaining", status.DaysRemaining)
	}
	status.Features = state.Features
	return status
}

// expiredMessage says when a license ended and what still works without it.
func expiredMessage(term fndlicense.Term) string {
	return "The license expired on " + term.ExpiresAt.UTC().Format(time.DateOnly) +
		" (UTC). Saved results and the reflector still work, but a PDF report of a saved result needs a license."
}

// unusableFile says why the license file on disk is not used, and what to do.
func unusableFile(loadErr error) (string, string, fndlicense.Reason) {
	if reject, ok := errors.AsType[*fndlicense.RejectError](loadErr); ok {
		if reject.Reason == fndlicense.ReasonWrongDevice {
			return cannotOpenMessage, cannotOpenHint, reject.Reason
		}
		return reject.Message, cmp.Or(reject.Hint(), activateHint), reject.Reason
	}
	return "The saved license file cannot be read.", activateHint, license.ReasonUnreadable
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

// messageWithoutFile is the message for whoever is not told where the license file is, as
// an API token. The reason and the hint stay, so a message that names the file is
// replaced whole, whatever its reason.
func messageWithoutFile(status LicenseStatus) string {
	if strings.Contains(status.Message, license.FileName) {
		return "The saved license file cannot be used."
	}
	return status.Message
}

// handleLicense reports the current licence state, and on DELETE removes it.
// Deactivation lives on this route rather than the CLI's own file write: the
// daemon holds the manager, so a licence removed anywhere else would go on
// being served from memory until a restart (#1335).
func (s *Server) handleLicense(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		status := licensingUnavailable(s.licenseError)
		status.Saved = s.licenseSaved
		if s.licenseManager != nil {
			status = LicenseStatusOf(s.licenseManager)
		}
		// Only the administrator, who signs in, is told where the file is.
		if _, token := apiTokenFrom(r.Context()); token {
			status.Message = messageWithoutFile(status)
		}
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, status)
	case http.MethodDelete:
		s.deactivateLicense(w, r)
	default:
		writeMethodNotAllowed(w, r)
	}
}

// activateHint is the way to a paid entitlement, for any refusal whose own
// reason has no better advice.
const activateHint = "Activate a Pro key in Settings > License, or with `stem license --activate <KEY>`."

// What a host shows whose license file does not open. The file does not say why, nor
// whether it held a license or a trial.
const (
	cannotOpenMessage = "Stem cannot open the saved license or trial: " +
		"an earlier version or another device saved it, or the file is damaged."
	cannotOpenHint = "Enter your license key in Settings > License. " +
		"A trial that was running has ended and cannot be started again. " +
		"Without a key, run `stem license --deactivate` on this computer to remove this notice."
)

// trialStartHint is the way back to a trial that the clock keeps from its start.
const trialStartHint = "Set the date and time of this host, then restart the service. If that does not help: " +
	activateHint

// renewHint is the same for a host whose license ends soon or has expired.
const renewHint = "To renew, contact Mustard Seed Networks, then enter the new key in Settings > License, " +
	"or run `stem license --activate <KEY>`."

// What a host shows whose license manager could not be built, for a cause that has no
// reason of its own.
const (
	licensingUnavailableMessage = "Licensing could not start on this host."
	licensingUnavailableHint    = "Check the service log (`stem logs`) for the licensing start-up error, fix it, " +
		"then restart the service."
)

// activationRefused is a refused activation or trial as the operator sees
// it, with its reason's message and next step.
func activationRefused(result *fndlicense.ActivationResult) error {
	return apierr.New(apierr.InvalidInput, result.Message, result.Hint).WithField("licenseKey")
}

// refuseActivation answers a refused activation. Without a reason of its own, saving
// it failed.
func (s *Server) refuseActivation(w http.ResponseWriter, r *http.Request, result *fndlicense.ActivationResult) {
	if result.Reason == "" {
		refuseLicense(w, r, notSaved(result), license.ReasonNotSaved, time.Time{})
		return
	}
	refuseLicense(w, r, activationRefused(result), result.Reason, result.ExpiresAt)
}

// refuseKey answers a refused key. Saving it can fail at its last step with the new license
// in place, and then the manager holds a license activated since began. A key that has a
// reason of its own keeps it: that license is another request's.
func (s *Server) refuseKey(
	w http.ResponseWriter, r *http.Request, result *fndlicense.ActivationResult, began time.Time,
) {
	held := s.licenseManager.GetState()
	if result.Reason == "" && held != nil && !held.ActivatedAt.Before(began) {
		refuseLicense(w, r, savedWithError(result), license.ReasonSavedWithError, time.Time{})
		return
	}
	s.refuseActivation(w, r, result)
}

// SavedStateRefuses is the license status when a trial was refused because of what is saved
// on this host: then the status has the reason, and the result does not.
func SavedStateRefuses(mgr *license.Manager, result *fndlicense.ActivationResult) (LicenseStatus, bool) {
	status := LicenseStatusOf(mgr)
	return status, !result.Success && result.Reason == "" && status.Reason != ""
}

// refuseTrial answers a refused trial.
func (s *Server) refuseTrial(w http.ResponseWriter, r *http.Request, result *fndlicense.ActivationResult) {
	if status, saved := SavedStateRefuses(s.licenseManager, result); saved {
		status.Message = messageWithoutFile(status)
		refuseForStatus(w, r, apierr.Precondition, status)
		return
	}
	s.refuseActivation(w, r, result)
}

// notSaved keeps the cause, which can name a file, for the log.
func notSaved(result *fndlicense.ActivationResult) error {
	return apierr.Wrap(errors.New(result.Message), apierr.Internal,
		"An error occurred while Stem was saving the license or trial, so it may not be saved.",
		"Run `stem logs` on this host to see why, and fix it. Then restart the service and look in Settings > License.")
}

// savedWithError keeps the disk's error for the log.
func savedWithError(result *fndlicense.ActivationResult) error {
	return apierr.Wrap(errors.New(result.Message), apierr.Internal,
		"The license was saved, but the disk reported an error.",
		"Restart the service and look in Settings > License. Run `stem logs` on this host to see the error.")
}

// refuseWithoutLicensing answers a license change on a host where licensing
// could not start.
func (s *Server) refuseWithoutLicensing(w http.ResponseWriter, r *http.Request) {
	refuseForStatus(w, r, apierr.Unavailable, licensingUnavailable(s.licenseError))
}

// refuseForStatus writes a refusal whose reason is the state of the license itself.
func refuseForStatus(w http.ResponseWriter, r *http.Request, code apierr.Code, status LicenseStatus) {
	refuseLicense(w, r, apierr.New(code, status.Message, status.Hint), status.Reason, status.ExpiresAt)
}

// refuseLicense writes a refusal with its reason beside the text, so that the
// page can say it in its own language.
func refuseLicense(
	w http.ResponseWriter, r *http.Request, cause error, reason fndlicense.Reason, expired time.Time,
) {
	refusal, id := apierr.Resolve(r.Context(), logging.Get(), cause)
	apierr.WriteJSON(w, r, logging.Get(), refusal.Code.HTTPStatus(), LicenseRefused{
		Code:      refusal.Code,
		Message:   refusal.Message,
		Hint:      refusal.Hint,
		Field:     refusal.Field,
		RequestID: id,
		Text:      refusal.Text,
		Reason:    reason,
		ExpiresAt: expired,
	})
}

// deactivateLicense removes the activation the daemon is holding.
func (s *Server) deactivateLicense(w http.ResponseWriter, r *http.Request) {
	if s.licenseManager == nil {
		s.refuseWithoutLicensing(w, r)
		return
	}
	if err := s.licenseManager.Deactivate(); err != nil {
		writeError(w, r, storageError(err, "the license removal"))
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
		s.refuseWithoutLicensing(w, r)
		return
	}

	var req LicenseActivateRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}
	if req.LicenseKey == "" {
		writeError(w, r, refuse(apierr.InvalidInput, i18n.RefusedLicenseKeyMissing, nil).WithField("licenseKey"))
		return
	}

	began := time.Now()
	result := s.licenseManager.Activate(req.LicenseKey)
	if !result.Success {
		s.refuseKey(w, r, result, began)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, result)
}

// handleLicenseTrial starts or checks trial status.
func (s *Server) handleLicenseTrial(w http.ResponseWriter, r *http.Request) {
	if s.licenseManager == nil {
		s.refuseWithoutLicensing(w, r)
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
			s.refuseTrial(w, r, result)
			return
		}
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, result)

	default:
		writeMethodNotAllowed(w, r)
	}
}
