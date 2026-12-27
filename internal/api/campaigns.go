// SPDX-License-Identifier: BUSL-1.1

package api

// A campaign runs one test plan against several devices, one at a time: devices
// on one port share its line rate, so side by side they would measure each
// other. It holds the runs from the first device to the last, so neither a test
// started by hand nor an update gets in between two of them.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/supervise"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

const (
	campaignWorker = "campaign"

	// quietTimeout is how long a campaign waits for a test that was given up to
	// stop sending, and quietPoll how often it looks.
	quietTimeout = time.Minute
	quietPoll    = 50 * time.Millisecond

	// maxReasonLength bounds what is kept of a device's reason, in characters.
	maxReasonLength = 1000
)

// earlyEndError is why a campaign ends before its last device, and what that makes
// it.
type earlyEndError struct {
	status campaign.Status
	end    i18n.Cause
}

func (e *earlyEndError) Error() string { return e.end.Reason }

var (
	errCampaignCancelled = &earlyEndError{campaign.Cancelled, i18n.CampaignCancelled.Cause()}
	errCampaignRunStop   = &earlyEndError{campaign.Cancelled, i18n.CampaignTestStopped.Cause()}
	errCampaignRevoked   = &earlyEndError{campaign.Cancelled, i18n.CampaignRevoked.Cause()}
	errCampaignExpired   = &earlyEndError{campaign.Cancelled, i18n.CampaignExpired.Cause()}
	errCampaignShutdown  = &earlyEndError{campaign.Interrupted, i18n.CampaignStemStopped.Cause()}
	errCampaignNotQuiet  = &earlyEndError{campaign.Interrupted, i18n.CampaignNotQuiet.Cause()}
	errCampaignFault     = &earlyEndError{campaign.Interrupted, i18n.CampaignFault.Cause()}
)

// activeCampaign is the campaign in progress.
type activeCampaign struct {
	id   string
	tags *vlantags.Hold
	// end stops it, for the reason given. done is closed when it has let go of the
	// runs and its end can be read.
	end  context.CancelCauseFunc
	done chan struct{}
}

// campaignRun is the worker's own copy of the campaign it runs.
type campaignRun struct {
	s       *Server
	c       campaign.Campaign
	request TestStartRequest // the plan; each device fills in the peer
	by      requester
	link    linkspeed.Speed // what every device is tested at
	steps   []RunPlanStep
	release func() // lets go of the runs
}

// startCampaign starts c, new or scheduled, and returns once it is under way.
func (s *Server) startCampaign(c campaign.Campaign) (campaign.Campaign, error) {
	request := TestStartRequest{Interface: c.Interface}
	if err := json.Unmarshal(c.Tests.RawMessage, &request.Tests); err != nil {
		return campaign.Campaign{}, fmt.Errorf("decode the campaign's plan: %w", err)
	}
	plan, err := planRun(request)
	if err != nil {
		return campaign.Campaign{}, err
	}
	if err = checkCampaignSteps(plan.Steps, c.Devices); err != nil {
		return campaign.Campaign{}, err
	}
	_, link, err := s.checkRun(request, plan.Steps)
	if err != nil {
		return campaign.Campaign{}, err
	}
	return s.launchCampaign(&campaignRun{
		s: s, c: c, request: request, by: campaignRequester(c), link: link, steps: plan.Steps,
	})
}

// launchCampaign takes the runs for run's campaign and starts its worker.
func (s *Server) launchCampaign(run *campaignRun) (campaign.Campaign, error) {
	c := run.c
	// Looked at before the runs are held, so that asking again and again does not
	// itself keep the update out, and after, for one that came in between.
	if s.updateWaits() {
		return campaign.Campaign{}, errUpdateWaits()
	}
	release, err := s.holdRuns(c.ID)
	if err != nil {
		return campaign.Campaign{}, err
	}
	if s.updateWaits() {
		release()
		return campaign.Campaign{}, errUpdateWaits()
	}
	before := c
	c.Status, c.StartedAt, c.Cause = campaign.Running, time.Now(), i18n.Cause{}
	if err = s.campaigns.Put(c); err != nil {
		release()
		if before.Status == campaign.Scheduled {
			_ = s.campaigns.Put(before)
		}
		return campaign.Campaign{}, storageError(err, "the campaign")
	}
	ctx, end := context.WithCancelCause(context.Background())
	active := &activeCampaign{id: c.ID, tags: s.vlanTags.Hold(), end: end, done: make(chan struct{})}
	s.activeCampaign.Store(active)
	run.c, run.release = c.Clone(), func() {
		active.tags.End()
		release()
	}

	group := supervise.New(logging.WithComponentLogger(campaignWorker).With("campaignId", c.ID))
	group.Add(campaignWorker, supervise.Fatal, func(context.Context) error {
		run.visitAll(ctx)
		return nil
	})
	logging.Info("Campaign started", "event", "campaign.started", "campaignId", c.ID,
		"devices", len(c.Devices), "interface", c.Interface, "user", run.by.account, "tokenId", run.by.token.ID)
	group.Start(context.Background())
	go func() {
		if group.Wait() != nil {
			s.stopRun(errCampaignFault.end, run.mine)
			run.end(errCampaignFault.status, errCampaignFault.end)
		}
		end(nil)
		// The next campaign may have started since this one let go of the runs.
		s.activeCampaign.CompareAndSwap(active, nil)
		close(active.done)
	}()
	return c, nil
}

// endCampaign ends the campaign in progress and waits, no longer than ctx,
// until it has let go of the runs. An empty id is whichever is in progress. It
// returns false if that campaign is not in progress.
func (s *Server) endCampaign(ctx context.Context, id string, why error) bool {
	active := s.activeCampaign.Load()
	if active == nil || (id != "" && active.id != id) {
		return false
	}
	active.end(why)
	select {
	case <-active.done:
	case <-ctx.Done():
	}
	return true
}

// endWaitingCampaign ends the campaign in progress for a stop that found nothing
// running: between two of its tests nothing does, and the next would still start.
func (s *Server) endWaitingCampaign(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, campaignCancelWait)
	defer cancel()
	return s.endCampaign(ctx, "", errCampaignCancelled)
}

// campaignRequester is who a campaign's runs are started by.
func campaignRequester(c campaign.Campaign) requester {
	return requester{
		account: c.StartedBy, token: apitoken.Token{ID: c.APITokenID, Name: c.APIToken}, campaign: c.ID,
	}
}

func (r *campaignRun) mine(origin runOrigin) bool { return origin.startedBy.campaign == r.c.ID }

// visitAll takes every device in turn, then once more those that did not
// answer.
func (r *campaignRun) visitAll(ctx context.Context) {
	turns := [campaign.Attempts]campaign.State{campaign.Waiting, campaign.NoAnswer}
	for _, turn := range turns {
		for i := range r.c.Devices {
			if r.c.Devices[i].State != turn {
				continue
			}
			why := r.over(ctx)
			if why == nil {
				why = r.quiet(ctx)
			}
			if why == nil {
				why = r.visit(ctx, &r.c.Devices[i])
			}
			if why != nil {
				r.endEarly(why)
				return
			}
		}
	}
	r.end(campaign.Completed, i18n.Cause{})
}

// over is why the campaign cannot go on, or nil. A campaign lasts no longer
// than the API token that started it, and compares devices tested at one link speed.
func (r *campaignRun) over(ctx context.Context) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err := r.s.campaignTokenEnded(r.by.token.ID); err != nil {
		return err
	}
	if err := r.linkIsBack(ctx); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		ended := classifyRunFailure(err)
		return &earlyEndError{campaign.Interrupted, i18n.Cause{Reason: ended.Message, Failure: ended.Failure}}
	}
	if err := r.s.stillAsFast(r.request.Interface, r.link); err != nil {
		return &earlyEndError{campaign.Interrupted, causeOf(err)}
	}
	return nil
}

// linkIsBack waits for the link that Stem restarted and, once a device had its turn, for one
// that somebody else took down.
func (r *campaignRun) linkIsBack(ctx context.Context) error {
	if err := r.s.linkIsBack(ctx, r.request.Interface, nil); err != nil {
		return err
	}
	if !slices.ContainsFunc(r.c.Devices, func(d campaign.DeviceResult) bool { return d.Attempts > 0 }) {
		return nil
	}
	return r.s.vlanTags.AwaitLink(ctx, r.request.Interface, func(secondsLeft int) {
		r.c.NoLinkSeconds = secondsLeft
		r.s.campaigns.Show(r.c)
	})
}

// quiet waits until the last test has let go of the link. One that was given up
// is over on paper while it may still be sending, into the next measurement.
func (r *campaignRun) quiet(ctx context.Context) error {
	deadline := time.Now().Add(quietTimeout)
	for r.s.otherRunHolds() {
		if time.Now().After(deadline) {
			return errCampaignNotQuiet
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(quietPoll):
		}
	}
	return nil
}

// otherRunHolds reports whether anything but the campaign itself holds the run
// lock. A run holds it until its worker has returned.
func (s *Server) otherRunHolds() bool {
	s.runHoldsMu.Lock()
	defer s.runHoldsMu.Unlock()
	return s.runHolds > 1
}

// campaignTokenEnded is why the token a campaign was asked for with no longer
// counts, or nil.
func (s *Server) campaignTokenEnded(id string) error {
	if id == "" {
		return nil
	}
	_, err := s.apiTokens.Left(id)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, apitoken.ErrExpired):
		return errCampaignExpired
	default:
		return errCampaignRevoked
	}
}

// visit probes one device and, if it answers, runs the plan against it. What
// goes wrong with the device is noted at the device; an error ends the whole
// campaign.
func (r *campaignRun) visit(ctx context.Context, d *campaign.DeviceResult) error {
	if d.Attempts == 0 {
		d.StartedAt = time.Now()
	}
	d.State, d.Verdict, d.EndedAt = campaign.Probing, "", time.Time{}
	d.Cause, d.FailedTest = i18n.Cause{}, ""
	d.Attempts++
	r.save()

	saved, err := r.device(d)
	if err != nil {
		r.settle(d, campaign.NotRun, modtypes.VerdictInconclusive, notPassed{Cause: causeOf(err)})
		return nil
	}
	first := r.steps[0] // Asked the way its first test goes.
	found, err := r.s.probeDevice(
		ctx,
		saved,
		device.Target{Address: d.Address, Port: d.Port},
		r.request.Interface,
		first.Config.marks(first.TestType),
		r.by,
	)
	if found.FramesSent > 0 {
		d.Probes++
	}
	switch {
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case err != nil:
		r.settle(d, campaign.Failed, modtypes.VerdictError, notPassed{Cause: causeOf(err)})
		return nil
	case found.stopped:
		return cmp.Or[error](r.s.campaignTokenEnded(r.by.token.ID), errCampaignRunStop)
	case found.Answer == ProbeNoAnswer:
		r.settle(d, campaign.NoAnswer, modtypes.VerdictError, notPassed{Reason: found.Message, Failure: found.Failure})
		return nil
	case found.Answer == ProbeFailed:
		r.settle(d, campaign.Failed, modtypes.VerdictError, notPassed{Reason: found.Message, Failure: found.Failure})
		return nil
	}
	if saved.paired != nil {
		if err = allowedBy(found.reflector, r.steps, r.request.Interface, r.link); err != nil {
			refused := failed(pairedFailure(err, saved.paired.At(d.Address).Address))
			// With the hint: what has to be entered or allowed is on the reflector.
			r.settle(d, campaign.NotRun, modtypes.VerdictInconclusive,
				notPassed{Reason: refused.Message + " " + refused.Hint, Failure: refused.Failure})
			return nil
		}
	}
	return r.test(ctx, d)
}

// device is the saved device that d stands for, with its pairing. It must still be the one
// saved at the planned address: what is tested there would else be another one's. One that
// was paired when the campaign was planned must still be, with the same reflector. One that
// was paired since has to prove itself from now on.
func (r *campaignRun) device(d *campaign.DeviceResult) (runDevice, error) {
	there, err := r.s.devices.At(d.Address, d.Port)
	switch {
	case errors.Is(err, device.ErrNotFound), err == nil && there.ID != d.DeviceID:
		return runDevice{}, errPlannedDevice()
	case err != nil:
		return runDevice{}, r.s.deviceError(err)
	}
	saved, err := r.s.runDeviceOf(d.DeviceID)
	if err != nil {
		return runDevice{}, err
	}
	if d.Fingerprint != "" && saved.fingerprint() != d.Fingerprint {
		return runDevice{}, errPlannedDevice()
	}
	if saved.paired != nil {
		d.Identity, d.Fingerprint = campaign.Certificate, saved.fingerprint()
	}
	return saved, nil
}

func errPlannedDevice() *apierr.Error {
	return refuse(apierr.Conflict, i18n.RefusedCampaignDeviceChanged, nil)
}

func (r *campaignRun) test(ctx context.Context, d *campaign.DeviceResult) error {
	// Again: the probe took its time, and a cable is moved once the device before is done.
	if why := r.over(ctx); why != nil {
		return why
	}
	saved, err := r.device(d)
	if err != nil {
		r.settle(d, campaign.NotRun, modtypes.VerdictInconclusive, notPassed{Cause: causeOf(err)})
		return nil
	}
	request := r.request
	request.Peer, request.PeerPort = d.Address, d.Port
	started, err := r.s.startRunOn(&saved, request, r.by)
	if err != nil {
		r.settle(d, campaign.Failed, modtypes.VerdictError, notPassed{Cause: causeOf(err)})
		return nil
	}
	d.State, d.RunID = campaign.Testing, started.SuiteID
	r.save()

	record, err := r.s.awaitRun(ctx, started.SuiteID)
	if err != nil {
		r.s.stopRun(earlyEnd(context.Cause(ctx)).end, r.mine)
		// The run has ended, so this does not wait.
		if record, err = r.s.awaitRun(context.Background(), started.SuiteID); err != nil {
			return context.Cause(ctx)
		}
	}
	if record.Status == statusCancelled || record.Status == statusStopped {
		return cmp.Or[error](context.Cause(ctx), r.s.campaignTokenEnded(r.by.token.ID), errCampaignRunStop)
	}
	verdict := modtypes.Verdict(record.Verdict)
	r.settle(d, campaign.Tested, modtypes.OverallVerdict(verdict), notPassedBecause(record))
	return nil
}

// notPassed is why a device did not pass, empty for one that did.
type notPassed struct {
	i18n.Cause

	testType string
}

// settle notes what a device came to.
func (r *campaignRun) settle(d *campaign.DeviceResult, state campaign.State, verdict modtypes.Verdict, why notPassed) {
	if runes := []rune(why.Reason); len(runes) > maxReasonLength {
		why.Reason = string(runes[:maxReasonLength]) + "…"
	}
	d.State, d.Verdict, d.EndedAt = state, verdict, time.Now()
	d.Cause, d.FailedTest = why.Cause, why.testType
	logging.Info("Campaign device done", "event", "campaign.device", "campaignId", r.c.ID, "deviceId", d.DeviceID,
		"state", string(state), "verdict", string(verdict), "attempts", d.Attempts, "suiteId", d.RunID)
	r.save()
}

func (r *campaignRun) endEarly(why error) {
	early := earlyEnd(why)
	r.end(early.status, early.end)
}

// earlyEnd is why as the end of a campaign. One that is none of those is a fault.
func earlyEnd(why error) *earlyEndError {
	if early, ok := errors.AsType[*earlyEndError](why); ok {
		return early
	}
	return errCampaignFault
}

// end keeps what the campaign came to, lets go of the runs and only then shows the end:
// whoever sees it may start the next campaign at once.
func (r *campaignRun) end(status campaign.Status, why i18n.Cause) {
	r.c.End(status, why, time.Now())
	logging.Info("Campaign ended", "event", "campaign.ended", "campaignId", r.c.ID,
		"status", string(status), "verdict", string(r.c.Verdict), "reason", why.Reason)
	r.logUnsaved(r.s.campaigns.Keep(r.c))
	r.release()
	r.s.campaigns.Show(r.c)
}

func (r *campaignRun) save() { r.logUnsaved(r.s.campaigns.Put(r.c)) }

func (r *campaignRun) logUnsaved(err error) {
	if err != nil {
		logging.Error("the campaign could not be saved; what it found since is lost when Stem stops",
			"event", "campaign.save_failed", "campaignId", r.c.ID, "error", err)
	}
}

// causeOf is what the API would have answered, without the next step.
func causeOf(err error) i18n.Cause {
	if known, ok := errors.AsType[*failureError](err); ok {
		return i18n.Cause{Reason: failed(known.failure).Message, Failure: &known.failure}
	}
	if refused, ok := errors.AsType[*apierr.Error](err); ok {
		cause := i18n.Cause{Reason: refused.Message}
		if refused.Text != nil {
			cause.Failure = &i18n.Failure{Code: i18n.Code(refused.Text.Code), Values: refused.Text.Values}
		}
		return cause
	}
	logging.Error("a campaign's device could not be tested", "event", "campaign.device_failed", "error", err)
	unknown := failed(i18n.TestFailed.Failure())
	return i18n.Cause{Reason: unknown.Message, Failure: unknown.Failure}
}

// notPassedBecause is the reason that the first test of the run that did not
// pass gave.
func notPassedBecause(record runstore.Record) notPassed {
	var result TestResultResponse
	if err := json.Unmarshal(record.Result, &result); err != nil {
		if record.Error != "" {
			return notPassed{Reason: record.Error}
		}
		return notPassed{Cause: i18n.ResultNotKept.Cause()}
	}
	for _, step := range result.Steps {
		if step.Status == stepPassed {
			continue
		}
		cause := i18n.Cause{Reason: step.Error, Failure: step.Failure}
		// A step with a hint has the operating system's cause, and its result the raw error.
		if step.Result != nil && step.Hint == "" {
			cause.Reason = cmp.Or(step.Result.Error, step.Result.Message, step.Error)
			cause.Why = step.Result.Why
		}
		cause.Reason = step.TestType + ": " + cmp.Or(cause.Reason, step.Status)
		return notPassed{cause, step.TestType}
	}
	return notPassed{}
}
