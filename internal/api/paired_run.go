// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

// unknownLineRate is what the dataplane tests at when the driver does not say.
const unknownLineRate = 10_000_000_000

// pairedSession is a session with the paired reflector, as a run uses it.
type pairedSession interface {
	tcptest.Streams

	Done() <-chan struct{}
	Why() refsession.Reason
	Close() error
}

// executeOne runs one execution of a step, in a session with the paired reflector
// when the test needs one (ADR-0017).
func (s *Server) executeOne(
	exec testExecutor, testType string, cfg *modtypes.TestConfig,
) (*modtypes.Result, error) {
	if !certify.NeedsPairing(testType) {
		return exec.Execute(testType, cfg)
	}
	if testType == certify.TestTCPThroughput && certify.BuildTCPConfig(cfg).BottleneckMbps == 0 {
		cfg.Params["bottleneck_mbps"] = s.lineRateMbps(cfg.Interface)
	}
	session, err := s.reflectorSession(testType, cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()
	cfg.Params[certify.ParamPairedSession] = session.Key()
	cfg.Params[certify.ParamPairedStreams] = tcptest.Streams(session)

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
		return nil, sessionEnded(session.Why())
	default:
	}
	if limited, ok := errors.AsType[*tcptest.WindowError](err); ok {
		return nil, windowRefused(limited)
	}
	return result, err
}

// lineRateMbps is the rate of the interface, or what the dataplane tests at when
// the driver does not say.
func (s *Server) lineRateMbps(iface string) float64 {
	return float64(cmp.Or(s.lineRate(iface), unknownLineRate)) / bitsPerMegabit
}

// openPairedSession asks the paired reflector to serve one execution of a test.
func (s *Server) openPairedSession(testType string, cfg *modtypes.TestConfig) (pairedSession, error) {
	code, err := s.pairings.Reflector()
	if err != nil {
		return nil, fmt.Errorf("read the paired reflector: %w", err)
	}
	// The result is recorded under the run's peer, so that is where the paired
	// reflector has to be, whatever address the code names.
	_, port, err := net.SplitHostPort(code.Address)
	if err != nil {
		return nil, fmt.Errorf("read the paired reflector's address: %w", err)
	}
	code.Address = net.JoinHostPort(cfg.Peer, port)
	dialer := &net.Dialer{}
	request := refsession.Request{Test: refsession.TestBroadcast, RateMbps: s.lineRateMbps(cfg.Interface)}
	if testType == certify.TestTCPThroughput {
		if dialer, err = tcptest.Dialer(cfg.Interface); err != nil {
			return nil, err
		}
		request = s.tcpRequest(cfg)
	} else {
		iface, ifaceErr := net.InterfaceByName(cfg.Interface)
		if ifaceErr != nil {
			return nil, fmt.Errorf("read the test interface's address: %w", ifaceErr)
		}
		request.MAC, request.Duration = iface.HardwareAddr, certify.BroadcastTestTime(cfg)
	}
	client, err := refsession.OpenFrom(context.Background(), dialer, code, request)
	if err != nil {
		return nil, sessionRefused(err, code.Address)
	}
	return client, nil
}

// tcpRequest is the session the TCP throughput test asks for.
func (s *Server) tcpRequest(cfg *modtypes.TestConfig) refsession.Request {
	test := certify.BuildTCPConfig(cfg)
	request := refsession.Request{
		Test:     refsession.TestTCP,
		RateMbps: s.lineRateMbps(cfg.Interface),
		Streams:  tcptest.StreamsNeeded(test.Streams),
		Duration: tcptest.TimeNeeded(test),
	}
	if s.reportedLineRate(cfg.Interface) == 0 { // Then the operator gave the path's.
		request.RateMbps = test.BottleneckMbps
	}
	return request
}

// requirePairing refuses a test that needs a paired reflector when there is none,
// before any of the run has started.
func (s *Server) requirePairing(testType string) error {
	if !certify.NeedsPairing(testType) {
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

// sessionError is why a test had no session with the paired reflector, in words
// for the operator.
type sessionError struct {
	failure runFailure
	cause   string
}

func (e *sessionError) Error() string { return e.cause }

// stepFailureText is what a step without a result says. Any error but a
// session's may name internals, and is only logged.
func stepFailureText(err error) string {
	if session, ok := errors.AsType[*sessionError](err); ok {
		return session.failure.Message
	}
	return "Test execution failed"
}

const pairAgain = "Make a new pairing code on the reflector's Reflector page, then enter it here on the Certify page."

// sessionRefused explains a session that could not be opened.
func sessionRefused(err error, address string) error {
	failure := runFailure{
		Message: "The paired reflector could not be reached.",
		Hint: "Check that the peer is the paired reflector's address, that Stem runs there with pairing on, and that its " +
			"firewall allows TCP to " + address + ".",
	}
	refused, isRefusal := errors.AsType[*refsession.RefusedError](err)
	switch {
	case errors.Is(err, refsession.ErrOtherReflector):
		host, _, _ := net.SplitHostPort(address)
		failure.Message = "The reflector at " + host + " is not the one you paired with."
		failure.Hint = "Enter the paired reflector's address as the peer. If that is its address, its pairing code was " +
			"replaced or another device is answering there. If you replaced the code, pair again with the new one."
	case isRefusal && refused.Reason == refsession.ReasonCredentials:
		failure.Message = "The reflector does not accept this pairing code."
		failure.Hint = pairAgain
	case isRefusal && refused.Reason == refsession.ReasonBusy:
		failure.Message = "The reflector is in use by another test master."
		failure.Hint = "Its Reflector page shows who is using it, and until when."
	case isRefusal && refused.Reason == refsession.ReasonIdle:
		failure.Message = "The paired reflector is not running."
		failure.Hint = "Start it on its Reflector page, then run the test again."
	case isRefusal && refused.Reason == refsession.ReasonRate:
		failure.Message = fmt.Sprintf("This test sends at line rate, and the reflector allows %g Mbps.", refused.Limit)
		failure.Hint = "Make a new pairing code on the reflector with a higher rate limit, or none."
	case isRefusal && refused.Reason == refsession.ReasonDuration:
		failure.Message = fmt.Sprintf(
			"This test could take longer than the %g minutes the reflector allows.",
			(time.Duration(refused.Limit) * time.Second).Minutes(),
		)
		failure.Hint = "Choose a shorter duration."
	case isRefusal:
		failure.Message = "The reflector refused the test: " + refused.Error() + "."
		failure.Hint = "Check that both computers run the same version of Stem."
	}
	return &sessionError{failure: failure, cause: "open a session with the paired reflector: " + err.Error()}
}

// windowRefused explains a TCP window one end does not allow.
func windowRefused(limited *tcptest.WindowError) error {
	message := limited.Error()
	return &sessionError{
		failure: runFailure{
			Message: strings.ToUpper(message[:1]) + message[1:] + ".",
			Hint: "Choose a smaller window, or 0 to leave it to the operating system. On Linux, net.core.rmem_max and " +
				"net.core.wmem_max set the limit.",
		},
		cause: message,
	}
}

// sessionEnded explains a session that ended before its test did. What was
// measured by then is not a result.
func sessionEnded(why refsession.Reason) error {
	failure := runFailure{
		Message: "The connection to the paired reflector was lost during the test.",
		Hint:    "Check the path to the reflector, then run the test again.",
	}
	switch why {
	case refsession.ReasonRevoked:
		failure.Message = "Pairing was turned off, or its code replaced, on the reflector during the test."
		failure.Hint = pairAgain
	case refsession.ReasonIdle:
		failure.Message = "The paired reflector was stopped during the test."
		failure.Hint = "Start it on its Reflector page, then run the test again."
	case refsession.ReasonExceeded, refsession.ReasonExpired:
		failure.Message = "The reflector ended the test: it passed the rate or the time agreed."
		failure.Hint = "Run the test again. If it happens again, run `stem support-bundle` and report it."
	case refsession.ReasonDisconnect, refsession.ReasonQuiet, refsession.ReasonFinished,
		refsession.ReasonCredentials, refsession.ReasonBusy, refsession.ReasonRate,
		refsession.ReasonDuration, refsession.ReasonStreams, refsession.ReasonRequest:
	}
	return &sessionError{
		failure: failure,
		cause:   "the session with the paired reflector ended during the test: " + string(why),
	}
}
