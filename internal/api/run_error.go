// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"log/slog"
	"strings"

	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// runFailure is why a run failed and what to do about it, as reported on
// /api/v1/stats. It is never the raw error: that names sockets and internals
// and belongs in the daemon log, which keeps it for support.
type runFailure struct {
	// Failure is nil for a refusal that only a program can cause: that has no code.
	Failure *i18n.Failure
	Message string
	Hint    string
	// Unreachable is that the operating system found no way to the peer.
	Unreachable bool
}

// level is how the failure is logged. A reflector that does not answer or a missed
// criterion is a result; an error is a fault of Stem, or a cause it does not know.
func (r runFailure) level() slog.Level {
	if r.Failure != nil && (r.Failure.Is(i18n.TestFailed) || r.Failure.Is(i18n.RunInternalFault)) {
		return slog.LevelError
	}
	return slog.LevelWarn
}

// failed is the failure f, worded in English for who does not read codes.
func failed(f i18n.Failure) runFailure {
	text, err := f.Text(language.AmericanEnglish)
	if err != nil {
		logging.Error("a failure has no text", "code", string(f.Code), "error", err)
	}
	return runFailure{Failure: &f, Message: text.Message, Hint: text.Hint}
}

// failureError is an error whose failure is known where it is made. The log gets cause.
type failureError struct {
	failure i18n.Failure
	cause   string
}

func (e *failureError) Error() string { return e.cause }

// classifyRunFailure maps a failed run's error onto stem's own outcomes, then
// the operating system's, falling back to the generic failure rather than
// echoing the error. The sentinels are matched by text as well as identity:
// the error arrives through the cgo dataplane and module executors, which do
// not all wrap.
func classifyRunFailure(err error) runFailure {
	if known, ok := errors.AsType[*failureError](err); ok {
		return failed(known.failure)
	}
	if taken, ok := errors.AsType[*dataplane.AddressTakenError](err); ok {
		return failed(i18n.AddressTakenBy(taken.Address.String(), taken.User.String()))
	}
	switch {
	case matches(err, dataplane.ErrNoFramesReturned):
		return failed(i18n.NoReturn.Failure())
	case matches(err, dataplane.ErrNoNeighbor):
		return failed(i18n.NoNeighbor.Failure())
	case matches(err, dataplane.ErrNoRoute):
		return failed(i18n.NoRoute.Failure())
	case matches(err, vlantags.ErrLinkDropped):
		return failed(i18n.LinkDropped.Failure())
	case matches(err, vlantags.ErrNoLink):
		return failed(i18n.NoLinkFor(int(vlantags.LinkWait.Seconds())))
	case matches(err, dataplane.ErrPortGone):
		return failed(i18n.PortGone.Failure())
	case matches(err, dataplane.ErrPortOff):
		return failed(i18n.PortOff.Failure())
	case matches(err, dataplane.ErrLinkLost):
		return failed(i18n.LinkLost.Failure())
	case matches(err, dataplane.ErrProgramRemoved):
		return failed(i18n.ProgramRemoved.Failure())
	case matches(err, dataplane.ErrNotPromiscuous):
		return failed(i18n.NotPromiscuous.Failure())
	case matches(err, dataplane.ErrThroughputNoPassingRate):
		return failed(i18n.CriteriaNotMet.Failure())
	case matches(err, dataplane.ErrY1564NothingTransmitted), matches(err, dataplane.ErrNoTrialsRun):
		return failed(i18n.NothingSent.Failure())
	}
	if e := osCause(err); e != nil {
		why := runFailure{Message: e.Message, Hint: e.Hint}
		if e.Text != nil {
			why = failed(i18n.Failure{Code: i18n.Code(e.Text.Code), Values: e.Text.Values})
		}
		why.Unreachable = e.Code == apierr.Unreachable
		return why
	}
	return failed(i18n.TestFailed.Failure())
}

// onVLAN names the VLAN of step as a possible cause of a failure for want of an answer.
func (r runFailure) onVLAN(step RunPlanStep) runFailure {
	id := step.Config.marks(step.TestType).VLANID
	if id == 0 || r.Failure == nil {
		return r
	}
	return failed(r.Failure.OnVLAN(id))
}

func matches(err, target error) bool {
	return errors.Is(err, target) || strings.Contains(err.Error(), target.Error())
}

// classifyResultFailure is the cause of a run whose step measured and returned
// an unsuccessful result, from the result's own verdict and reason.
func classifyResultFailure(verdict modtypes.Verdict, why *i18n.Why) runFailure {
	switch {
	case why == nil:
	case why.Is(i18n.StepNotSent), why.Is(i18n.NoTrials):
		return failed(i18n.NothingSent.Failure())
	case why.Is(i18n.NothingReturned):
		return failed(i18n.NoReturn.Failure())
	case why.Is(i18n.BroadcastUnheard):
		return failed(i18n.NoBroadcast.Failure())
	}
	if verdict == modtypes.VerdictFail {
		return failed(i18n.CriteriaNotMet.Failure())
	}
	return failed(i18n.TestFailed.Failure())
}

// codeOfResult is the code kept with an unsuccessful result, or nil. A missed limit is no
// fault and has its judgement, and a code that only says "failed" would hide the result's
// own words.
func codeOfResult(result *TestResultResponse, why *i18n.Failure) *i18n.Failure {
	if result.Verdict == modtypes.VerdictFail || result.Error != "" && why.Is(i18n.TestFailed) {
		return nil
	}
	return why
}
