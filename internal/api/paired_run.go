// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// pairedSession is a session with the paired reflector, as a run uses it.
type pairedSession interface {
	tcptest.Streams

	Done() <-chan struct{}
	Why() refsession.Reason
	Close() error
}

// farEndSession is one whose reflector sends a stream of its own.
type farEndSession interface {
	pairedSession
	twoway.Reflector
}

// executeOne runs one execution of a step, in a session with the paired reflector
// when the test needs one (ADR-0017). It starts nothing once ctx, the run, has ended.
func (s *Server) executeOne(
	ctx context.Context, exec testExecutor, target runDevice, testType string, cfg *modtypes.TestConfig,
) (*modtypes.Result, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !certify.NeedsPairing(testType) {
		return exec.Execute(testType, cfg)
	}
	if testType == certify.TestTCPThroughput && certify.BuildTCPConfig(cfg).BottleneckMbps == 0 {
		cfg.Params["bottleneck_mbps"] = float64(cfg.LinkBps) / bitsPerMegabit
	}
	session, err := onceForwarding(ctx, s, cfg.Interface, func() (pairedSession, error) {
		return s.reflectorSession(ctx, target, testType, cfg)
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()
	cfg.Params[certify.ParamPairedSession] = session.Key()
	cfg.Params[certify.ParamPairedStreams] = tcptest.Streams(session)
	if farEnd, ok := session.(farEndSession); ok {
		cfg.Params[certify.ParamPairedFarEnd] = twoway.Reflector(farEnd)
	}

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
		if dataplane.PortFailed(err) { // The session broke for want of a link.
			return nil, err
		}
		return nil, sessionEnded(session.Why())
	default:
	}
	if limited, ok := errors.AsType[*tcptest.WindowError](err); ok {
		return nil, windowRefused(limited)
	}
	if failure, failed := trialFailed(err); failed {
		return nil, &failureError{failure: failure, cause: err.Error()}
	}
	return result, err
}

// networkAskEvery is how long Stem waits between two attempts to reach a reflector.
const networkAskEvery = 250 * time.Millisecond

// onceForwarding repeats try while the reflector cannot be reached and iface's link has just
// come back from a restart that Stem caused: the switch may still hold the port.
func onceForwarding[T any](ctx context.Context, s *Server, iface string, try func() (T, error)) (T, error) {
	for {
		found, err := try()
		if err == nil || hasAnswered(err) || s.vlanTags.LinkReturns(iface) == 0 {
			return found, err
		}
		select {
		case <-ctx.Done():
			return found, err
		case <-time.After(networkAskEvery):
		}
	}
}

// hasAnswered reports whether err is what a reflector said, or shows that another one is there.
func hasAnswered(err error) bool {
	_, refused := errors.AsType[*refsession.RefusedError](err)
	_, unanswered := errors.AsType[*unansweredError](err)
	return refused || unanswered || errors.Is(err, refsession.ErrOtherReflector)
}

// runDevice is the saved device a run was started for, and the pairing it had
// then. The whole run keeps to both.
type runDevice struct {
	id string
	// paired is nil for a device that is not paired: only its address is known.
	paired *pairing.DevicePairing
}

// runDeviceOf is the device saved as id with its pairing. A pairing that cannot be read
// is an error: the device must not be tested as one that has none.
func (s *Server) runDeviceOf(id string) (runDevice, error) {
	paired, err := s.pairings.Device(id)
	switch {
	case err == nil:
		return runDevice{id: id, paired: &paired}, nil
	case errors.Is(err, pairing.ErrNotPaired):
		return runDevice{id: id}, nil
	default:
		return runDevice{}, pairingUnreadable(err)
	}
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
	ctx context.Context, target runDevice, testType string, cfg *modtypes.TestConfig,
) (pairedSession, error) {
	if err := s.unchanged(target); err != nil {
		return nil, deviceChanged(err)
	}
	return s.openSessionWith(ctx, *target.paired, testType, cfg)
}

// deviceChanged ends a step whose device is not the one the run was started for.
func deviceChanged(err error) error {
	return &failureError{
		failure: i18n.DeviceChanged.Failure(),
		cause:   "compare the device with the one the run started with: " + err.Error(),
	}
}

// proveDevice has the reflector at peer prove that it is the one the run was started
// for, that it would answer the step's frames, and that the step sends no more than it
// allows, before a test that anything at that address would answer. A probe has just done
// the first two and sends next to nothing. A TCP test has a session that proves it, and
// sends no test frames. The broadcast test's session is held to what the reflector allows.
func (s *Server) proveDevice(
	ctx context.Context, plan *runPlan, iface string, step RunPlanStep,
) (refsession.State, error) {
	if plan.Device.paired == nil || plan.StartedBy.probe || step.TestType == certify.TestTCPThroughput {
		return refsession.State{}, nil
	}
	if err := s.unchanged(plan.Device); err != nil {
		return refsession.State{}, deviceChanged(err)
	}
	code := plan.Device.paired.At(plan.Peer)
	vlanID := step.Config.marks(step.TestType).VLANID
	state, err := s.reflectorReady(ctx, iface, vlanID, code, plan.PeerPort, step.TestType)
	if err == nil && !certify.NeedsPairing(step.TestType) {
		err = allowedBy(state, []RunPlanStep{step}, iface, plan.Link)
	}
	if err != nil {
		return refsession.State{}, sessionRefused(err, code.Address)
	}
	return state, nil
}

// allowedBy refuses the first of steps that sends more than the reflector's link carries
// or its operator allows, as a session would. Its link has to be known: a loss on a
// slower one would read as a fault of the path.
func allowedBy(reflector refsession.State, steps []RunPlanStep, iface string, link linkspeed.Speed) error {
	const rounding = 1e-9
	plan := &runPlan{Link: link}
	for _, step := range steps {
		runs := stepFrameRuns(step)
		if len(runs) == 0 {
			runs = []frameRun{{}}
		}
		for _, run := range runs {
			cfg := plan.moduleConfig(iface, step, run)
			sends := float64(cfg.LinkBps) / bitsPerMegabit
			if load, ok := offeredLoad(step.TestType, cfg); ok {
				sends = load.Mbps * load.WireShare
			}
			sends /= 1 + rounding
			switch {
			case reflector.LinkMbps == 0:
				return &refsession.RefusedError{Reason: refsession.ReasonLinkUnknown}
			case reflector.MaxMbps > 0 && sends > reflector.MaxMbps:
				return &refsession.RefusedError{Reason: refsession.ReasonRate, Limit: reflector.MaxMbps}
			case sends > reflector.LinkMbps:
				return &refsession.RefusedError{Reason: refsession.ReasonLink, Limit: reflector.LinkMbps}
			}
		}
	}
	return nil
}

// reflectorReady has the reflector that code names prove itself over iface, on VLAN
// vlanID if that is not 0, and say that it runs with settings that answer testType's
// frames, sent from there to port.
func (s *Server) reflectorReady(
	ctx context.Context, iface string, vlanID uint16, code pairing.Code, port uint16, testType string,
) (refsession.State, error) {
	state, err := onceForwarding(ctx, s, iface, func() (refsession.State, error) {
		by, err := s.connectsBy(iface, vlanID)
		if err != nil {
			return refsession.State{}, err
		}
		return s.checkReflector(ctx, by, code)
	})
	switch {
	case err != nil:
		return state, err
	case !state.Running:
		return state, &refsession.RefusedError{Reason: refsession.ReasonIdle}
	}
	host, _, _ := net.SplitHostPort(code.Address)
	asked := state
	if testType == certify.TestRFC2889Broadcast {
		asked.Filter, asked.OUI = "", "" // Its session is answered whatever these are.
	}
	return state, answersNothing(asked, pathTo(iface, host, port))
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
	ctx context.Context, paired pairing.DevicePairing, testType string, cfg *modtypes.TestConfig,
) (pairedSession, error) {
	code := paired.At(cfg.Peer)
	by, err := s.connectsBy(cfg.Interface, cfg.VLAN.ID)
	if err != nil {
		return nil, err
	}
	dialer, err := s.dialFrom(by, code.Address)
	if err != nil {
		return nil, sessionRefused(err, code.Address)
	}
	request := refsession.Request{Test: refsession.TestBroadcast, RateMbps: float64(cfg.LinkBps) / bitsPerMegabit}
	switch testType {
	case certify.TestTCPThroughput:
		request = tcpRequest(cfg)
	case certify.TestTwoWay:
		request = certify.TwoWayRequest(cfg)
	default:
		iface, ifaceErr := net.InterfaceByName(cfg.Interface)
		if ifaceErr != nil {
			return nil, fmt.Errorf("read the test interface's address: %w", ifaceErr)
		}
		request.MAC, request.Duration = iface.HardwareAddr, certify.BroadcastTestTime(cfg)
	}
	client, err := refsession.OpenFrom(ctx, dialer, code, request)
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

const pairAgain = "Make a new pairing code on the reflector's Reflector page, then enter it here on the Devices page."

// sessionRefused explains a session that could not be opened.
func sessionRefused(err error, address string) error {
	return &failureError{
		failure: pairedFailure(err, address), cause: "open a session with the paired reflector: " + err.Error(),
	}
}

// pairedFailure is why the paired reflector at address, with its session port, did not
// do what it was asked.
func pairedFailure(err error, address string) i18n.Failure {
	if known, ok := errors.AsType[*failureError](err); ok {
		return known.failure
	}
	if unanswered, ok := errors.AsType[*unansweredError](err); ok {
		return unanswered.failure
	}
	refused, isRefusal := errors.AsType[*refsession.RefusedError](err)
	switch {
	case errors.Is(err, tcptest.ErrNoAddress):
		return i18n.NoIPv4.Failure()
	case errors.Is(err, refsession.ErrOtherReflector):
		host, _, _ := net.SplitHostPort(address)
		return i18n.OtherReflectorAt(host)
	case errors.Is(err, refsession.ErrSendsNothing):
		return i18n.SendsNothing.Failure()
	case isRefusal:
		return refusalFailure(refused)
	}
	return i18n.NotReachedAt(address)
}

// refusalFailure is why the paired reflector refused.
func refusalFailure(refused *refsession.RefusedError) i18n.Failure {
	switch refused.Reason {
	case refsession.ReasonCredentials:
		return i18n.RefusedCode.Failure()
	case refsession.ReasonBusy:
		return i18n.RefusedBusy.Failure()
	case refsession.ReasonEnding:
		return i18n.RefusedEnding.Failure()
	case refsession.ReasonIdle:
		return i18n.RefusedIdle.Failure()
	case refsession.ReasonRate:
		return i18n.OverRate(refused.Limit)
	case refsession.ReasonRateLow:
		return i18n.UnderRate(refused.Limit)
	case refsession.ReasonLink:
		return i18n.OverLink(refused.Limit)
	case refsession.ReasonLinkShared:
		return i18n.OverSharedLink(refused.Limit)
	case refsession.ReasonLinkUnknown:
		return i18n.RefusedLinkUnknown.Failure()
	case refsession.ReasonDuration:
		return i18n.OverTime((time.Duration(refused.Limit) * time.Second).Minutes())
	case refsession.ReasonStreams:
		return i18n.OverStreams(refused.Limit)
	case refsession.ReasonRequest, refsession.ReasonExceeded, refsession.ReasonFinished,
		refsession.ReasonExpired, refsession.ReasonQuiet, refsession.ReasonRevoked, refsession.ReasonDisconnect:
	}
	return i18n.Refused.Failure()
}

// windowRefused explains a TCP window one end does not allow.
func windowRefused(limited *tcptest.WindowError) error {
	return &failureError{
		failure: i18n.OverWindow(limited.Reflector, limited.Allowed, limited.Wanted),
		cause:   limited.Error(),
	}
}

// trialFailed is why a trial of a two-way test could not run at one of its ends.
func trialFailed(err error) (i18n.Failure, bool) {
	if errors.Is(err, twoway.ErrNothingCameBack) {
		return i18n.NothingBackFrom(refsession.TwoWayPort), true
	}
	failed, ok := errors.AsType[*refsession.TrialError](err)
	if !ok {
		return i18n.Failure{}, false
	}
	switch failed.Failure {
	case refsession.TrialNoPort:
		return i18n.PortHeldAtReflector(refsession.TwoWayPort), true
	case refsession.TrialNothingArrived:
		return i18n.NothingReached(refsession.TwoWayPort), true
	case refsession.TrialTwoTags:
		return i18n.TwoTags.Failure(), true
	case refsession.TrialLink:
		return i18n.TrialOverLink.Failure(), true
	case refsession.TrialFailed:
	}
	return i18n.FarEndFailed.Failure(), true
}

// sessionEnded explains a session that ended before its test did. What was
// measured by then is not a result.
func sessionEnded(why refsession.Reason) error {
	failure := i18n.SessionLost
	switch why {
	case refsession.ReasonRevoked:
		failure = i18n.SessionRevoked
	case refsession.ReasonIdle:
		failure = i18n.SessionStopped
	case refsession.ReasonExceeded, refsession.ReasonExpired:
		failure = i18n.SessionExceeded
	case refsession.ReasonLink, refsession.ReasonLinkShared, refsession.ReasonLinkUnknown:
		failure = i18n.SessionLink
	case refsession.ReasonDisconnect, refsession.ReasonQuiet, refsession.ReasonFinished,
		refsession.ReasonCredentials, refsession.ReasonBusy, refsession.ReasonEnding, refsession.ReasonRate,
		refsession.ReasonRateLow, refsession.ReasonDuration, refsession.ReasonStreams, refsession.ReasonRequest:
	}
	return &failureError{
		failure: failure.Failure(),
		cause:   "the session with the paired reflector ended during the test: " + string(why),
	}
}
