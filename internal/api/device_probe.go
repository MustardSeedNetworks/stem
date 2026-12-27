// SPDX-License-Identifier: BUSL-1.1

package api

// Whether a saved device answers: a short UDP probe, run like any other test so
// that it meets the same refusals, and left out of the run history.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/measure"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	probeFrames     = 5
	probeIntervalMs = 100

	// probeTimeout ends a probe that hangs. After a test the card may restart the link, and a
	// switch then holds the port for up to 40 seconds.
	probeTimeout = time.Minute
	// probeAnswerWithin is when the HTTP answer to a probe is cut off.
	probeAnswerWithin = 2 * probeTimeout
)

// ProbeAnswer is what a probe found.
type ProbeAnswer string

const (
	// ProbeAnswered is at least one frame back from the address.
	ProbeAnswered ProbeAnswer = "answered"
	// ProbeNoAnswer is none. The host may be up without a reflector on that port.
	ProbeNoAnswer ProbeAnswer = "no_answer"
	// ProbeFailed is a probe that found out nothing, for a reason on this side.
	ProbeFailed ProbeAnswer = "failed"
)

// DeviceProbe is whether something at a device's address returned test frames, and
// for a paired device that it is the paired reflector.
type DeviceProbe struct {
	Answer ProbeAnswer `json:"answer" jsonschema:"enum=answered,enum=no_answer,enum=failed"`
	// Message is why the answer is not "answered", and Hint what to do.
	Message string `json:"message,omitempty"`
	Hint    string `json:"hint,omitempty"`
	// Failure is the cause by its code, absent for one that has none.
	Failure        *i18n.Failure `json:"failure,omitempty"`
	FramesSent     uint64        `json:"framesSent"`
	FramesReceived uint64        `json:"framesReceived"`
	// RTTAvgUs is the mean round trip in microseconds, absent when none was timed.
	RTTAvgUs float64 `json:"rttAvgUs,omitempty"`
	// Fingerprint is the certificate that the device proved to have. Without one
	// the answer does not say which machine gave it.
	Fingerprint string `json:"fingerprint,omitempty"`
	// VLANID is the VLAN that the frames went out on, absent for frames without a tag.
	VLANID   uint16    `json:"vlanId,omitempty"`
	ProbedAt time.Time `json:"probedAt"`

	// stopped is a probe that someone ended.
	stopped bool
	// reflector is what a paired one said of itself.
	reflector refsession.State
}

func (p *DeviceProbe) explain(why runFailure) {
	p.Message, p.Hint, p.Failure = why.Message, why.Hint, why.Failure
}

// DeviceProbeRequest is the body of POST /api/v1/devices/{id}/probe.
type DeviceProbeRequest struct {
	// Interface is where to probe from; empty is the selected one.
	Interface string `json:"interface,omitempty"`
	// The VLAN to ask on, as a test's settings give it; without an ID the frames have no tag.
	VLANID       uint16 `json:"vlanId,omitempty"`
	VLANPriority uint8  `json:"vlanPriority,omitempty"`
	VLANSource   string `json:"vlanSource,omitempty"`
}

func (s *Server) handleDeviceProbe(w http.ResponseWriter, r *http.Request) {
	var req DeviceProbeRequest
	if !decodeJSONStrict(w, r, &req, maxDeviceRequestBody) {
		return
	}
	target, err := s.devices.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, r, s.deviceError(err))
		return
	}
	if s.updateWaits() {
		writeError(w, r, errUpdateWaits())
		return
	}
	if err = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(probeAnswerWithin)); err != nil {
		logging.Debug("the answer to a probe keeps the usual time limit", "error", err)
	}
	by := s.startedBy(r)
	saved, err := s.runDeviceOf(target.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	marks := MarkSettings{VLANID: req.VLANID, VLANPriority: req.VLANPriority, VLANSource: req.VLANSource}
	found, err := s.probeDevice(r.Context(), saved, target.Target, req.Interface, marks, by)
	if err != nil {
		writeError(w, r, err)
		return
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, found)
}

// probeDevice finds out whether saved answers at target, with marks on its frames. A paired one
// has to prove who it is first: nothing is sent to another reflector at its address. An
// error is a probe that could not be started or did not end.
func (s *Server) probeDevice(
	ctx context.Context, saved runDevice, target device.Target, iface string, marks MarkSettings, by requester,
) (DeviceProbe, error) {
	if err := checkTestable(target); err != nil {
		return DeviceProbe{}, err
	}
	request := TestStartRequest{
		Interface: iface,
		Peer:      target.Address,
		PeerPort:  target.Port,
		Tests: []TestStepRequest{{
			TestType: measure.TestUDPProbe,
			Config: &TestConfig{Probe: &ProbeTestConfig{
				MarkSettings: marks, Count: probeFrames, IntervalMs: probeIntervalMs,
			}},
		}},
	}
	plan, err := planRun(request)
	if err != nil {
		return DeviceProbe{}, err
	}
	// The proof and the frames have to leave by the same port, whichever is selected by then.
	if request.Interface, _, err = s.checkRun(request, plan.Steps); err != nil {
		return DeviceProbe{}, err
	}
	var state refsession.State
	if saved.paired != nil {
		var refused *DeviceProbe
		if state, refused = s.identify(ctx, saved, request.Interface, marks.VLANID, target); refused != nil {
			return *refused, nil
		}
	}
	by.probe = true
	started, err := s.startRunOn(&saved, request, by)
	if err != nil {
		return DeviceProbe{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.probeTimeout)
	defer cancel()
	record, err := s.awaitRun(ctx, started.SuiteID)
	if err != nil {
		s.stopRun(i18n.RunProbeGivenUp.Cause(), func(origin runOrigin) bool { return origin.id == started.SuiteID })
		return DeviceProbe{}, apierr.Wrap(err, apierr.Unavailable, "The probe did not end in time.",
			"Try again. If it happens again, check the service log (`stem logs`).")
	}
	found, err := readProbe(record)
	found.Fingerprint, found.reflector, found.VLANID = saved.fingerprint(), state, marks.VLANID
	return found, err
}

// identify has the reflector at target prove over iface that it is the one saved is paired
// with. It returns what that one says of itself, or the answer for one that nothing may be
// sent to.
func (s *Server) identify(
	ctx context.Context, saved runDevice, iface string, vlanID uint16, target device.Target,
) (refsession.State, *DeviceProbe) {
	code := saved.paired.At(target.Address)
	state, err := s.reflectorReady(ctx, iface, vlanID, code, target.Port, measure.TestUDPProbe)
	if err == nil {
		return state, nil
	}
	logging.Warn("A paired device was not tested", "event", "device.not_identified",
		"deviceId", saved.id, "address", code.Address, "error", err)
	found := &DeviceProbe{Answer: ProbeNoAnswer, VLANID: vlanID, ProbedAt: time.Now()}
	why := pairedFailure(err, code.Address)
	if vlanID != 0 {
		why = why.OnVLAN(vlanID)
	}
	found.explain(failed(why))
	// One that could not be reached may answer later. Any other has answered.
	if hasAnswered(err) || why.Code == i18n.NoVLANInterface {
		found.Answer = ProbeFailed
	}
	return state, found
}

// checkTestable refuses an address that this computer's own networks show to be
// no other host's: one of its own, or a subnet's broadcast or network address.
// It is asked at each start, because both change with the network.
func checkTestable(target device.Target) error {
	address, err := netip.ParseAddr(target.Address)
	if err != nil {
		return apierr.Wrap(err, apierr.InvalidInput, "The address is not an IPv4 address.",
			"Correct the device's address.").WithField("address")
	}
	networks, err := net.InterfaceAddrs()
	if err != nil {
		return mapStartError(err)
	}
	var prefixes []netip.Prefix
	for _, network := range networks {
		if prefix, parseErr := netip.ParsePrefix(network.String()); parseErr == nil {
			prefixes = append(prefixes, prefix)
		}
	}
	if why := notAnotherHost(address, prefixes); why != "" {
		return apierr.New(apierr.InvalidInput, why, "Correct the device's address.").WithField("address")
	}
	return nil
}

// notAnotherHost is why address cannot be another host's, given this computer's
// addresses with their networks, or empty.
func notAnotherHost(address netip.Addr, own []netip.Prefix) string {
	for _, prefix := range own {
		if prefix.Addr() == address {
			return address.String() + " is this Stem's own address."
		}
		// Networks of one or two addresses have no broadcast address.
		if !prefix.Addr().Is4() || prefix.Bits() > 30 || !prefix.Contains(address) {
			continue
		}
		host := binary.BigEndian.Uint32(address.AsSlice()) & (math.MaxUint32 >> prefix.Bits())
		if host == 0 || host == math.MaxUint32>>prefix.Bits() {
			return address.String() + " is the broadcast or network address of " + prefix.Masked().
				String() +
				", not one device's."
		}
	}
	return ""
}

// readProbe is what the record of a probe's run says about the device.
func readProbe(record runstore.Record) (DeviceProbe, error) {
	var result struct {
		Steps []struct {
			Error       string        `json:"error"`
			Failure     *i18n.Failure `json:"failure"`
			Hint        string        `json:"hint"`
			Unreachable bool          `json:"unreachable"`
			Result      struct {
				Data dataplane.ProbeResult `json:"data"`
			} `json:"result"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(record.Result, &result); err != nil {
		return DeviceProbe{}, fmt.Errorf("decode the probe's result: %w", err)
	}
	found := DeviceProbe{Answer: ProbeFailed, ProbedAt: record.CompletedAt}
	if record.Status == statusCancelled || record.Status == statusStopped {
		found.Message, found.stopped = "The probe was stopped.", true
		return found, nil
	}
	if len(result.Steps) != 1 {
		return DeviceProbe{}, fmt.Errorf("the probe's run has %d steps, want 1", len(result.Steps))
	}
	step := result.Steps[0]
	measured := step.Result.Data
	found.FramesSent, found.FramesReceived = measured.FramesSent, measured.FramesReceived
	if found.FramesReceived > 0 {
		found.Answer = ProbeAnswered
		if measured.RTTSamples > 0 {
			found.RTTAvgUs = measured.RTTAvgUs
		}
		return found, nil
	}
	why := runFailure{Message: step.Error, Hint: step.Hint, Unreachable: step.Unreachable}
	if step.Failure != nil {
		why = failed(*step.Failure)
	}
	found.explain(why)
	// A cause that lies with the peer or the way to it, and not with this host.
	if why.Unreachable || step.Failure != nil && step.Failure.Silent() {
		found.Answer = ProbeNoAnswer
	}
	return found, nil
}
