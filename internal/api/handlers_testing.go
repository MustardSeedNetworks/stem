// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/reflector"
)

var errTestAlreadyRunning = errors.New("test already running")

// handleTestStart starts a test run via the module system.
func (s *Server) handleTestStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var req TestStartRequest
	if !decodeTests(w, r, &req) {
		return
	}
	if s.updateWaits() {
		writeError(w, r, errUpdateWaits())
		return
	}
	started, err := s.startRun(req, s.startedBy(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, started)
}

// startRun starts the run req describes and returns once it is under way. The
// API and any caller in the daemon itself come through here, so each gets the
// same refusals, as errors an API answer can carry; by goes in the run's
// record, the zero requester for the daemon.
func (s *Server) startRun(req TestStartRequest, by requester) (TestStartResponse, error) {
	return s.startRunOn(nil, req, by)
}

// startRunOn is startRun for a device that the caller has already found, whichever is
// saved at the peer's address by now.
func (s *Server) startRunOn(target *runDevice, req TestStartRequest, by requester) (TestStartResponse, error) {
	started, err := s.launchRun(target, req, by)
	if err != nil {
		return TestStartResponse{}, err
	}
	// Once the run is registered and testRunMu is free again: its token may have
	// been revoked while it was starting.
	s.holdRunToToken()
	return started, nil
}

// planRun is newRunPlan with its refusal as the API answers it.
func planRun(req TestStartRequest) (*runPlan, error) {
	plan, err := newRunPlan("", req)
	if err != nil {
		// newRunPlan's own text names the step at fault ("unknown test
		// type: x", "select at least one test").
		return nil, apierr.Wrap(
			err,
			apierr.InvalidInput,
			"The run cannot be planned: "+err.Error()+".",
			"Choose one or more tests from the list (`stem list-tests` prints them), then start again.",
		).WithField("tests")
	}
	return plan, nil
}

func (s *Server) launchRun(target *runDevice, req TestStartRequest, by requester) (TestStartResponse, error) {
	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()

	plan, err := planRun(req)
	if err != nil {
		return TestStartResponse{}, err
	}
	iface, link, err := s.checkRun(req, plan.Steps)
	if err != nil {
		return TestStartResponse{}, err
	}

	if len(plan.Steps) == 1 && plan.Steps[0].Module == moduleReflector {
		runID, reflectErr := s.startReflectorRun(req, iface, plan.Steps[0], by)
		if reflectErr != nil {
			return TestStartResponse{}, reflectErr
		}
		return TestStartResponse{Status: "started", SuiteID: runID}, nil
	}
	if plan.Peer == "" {
		return TestStartResponse{}, apierr.Invalid("peer",
			"No peer is set: test traffic needs a reflector to send to.",
			"Enter the peer's IP address (a host running `stem reflect` or the Reflector page), then start again.")
	}

	if target != nil {
		plan.Device = *target
	} else if err = s.resolveDevice(plan); err != nil {
		return TestStartResponse{}, err
	}
	if err = s.checkPairedWay(plan, iface); err != nil {
		return TestStartResponse{}, err
	}

	release, err := s.holdRunLock()
	if err != nil {
		return TestStartResponse{}, mapStartError(err)
	}
	plan.Interface, plan.Link, plan.StartedBy = iface, link, by
	letGo := s.holdTags(plan)
	runID, err := s.beginRunPlan(plan)
	if err != nil {
		letGo()
		release()
		return TestStartResponse{}, mapStartError(err)
	}

	logging.Info("Starting run plan",
		"suiteId", plan.ID,
		"steps", len(plan.Steps),
		"interface", iface,
	)
	s.startRunPlan(runID, iface, plan.ID, func() {
		letGo()
		release()
	})
	return TestStartResponse{Status: "started", SuiteID: plan.ID, Message: "Run plan started"}, nil
}

// holdTags has one change of the card serve all steps of the plan, and one all devices of a
// campaign: a card may restart its link over it, and a switch then holds the port for a
// while. The function it returns ends that for a plan of its own.
func (s *Server) holdTags(plan *runPlan) func() {
	plan.freeSources = map[string]bool{}
	plan.stillAsFast = func(iface string) error { return s.stillAsFast(iface, plan.Link) }
	plan.onLinkWait = func(waiting bool) {
		s.statsMu.Lock()
		defer s.statsMu.Unlock()
		plan.WaitsForLink = waiting
	}
	plan.noLink = func(secondsLeft int) {
		s.statsMu.Lock()
		defer s.statsMu.Unlock()
		plan.NoLinkSeconds = secondsLeft
	}
	if active := s.activeCampaign.Load(); active != nil && active.id == plan.StartedBy.campaign {
		plan.tags = active.tags
		return func() {}
	}
	plan.tags = s.vlanTags.Hold()
	return plan.tags.End
}

// checkRun returns the interface a run goes out on and its link's speed, or the first reason that
// this install cannot run steps on it.
func (s *Server) checkRun(req TestStartRequest, steps []RunPlanStep) (string, linkspeed.Speed, error) {
	var link linkspeed.Speed
	if err := s.checkSteps(steps); err != nil {
		return "", link, err
	}
	iface, err := s.resolveTestInterface(req.Interface)
	if err != nil {
		return "", link, apierr.Invalid("interface",
			"No network interface is selected for this run.",
			"Choose the interface to test from in the run form, or pass `-i <interface>` to `stem test`.")
	}
	// Re-validate interface exists before starting test (#42).
	if err = checkInterfaceExists(iface); err != nil {
		return "", link, err
	}
	if err = s.requireDataplane("test start"); err != nil {
		return "", link, err
	}
	if err = s.requireApprovedInterface(iface); err != nil {
		return "", link, err
	}
	if len(steps) == 1 && steps[0].Module == moduleReflector {
		return iface, link, nil // It sends back what it gets, at the rate it gets it.
	}
	if link, err = s.linkSpeed(iface); err != nil {
		return "", link, err
	}
	port := readVLANPort(iface)
	for _, step := range steps {
		if err = port.check(step); err != nil {
			return "", link, err
		}
	}
	if err = checkLoads(steps, iface, link); err != nil {
		return "", link, err
	}
	settleRates(steps, iface, link)
	return iface, link, nil
}

// checkSteps returns the first step that is not licensed or carries settings
// its test cannot honor.
func (s *Server) checkSteps(steps []RunPlanStep) error {
	for _, step := range steps {
		if feature, gated := featureForTestType(step.TestType); gated && !s.hasFeature(feature) {
			return s.testNeedsPro(feature)
		}
		if frameErr := validateFrameSizes(step); frameErr != nil {
			return apierr.Wrap(
				frameErr,
				apierr.InvalidInput,
				"The "+frameErr.Error()+".",
				fmt.Sprintf(
					"Set the frame size to at least %d bytes, or 0 for the test's default.",
					MinExtendedFrameSize,
				),
			).WithField("frameSize")
		}
		if settingErr := cmp.Or(
			validateTestSettings(step),
			validateTaggedSizes(step),
		); settingErr != nil {
			return settingErr
		}
	}
	return nil
}

func (s *Server) startReflectorRun(
	req TestStartRequest, iface string, step RunPlanStep, by requester,
) (string, error) {
	run := s.reflectorRunConfig(req, iface)
	if _, _, invalid := s.buildReflectorConfigUpdate(&run); invalid != nil {
		return "", invalid
	}
	release, err := s.holdRunLock()
	if err != nil {
		return "", mapStartError(err)
	}
	runID, err := s.beginTestRun(step.TestType, step.Module)
	if err != nil {
		release()
		return "", mapStartError(err)
	}
	s.attributeRun(iface, by)
	// The only module that reaches this path is the reflector: a plan of one
	// step whose module is the reflector, checked by the caller.
	if err = s.executeReflector(run, release); err != nil {
		s.recordStartFailure(err, step.Module, step.TestType)
		return "", mapStartError(err)
	}
	return runID, nil
}

// reflectorRunConfig is what a requested reflector starts with: the filters the
// request carries, or the saved configuration under the requested profile.
func (s *Server) reflectorRunConfig(req TestStartRequest, iface string) ReflectorConfig {
	s.statsMu.RLock()
	run := s.reflectorConfig
	s.statsMu.RUnlock()
	run.Interface = iface
	if req.Profile != "" {
		run.Profile = req.Profile
	}
	if req.Reflector != nil {
		run.SignatureFilter = nil
		run.OUIFilter = req.Reflector.OUIFilter
		run.PortFilter = req.Reflector.PortFilter
	}
	return run
}

// stopRunning stops the running reflector. The caller holds reflectorMu.
func (s *Server) stopRunning(exec *reflector.Executor) {
	exec.Stop()
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	s.markStoppedLocked()
	s.takeReflectorReleaseLocked()()
}

// handleTestStop stops the current test or reflector.
func (s *Server) handleTestStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	stopped := s.stopRun(i18n.RunCancelled.Cause(), func(runOrigin) bool { return true })
	if !stopped {
		stopped = s.endWaitingCampaign(r.Context())
	}
	if !stopped {
		writeError(w, r, apierr.New(apierr.Conflict,
			"No test or reflector is running, so there is nothing to stop.",
			"Refresh the page to see the current run state."))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, StatusResponse{Status: statusStopped})
}

// stopRun stops the test or reflector in progress if which accepts where it
// came from, and reports whether it did. why is what the result of a test says.
func (s *Server) stopRun(why i18n.Cause, which func(runOrigin) bool) bool {
	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()
	s.reflectorMu.Lock()
	defer s.reflectorMu.Unlock()

	s.statsMu.Lock()
	if !which(s.runOrigin) {
		s.statsMu.Unlock()
		return false
	}
	testType := s.currentTest
	exec := s.reflectorExec

	// Check if reflector is running.
	if exec != nil && exec.IsRunning() {
		s.statsMu.Unlock()
		s.stopRunning(exec)
		logging.Info("Reflector stopped via API")
		return true
	}

	// Check if a test is running.
	if s.testStatus != statusRunning && s.testStatus != statusStarting {
		s.statsMu.Unlock()
		return false
	}

	s.abandonRunLocked()
	s.testStatus = statusCancelled
	s.currentTest = ""
	s.currentRunID = ""
	s.currentModule = ""
	s.cancelRunPlanLocked(why)
	s.statsMu.Unlock()

	logging.Info("Test cancelled", "testType", testType)
	return true
}

// markStoppedLocked records a run that was stopped rather than finished,
// including in the result the UI reads back.
//
// startReflector stores a result with Status "running" so the run is
// observable while it runs; the stop path used to leave it there, so
// /api/v1/test/result went on describing a run that had ended and the web UI
// — which only keeps a terminal result — showed "no tests running" straight
// after a real one (#1248). The captured data is kept: what the run measured
// is still what it measured.
//
// A copy is stored rather than the stored pointer mutated, because
// handleTestResult releases statsMu before serialising it.
//
// Callers must hold s.statsMu.
func (s *Server) markStoppedLocked() {
	s.testStatus = statusStopped
	s.currentTest = ""
	s.currentRunID = ""
	if s.runPlan != nil {
		// Only a shutdown stops a plan here; its finished steps are kept.
		s.cancelRunPlanLocked(i18n.RunStemStopped.Cause())
		return
	}
	if s.testResult != nil {
		stopped := *s.testResult
		stopped.Status = statusStopped
		s.stampRunRecordLocked(&stopped)
		s.testResult = &stopped
	}
}

// handleTestResult returns the result of the last completed test.
func (s *Server) handleTestResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r)
		return
	}

	s.statsMu.RLock()
	result := s.testResult
	status := s.testStatus
	currentTest := s.currentTest
	s.statsMu.RUnlock()

	if result != nil {
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, result)
		return
	}

	// No result available, return current status.
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, TestResultResponse{
		Status:   status,
		TestType: currentTest,
		Module:   "",
		Error:    "",
		Message:  "No test result available",
		Data:     nil,
	})
}

func (s *Server) resolveTestModule(testType string) (services.Module, error) {
	mod := services.GetModuleForTest(testType)
	if mod == nil {
		return nil, fmt.Errorf("unknown test type: %s", testType)
	}
	if !mod.CanRun(testType) {
		return nil, fmt.Errorf("module %s cannot run test type: %s", mod.Name(), testType)
	}
	return mod, nil
}

func (s *Server) resolveTestInterface(requested string) (string, error) {
	if requested != "" {
		return requested, nil
	}

	s.statsMu.RLock()
	iface := s.selectedIface
	s.statsMu.RUnlock()

	if iface == "" {
		return "", errors.New("no interface specified")
	}
	return iface, nil
}

// checkInterfaceExists refuses an interface this host does not have.
func checkInterfaceExists(name string) error {
	ifaces, err := netif.DetectInterfaces()
	if err != nil {
		return mapStartError(err)
	}
	for _, iface := range ifaces {
		if iface.Name == name {
			return nil
		}
	}
	return interfaceMissing(name)
}

// beginTestRun reserves the daemon for a single-step run and returns the ID
// that names it. The caller reports that ID rather than re-deriving one from
// testRunID, which it could only read outside statsMu.
func (s *Server) beginTestRun(testType, module string) (string, error) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if err := s.runsFreeLocked(""); err != nil {
		return "", err
	}
	s.testStatus = statusStarting
	s.testError = runFailure{}
	s.runStartedAt = time.Now()
	s.currentTest = testType
	s.currentModule = module
	s.testResult = nil
	s.runPlan = nil
	s.currentRunID = s.newRunIDLocked()
	s.runOrigin = runOrigin{id: s.currentRunID}
	return s.currentRunID, nil
}

func (s *Server) beginRunPlan(plan *runPlan) (uint64, error) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if err := s.runsFreeLocked(plan.StartedBy.campaign); err != nil {
		return 0, err
	}
	s.testStatus = statusStarting
	s.testError = runFailure{}
	s.runStartedAt = time.Now()
	plan.ID = s.newRunIDLocked()
	s.runPlan = plan
	s.runOrigin = runOrigin{
		id: plan.ID, iface: plan.Interface, peer: plan.Peer, peerPort: plan.PeerPort, device: plan.Device,
		startedBy: plan.StartedBy,
	}
	s.currentTest = plan.Steps[0].TestType
	s.currentModule = plan.Steps[0].Module
	s.testResult = nil
	return s.testRunID, nil
}

// recordStartFailure ends a run whose start failed.
func (s *Server) recordStartFailure(execErr error, module, testType string) {
	s.statsMu.Lock()
	s.testStatus = statusError
	s.testError = classifyRunFailure(execErr)
	// Store a sanitized error message for internal state - don't leak details.
	s.testResult = &TestResultResponse{
		Status:   statusError,
		TestType: testType,
		Module:   module,
		Verdict:  modtypes.VerdictError,
		Error:    s.testError.Message,
		Failure:  s.testError.Failure,
	}
	s.stampRunRecordLocked(s.testResult)
	s.statsMu.Unlock()

	logging.Warn("Test execution failed", "testType", testType, "module", module)
}
