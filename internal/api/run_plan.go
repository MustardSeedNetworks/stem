// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/supervise"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

const (
	stepPending = "pending"
	stepRunning = "running"
	stepPassed  = "passed"
	stepFailed  = "failed"
	// stepInconclusive is a step that measured and had nothing to judge the
	// measurement against. It does not stop the plan.
	stepInconclusive = "inconclusive"
	// stepNotJudged is a stored step that an earlier version judged.
	stepNotJudged = "notJudged"
	stepSkipped   = "skipped"

	// runPlanWorker names the supervised worker in the log line an operator
	// reads when a run faults.
	runPlanWorker = "run-plan"
)

// errNoResult reports an executor that returned neither a result nor an error.
var errNoResult = errors.New("test returned no result")

// maxPlanSteps is how many tests one run may hold, more than twice as many as
// there are test types. A run is stored, shown and reported as one record.
const maxPlanSteps = 50

type runPlan struct {
	ID              string
	Peer            string
	PeerPort        uint16
	Device          runDevice
	Interface       string
	Link            linkspeed.Speed // read when the run started
	StartedBy       requester
	tags            *vlantags.Hold
	stillAsFast     func(iface string) error // whether the link carries what the plan paces against
	onLinkWait      func(waiting bool)
	freeSources     map[string]bool // modtypes.VLAN.FreeSources
	WaitsForLink    bool            // a test waits for the port's link, which Stem restarted
	noLink          func(secondsLeft int)
	NoLinkSeconds   int // how much longer the next test waits for the port's link, 0 for not at all
	Steps           []RunPlanStep
	Current         int
	Complete        int
	StepStarted     time.Time
	StepElapsedSec  int64
	StepEstimateSec *int64
}

func newRunPlan(id string, request TestStartRequest) (*runPlan, error) {
	if len(request.Tests) == 0 {
		return nil, errors.New("select at least one test")
	}
	if len(request.Tests) > maxPlanSteps {
		return nil, fmt.Errorf("select at most %d tests for one run; this one has %d", maxPlanSteps, len(request.Tests))
	}
	steps := make([]RunPlanStep, len(request.Tests))
	for i, stepRequest := range request.Tests {
		module := services.GetModuleForTest(stepRequest.TestType)
		if module == nil || !module.CanRun(stepRequest.TestType) {
			return nil, fmt.Errorf("unknown test type: %s", stepRequest.TestType)
		}
		steps[i] = RunPlanStep{
			TestType: stepRequest.TestType,
			Module:   module.Name(),
			Status:   stepPending,
			Config:   stepRequest.Config,
		}
	}
	peerPort := request.PeerPort
	if peerPort == 0 {
		peerPort = DefaultPortFilter
	}
	return &runPlan{ID: id, Peer: strings.TrimSpace(request.Peer), PeerPort: peerPort, Steps: steps, Current: -1}, nil
}

// startRunPlan launches the run plan under a supervisor. The plan executes
// the dataplane, which is where a fault becomes a Go panic (a nil executor
// state, an out-of-range index in a parsed frame): before #1336 this was a
// bare `go s.runTestPlan(...)`, so that panic killed the daemon and systemd
// restarted it with every other in-flight run lost. Supervised, the panic is
// one log line and a failed run, and the daemon keeps serving.
//
// The group holds one worker with [supervise.Fatal] because a run is not
// restartable: repeating a measurement the operator did not ask for twice
// would be worse than reporting the failure. runPlanFailed records it.
//
// release drops the plan's run-lock hold once the worker has returned, not
// when the run's status turns terminal: a cancelled step keeps driving the
// dataplane until its executor notices, and an update must not start under it.
func (s *Server) startRunPlan(runID uint64, iface string, suiteID string, release func()) {
	// The suite id rides on the supervisor's own logger so the single line it
	// writes when the worker faults already identifies the run; a second line
	// from runPlanFailed adding it would report one fault twice.
	log := logging.WithComponentLogger(runPlanWorker).With("suiteId", suiteID)
	group := supervise.New(log)
	group.Add(runPlanWorker, supervise.Fatal, func(context.Context) error {
		s.runTestPlan(runID, iface)
		return nil
	})
	group.Start(context.Background())

	go func() {
		defer release()
		if group.Wait() != nil {
			s.runPlanFailed(runID)
		}
	}()
}

// runPlanFailed records a run that ended in a supervised fault rather than in
// a result. The running step is marked failed and the rest skipped, exactly
// as an executor error would (finishPlanStep), so the UI and `stem test`
// read one vocabulary for "this run did not produce a measurement". The
// operator-visible cause never carries the panic value: the supervisor has
// already logged that line, and a raw panic string is not a diagnosis. This
// function writes nothing to the log for the same reason.
func (s *Server) runPlanFailed(runID uint64) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if s.testRunID != runID || s.runPlan == nil {
		return
	}
	current := s.runPlan.Current
	if current >= 0 && current < len(s.runPlan.Steps) {
		step := &s.runPlan.Steps[current]
		step.Status = stepFailed
		fault := failed(i18n.InternalFault.Failure())
		step.Error, step.Failure = fault.Message, fault.Failure
		step.Result = stepResponse(*step, &modtypes.Result{Verdict: modtypes.VerdictError, Reason: step.Error})
		s.runPlan.StepElapsedSec = int64(time.Since(s.runPlan.StepStarted).Seconds())
	}
	for later := current + 1; later < len(s.runPlan.Steps); later++ {
		s.runPlan.Steps[later].Status = stepSkipped
	}
	s.testStatus = statusError
	s.testError = failed(i18n.InternalFault.Failure())
	s.currentTest = ""
	s.currentRunID = ""
	s.currentModule = ""
	s.testResult = s.planResult(modtypes.VerdictError, "Run plan failed")
}

func (s *Server) runTestPlan(runID uint64, iface string) {
	ctx, end := context.WithCancel(context.Background())
	defer end()
	s.statsMu.Lock()
	plan := s.runPlan
	if plan == nil || s.testRunID != runID {
		s.statsMu.Unlock()
		return
	}
	s.endRun = end
	s.statsMu.Unlock()

	for index := range plan.Steps {
		step, started := s.startPlanStep(runID, index)
		if !started {
			return
		}
		result, err := s.executePlanStep(ctx, plan, iface, step)
		if !s.finishPlanStep(runID, index, result, err) {
			return
		}
	}
	s.finishRunPlan(runID)
}

func (s *Server) startPlanStep(runID uint64, index int) (RunPlanStep, bool) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if s.testRunID != runID || s.runPlan == nil {
		return RunPlanStep{}, false
	}
	step := &s.runPlan.Steps[index]
	step.Status = stepRunning
	s.runPlan.Current = index
	s.runPlan.StepStarted = time.Now()
	s.runPlan.StepElapsedSec = 0
	s.runPlan.StepEstimateSec = estimateStepSeconds(*step)
	s.currentTest = step.TestType
	s.currentModule = step.Module
	s.testStatus = statusRunning
	return *step, true
}

// abandonRunLocked ends the run in progress wherever it is, also while a test's session
// with its reflector is still opening. Callers hold statsMu.
func (s *Server) abandonRunLocked() {
	s.testRunID++
	if s.endRun != nil {
		s.endRun()
		s.endRun = nil
	}
}

func (s *Server) executePlanStep(
	ctx context.Context,
	plan *runPlan,
	iface string,
	step RunPlanStep,
) (*TestResultResponse, error) {
	resolver := s.testExecutorResolver()
	if resolver == nil {
		resolver = services.Factory
	}
	factory, ok := resolver(step.Module)
	if !ok {
		return nil, fmt.Errorf("executor not implemented for module: %s", step.Module)
	}
	if err := s.requireApprovedInterface(iface); err != nil {
		plan.dropProgram(iface)
		return nil, err
	}
	if plan.Current > 0 {
		// Somebody may be moving a cable.
		if err := s.vlanTags.AwaitLink(ctx, iface, plan.noLink); err != nil {
			return nil, err
		}
	}
	if step.TestType == certify.TestTCPThroughput {
		plan.dropProgram(iface) // A card receives the system's own TCP more slowly with one.
	}
	exec, err := factory(iface)
	if err != nil {
		return nil, fmt.Errorf("create %s executor: %w", step.Module, err)
	}
	defer exec.Close()

	cancel := func() {
		if cancellable, can := exec.(interface{ Cancel() }); can {
			cancellable.Cancel()
		}
	}
	defer context.AfterFunc(ctx, cancel)()

	link := s.watchLink(iface, linkCheckEvery, plan.Link, cancel)
	response, execErr := s.measureStep(ctx, exec, plan, iface, step)
	if fell := link.finding(); fell != nil {
		// Whatever the test says of being cut short, this is why.
		execErr = fell
	}
	if response != nil {
		response.FarEndUnchecked = plan.Device.paired == nil
		response.DeviceProven = plan.Device.paired != nil // Or measureStep had none.
	}
	return withPacketPath(exec, response), execErr
}

// measureStep runs a step at each of its frame sizes.
func (s *Server) measureStep(
	ctx context.Context, exec testExecutor, plan *runPlan, iface string, step RunPlanStep,
) (*TestResultResponse, error) {
	if err := s.linkIsBack(ctx, iface, plan.onLinkWait); err != nil {
		return nil, err
	}
	reflector, err := s.proveDevice(ctx, plan, iface, step)
	if err != nil {
		return nil, err
	}
	config := func(run frameRun) *modtypes.TestConfig {
		cfg := plan.moduleConfig(iface, step, run)
		cfg.VLAN.KeptByFarEnd, cfg.DSCP.KeptByFarEnd = reflector.KeepsTags, reflector.KeepsDSCP
		return cfg
	}
	runs := stepFrameRuns(step)
	if len(runs) == 0 {
		if err = s.stillAsFast(iface, plan.Link); err != nil {
			return nil, err
		}
		result, execErr := s.executeOne(ctx, exec, plan.Device, step.TestType, config(frameRun{}))
		if result == nil {
			return nil, execErr
		}
		response := stepResponse(step, result)
		response.Criteria, response.VLAN, response.DSCP = result.Criteria, result.VLAN, result.DSCP
		return response, execErr
	}
	return s.executeEachFrameSize(ctx, exec, plan, iface, step, runs, config)
}

// dropProgram takes the XDP program that stays on the port between the run's tests off.
func (p *runPlan) dropProgram(iface string) {
	if p.tags != nil {
		p.tags.DropProgram(iface)
	}
}

// packetPathReporter is a test master executor that can say which packet path
// its runs took (ADR-0014 §4).
type packetPathReporter interface {
	PacketPath() (packetpath.PacketPath, bool)
}

// withPacketPath records in a step's result the packet path its executor ran
// on, when the executor knows it.
func withPacketPath(exec testExecutor, response *TestResultResponse) *TestResultResponse {
	reporter, ok := exec.(packetPathReporter)
	if response == nil || !ok {
		return response
	}
	if path, known := reporter.PacketPath(); known {
		response.PacketPath = &path
	}
	return response
}

// FrameSizeResult is one frame size's measurement within a step that measures
// several. A mixed-size stream's row has FrameSize 0, Mix "IMIX" or "EMIX", its
// mean frame size, and a note of what its figures cover.
type FrameSizeResult struct {
	FrameSize    uint32           `json:"frameSize"`
	Mix          string           `json:"mix,omitempty"`
	AvgFrameSize float64          `json:"avgFrameSize,omitempty"`
	Note         string           `json:"note,omitempty"`
	Verdict      modtypes.Verdict `json:"verdict"`
	Reason       string           `json:"reason,omitempty"`
	// VLAN is what became of the VLAN tag on the frames, whose size counts it.
	VLAN *modtypes.TagResult `json:"vlan,omitempty"`
	// DSCP is what became of the DSCP value in the IPv4 headers.
	DSCP *modtypes.DSCPResult `json:"dscp,omitempty"`
	Data any                  `json:"data,omitempty"`
}

// frameRun is one execution of a step: a fixed frame size, or a mix.
type frameRun struct {
	size  uint32
	mix   []modtypes.FrameMixEntry
	label string // "IMIX" or "EMIX" for a mix
}

// name is how an error message refers to the run.
func (r frameRun) name() string {
	if r.mix != nil {
		return r.label
	}
	return fmt.Sprintf("frame size %d", r.size)
}

// executeEachFrameSize runs the step once per selected size, because the
// modules measure one size per call. A size whose verdict fails is still a
// measurement, so the remaining sizes run; an execution error ends the step
// with the sizes measured so far.
func (s *Server) executeEachFrameSize(
	ctx context.Context,
	exec testExecutor,
	plan *runPlan,
	iface string,
	step RunPlanStep,
	runs []frameRun,
	config func(frameRun) *modtypes.TestConfig,
) (*TestResultResponse, error) {
	measured := frameSizeResults{worst: modtypes.VerdictPass}
	for _, run := range runs {
		if err := s.stillAsFast(iface, plan.Link); err != nil {
			if len(measured.rows) == 0 {
				return nil, err
			}
			return measured.response(step), err
		}
		result, execErr := s.executeOne(ctx, exec, plan.Device, step.TestType, config(run))
		if result != nil {
			measured.add(run, result)
		}
		if execErr != nil {
			if len(measured.rows) == 0 {
				return nil, execErr
			}
			return measured.response(step), execErr
		}
	}
	return measured.response(step), nil
}

// frameSizeResults gathers a step's executions into the step's one result.
type frameSizeResults struct {
	rows []FrameSizeResult
	// worst is the step's verdict, and reason the reason the first execution to
	// reach it gave.
	worst  modtypes.Verdict
	reason string
	why    *i18n.Why
	// criteria are the same for every size.
	criteria modtypes.Criteria
}

// measured is data, or nil for the empty list of a test that measured nothing: an
// answer leaves out what there is none of.
func measured(data any) any {
	if list := reflect.ValueOf(data); list.Kind() == reflect.Slice && list.Len() == 0 {
		return nil
	}
	return data
}

func (r *frameSizeResults) add(run frameRun, result *modtypes.Result) {
	row := FrameSizeResult{
		FrameSize: run.size,
		Verdict:   modtypes.OverallVerdict(result.Verdict),
		Reason:    result.Reason,
		VLAN:      result.VLAN,
		DSCP:      result.DSCP,
		Data:      measured(result.Data),
	}
	if run.mix != nil {
		row.Mix = run.label
		row.AvgFrameSize = modtypes.FrameMixMean(run.mix)
		row.Note = "One stream of interleaved frame sizes. Rate, delay and loss cover the whole mix, not each size."
	}
	r.rows = append(r.rows, row)
	if result.Criteria != nil {
		r.criteria = result.Criteria
	}
	if overall := modtypes.OverallVerdict(r.worst, row.Verdict); overall != r.worst {
		r.worst = overall
		r.because(run, result)
	}
}

// because keeps why the result of run is what the step's verdict goes by.
func (r *frameSizeResults) because(run frameRun, result *modtypes.Result) {
	why := result.Why
	switch {
	case why == nil && result.Reason != "":
		r.reason, r.why = run.name()+": "+result.Reason, nil
		return
	case why == nil:
		why = new(i18n.NoVerdict.Why())
	}
	at := *why
	at.FrameSize, at.Mix = run.size, run.label
	r.reason, r.why = at.String(), &at
}

func (r *frameSizeResults) response(step RunPlanStep) *TestResultResponse {
	response := stepResponse(step, &modtypes.Result{Verdict: r.worst, Reason: r.reason, Why: r.why, Data: r.rows})
	response.Criteria = r.criteria
	tags, values := make([]*modtypes.TagResult, len(r.rows)), make([]*modtypes.DSCPResult, len(r.rows))
	for i, row := range r.rows {
		tags[i], values[i] = row.VLAN, row.DSCP
	}
	response.VLAN, response.DSCP = modtypes.CombineTags(tags...), modtypes.CombineDSCP(values...)
	return response
}

func stepResponse(step RunPlanStep, result *modtypes.Result) *TestResultResponse {
	response := &TestResultResponse{
		Status:   statusCompleted,
		TestType: step.TestType,
		Module:   step.Module,
		Verdict:  result.Verdict,
		Why:      result.Why,
		Data:     measured(result.Data),
	}
	if result.Verdict == "" {
		none := i18n.NoVerdict.Why()
		response.Verdict, response.Error, response.Why = modtypes.VerdictError, none.String(), &none
		return response
	}
	if result.Verdict == modtypes.VerdictInconclusive {
		response.Message = result.Reason
	} else {
		response.Error = result.Reason
	}
	return response
}

// stepStatusOf is the status of a finished step. Only an explicit pass passes.
func stepStatusOf(verdict modtypes.Verdict) string {
	switch verdict {
	case modtypes.VerdictPass:
		return stepPassed
	case modtypes.VerdictInconclusive:
		return stepInconclusive
	case modtypes.VerdictFail, modtypes.VerdictError, modtypes.VerdictNotJudged:
	}
	return stepFailed
}

// stepFrameSizes is the list of frame sizes a step measures, one call per
// size, or nil when the step configures a single size. RFC 2544 runs each of
// its tests at every selected size (RFC 2544 §26), and the Y.1564 form, which
// configures MEF too, selects several.
func stepFrameSizes(step RunPlanStep) []uint32 {
	if step.Config == nil {
		return nil
	}
	switch {
	case IsRFC2544Test(step.TestType) && step.Config.RFC2544 != nil:
		return step.Config.RFC2544.FrameSizes
	case IsServiceActivationTest(step.TestType) && step.Config.Y1564 != nil:
		return step.Config.Y1564.FrameSizes
	default:
		return nil
	}
}

// stepFrameMix is the mixed-size stream a step measures after its fixed
// sizes, and the row label it is reported under; nil when it has none.
func stepFrameMix(step RunPlanStep) ([]modtypes.FrameMixEntry, string) {
	if step.Config == nil {
		return nil, ""
	}
	switch {
	case IsRFC2544Test(step.TestType) && step.Config.RFC2544 != nil:
		return step.Config.RFC2544.Imix, imixLabel
	case IsServiceActivationTest(step.TestType) && step.Config.Y1564 != nil:
		return step.Config.Y1564.Emix, emixLabel
	default:
		return nil, ""
	}
}

// stepFrameRuns is every execution a step makes: one per selected size, then
// the mix, if any. Empty means one run at the step's single size.
func stepFrameRuns(step RunPlanStep) []frameRun {
	sizes := stepFrameSizes(step)
	runs := make([]frameRun, 0, len(sizes)+1)
	for _, size := range sizes {
		runs = append(runs, frameRun{size: size})
	}
	if mix, label := stepFrameMix(step); mix != nil {
		runs = append(runs, frameRun{mix: mix, label: label})
	}
	return runs
}

// stepExecutions is stepFrameRuns, with the one run at the step's single size.
func stepExecutions(step RunPlanStep) []frameRun {
	if runs := stepFrameRuns(step); len(runs) > 0 {
		return runs
	}
	return []frameRun{{}}
}

// moduleConfig builds the module's config for one execution. A run with
// neither a size nor a mix leaves the step's own single size, or the module
// default.
func (p *runPlan) moduleConfig(iface string, step RunPlanStep, run frameRun) *modtypes.TestConfig {
	cfg := convertToModuleConfig(iface, step.TestType, step.Config)
	cfg.Peer = p.Peer
	cfg.PeerPort = p.PeerPort
	if p.tags != nil {
		cfg.VLAN.Card = checkedCard{Hold: p.tags, stillAsFast: p.stillAsFast}
		cfg.VLAN.OnWait, cfg.VLAN.FreeSources = p.onLinkWait, p.freeSources
	}
	cfg.PacketSocket = p.StartedBy.probe
	if run.size > 0 {
		cfg.FrameSize = run.size
	}
	cfg.FrameMix = run.mix
	if cfg.FrameSize == 0 {
		cfg.FrameSize = max(usualFrameSize(step.TestType), smallestFrameSize+cfg.VLAN.Bytes())
	}
	cfg.LinkBps = uint64(math.Round(p.Link.MbpsFor(wireFrameSize(step.TestType, cfg)) * bitsPerMegabit))
	return cfg
}

// usualFrameSize is what a test of one frame size sends when nobody chose one.
func usualFrameSize(testType string) uint32 {
	switch {
	case isRFC2889Test(testType):
		return smallestFrameSize
	case isTSNTest(testType), isProbeTest(testType):
		return smallestTimedFrameSize
	default:
		return defaultFrameSize
	}
}

// wireFrameSize is the mean size of the frames an execution sends.
func wireFrameSize(testType string, cfg *modtypes.TestConfig) float64 {
	switch {
	case cfg.FrameMix != nil:
		return modtypes.FrameMixMean(cfg.FrameMix)
	case isPathCheckTest(testType):
		return certify.PathCheckFrameSize(cfg)
	default:
		return float64(cfg.FrameSize)
	}
}

func (s *Server) finishPlanStep(
	runID uint64,
	index int,
	result *TestResultResponse,
	err error,
) bool {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if s.testRunID != runID || s.runPlan == nil {
		return false
	}
	step := &s.runPlan.Steps[index]
	s.runPlan.StepElapsedSec = int64(time.Since(s.runPlan.StepStarted).Seconds())
	if errors.Is(err, errLinkFell) {
		s.stopSlowerRunLocked(step, index, result, err)
		return false
	}
	measured := result
	switch {
	case result == nil:
		err = cmp.Or(err, errNoResult)
		result = stepResponse(
			*step,
			&modtypes.Result{Verdict: modtypes.VerdictError, Reason: classifyRunFailure(err).Message},
		)
	case err != nil:
		result.Verdict = modtypes.VerdictError
	}
	if result.Verdict == modtypes.VerdictError {
		takeMarks(result, modtypes.EndedInError)
	}
	step.Status = stepStatusOf(result.Verdict)
	step.Result = result
	if step.Status == stepFailed {
		var logCause string
		if err != nil {
			logCause = err.Error()
			s.testError = endStep(step, err, measured)
		} else {
			logCause = "test returned an unsuccessful result: " + result.Error
			step.Error = result.Error
			s.testError = classifyResultFailure(result.Verdict, result.Why).onVLAN(*step)
			step.Failure = codeOfResult(result, s.testError.Failure)
		}
		for later := index + 1; later < len(s.runPlan.Steps); later++ {
			s.runPlan.Steps[later].Status = stepSkipped
		}
		s.testStatus = statusError
		s.currentTest = ""
		s.currentRunID = ""
		s.currentModule = ""
		s.testResult = s.planResult(result.Verdict, "Run plan failed")
		logging.Get().Log(
			context.Background(),
			s.testError.level(),
			"Run plan step failed",
			"suiteId",
			s.runPlan.ID,
			"testType",
			step.TestType,
			"error",
			logCause,
		)
		return false
	}
	s.runPlan.Complete++
	s.testResult = s.planResult("", "Run plan in progress")
	return true
}

// endStep keeps why the step came to no result, and measured is what it had by then, or nil.
func endStep(step *RunPlanStep, err error, measured *TestResultResponse) runFailure {
	why := classifyRunFailure(err).onVLAN(*step)
	step.Error, step.Failure = why.Message, why.Failure
	switch {
	case why.Failure == nil:
		step.Hint, step.Unreachable = why.Hint, why.Unreachable
	case measured != nil:
		if step.Failure = codeOfResult(measured, why.Failure); step.Failure == nil {
			step.Error = cmp.Or(measured.Error, why.Message)
		}
	}
	return why
}

// stopSlowerRunLocked ends a run at step index, before it sends anything more than its
// link now carries. That is no fault of what was tested, so the run has no verdict.
func (s *Server) stopSlowerRunLocked(step *RunPlanStep, index int, result *TestResultResponse, err error) {
	why := classifyRunFailure(err)
	message := why.Message
	step.Failure = why.Failure
	if result == nil {
		result = stepResponse(*step, &modtypes.Result{Verdict: modtypes.VerdictInconclusive, Reason: message})
	}
	unjudged(result, message)
	step.Status, step.Result = stepInconclusive, result
	for later := index + 1; later < len(s.runPlan.Steps); later++ {
		s.runPlan.Steps[later].Status = stepSkipped
	}
	s.testStatus = statusCompleted
	s.currentTest = ""
	s.currentRunID = ""
	s.currentModule = ""
	s.testResult = s.planResult(modtypes.VerdictInconclusive, message)
	logging.Warn("Run plan stopped: its link became slower",
		"suiteId", s.runPlan.ID, "testType", step.TestType, "reason", message)
}

func (s *Server) cancelRunPlanLocked(why i18n.Cause) {
	if s.runPlan == nil {
		return
	}
	if s.runPlan.Current >= 0 && s.runPlan.Current < len(s.runPlan.Steps) {
		step := &s.runPlan.Steps[s.runPlan.Current]
		if step.Status == stepRunning {
			step.Status = statusCancelled
			s.runPlan.StepElapsedSec = int64(time.Since(s.runPlan.StepStarted).Seconds())
		}
	}
	for i := s.runPlan.Current + 1; i < len(s.runPlan.Steps); i++ {
		s.runPlan.Steps[i].Status = stepSkipped
	}
	s.testResult = s.planResult(modtypes.VerdictInconclusive, why.Reason)
	s.testResult.Why = why.Why
}

func (s *Server) finishRunPlan(runID uint64) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if s.testRunID != runID || s.runPlan == nil {
		return
	}
	s.testStatus = statusCompleted
	s.currentTest = ""
	s.currentRunID = ""
	s.currentModule = ""
	verdict := s.runPlan.verdict()
	s.testResult = s.planResult(verdict, "Run plan completed")
	logging.Info("Run plan completed",
		"suiteId", s.runPlan.ID, "steps", len(s.runPlan.Steps), "verdict", verdict)
}

// verdict is the finished plan's verdict: a pass only when every step passed.
func (p *runPlan) verdict() modtypes.Verdict {
	verdicts := make([]modtypes.Verdict, len(p.Steps))
	for i, step := range p.Steps {
		if step.Result != nil {
			verdicts[i] = step.Result.Verdict
		}
	}
	return modtypes.OverallVerdict(verdicts...)
}

// describe projects the plan onto a stats snapshot. A nil receiver is the
// no-plan case, so the caller does not repeat the check.
func (p *runPlan) describe(stats *Stats) {
	if p == nil {
		return
	}
	stats.SuiteID = p.ID
	stats.Steps = append([]RunPlanStep(nil), p.Steps...)
	stats.StepsTotal = len(p.Steps)
	stats.StepsComplete = p.Complete
	if p.Current < 0 {
		return
	}
	stats.CurrentStep = p.Current + 1
	stats.ElapsedSeconds = p.StepElapsedSec
	if p.Steps[p.Current].Status != stepRunning {
		return
	}
	stats.Phase = "Executing " + p.Steps[p.Current].TestType
	stats.WaitingForLink, stats.NoLinkSeconds = p.WaitsForLink, p.NoLinkSeconds
	stats.ElapsedSeconds = int64(time.Since(p.StepStarted).Seconds())
	if p.StepEstimateSec != nil {
		remaining := max(0, *p.StepEstimateSec-stats.ElapsedSeconds)
		stats.EstimatedRemainingSeconds = &remaining
	}
}
