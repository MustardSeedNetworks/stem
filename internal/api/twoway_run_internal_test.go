// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// sendingSession is a session whose reflector sends a stream of its own.
type sendingSession struct{ grantedSession }

func (sendingSession) StartTrial(context.Context, refsession.Trial) error { return nil }
func (sendingSession) Heard()                                             {}

func (sendingSession) TrialCounts(context.Context, uint32) (refsession.TrialCounts, error) {
	return refsession.TrialCounts{}, nil
}

type farEndExecutor struct {
	farEnd any
	err    error
}

func (e *farEndExecutor) Execute(_ string, cfg *modtypes.TestConfig) (*modtypes.Result, error) {
	e.farEnd = cfg.Params[certify.ParamPairedFarEnd]
	return &modtypes.Result{}, e.err
}
func (*farEndExecutor) Close() {}

func runInSession(t *testing.T, session pairedSession, exec testExecutor) (*modtypes.Result, error) {
	t.Helper()
	s := &Server{reflectorSession: func(
		context.Context, runDevice, string, *modtypes.TestConfig,
	) (pairedSession, error) {
		return session, nil
	}}
	return s.executeOne(
		t.Context(),
		exec,
		runDevice{},
		certify.TestTwoWay,
		&modtypes.TestConfig{Params: map[string]any{}},
	)
}

func TestTheTwoWayTestIsGivenTheFarEndOfItsSession(t *testing.T) {
	exec := &farEndExecutor{}
	if _, err := runInSession(
		t,
		sendingSession{},
		exec,
	); err != nil ||
		exec.farEnd != twoway.Reflector(sendingSession{}) {
		t.Errorf("far end %v, err %v; want the session", exec.farEnd, err)
	}
}

// Each fault has its own words, and none of them leaves a result behind.
func TestATrialThatFailedSaysWhy(t *testing.T) {
	port := fmt.Sprintf("port %d", refsession.TwoWayPort)
	seen := map[string]error{}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&refsession.TrialError{Failure: refsession.TrialNoPort}, port},
		{&refsession.TrialError{Failure: refsession.TrialNothingArrived}, port},
		{twoway.ErrNothingCameBack, port},
		{&refsession.TrialError{Failure: refsession.TrialTwoTags}, "VLAN tag"},
		{&refsession.TrialError{Failure: refsession.TrialLink}, "link"},
		{&refsession.TrialError{Failure: refsession.TrialFailed}, "reflector"},
	} {
		result, err := runInSession(t, sendingSession{}, &farEndExecutor{err: fmt.Errorf("start trial 3: %w", tc.err)})
		failure := classifyRunFailure(err)
		if result != nil || !strings.Contains(failure.Message+" "+failure.Hint, tc.want) {
			t.Errorf("%v: result %v, failure %+v; want no result and %q", tc.err, result, failure, tc.want)
		}
		if other := seen[failure.Message]; other != nil {
			t.Errorf("%v reads like %v: %q", tc.err, other, failure.Message)
		}
		seen[failure.Message] = tc.err
	}
}

func TestAnyOtherErrorIsNotATrialsFault(t *testing.T) {
	if failure, failed := trialFailed(errors.New("the interface is gone")); failed {
		t.Errorf("reads as %+v", failure)
	}
}
