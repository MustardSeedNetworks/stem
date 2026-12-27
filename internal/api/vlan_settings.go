// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// ethernetBytes is what a frame has beside its payload, tags apart: the addresses, the
// EtherType and the FCS.
const ethernetBytes = 18

// marks are what testType's block puts on its frames, the zero value for none.
func (c *TestConfig) marks(testType string) MarkSettings {
	if c == nil {
		return MarkSettings{}
	}
	if settings := c.markSettings(testType); settings != nil {
		return *settings
	}
	return MarkSettings{}
}

// markSettings is where testType's block holds its marks, or nil without a block.
func (c *TestConfig) markSettings(testType string) *MarkSettings {
	switch {
	case IsRFC2544Test(testType) && c.RFC2544 != nil:
		return &c.RFC2544.MarkSettings
	case isRFC2889Test(testType) && c.RFC2889 != nil:
		return &c.RFC2889.MarkSettings
	case testType == certify.TestTwoWay && c.TwoWay != nil:
		return &c.TwoWay.MarkSettings
	case isPathCheckTest(testType) && c.PathCheck != nil:
		return &c.PathCheck.MarkSettings
	case IsServiceActivationTest(testType) && c.Y1564 != nil:
		return &c.Y1564.MarkSettings
	case isProbeTest(testType) && c.Probe != nil:
		return &c.Probe.MarkSettings
	case isTSNTest(testType) && c.TSN != nil:
		return &c.TSN.MarkSettings
	case isTrafficGenTest(testType) && c.TrafficGen != nil:
		return &c.TrafficGen.MarkSettings
	}
	return nil
}

// WithMarks is c with these marks on testType's frames. It makes the block that the test reads
// if c has none, and says false for a test whose frames Stem does not build.
func (c *TestConfig) WithMarks(testType string, marks MarkSettings) (*TestConfig, bool) {
	if c == nil {
		c = &TestConfig{}
		switch {
		case isRFC2889Test(testType):
			c.RFC2889 = &RFC2889TestConfig{}
		case testType == certify.TestTwoWay:
			c.TwoWay = &TwoWayTestConfig{}
		case isPathCheckTest(testType):
			c.PathCheck = &PathCheckTestConfig{}
		case isProbeTest(testType):
			c.Probe = &ProbeTestConfig{}
		case isTSNTest(testType):
			c.TSN = &TSNTestConfig{}
		case isTrafficGenTest(testType):
			c.TrafficGen = &TrafficGenTestConfig{}
		}
	}
	settings := c.markSettings(testType)
	if settings == nil {
		return nil, false
	}
	*settings = marks
	return c, true
}

// checkMarks refuses what no frame can carry, and a part of a VLAN tag that would be
// ignored.
func checkMarks(c MarkSettings) error {
	switch {
	case c.DSCP != nil && *c.DSCP > modtypes.MaxDSCP:
		return refuse(apierr.InvalidInput, i18n.RefusedDSCPRange, apierr.Values{"value": *c.DSCP}).WithField("dscp")
	case c.VLANID > modtypes.MaxVLANID:
		return refuse(apierr.InvalidInput, i18n.RefusedVLANRange, apierr.Values{"vlan": c.VLANID}).WithField("vlanId")
	case c.VLANPriority > modtypes.MaxVLANPriority:
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedVLANPriorityRange,
			apierr.Values{"priority": c.VLANPriority},
		).WithField("vlanPriority")
	case c.VLANID == 0 && c.VLANPriority != 0:
		return refuse(apierr.InvalidInput, i18n.RefusedVLANPriorityAlone, nil).WithField("vlanPriority")
	case c.VLANID == 0 && c.VLANSource != "":
		return refuse(apierr.InvalidInput, i18n.RefusedVLANSourceAlone, nil).WithField("vlanSource")
	case c.VLANSource != "" && !isHostIPv4(c.VLANSource):
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedVLANSource,
			apierr.Values{"address": c.VLANSource},
		).WithField("vlanSource")
	}
	return nil
}

func isHostIPv4(text string) bool {
	address, err := netip.ParseAddr(text)
	return err == nil && address.Is4() && !address.IsUnspecified() && !address.IsMulticast() &&
		!address.IsLoopback() && address != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// vlanPort is what the way to a VLAN depends on.
type vlanPort struct {
	name string
	// tags says that it is a VLAN interface itself.
	tags bool
	mtu  int
	// interfaceOn is the port's interface on a VLAN.
	interfaceOn func(id uint16) (vlanInterface, error)
}

// vlanInterface is a port's interface on a VLAN, the zero value for none.
type vlanInterface struct {
	name       string
	on         bool // Whether it is turned on; its port may have no link.
	hasAddress bool // Whether it has an IPv4 address.
}

func (i vlanInterface) usable() bool { return i.name != "" && i.on && i.hasAddress }

func readVLANPort(name string) vlanPort {
	port := vlanPort{name: name, tags: netif.IsVLAN(name), interfaceOn: func(id uint16) (vlanInterface, error) {
		return readVLANInterface(name, id)
	}}
	if iface, err := net.InterfaceByName(name); err == nil {
		port.mtu = iface.MTU
	}
	return port
}

func readVLANInterface(port string, id uint16) (vlanInterface, error) {
	name, err := netif.VLANInterface(port, id)
	if err != nil || name == "" {
		return vlanInterface{}, err
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return vlanInterface{}, err
	}
	addresses, err := iface.Addrs()
	if err != nil {
		return vlanInterface{}, err
	}
	return vlanInterface{
		name: name, on: iface.Flags&net.FlagUp != 0,
		hasAddress: slices.ContainsFunc(addresses, func(address net.Addr) bool {
			network, ok := address.(*net.IPNet)
			return ok && network.IP.To4() != nil
		}),
	}, nil
}

// connectsBy is what a connection to a paired reflector leaves by when the test frames
// leave port on VLAN id: the port's own interface there, which the system puts on the
// VLAN. Without one there is no connection. Through the port it would have no tag, and at
// the same address off the VLAN there may be another machine.
func (s *Server) connectsBy(port string, id uint16) (string, error) {
	if id == 0 {
		return port, nil
	}
	iface, err := s.vlanInterface(port, id)
	if err != nil || !iface.usable() {
		return "", noVLANInterface(port, id, err)
	}
	return iface.name, nil
}

// noVLANInterface refuses a paired reflector on a VLAN that port has no usable interface
// on. The look-up may have failed with cause.
func noVLANInterface(port string, id uint16, cause error) error {
	why := &failureError{
		failure: i18n.NoInterfaceOnVLAN(port, id), cause: fmt.Sprintf("no usable interface on VLAN %d of %s", id, port),
	}
	if cause != nil {
		why.cause += ": " + cause.Error()
	}
	return refuseFor(apierr.InvalidInput, why.failure).WithCause(why).WithField("vlanId")
}

// checkPairedWay refuses a plan for a paired device whose certificate could not be checked
// on the VLAN of its test frames.
func (s *Server) checkPairedWay(plan *runPlan, iface string) error {
	if plan.Device.paired == nil {
		return nil
	}
	for _, step := range plan.Steps {
		if _, err := s.connectsBy(iface, step.Config.marks(step.TestType).VLANID); err != nil {
			return err
		}
	}
	return nil
}

// check refuses a step whose VLAN cannot be used through the port, before anything is
// sent. Found out later, it would look like a peer that does not answer.
func (p vlanPort) check(step RunPlanStep) error {
	vlan := step.Config.marks(step.TestType)
	if vlan.VLANID == 0 {
		return nil
	}
	if p.tags {
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedVLANOnVLAN,
			apierr.Values{valueInterface: p.name},
		).WithField("vlanId")
	}
	iface, err := p.interfaceOn(vlan.VLANID)
	hasInterface := iface.name != ""
	if errors.Is(err, netif.ErrServiceVLAN) && (vlan.VLANSource == "" || certify.NeedsPairing(step.TestType)) {
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedVLANServiceTag,
			apierr.Values{valueInterface: p.name, "vlan": vlan.VLANID},
		).WithField("vlanId")
	}
	if err != nil && !errors.Is(err, netif.ErrServiceVLAN) {
		return refuse(
			apierr.Unavailable,
			i18n.RefusedVLANInterfaceUnread,
			apierr.Values{valueInterface: p.name, "vlan": vlan.VLANID},
		).WithCause(err)
	}
	if certify.NeedsPairing(step.TestType) && !iface.usable() {
		return noVLANInterface(p.name, vlan.VLANID, nil)
	}
	if !hasInterface && vlan.VLANSource == "" {
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedVLANNoAddress,
			apierr.Values{valueInterface: p.name, "vlan": vlan.VLANID},
		).WithField("vlanSource")
	}
	if vlan.VLANSource == "" {
		if err = p.unusable(iface, step); err != nil {
			return err
		}
	}
	largest := largestFrame(step)
	if limit := p.mtu + ethernetBytes + modtypes.TagBytes; p.mtu > 0 && largest > limit {
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedVLANFrameLarge,
			apierr.Values{valueInterface: p.name, valueLimit: limit, "size": largest},
		).WithField("frameSize")
	}
	return nil
}

// unusable refuses a VLAN interface that a step needs and that is off or has no address.
func (p vlanPort) unusable(iface vlanInterface, step RunPlanStep) error {
	if iface.on && iface.hasAddress {
		return nil
	}
	why := i18n.RefusedVLANInterfaceOff
	if iface.on {
		why = i18n.RefusedVLANInterfaceNoIPv4
	}
	return refuse(apierr.InvalidInput, why, apierr.Values{
		valueInterface: iface.name, "port": p.name, "vlan": step.Config.marks(step.TestType).VLANID,
	}).WithField("vlanSource")
}

// largestFrame is the longest frame a step sends, its tag and FCS included.
func largestFrame(step RunPlanStep) int {
	largest := uint32(0)
	plan := &runPlan{}
	for _, run := range stepExecutions(step) {
		cfg := plan.moduleConfig("", step, run)
		if run.mix == nil {
			largest = max(largest, uint32(wireFrameSize(step.TestType, cfg)))
		}
		for _, entry := range run.mix {
			largest = max(largest, entry.Size)
		}
	}
	return int(largest)
}

// validateTaggedSizes refuses a frame size that has no room for the VLAN tag, which it
// counts, and the test's own payload.
func validateTaggedSizes(step RunPlanStep) error {
	if step.Config.marks(step.TestType).VLANID == 0 {
		return nil
	}
	smallest := uint32(smallestFrameSize + modtypes.TagBytes)
	if !IsRFC2544Test(step.TestType) && !isRFC2889Test(step.TestType) {
		smallest = MinExtendedFrameSize + modtypes.TagBytes
	}
	if isPathCheckTest(step.TestType) {
		return nil // It chooses its frames by the segment size.
	}
	plan := &runPlan{}
	for _, run := range stepExecutions(step) {
		sizes := []uint32{plan.moduleConfig("", step, run).FrameSize}
		if run.mix != nil {
			if err := checkMixTest(step.TestType, run.label); err != nil {
				return refuse(apierr.InvalidInput, i18n.RefusedMixNotHere,
					apierr.Values{"test": step.TestType, "mix": run.label}).WithCause(err).WithField("frameSize")
			}
			if err := modtypes.ValidateFrameMix(run.mix, smallest); err != nil {
				return refuse(apierr.InvalidInput, i18n.RefusedVLANMix,
					apierr.Values{"mix": run.label, valueLimit: smallest}).WithCause(err).WithField("frameSize")
			}
			sizes = nil
		}
		for _, size := range sizes {
			if size < smallest {
				return refuse(apierr.InvalidInput, i18n.RefusedVLANFrameSmall,
					apierr.Values{"size": size, valueLimit: smallest}).WithField("frameSize")
			}
		}
	}
	return nil
}
