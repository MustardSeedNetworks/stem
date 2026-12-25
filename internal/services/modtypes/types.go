// SPDX-License-Identifier: BUSL-1.1

// Package modtypes provides shared types used across all module executors.
// This package exists to avoid import cycles between modules and sub-modules.
package modtypes

import (
	"errors"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

// Error sentinels for module operations.
var (
	// ErrTestNotImplemented is returned when a test type is not yet implemented.
	ErrTestNotImplemented = errors.New("test type not implemented")

	// ErrModuleNotExecutor is returned when trying to execute on a non-executor module.
	ErrModuleNotExecutor = errors.New("module does not support execution")

	// ErrInvalidConfig is returned when test configuration is invalid.
	ErrInvalidConfig = errors.New("invalid test configuration")
)

// Executor runs a module's tests against a live dataplane. Each executable
// module owns its Executor; the factory is held in the module registry
// (Registry.Factory) alongside the module's metadata, so a module is a single
// source of truth rather than being split across a parallel map in the API
// layer. Reflector has a different lifecycle and is not an Executor.
type Executor interface {
	Close()
	Execute(testType string, cfg *TestConfig) (*Result, error)
}

// ExecutorFactory builds an Executor bound to a network interface.
type ExecutorFactory func(iface string) (Executor, error)

// Result is a generic test result returned by all module executors. Build it
// with NewResult or NewErrorResult, which take the verdict from the measurement.
type Result struct {
	TestType   string
	ModuleName string
	Verdict    Verdict
	// Reason is why the verdict is not a pass, in English, and Why the same by its code.
	// A test that could not run has no Why.
	Reason string
	Why    *i18n.Why
	// Criteria are the limits the verdict was judged against, nil without any.
	Criteria Criteria
	// VLAN is what became of the tag on the frames, nil for a test without one.
	VLAN *TagResult
	// DSCP is what became of the value in the IP headers, nil when none was chosen.
	DSCP *DSCPResult
	Data any
}

// Load is the highest rate a test's settings make it send.
type Load struct {
	Field string // the request's setting
	Name  string // how a message begins that says what the rate is
	Mbps  float64
	// WireShare is how many bits the wire carries for each bit that Mbps counts.
	WireShare float64
	Frames    string // what the share depends on, if it does
	Hint      string // what to change; the default is the rate or the frame size
}

// WireOverheadBytes is what each Ethernet frame takes beside its own bytes: the
// preamble, the start of frame delimiter and the gap.
const WireOverheadBytes = 20

// DefaultMbps is a test's default rate, or what its link carries when that is less:
// nobody asked for the default, so it must not be what a link is too slow for.
func (c *TestConfig) DefaultMbps(mbps, wireShare float64) float64 {
	const bitsPerMegabit = 1e6
	if c.LinkBps == 0 {
		return mbps
	}
	return min(mbps, float64(c.LinkBps)/bitsPerMegabit/wireShare)
}

// TestConfig holds configuration for test execution.
type TestConfig struct {
	Interface string
	// LinkBps is the link's speed in bits per second (internal/linkspeed).
	LinkBps   uint64
	Peer      string
	PeerPort  uint16
	FrameSize uint32
	// VLAN is the tag on every frame. FrameSize counts it.
	VLAN VLAN
	// PacketSocket sends without XDP. That is slower, and never restarts the port's link.
	PacketSocket bool
	// DSCP is the value in every frame's IP header.
	DSCP DSCP
	// FrameMix, when set, replaces FrameSize with one mixed-size stream.
	FrameMix []FrameMixEntry
	Duration int
	Params   map[string]any
}

// Parameter extraction helpers for safe type conversion.
// JSON decoding converts all numbers to float64, so we need to handle both
// native types and float64 conversions.

// GetFloat64Param extracts a float64 parameter from a map.
func GetFloat64Param(params map[string]any, key string, defaultVal float64) float64 {
	if params == nil {
		return defaultVal
	}
	v, ok := params[key]
	if !ok {
		return defaultVal
	}
	return convertToFloat64(v, defaultVal)
}

// convertToFloat64 converts various numeric types to float64.
func convertToFloat64(v any, defaultVal float64) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int:
		return float64(val)
	case int64:
		return float64(val)
	case int32:
		return float64(val)
	default:
		return defaultVal
	}
}

// GetUint64Param extracts a uint64 parameter from a map.
func GetUint64Param(params map[string]any, key string, defaultVal uint64) uint64 {
	if params == nil {
		return defaultVal
	}
	v, ok := params[key]
	if !ok {
		return defaultVal
	}
	return convertToUint64(v, defaultVal)
}

// convertToUint64 converts various numeric types to uint64.
func convertToUint64(v any, defaultVal uint64) uint64 {
	switch val := v.(type) {
	case float64:
		if val >= 0 {
			return uint64(val)
		}
	case uint64:
		return val
	case int64:
		if val >= 0 {
			return uint64(val)
		}
	case int:
		if val >= 0 {
			return uint64(val)
		}
	}
	return defaultVal
}

// GetUint32Param extracts a uint32 parameter from a map.
func GetUint32Param(params map[string]any, key string, defaultVal uint32) uint32 {
	if params == nil {
		return defaultVal
	}
	v, ok := params[key]
	if !ok {
		return defaultVal
	}
	return convertToUint32(v, defaultVal)
}

// convertToUint32 converts various numeric types to uint32.
func convertToUint32(v any, defaultVal uint32) uint32 {
	const maxUint32 = 4294967295 // ^uint32(0)

	switch val := v.(type) {
	case float64:
		if val >= 0 && val <= maxUint32 {
			return uint32(val)
		}
	case uint32:
		return val
	case int:
		if val >= 0 && val <= maxUint32 {
			return uint32(val)
		}
	case int64:
		if val >= 0 && val <= maxUint32 {
			return uint32(val)
		}
	}
	return defaultVal
}

// GetIntParam extracts an int parameter from a map.
func GetIntParam(params map[string]any, key string, defaultVal int) int {
	if params == nil {
		return defaultVal
	}
	v, ok := params[key]
	if !ok {
		return defaultVal
	}
	return convertToInt(v, defaultVal)
}

// convertToInt converts various numeric types to int.
func convertToInt(v any, defaultVal int) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case int64:
		return int(val)
	case int32:
		return int(val)
	default:
		return defaultVal
	}
}

// GetBoolParam extracts a bool parameter from a map.
func GetBoolParam(params map[string]any, key string, defaultVal bool) bool {
	if params == nil {
		return defaultVal
	}
	v, exists := params[key]
	if !exists {
		return defaultVal
	}
	if b, isBool := v.(bool); isBool {
		return b
	}
	return defaultVal
}

// GetStringParam extracts a string parameter from a map.
func GetStringParam(params map[string]any, key string, defaultVal string) string {
	if params == nil {
		return defaultVal
	}
	v, exists := params[key]
	if !exists {
		return defaultVal
	}
	if s, isString := v.(string); isString {
		return s
	}
	return defaultVal
}

// GetUint8Param extracts a uint8 parameter from a map with bounds checking.
func GetUint8Param(params map[string]any, key string, defaultVal uint8) uint8 {
	if params == nil {
		return defaultVal
	}
	v, ok := params[key]
	if !ok {
		return defaultVal
	}
	return convertToUint8(v, defaultVal)
}

// convertToUint8 converts various numeric types to uint8.
func convertToUint8(v any, defaultVal uint8) uint8 {
	const maxUint8 = 255

	switch val := v.(type) {
	case float64:
		if val >= 0 && val <= maxUint8 {
			return uint8(val)
		}
	case uint8:
		return val
	case int:
		if val >= 0 && val <= maxUint8 {
			return uint8(val)
		}
	case int64:
		if val >= 0 && val <= maxUint8 {
			return uint8(val)
		}
	case uint32:
		if val <= maxUint8 {
			return uint8(val)
		}
	}
	return defaultVal
}

// SafeIntToUint32 converts an int to uint32 with bounds checking.
// Returns 0 for negative values, [math.MaxUint32] for overflow.
func SafeIntToUint32(n int) uint32 {
	const maxUint32 = 4294967295

	if n < 0 {
		return 0
	}
	if n > maxUint32 {
		return maxUint32
	}
	return uint32(n)
}
