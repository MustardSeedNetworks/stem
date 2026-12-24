// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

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
	exec testExecutor, target runDevice, testType string, cfg *modtypes.TestConfig,
) (*modtypes.Result, error) {
	if !certify.NeedsPairing(testType) {
		return exec.Execute(testType, cfg)
	}
	if testType == certify.TestTCPThroughput && certify.BuildTCPConfig(cfg).BottleneckMbps == 0 {
		cfg.Params["bottleneck_mbps"] = float64(cfg.LinkBps) / bitsPerMegabit
	}
	session, err := s.reflectorSession(target, testType, cfg)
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

// runDevice is the saved device a run was started for, and the pairing it had
// then. The whole run keeps to both.
type runDevice struct {
	id string
	// paired is nil for a device that is not paired: only its address is known.
	paired *pairing.DevicePairing
}

// fingerprint is the certificate that every test of the run requires, "" without one.
func (d runDevice) fingerprint() string {
	if d.paired == nil {
		return ""
	}
	return d.paired.Fingerprint
}

// openPairedSession asks the reflector the run was started for to serve one
// execution of a test. A device that was removed or paired again since ends the
// step: its results would be about another reflector.
func (s *Server) openPairedSession(
	target runDevice, testType string, cfg *modtypes.TestConfig,
) (pairedSession, error) {
	if err := s.unchanged(target); err != nil {
		return nil, deviceChanged(err)
	}
	return s.openSessionWith(*target.paired, testType, cfg)
}

// deviceChanged ends a step whose device is not the one the run was started for.
func deviceChanged(err error) error {
	return &sessionError{
		failure: runFailure{
			Message: "The device changed during the run.",
			Hint:    "It was removed, or its pairing was changed. Check it on the Devices page, then run the test again.",
		},
		cause: "compare the device with the one the run started with: " + err.Error(),
	}
}

// proveDevice has the reflector at peer prove that it is the one the run was started
// for, before a test that anything at that address would answer. A session proves it for
// the tests that have one, and a probe has just done this.
func (s *Server) proveDevice(plan *runPlan, iface, testType string) error {
	if plan.Device.paired == nil || plan.StartedBy.probe || certify.NeedsPairing(testType) {
		return nil
	}
	if err := s.unchanged(plan.Device); err != nil {
		return deviceChanged(err)
	}
	code := plan.Device.paired.At(plan.Peer)
	if err := s.reflectorReady(context.Background(), iface, code); err != nil {
		return sessionRefused(err, code.Address)
	}
	return nil
}

// reflectorReady has the reflector that code names prove itself over iface, and say that
// it runs.
func (s *Server) reflectorReady(ctx context.Context, iface string, code pairing.Code) error {
	state, err := s.checkReflector(ctx, iface, code)
	if err == nil && !state.Running {
		return &refsession.RefusedError{Reason: refsession.ReasonIdle}
	}
	return err
}

// unchanged compares the pairing with the one the run started with. A device that is
// removed takes its pairing with it.
func (s *Server) unchanged(target runDevice) error {
	if target.paired == nil {
		return pairing.ErrNotPaired
	}
	now, err := s.pairings.Device(target.id)
	if err != nil {
		return err
	}
	if now != *target.paired {
		return errors.New("it was paired again")
	}
	return nil
}

func (s *Server) openSessionWith(
	paired pairing.DevicePairing, testType string, cfg *modtypes.TestConfig,
) (pairedSession, error) {
	code := paired.At(cfg.Peer)
	dialer, err := s.dialFrom(cfg.Interface, code.Address)
	if err != nil {
		return nil, sessionRefused(err, code.Address)
	}
	request := refsession.Request{Test: refsession.TestBroadcast, RateMbps: float64(cfg.LinkBps) / bitsPerMegabit}
	if testType == certify.TestTCPThroughput {
		request = tcpRequest(cfg)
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
func tcpRequest(cfg *modtypes.TestConfig) refsession.Request {
	test := certify.BuildTCPConfig(cfg)
	return refsession.Request{
		Test:     refsession.TestTCP,
		RateMbps: test.BottleneckMbps,
		Streams:  tcptest.StreamsNeeded(test.Streams),
		Duration: tcptest.TimeNeeded(test),
	}
}

// resolveDevice finds the device a run is for, once, before any of the run has
// started. It refuses a run with a test that needs a paired reflector when none is
// saved at the peer. The reflector's certificate, not the address, then decides
// whether the right one answers there.
func (s *Server) resolveDevice(plan *runPlan) error {
	needsPairing := slices.ContainsFunc(plan.Steps, func(step RunPlanStep) bool {
		return certify.NeedsPairing(step.TestType)
	})
	target, err := s.devices.At(plan.Peer, plan.PeerPort)
	if err == nil {
		plan.Device.id = target.ID
	}
	if err == nil {
		var paired pairing.DevicePairing
		if paired, err = s.pairings.Device(target.ID); err == nil {
			plan.Device.paired = &paired
		} else if !needsPairing && !errors.Is(err, pairing.ErrNotPaired) {
			// Not a device without a pairing: it must not be tested as one.
			return pairingUnreadable(err)
		}
	}
	switch {
	case errors.Is(err, device.ErrUnusable):
		return s.deviceError(err) // The peer may be a paired device.
	case err == nil, !needsPairing:
		return nil
	case errors.Is(err, device.ErrNotFound):
		return apierr.Wrap(err, apierr.InvalidInput, "This test needs a paired reflector, and no device is saved at "+
			net.JoinHostPort(plan.Peer, strconv.Itoa(int(plan.PeerPort)))+".",
			"Save the device and pair it on the Devices page.").WithField("peer")
	default:
		return apierr.Wrap(err, apierr.InvalidInput, "This test needs a paired reflector, and the device at "+
			plan.Peer+" is not paired.", pairAgain).WithField("peer")
	}
}

// pairingUnreadable refuses to test a device whose pairing is there and cannot be read.
func pairingUnreadable(err error) error {
	return apierr.Wrap(err, apierr.Unavailable, "Stem cannot read this device's pairing, so it was not tested.",
		"On the Devices page, forget the pairing, then pair the device again.")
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

const pairAgain = "Make a new pairing code on the reflector's Reflector page, then enter it here on the Devices page."

// sessionRefused explains a session that could not be opened.
func sessionRefused(err error, address string) error {
	return &sessionError{
		failure: pairedFailure(err, address), cause: "open a session with the paired reflector: " + err.Error(),
	}
}

// pairedFailure is why the paired reflector at address, with its session port, did not
// do what it was asked, in words for the operator.
func pairedFailure(err error, address string) runFailure {
	failure := runFailure{
		Message: "The paired reflector could not be reached.",
		Hint: "Check that the peer is the paired reflector's address, that the test interface leads to it, that Stem runs " +
			"there with pairing on, and that its firewall allows TCP to " + address + ".",
	}
	refused, isRefusal := errors.AsType[*refsession.RefusedError](err)
	switch {
	case errors.Is(err, tcptest.ErrNoAddress):
		failure.Message = "The test interface has no IPv4 address."
		failure.Hint = "Give it one in the reflector's network, or choose another interface, then run the test again."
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
	case isRefusal && refused.Reason == refsession.ReasonEnding:
		failure.Message = "The reflector is still ending the last test."
		failure.Hint = "Run the test again in a minute. If it goes on, restart Stem on the reflector: its log says " +
			"what it is waiting for."
	case isRefusal && refused.Reason == refsession.ReasonIdle:
		failure.Message = "The paired reflector is not running."
		failure.Hint = "Start it on its Reflector page, then run the test again."
	case isRefusal && refused.Reason == refsession.ReasonRate:
		failure.Message = fmt.Sprintf("This test sends at line rate, and the reflector allows %g Mbps.", refused.Limit)
		failure.Hint = "Make a new pairing code on the reflector with a higher rate limit, or none."
	case isRefusal && refused.Reason == refsession.ReasonLink:
		failure.Message = fmt.Sprintf("This test sends more than the reflector's %g Mbps link carries.", refused.Limit)
		failure.Hint = fmt.Sprintf(
			"Enter %g Mbps as the speed of this computer's interface, or as the path's rate in a "+
				"TCP test, then run it again.",
			refused.Limit,
		)
	case isRefusal && refused.Reason == refsession.ReasonLinkUnknown:
		failure.Message = "The reflector does not know how fast its link is."
		failure.Hint = "On the reflector, enter it beside the interface on the Reflector page, or run " +
			"`stem interface speed`. Then run the test again."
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
	return failure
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
		refsession.ReasonCredentials, refsession.ReasonBusy, refsession.ReasonEnding, refsession.ReasonRate,
		refsession.ReasonLink, refsession.ReasonLinkUnknown,
		refsession.ReasonDuration, refsession.ReasonStreams, refsession.ReasonRequest:
	}
	return &sessionError{
		failure: failure,
		cause:   "the session with the paired reflector ended during the test: " + string(why),
	}
}
