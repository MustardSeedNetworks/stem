// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// unknownLineRate is what the dataplane tests at when the driver does not say.
const unknownLineRate = 10_000_000_000

// pairedSession is a session with the paired reflector, as a run uses it.
type pairedSession interface {
	ID() uint32
	Done() <-chan struct{}
	Why() refsession.Reason
	Close() error
}

// executeOne runs one execution of a step, in a session with the paired reflector
// when the test needs one (ADR-0017).
func (s *Server) executeOne(
	exec testExecutor, testType string, cfg *modtypes.TestConfig,
) (*modtypes.Result, error) {
	if testType != certify.TestRFC2889Broadcast {
		return exec.Execute(testType, cfg)
	}
	session, err := s.broadcastSession(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()
	cfg.Params[certify.ParamPairedSession] = session.ID()

	// Frames sent after the session ends are not answered and would read as loss.
	finished := make(chan struct{})
	go func() {
		select {
		case <-session.Done():
			if cancellable, ok := exec.(interface{ Cancel() }); ok {
				cancellable.Cancel()
			}
		case <-finished:
		}
	}()
	result, err := exec.Execute(testType, cfg)
	close(finished)
	select {
	case <-session.Done():
		return nil, fmt.Errorf("the session with the paired reflector ended during the test: %s", session.Why())
	default:
		return result, err
	}
}

// openBroadcastSession asks the paired reflector to answer the broadcast frames
// that cfg's interface sends.
func (s *Server) openBroadcastSession(cfg *modtypes.TestConfig) (pairedSession, error) {
	code, err := s.pairings.Reflector()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, certify.ErrNotPaired
	}
	if err != nil {
		return nil, fmt.Errorf("read the paired reflector: %w", err)
	}
	iface, err := net.InterfaceByName(cfg.Interface)
	if err != nil {
		return nil, fmt.Errorf("read the test interface's address: %w", err)
	}
	client, err := refsession.Open(context.Background(), code, refsession.Request{
		Test:     refsession.TestBroadcast,
		MAC:      iface.HardwareAddr,
		Duration: certify.BroadcastTestTime(cfg),
		RateMbps: float64(cmp.Or(s.lineRate(cfg.Interface), unknownLineRate)) / bitsPerMegabit,
	})
	if err != nil {
		return nil, err
	}
	return client, nil
}

// requirePairing refuses a test that needs a paired reflector when there is none,
// before any of the run has started.
func (s *Server) requirePairing(testType string) error {
	if testType != certify.TestRFC2889Broadcast {
		return nil
	}
	if _, err := s.pairings.Reflector(); err != nil {
		return apierr.Wrap(
			err,
			apierr.InvalidInput,
			"This test needs a reflector that this computer is paired with.",
			"Make a pairing code on the reflector's Reflector page, then enter it here on the Certify page.",
		).WithField("tests")
	}
	return nil
}
