// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/apierr/classify"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// runFailure is why a run failed and what to do about it, as reported on
// /api/v1/stats. It is never the raw error: that names sockets and internals
// and belongs in the daemon log, which keeps it for support.
type runFailure struct {
	Message string
	Hint    string
}

// level is how the failure is logged. A reflector that does not answer or a missed
// criterion is a result; an error is a fault of Stem, or a cause it does not know.
func (f runFailure) level() slog.Level {
	if f == outcomeGeneric.failure() || f == outcomeInternalFault.failure() {
		return slog.LevelError
	}
	return slog.LevelWarn
}

// runOutcome is one of stem's own run outcomes. The operating-system causes
// (privilege, a missing interface, an address in use, an unreachable peer) are
// roots classify's; these are the ones only stem knows.
type runOutcome int

const (
	// outcomeGeneric is a run that failed for a reason nothing recognised.
	outcomeGeneric runOutcome = iota
	// outcomeInternalFault is the run that never produced a measurement
	// because the daemon itself faulted: a supervised panic in the dataplane
	// (#1336). Distinct from outcomeGeneric, which points at the network.
	outcomeInternalFault
	// outcomeCriteriaNotMet is a run that measured and missed its acceptance
	// criteria (#1463): nothing faulted, and the step's own result says which
	// criterion failed.
	outcomeCriteriaNotMet
	// outcomeNothingSent is a step that put no frame on the wire, so it
	// measured nothing (#1482). A frame larger than the interface MTU is the
	// usual reason.
	outcomeNothingSent
	// outcomeNoReturn is a peer that sent nothing back.
	outcomeNoReturn
	// outcomeNoNeighbor is a peer, or the gateway to it, that did not answer
	// on the local network.
	outcomeNoNeighbor
	// outcomeNoBroadcast is a paired reflector that heard no broadcast frame.
	outcomeNoBroadcast
	// outcomeNotPromiscuous is a port that would not take every frame.
	outcomeNotPromiscuous
	// outcomeLinkDropped is this computer's own link, which Stem restarted and which did not
	// come back.
	outcomeLinkDropped
)

// failure is what the operator is told about the outcome.
func (o runOutcome) failure() runFailure {
	switch o {
	case outcomeInternalFault:
		return runFailure{
			Message: "The run stopped on an internal fault in stem.",
			Hint:    "Retry once. If it fails again, run `stem support-bundle` and report it.",
		}
	case outcomeCriteriaNotMet:
		return runFailure{
			Message: "The test ran and did not meet its acceptance criteria.",
			Hint:    "Open the step results to see which criterion failed, then adjust the load or the criteria.",
		}
	case outcomeNothingSent:
		return runFailure{
			Message: "The test transmitted no frames.",
			Hint:    "Check the frame sizes against the interface MTU, then run again.",
		}
	case outcomeNoReturn:
		return runFailure{
			Message: "The peer returned no frames.",
			Hint: "Check that the reflector is running, that its address and port are right, and that its profile " +
				"is not NetAlly, which does not answer Stem. Then check that the path carries UDP to that port.",
		}
	case outcomeNoNeighbor:
		return runFailure{
			Message: "Nothing answered at the peer's address on the local network.",
			Hint: "Check that the peer is switched on and connected, and that its address and the interface are right. " +
				"For a peer in another network, check the gateway.",
		}
	case outcomeNoBroadcast:
		return runFailure{
			Message: "No broadcast frame was answered.",
			Hint: "Check that the reflector's test port is on the same network as this one, with no router between them, " +
				"and whether the switch blocks or limits broadcasts.",
		}
	case outcomeNotPromiscuous:
		return runFailure{
			Message: "The system refused to let Stem receive every frame on the port.",
			Hint: "Without that, the network card can drop the answers from a VLAN that this computer has no interface on. " +
				"Give this computer a VLAN interface on the port and leave the VLAN address out, " +
				"or allow Stem to open packet sockets (CAP_NET_RAW).",
		}
	case outcomeLinkDropped:
		return runFailure{
			Message: "This computer's link did not come back after Stem changed a setting of its network card.",
			Hint:    "Check the cable and the port that it is connected to, then run the test again.",
		}
	case outcomeGeneric:
	}
	return runFailure{
		Message: "The test failed.",
		Hint:    "Check the step results, and the daemon log (`stem logs`) for the cause.",
	}
}

// classifyRunFailure maps a failed run's error onto stem's own outcomes, then
// the operating system's, falling back to the generic failure rather than
// echoing the error. The sentinels are matched by text as well as identity:
// the error arrives through the cgo dataplane and module executors, which do
// not all wrap.
func classifyRunFailure(err error) runFailure {
	if session, ok := errors.AsType[*sessionError](err); ok {
		return session.failure
	}
	if taken, ok := errors.AsType[*dataplane.AddressTakenError](err); ok {
		return addressTaken(taken)
	}
	switch {
	case matches(err, dataplane.ErrNoFramesReturned):
		return outcomeNoReturn.failure()
	case matches(err, dataplane.ErrNoNeighbor):
		return outcomeNoNeighbor.failure()
	case matches(err, vlantags.ErrLinkDropped):
		return outcomeLinkDropped.failure()
	case matches(err, dataplane.ErrNotPromiscuous):
		return outcomeNotPromiscuous.failure()
	case matches(err, dataplane.ErrThroughputNoPassingRate):
		return outcomeCriteriaNotMet.failure()
	case matches(err, dataplane.ErrY1564NothingTransmitted), matches(err, dataplane.ErrNoTrialsRun):
		return outcomeNothingSent.failure()
	}
	if e := classify.Cause(err); e != nil {
		return runFailure{Message: e.Message, Hint: e.Hint}
	}
	return outcomeGeneric.failure()
}

func addressTaken(e *dataplane.AddressTakenError) runFailure {
	return runFailure{
		Message: fmt.Sprintf("The address %s is already in use on the VLAN: %s answered for it.", e.Address, e.User),
		Hint: "Enter an address that nothing uses there, neither another device nor another port of this computer. " +
			"Some routers answer for every address. Then give this computer a VLAN interface on the port instead, " +
			"and leave the address out.",
	}
}

func matches(err, target error) bool {
	return errors.Is(err, target) || strings.Contains(err.Error(), target.Error())
}

// classifyResultFailure is the cause of a run whose step measured and returned
// an unsuccessful result, from the result's own verdict and failure text.
func classifyResultFailure(verdict modtypes.Verdict, failure string) runFailure {
	for text, outcome := range map[string]runOutcome{
		dataplane.ErrY1564NothingTransmitted.Error(): outcomeNothingSent,
		dataplane.ErrNoTrialsRun.Error():             outcomeNothingSent,
		dataplane.ErrNoFramesReturned.Error():        outcomeNoReturn,
		dataplane.ErrNoBroadcastAnswered.Error():     outcomeNoBroadcast,
	} {
		if strings.Contains(failure, text) {
			return outcome.failure()
		}
	}
	if verdict == modtypes.VerdictFail {
		return outcomeCriteriaNotMet.failure()
	}
	return outcomeGeneric.failure()
}
