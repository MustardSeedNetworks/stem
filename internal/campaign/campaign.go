// SPDX-License-Identifier: BUSL-1.1

// Package campaign keeps campaigns: one test plan run against several devices,
// one after the other. A campaign's record holds what each device came to by
// itself, so it can still be read when the stored runs it names are gone.
package campaign

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Status is where a campaign is.
type Status string

const (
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
	// NotRun is a device the campaign ended before.
	NotRun State = "not_run"
)

// AddressOnly is the identity of a device known by its address alone: whatever
// answered there was tested.
const AddressOnly = "address_only"

// Device is one device of a campaign, as it was when the campaign started.
type Device struct {
	DeviceID string `json:"deviceId"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     uint16 `json:"port"`
	// Identity says how sure it is which device was tested.
	Identity string `json:"identity" jsonschema:"enum=address_only"`

	State State `json:"state" jsonschema:"enum=waiting,enum=probing,enum=testing,enum=tested,enum=no_answer,enum=failed,enum=interrupted,enum=not_run"`
	// Verdict is absent until the campaign is done with the device.
	Verdict modtypes.Verdict `json:"verdict,omitempty" jsonschema:"enum=pass,enum=fail,enum=inconclusive,enum=error"`
	// Reason is why the verdict is not a pass.
	Reason string `json:"reason,omitempty"`
	// Attempts counts the probes.
	Attempts int `json:"attempts"`
	// RunID names the stored run, which may have been deleted since.
	RunID     string    `json:"runId,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
}

// Summary is a campaign without its plan and devices.
type Summary struct {
	ID     string `json:"id"`
	Status Status `json:"status" jsonschema:"enum=running,enum=completed,enum=cancelled,enum=interrupted"`
	// Verdict is a pass only if every device passed. It is absent until the end.
	Verdict modtypes.Verdict `json:"verdict,omitempty" jsonschema:"enum=pass,enum=fail,enum=inconclusive,enum=error"`
	// Reason is why the campaign ended early.
	Reason string `json:"reason,omitempty"`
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

// Campaign is a campaign with its plan and what each device came to.
type Campaign struct {
	Summary

	// Tests is the plan, as it was asked for.
	Tests   json.RawMessage `json:"tests"`
	Devices []Device        `json:"devices"`
}

// End closes the campaign: the device whose turn it was is interrupted, those
// after it were not run, and none of them can make the verdict a pass. at is
// zero when it is not known.
func (c *Campaign) End(status Status, reason string, at time.Time) {
	verdicts := make([]modtypes.Verdict, len(c.Devices))
	for i := range c.Devices {
		d := &c.Devices[i]
		switch d.State {
		case Probing, Testing:
			d.State, d.Verdict, d.Reason, d.EndedAt = Stopped, modtypes.VerdictInconclusive, reason, at
		case Waiting:
			d.State, d.Verdict, d.Reason = NotRun, modtypes.VerdictInconclusive, reason
		case Tested, NoAnswer, Failed, Stopped, NotRun:
		}
		verdicts[i] = d.Verdict
	}
	c.Status, c.Reason, c.EndedAt = status, reason, at
	c.Verdict = modtypes.OverallVerdict(verdicts...)
}

// Clone returns a copy that shares nothing that changes.
func (c *Campaign) Clone() Campaign {
	copied := *c
	copied.Devices = slices.Clone(c.Devices)
	return copied
}
