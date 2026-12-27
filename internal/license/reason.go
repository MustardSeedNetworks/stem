// SPDX-License-Identifier: BUSL-1.1

package license

import fnd "github.com/MustardSeedNetworks/roots/pkg/license"

// Why a saved license or trial is not in force, beside the reasons roots gives.
const (
	// ReasonTrialEnded is a trial that reached its end.
	ReasonTrialEnded fnd.Reason = "trial_ended"
	// ReasonTrialStart is a trial whose start is missing or in the future, as
	// when the clock was set back.
	ReasonTrialStart fnd.Reason = "trial_start"
	// ReasonUnreadable is a license file that cannot be read.
	ReasonUnreadable fnd.Reason = "unreadable"
	// ReasonNotInForce is a saved license with no reason of its own.
	ReasonNotInForce fnd.Reason = "not_in_force"
	// ReasonUnavailable is licensing that could not start, for a cause that has
	// no reason of its own.
	ReasonUnavailable fnd.Reason = "unavailable"
	// ReasonNotSaved is a key or trial that was accepted, but saving it failed.
	ReasonNotSaved fnd.Reason = "not_saved"
	// ReasonSavedWithError is a key that was saved although the disk reported an error.
	ReasonSavedWithError fnd.Reason = "saved_with_error"
)

// Reasons are all the reasons that Stem gives.
func Reasons() []fnd.Reason {
	return append(fnd.Reasons(),
		ReasonTrialEnded, ReasonTrialStart, ReasonUnreadable, ReasonNotInForce, ReasonUnavailable,
		ReasonNotSaved, ReasonSavedWithError)
}
