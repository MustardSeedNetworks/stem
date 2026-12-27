// SPDX-License-Identifier: BUSL-1.1

// Package certify implements the Certify module, which tests against limits. It certifies nothing.
// This module owns the RFC 2889 two-port forwarding test, UDP path checks, and the TSN latency test.
package certify

import (
	"errors"
	"slices"
)

const (
	// ModuleName is the unique identifier for the Certify module.
	ModuleName = "certify"

	// DisplayName is the human-readable name.
	DisplayName = "Certify"

	// ColorHex is the module's UI color (Green).
	ColorHex = "#16a34a"

	// StandardRef is the primary standard this module implements.
	StandardRef = "RFC 2889/TSN"
)

// Test type identifiers. Used as the canonical wire name in the API,
// the registry, and the dispatcher.
const (
	TestRFC2889Forwarding   = "rfc2889_forwarding"
	TestRFC2889Broadcast    = "rfc2889_broadcast"
	TestPathCheckThroughput = "pathcheck_throughput"
	TestPathCheckRTT        = "pathcheck_rtt"
	TestTSNLatency          = "tsn_latency"
	TestTCPThroughput       = "rfc6349_throughput"
	TestTwoWay              = "two_way_throughput"
)

func testTypes() []string {
	return []string{
		// RFC 2889 LAN Switch
		TestRFC2889Forwarding,
		TestRFC2889Broadcast,
		// RFC 6349 TCP
		TestTCPThroughput,
		// Stem's own
		TestTwoWay,
		// UDP path checks
		TestPathCheckThroughput,
		TestPathCheckRTT,
		// TSN
		TestTSNLatency,
	}
}

func testDescriptions() map[string]string {
	return map[string]string{
		// RFC 2889
		TestRFC2889Forwarding: "RFC 2889 throughput and forwarding rate, two ports",
		TestRFC2889Broadcast:  "RFC 2889 broadcast forwarding and latency, with a paired reflector",
		// RFC 6349
		TestTCPThroughput: "RFC 6349 TCP throughput, with a paired reflector",
		// Stem's own
		TestTwoWay: "Two-way throughput, a rate for each direction, with a paired reflector",
		// UDP path checks
		TestPathCheckThroughput: "Path throughput check, UDP (rate, window, RTT, delivery)",
		TestPathCheckRTT:        "Path RTT check, UDP",
		// TSN
		TestTSNLatency: "TSN round-trip latency, mean deviation and loss",
	}
}

// Parameters that carry the paired session a test runs in (ADR-0017): the key
// that marks the frames of a broadcast or two-way test (refsession.FrameKey), its connections for
// a TCP test, or its far end for a two-way one (twoway.Reflector).
const (
	ParamPairedSession = "paired_session"
	ParamPairedStreams = "paired_streams"
	ParamPairedFarEnd  = "paired_far_end"
)

// NeedsPairing reports whether a test runs in a session with a paired reflector.
func NeedsPairing(testType string) bool {
	return testType == TestRFC2889Broadcast || testType == TestTCPThroughput || testType == TestTwoWay
}

// ErrNotPaired means a test that needs a paired session was run without one.
var ErrNotPaired = errors.New(
	"this test needs a paired reflector: pair the device on the Devices page",
)

// Module implements the services.Module interface for the Certify tests.
type Module struct{}

// New creates a new Certify module instance.
func New() *Module {
	return &Module{}
}

// Name returns the module's unique identifier.
func (m *Module) Name() string {
	return ModuleName
}

// DisplayName returns the human-readable name.
func (m *Module) DisplayName() string {
	return DisplayName
}

// Description returns a brief description of the module's purpose.
func (m *Module) Description() string {
	return "RFC 2889 two-port forwarding, UDP path, and TSN round-trip latency tests against limits"
}

// Color returns the module's UI color in hex format.
func (m *Module) Color() string {
	return ColorHex
}

// Standard returns the primary standard this module implements.
func (m *Module) Standard() string {
	return StandardRef
}

// TestTypes returns the list of test types this module can execute.
func (m *Module) TestTypes() []string {
	return testTypes()
}

// CanRun returns true if this module can execute the given test type.
func (m *Module) CanRun(testType string) bool {
	return slices.Contains(testTypes(), testType)
}

// TestDescription returns the description for a given test type.
func (m *Module) TestDescription(testType string) string {
	return testDescriptions()[testType]
}
