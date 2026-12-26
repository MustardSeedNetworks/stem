// SPDX-License-Identifier: BUSL-1.1

// Package campaign keeps campaigns: one test plan run against several devices,
// one after the other. A campaign's record holds what each device came to by
// itself, so it can still be read when the stored runs it names are gone.
package campaign

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Status is where a campaign is.
type Status string

const (
	// Scheduled is a campaign whose start time has not come.
	Scheduled Status = "scheduled"
	// Missed is a campaign that could not start at its time. It is not run
	// late.
	Missed Status = "missed"
	// Running is a campaign with devices still to come.
	Running Status = "running"
	// Completed is a campaign that got to the end of its list, whatever the
	// devices came to.
	Completed Status = "completed"
	// Cancelled is a campaign that was stopped.
	Cancelled Status = "cancelled"
	// Interrupted is a campaign that Stem ended, by stopping or by a fault.
	Interrupted Status = "interrupted"
)

// State is where one device of a campaign is.
type State string

const (
	// Waiting is a device whose turn has not come.
	Waiting State = "waiting"
	// Probing is a device being asked whether it answers.
	Probing State = "probing"
	// Testing is a device the plan is running against.
	Testing State = "testing"
	// Tested is a device the plan ran against. Its verdict says how it did.
	Tested State = "tested"
	// NoAnswer is a device from which no probe came back.
	NoAnswer State = "no_answer"
	// Failed is a device whose probe or plan could not be started.
	Failed State = "failed"
	// Stopped is the device whose turn it was when the campaign ended early.
	Stopped State = "interrupted"
	// NotRun is a device the campaign ended before, that is no longer the one it was
	// planned with, or whose reflector does not allow what the plan sends.
	NotRun State = "not_run"
)

// errContradiction refuses a stored campaign that says two things at once.
var errContradiction = errors.New("the campaign's file contradicts itself")

const (
	// AddressOnly is the identity of a device known by its address alone: whatever
	// answered there was tested.
	AddressOnly = "address_only"
	// Certificate is the identity of a paired device: nothing was sent to it before its
	// reflector had proved to be the paired one.
	Certificate = "certificate"
)

// DeviceResult is one device of a campaign, as it was when the campaign started.
type DeviceResult struct {
	// Cause is why the verdict is not a pass.
	i18n.Cause

	DeviceID string `json:"deviceId"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     uint16 `json:"port"`
	// Identity says how sure it is which device was tested.
	Identity string `json:"identity" jsonschema:"enum=address_only,enum=certificate"`
	// Fingerprint is the certificate that the device has to have, if it is paired.
	Fingerprint string `json:"fingerprint,omitempty"`

	State State `json:"state" jsonschema:"enum=waiting,enum=probing,enum=testing,enum=tested,enum=no_answer,enum=failed,enum=interrupted,enum=not_run"`
	// Verdict is absent until the campaign is done with the device.
	Verdict modtypes.Verdict `json:"verdict,omitempty" jsonschema:"enum=pass,enum=fail,enum=inconclusive,enum=error"`
	// FailedTest is the test that gave the cause, absent when none was started.
	FailedTest string `json:"failedTest,omitempty"`
	// Attempts counts how often it was the device's turn, with or without a probe.
	Attempts int `json:"attempts"`
	// Probes counts the probes that ended and sent frames, absent for none: a paired device
	// that does not prove its identity is sent nothing.
	Probes int `json:"probes,omitempty"`
	// RunID names the stored run, which may have been deleted since.
	RunID     string    `json:"runId,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
}

// Summary is a campaign without its plan and devices.
type Summary struct {
	// Cause is why the campaign ended early, did not start, or could not start yet.
	i18n.Cause

	ID     string `json:"id"`
	Status Status `json:"status" jsonschema:"enum=scheduled,enum=missed,enum=running,enum=completed,enum=cancelled,enum=interrupted"`
	// Verdict is a pass only if every device passed. It is absent until the end.
	Verdict modtypes.Verdict `json:"verdict,omitempty" jsonschema:"enum=pass,enum=fail,enum=inconclusive,enum=error"`
	// StartAt is when the campaign was due to start, StartedAt when it did.
	StartAt   time.Time `json:"startAt"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	// EndedAt is absent when Stem was cut off and nobody noted the time.
	EndedAt     time.Time `json:"endedAt,omitzero"`
	Interface   string    `json:"interface"`
	DeviceCount int       `json:"deviceCount"`
	// StartedBy is the account, and APIToken and APITokenID the API token the
	// request came with, if one did.
	StartedBy   string `json:"startedBy,omitempty"`
	APIToken    string `json:"apiToken,omitempty"`
	APITokenID  string `json:"apiTokenId,omitempty"`
	StemVersion string `json:"stemVersion"`
	StemCommit  string `json:"stemCommit"`
}

// Plan is the tests of a campaign as JSON: the list of steps that the request
// for it named. It has a type of its own so that the API description can say so.
type Plan struct{ json.RawMessage }

// Campaign is a campaign with its plan and what each device came to.
type Campaign struct {
	Summary

	// Tests is the plan, as it was asked for.
	Tests   Plan           `json:"tests"`
	Devices []DeviceResult `json:"devices"`
	// NoLinkSeconds is how much longer the campaign waits for its port, which has no link.
	NoLinkSeconds int `json:"noLinkSeconds,omitempty"`
}

// End closes the campaign: the device whose turn it was is interrupted, those
// after it were not run, and none of them can make the verdict a pass. at is
// zero when it is not known.
func (c *Campaign) End(status Status, why i18n.Cause, at time.Time) {
	for i := range c.Devices {
		d := &c.Devices[i]
		switch d.State {
		case Probing, Testing:
			d.State, d.Verdict, d.Cause, d.EndedAt = Stopped, modtypes.VerdictInconclusive, why, at
		case Waiting:
			d.State, d.Verdict, d.Cause = NotRun, modtypes.VerdictInconclusive, why
		case Tested, NoAnswer, Failed, Stopped, NotRun:
		}
	}
	c.Status, c.Cause, c.EndedAt = status, why, at
	c.Verdict = c.verdict()
}

// verdict is what the devices came to together. Only a device that was tested
// counts with the verdict it has.
func (c *Campaign) verdict() modtypes.Verdict {
	verdicts := make([]modtypes.Verdict, len(c.Devices))
	for i, d := range c.Devices {
		switch d.State {
		case Tested:
			verdicts[i] = d.Verdict
		case Stopped, NotRun:
			verdicts[i] = modtypes.VerdictInconclusive
		case NoAnswer, Failed, Waiting, Probing, Testing:
			verdicts[i] = modtypes.VerdictError
		}
	}
	return modtypes.OverallVerdict(verdicts...)
}

// Attempts is how often a device that does not answer is asked.
const Attempts = 2

// allVisited reports whether the campaign was done with every device, so that
// only its end was not noted when Stem was cut off.
func (c *Campaign) allVisited() bool {
	return !slices.ContainsFunc(c.Devices, func(d DeviceResult) bool {
		return d.State != Tested && d.State != Failed && d.State != NotRun &&
			(d.State != NoAnswer || d.Attempts < Attempts)
	})
}

// lastEnd is when the campaign was done with the last of its devices.
func (c *Campaign) lastEnd() time.Time {
	var last time.Time
	for _, d := range c.Devices {
		if d.EndedAt.After(last) {
			last = d.EndedAt
		}
	}
	return last
}

// settle checks a campaign that was read from a file and works out again what
// it came to, instead of believing the file: a restored or edited one could
// call a campaign a pass that was none.
func (c *Campaign) settle() error {
	switch c.Status {
	case Running:
		if c.allVisited() {
			c.End(Completed, i18n.Cause{}, c.lastEnd())
		} else {
			c.End(Interrupted, i18n.CampaignStemStopped.Cause(), time.Time{})
		}
	case Scheduled:
		return c.checkScheduled()
	case Completed, Cancelled, Interrupted, Missed:
	default:
		return fmt.Errorf("%w: status %q", errContradiction, c.Status)
	}
	for _, d := range c.Devices {
		if err := d.checkEnded(c.Status); err != nil {
			return err
		}
	}
	c.DeviceCount = len(c.Devices)
	c.Verdict = c.verdict()
	if c.Verdict == modtypes.VerdictPass && c.Status != Completed {
		return fmt.Errorf("%w: every device passed and the campaign is %s", errContradiction, c.Status)
	}
	if c.Status == Missed && slices.ContainsFunc(c.Devices, func(d DeviceResult) bool { return d.State != NotRun }) {
		return fmt.Errorf("%w: a campaign that never started has a device that was visited", errContradiction)
	}
	return nil
}

// checkEnded refuses a device whose state does not go with its verdict, or with
// a campaign that ended as status.
func (d DeviceResult) checkEnded(status Status) error {
	fits := false
	switch d.State {
	case Tested:
		fits = modtypes.OverallVerdict(d.Verdict) == d.Verdict
	case NoAnswer, Failed:
		fits = d.Verdict == modtypes.VerdictError
	case Stopped:
		fits = d.Verdict == modtypes.VerdictInconclusive && status != Completed
	case NotRun:
		fits = d.Verdict == modtypes.VerdictInconclusive && (status != Completed || d.Reason != "")
	case Waiting, Probing, Testing:
	}
	if !fits {
		return fmt.Errorf("%w: a %s campaign has a device in state %q with the verdict %q",
			errContradiction, status, d.State, d.Verdict)
	}
	return nil
}

// checkScheduled refuses a campaign that has yet to start and already has
// something to show for it.
func (c *Campaign) checkScheduled() error {
	if len(c.Devices) == 0 || c.StartAt.IsZero() || !c.StartedAt.IsZero() || c.Verdict != "" {
		return fmt.Errorf("%w: it is scheduled without devices or a start time, or has started", errContradiction)
	}
	for _, d := range c.Devices {
		if d.State != Waiting || d.Verdict != "" || d.Attempts != 0 || d.Probes != 0 || d.RunID != "" {
			return fmt.Errorf("%w: it is scheduled and has a device in state %s", errContradiction, d.State)
		}
	}
	c.DeviceCount = len(c.Devices)
	return nil
}

// Clone returns a copy that shares nothing that changes.
func (c *Campaign) Clone() Campaign {
	copied := *c
	copied.Devices = slices.Clone(c.Devices)
	return copied
}
