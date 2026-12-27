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
		return apierr.Invalid("dscp", fmt.Sprintf("There is no DSCP value %d.", *c.DSCP),
			"Enter a value from 0 to 63, or leave it out.")
	case c.VLANID > modtypes.MaxVLANID:
		return apierr.Invalid("vlanId", fmt.Sprintf("There is no VLAN %d.", c.VLANID),
			"Enter an ID from 1 to 4094, or leave it out to send the frames without a tag.")
	case c.VLANPriority > modtypes.MaxVLANPriority:
		return apierr.Invalid("vlanPriority", fmt.Sprintf("The priority %d is outside 0 to 7.", c.VLANPriority),
			"Choose a priority from 0 to 7.")
	case c.VLANID == 0 && c.VLANPriority != 0:
		return apierr.Invalid("vlanPriority", "A priority is part of a VLAN tag, and no VLAN ID is set.",
			"Enter the VLAN ID, or leave the priority out.")
	case c.VLANID == 0 && c.VLANSource != "":
		return apierr.Invalid("vlanSource", "An address in the VLAN is set, and no VLAN ID.",
			"Enter the VLAN ID, or leave the address out.")
	case c.VLANSource != "" && !isHostIPv4(c.VLANSource):
		return apierr.Invalid("vlanSource", fmt.Sprintf("%q is not an IPv4 address of a computer.", c.VLANSource),
			"Enter a free address of the VLAN's network, such as 192.0.2.10.")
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
	text := failed(why.failure)
	return apierr.Wrap(why, apierr.InvalidInput, text.Message, text.Hint).WithField("vlanId")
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
		return apierr.Invalid("vlanId",
			fmt.Sprintf("Interface %s already puts its frames on a VLAN, and a second tag would hide it.", p.name),
			"Leave the VLAN ID out to test on that VLAN, or choose the port itself.")
	}
	iface, err := p.interfaceOn(vlan.VLANID)
	hasInterface := iface.name != ""
	if errors.Is(err, netif.ErrServiceVLAN) && (vlan.VLANSource == "" || certify.NeedsPairing(step.TestType)) {
		return apierr.Invalid(
			"vlanId",
			fmt.Sprintf(
				"The interface that port %s has on VLAN %d is of the 802.1ad kind, and Stem sends 802.1Q frames.",
				p.name,
				vlan.VLANID,
			),
			fmt.Sprintf("Give this computer an 802.1Q interface for VLAN %d on %s.", vlan.VLANID, p.name),
		)
	}
	if err != nil && !errors.Is(err, netif.ErrServiceVLAN) {
		return apierr.Wrap(err, apierr.Unavailable,
			fmt.Sprintf("Stem could not find out whether port %s has an interface on VLAN %d.", p.name, vlan.VLANID),
			"Try again. If it happens again, check the service log (`stem logs`).")
	}
	if certify.NeedsPairing(step.TestType) && !iface.usable() {
		return noVLANInterface(p.name, vlan.VLANID, nil)
	}
	if !hasInterface && vlan.VLANSource == "" {
		return apierr.Invalid(
			"vlanSource",
			fmt.Sprintf("Port %s has no interface on VLAN %d, so Stem has no address there to find the peer from.",
				p.name, vlan.VLANID),
			fmt.Sprintf(
				"Enter a free address of that VLAN's network for this computer. For a paired device, or a peer "+
					"behind a router, give this computer a VLAN interface for VLAN %d on %s instead.",
				vlan.VLANID,
				p.name,
			),
		)
	}
	if vlan.VLANSource == "" {
		if err = p.unusable(iface, step); err != nil {
			return err
		}
	}
	largest := largestFrame(step)
	if limit := p.mtu + ethernetBytes + modtypes.TagBytes; p.mtu > 0 && largest > limit {
		return apierr.Invalid("frameSize",
			fmt.Sprintf("Port %s sends frames of up to %d bytes with a VLAN tag, and this test has one of %d.",
				p.name, limit, largest),
			"Choose smaller frames, or raise the port's MTU.")
	}
	return nil
}

// unusable refuses a VLAN interface that a step needs and that is off or has no address.
func (p vlanPort) unusable(iface vlanInterface, step RunPlanStep) error {
	id := step.Config.marks(step.TestType).VLANID
	lacks, repair := "is turned off", "Turn it on, with an IPv4 address of that VLAN's network"
	switch {
	case iface.on && iface.hasAddress:
		return nil
	case iface.on:
		lacks, repair = "has no IPv4 address", "Give it an IPv4 address of that VLAN's network"
	}
	message := fmt.Sprintf("Interface %s, which port %s has on VLAN %d, %s.", iface.name, p.name, id, lacks)
	return apierr.Invalid("vlanSource", message,
		repair+", or enter a free address of the network here for this computer.")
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
				return apierr.Invalid("frameSize", err.Error()+".", "Leave the mix out for this test.")
			}
			if err := modtypes.ValidateFrameMix(run.mix, smallest); err != nil {
				return taggedSizeError(run.label+": "+err.Error(), smallest)
			}
			sizes = nil
		}
		for _, size := range sizes {
			if size < smallest {
				return taggedSizeError(fmt.Sprintf(
					"A frame of %d bytes has no room for a VLAN tag and the test's data", size), smallest)
			}
		}
	}
	return nil
}

func taggedSizeError(message string, smallest uint32) error {
	return apierr.Invalid("frameSize", message+".",
		fmt.Sprintf("With a VLAN tag, which the frame size counts, choose at least %d bytes.", smallest))
}
