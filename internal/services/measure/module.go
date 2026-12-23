// SPDX-License-Identifier: BUSL-1.1

// Package measure implements the Measure module: the UDP probe, which reports
// round-trip delay and loss.
package measure

import "slices"

const (
	// ModuleName is the unique identifier for the Measure module.
	ModuleName = "measure"

	// DisplayName is the human-readable name.
	DisplayName = "Measure"

	// ColorHex is the module's UI color (Blue).
	ColorHex = "#2563eb"

	// StandardRef says what the module's test is; it follows no standard.
	StandardRef = "UDP probe"

	// TestUDPProbe is the module's one test type.
	TestUDPProbe = "udp_probe"
)

func testTypes() []string {
	return []string{TestUDPProbe}
}

func testDescriptions() map[string]string {
	return map[string]string{TestUDPProbe: "Round-trip delay and loss, UDP probe"}
}

// Module implements the services.Module interface for the UDP probe.
type Module struct{}

// New creates a new Measure module instance.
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
	return "Round-trip delay and loss, measured with UDP probes"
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
