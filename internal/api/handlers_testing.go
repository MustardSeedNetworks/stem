// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

var errTestAlreadyRunning = errors.New("test already running")

// handleTestStart starts a test run via the module system.
func (s *Server) handleTestStart(w http.ResponseWriter, r *http.Request) {
	s.startTest(w, r)
	s.holdRunToToken()
}

func (s *Server) startTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	s.testRunMu.Lock()
	defer s.testRunMu.Unlock()

	var req TestStartRequest
	if !decodeJSONStrict(w, r, &req, maxRequestBodySize) {
		return
	}

	plan, planErr := newRunPlan("", req)
	if planErr != nil {
		// newRunPlan's own text names the step at fault ("unknown test
		// type: x", "select at least one test").
		writeError(w, r, apierr.Wrap(
			planErr,
			apierr.InvalidInput,
			"The run cannot be planned: "+planErr.Error()+".",
			"Choose one or more tests from the list (`stem list-tests` prints them), then start again.",
		).WithField("tests"))
		return
	}

	if !s.stepsAllowed(w, r, plan.Steps) {
		return
	}

	iface, ifaceErr := s.resolveTestInterface(req.Interface)
	if ifaceErr != nil {
		writeError(w, r, apierr.Invalid("interface",
			"No network interface is selected for this run.",
			"Choose the interface to test from in the run form, or pass `-i <interface>` to `stem test`."))
		return
	}

	// Re-validate interface exists before starting test (#42).
	if !s.validateInterfaceForTest(w, r, iface) {
		return
	}
	if s.refuseWithoutDataplane(w, r, "test start") {
		return
	}
	if approvalErr := s.requireApprovedInterface(iface); approvalErr != nil {
		writeError(w, r, approvalErr)
		return
	}

	if cirErr := checkCIRFitsTheLine(plan.Steps, s.lineRate(iface)); cirErr != nil {
		writeError(w, r, cirErr)
		return
	}

	if len(plan.Steps) == 1 && plan.Steps[0].Module == moduleReflector {
		s.startReflectorRequest(w, r, req, iface, plan.Steps[0])
		return
	}
	if plan.Peer == "" {
		writeError(w, r, apierr.Invalid("peer",
			"No peer is set: test traffic needs a reflector to send to.",
			"Enter the peer's IP address (a host running `stem reflect` or the Reflector page), then start again."))
		return
	}

	release, ok := s.acquireRunLock(w, r)
	if !ok {
		return
	}
	plan.Interface, plan.StartedBy = iface, s.startedBy(r)
	runID, beginErr := s.beginRunPlan(plan)
	if beginErr != nil {
		release()
		writeError(w, r, mapStartError(beginErr))
		return
	}

	logging.Info("Starting run plan",
		"suiteId", plan.ID,
		"steps", len(plan.Steps),
		"interface", iface,
	)
	s.startRunPlan(runID, iface, plan.ID, release)

	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, TestStartResponse{
		Status:  "started",
		SuiteID: plan.ID,
		Message: "Run plan started",
	})
}

// stepsAllowed reports whether every step is licensed and carries settings its
// test can honor. It answers the request with the first refusal.
func (s *Server) stepsAllowed(w http.ResponseWriter, r *http.Request, steps []RunPlanStep) bool {
	for _, step := range steps {
		if feature, gated := featureForTestType(step.TestType); gated && !s.hasFeature(feature) {
			s.sendFeatureGate(w, r, feature)
			return false
		}
		if frameErr := validateFrameSizes(step); frameErr != nil {
			writeError(w, r, apierr.Wrap(
				frameErr,
				apierr.InvalidInput,
				"The "+frameErr.Error()+".",
				fmt.Sprintf(
					"Set the frame size to at least %d bytes, or 0 for the test's default.",
					MinExtendedFrameSize,
				),
			).WithField("frameSize"))
			return false
		}
		if settingErr := cmp.Or(validateFrameLossStep(step), validateTestSettings(step)); settingErr != nil {
			writeError(w, r, settingErr)
			return false
		}
	}
	return true
}

func (s *Server) startReflectorRequest(
	w http.ResponseWriter,
	r *http.Request,
	req TestStartRequest,
	iface string,
	step RunPlanStep,
) {
	run := s.reflectorRunConfig(req, iface)
	if _, _, invalid := s.buildReflectorConfigUpdate(&run); invalid != nil {
		writeError(w, r, invalid)
		return
	}
	release, ok := s.acquireRunLock(w, r)
	if !ok {
		return
	}
	runID, err := s.beginTestRun(step.TestType, step.Module)
	if err != nil {
		release()
		writeError(w, r, mapStartError(err))
		return
	}
	s.attributeRun(iface, s.startedBy(r))
	// The only module that reaches this path is the reflector: a plan of one
	// step whose module is the reflector, checked by the caller.
	if execErr := s.executeReflector(run, release); execErr != nil {
		s.respondTestExecutionError(w, r, execErr, step.Module, step.TestType)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, TestStartResponse{Status: "started", SuiteID: runID})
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

// acquireRunLock takes a hold on the run lock for a run about to start. The
// only other holder is `stem update`, so a refusal means an update is
// installing and the run would measure a binary that is being replaced.
func (s *Server) acquireRunLock(w http.ResponseWriter, r *http.Request) (func(), bool) {
	release, err := s.holdRunLock()
	if err != nil {
		writeError(w, r, mapStartError(err))
		return nil, false
	}
	return release, true
}

// handleTestStop stops the current test or reflector.
func (s *Server) handleTestStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	if !s.stopRun("Run plan cancelled", func(runOrigin) bool { return true }) {
		writeError(w, r, apierr.New(apierr.Conflict,
			"No test or reflector is running, so there is nothing to stop.",
			"Refresh the page to see the current run state."))
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, StatusResponse{Status: statusStopped})
}

// stopRun stops the test or reflector in progress if which accepts where it
// came from, and reports whether it did. why is what the result of a test says.
func (s *Server) stopRun(why string, which func(runOrigin) bool) bool {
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
		exec.Stop()
		s.statsMu.Lock()
		s.markStoppedLocked()
		s.takeReflectorReleaseLocked()()
		s.statsMu.Unlock()
		logging.Info("Reflector stopped via API")
		return true
	}

	// Check if a test is running.
	if s.testStatus != statusRunning && s.testStatus != statusStarting {
		s.statsMu.Unlock()
		return false
	}

	execToCancel := s.activeTestExec
	s.activeTestExec = nil
	s.testRunID++
	s.testStatus = statusCancelled
	s.currentTest = ""
	s.currentRunID = ""
	s.currentModule = ""
	s.cancelRunPlanLocked(why)
	s.statsMu.Unlock()
	if cancellable, ok := execToCancel.(interface{ Cancel() }); ok {
		cancellable.Cancel()
	}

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
		s.cancelRunPlanLocked("Stem was stopped during this run")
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

// validateInterfaceForTest re-validates the interface exists before starting a test.
func (s *Server) validateInterfaceForTest(w http.ResponseWriter, r *http.Request, ifaceName string) bool {
	ifaces, err := netif.DetectInterfaces()
	if err != nil {
		writeError(w, r, mapStartError(err))
		return false
	}

	for _, iface := range ifaces {
		if iface.Name == ifaceName {
			return true
		}
	}

	writeError(w, r, interfaceMissing(ifaceName))
	return false
}

// beginTestRun reserves the daemon for a single-step run and returns the ID
// that names it. The caller reports that ID rather than re-deriving one from
// testRunID, which it could only read outside statsMu.
func (s *Server) beginTestRun(testType, module string) (string, error) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if s.testStatus == statusRunning || s.testStatus == statusStarting {
		return "", errTestAlreadyRunning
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
	if s.testStatus == statusRunning || s.testStatus == statusStarting {
		return 0, errTestAlreadyRunning
	}
	s.testStatus = statusStarting
	s.testError = runFailure{}
	s.runStartedAt = time.Now()
	plan.ID = s.newRunIDLocked()
	s.runPlan = plan
	s.runOrigin = runOrigin{
		id: plan.ID, iface: plan.Interface, peer: plan.Peer, peerPort: plan.PeerPort, startedBy: plan.StartedBy,
	}
	s.currentTest = plan.Steps[0].TestType
	s.currentModule = plan.Steps[0].Module
	s.testResult = nil
	return s.testRunID, nil
}

func (s *Server) respondTestExecutionError(
	w http.ResponseWriter,
	r *http.Request,
	execErr error,
	module, testType string,
) {
	s.statsMu.Lock()
	s.testStatus = statusError
	s.testError = classifyRunFailure(execErr)
	// Store a sanitized error message for internal state - don't leak details.
	s.testResult = &TestResultResponse{
		Status:   statusError,
		TestType: testType,
		Module:   module,
		Verdict:  modtypes.VerdictError,
		Error:    "Test execution failed",
		Message:  "",
		Data:     nil,
	}
	s.stampRunRecordLocked(s.testResult)
	s.statsMu.Unlock()

	logging.Warn("Test execution failed", "testType", testType, "module", module)
	writeError(w, r, mapStartError(execErr))
}
