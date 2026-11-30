// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"strings"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr/classify"

	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// runFailure is why a run failed and what to do about it, as reported on
// /api/v1/stats. It is never the raw error: that names sockets and internals
// and belongs in the daemon log, which keeps it for support.
type runFailure struct {
	Message string
	Hint    string
}

// Stem's own run outcomes. The operating-system causes (privilege, a missing
// interface, an address in use, an unreachable peer) are foundation classify's;
// these are the ones only stem knows.
var (
	// failureGeneric is a run that failed for a reason nothing recognised.
	failureGeneric = runFailure{
		Message: "The test failed.",
		Hint:    "Check the step results, and the daemon log (`stem logs`) for the cause.",
	}
	// failureInternalFault is the run that never produced a measurement
	// because the daemon itself faulted: a supervised panic in the dataplane
	// (#1336). Distinct from failureGeneric, which points at the network.
	failureInternalFault = runFailure{
		Message: "The run stopped on an internal fault in stem.",
		Hint:    "Retry once. If it fails again, run `stem support-bundle` and report it.",
	}
	// failureCriteriaNotMet is a run that measured and missed its acceptance
	// criteria (#1463): nothing faulted, and the step's own result says which
	// criterion failed.
	failureCriteriaNotMet = runFailure{
		Message: "The test ran and did not meet its acceptance criteria.",
		Hint:    "Open the step results to see which criterion failed, then adjust the load or the criteria.",
	}
	// failureNothingSent is a step that put no frame on the wire, so it
	// measured nothing (#1482). A frame larger than the interface MTU is the
	// usual reason.
	failureNothingSent = runFailure{
		Message: "The test transmitted no frames.",
		Hint:    "Check the frame sizes against the interface MTU, then run again.",
	}
	// failureNoReturn is a peer that sent nothing back.
	failureNoReturn = runFailure{
		Message: "The peer returned no frames.",
		Hint: "Check that the peer is running a reflector on the same profile and port, " +
			"and that the path between them carries the traffic.",
	}
)

// classifyRunFailure maps a failed run's error onto stem's own outcomes, then
// the operating system's, falling back to the generic failure rather than
// echoing the error. The sentinels are matched by text as well as identity:
// the error arrives through the cgo dataplane and module executors, which do
// not all wrap.
func classifyRunFailure(err error) runFailure {
	switch {
	case matches(err, dataplane.ErrNoFramesReturned):
		return failureNoReturn
	case matches(err, dataplane.ErrThroughputNoPassingRate):
		return failureCriteriaNotMet
	case matches(err, dataplane.ErrY1564NothingTransmitted):
		return failureNothingSent
	}
	if e := classify.Cause(err); e != nil {
		return runFailure{Message: e.Message, Hint: e.Hint}
	}
	return failureGeneric
}

func matches(err, target error) bool {
	return errors.Is(err, target) || strings.Contains(err.Error(), target.Error())
}

// classifyResultFailure is the cause of a run whose step measured and returned
// an unsuccessful result, from the result's own failure text.
func classifyResultFailure(failure string) runFailure {
	if strings.Contains(failure, dataplane.ErrY1564NothingTransmitted.Error()) {
		return failureNothingSent
	}
	return failureCriteriaNotMet
}
