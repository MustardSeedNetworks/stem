// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Config holds dataplane test configuration parameters. Every build shares it,
// so a setting cannot exist in one and not the other.
type Config struct {
	Interface string
	Peer      string
	PeerPort  uint16
	// VLAN is the tag on every frame, whose size counts it.
	VLAN modtypes.VLAN
	// PacketSocket sends without XDP.
	PacketSocket bool
	// DSCP is the value in every frame's IP header.
	DSCP modtypes.DSCP
	// Services has the Y.1564 services whose frames carry marks of their own.
	Services []ServiceWay
	// LineRate is the link's speed in bits per second, which tests pace against; 0 is
	// what the driver reports.
	LineRate       uint64
	AutoDetect     bool
	TestType       TestType
	FrameSize      uint32
	IncludeJumbo   bool
	TrialDuration  time.Duration
	WarmupPeriod   time.Duration
	InitialRatePct float64
	ResolutionPct  float64
	MaxIterations  uint32
	AcceptableLoss float64
	MeasureLatency bool
	UsePacing      bool
	// Y1564StepDuration is each Y.1564 configuration step's duration; zero
	// keeps the dataplane default.
	Y1564StepDuration time.Duration
	// LossStepPct is the offered-load step of the RFC 2544 frame loss sweep;
	// zero keeps the dataplane default.
	LossStepPct float64
}

// ServiceWay is the VLAN and the DSCP value of one Y.1564 service's frames.
type ServiceWay struct {
	ServiceID uint32
	VLANID    uint16 // 0 for no tag
	Priority  uint8
	// Source is this computer's IPv4 address in the VLAN, for a port that has no
	// interface there.
	Source string
	DSCP   modtypes.DSCP
}

// PeerConfig preserves the dataplane defaults while directing traffic to a reflector.
func PeerConfig(iface, peer string, peerPort uint16) Config {
	return Config{
		Interface: iface,
		Peer:      peer,
		PeerPort:  peerPort,
		UsePacing: true,
	}
}
