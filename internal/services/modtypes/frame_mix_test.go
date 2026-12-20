// SPDX-License-Identifier: BUSL-1.1

package modtypes_test

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func TestValidateFrameMix(t *testing.T) {
	tooMany := make([]modtypes.FrameMixEntry, modtypes.MaxFrameMixEntries+1)
	for i := range tooMany {
		tooMany[i] = modtypes.FrameMixEntry{Size: uint32(100 + i), Weight: 1}
	}

	tests := []struct {
		name    string
		mix     []modtypes.FrameMixEntry
		minSize uint32
		valid   bool
	}{
		{"simple IMIX", modtypes.SimpleIMIX(), modtypes.MinFrameMixSize, true},
		{"simple IMIX under the Y.1564 minimum", modtypes.SimpleIMIX(), 70, false},
		{"one size", []modtypes.FrameMixEntry{{Size: 512, Weight: 1}}, 64, true},
		{"largest size and weight", []modtypes.FrameMixEntry{{Size: 9216, Weight: 1000}}, 64, true},
		{"empty", nil, 64, false},
		{"too many sizes", tooMany, 64, false},
		{"size below the minimum", []modtypes.FrameMixEntry{{Size: 63, Weight: 1}}, 64, false},
		{"size above the maximum", []modtypes.FrameMixEntry{{Size: 9217, Weight: 1}}, 64, false},
		{"zero weight", []modtypes.FrameMixEntry{{Size: 128, Weight: 0}}, 64, false},
		{"weight above the maximum", []modtypes.FrameMixEntry{{Size: 128, Weight: 1001}}, 64, false},
		{"repeated size", []modtypes.FrameMixEntry{{Size: 128, Weight: 1}, {Size: 128, Weight: 2}}, 64, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := modtypes.ValidateFrameMix(tc.mix, tc.minSize)
			if tc.valid && err != nil {
				t.Fatalf("ValidateFrameMix = %v, want nil", err)
			}
			if !tc.valid && !errors.Is(err, modtypes.ErrInvalidFrameMix) {
				t.Fatalf("ValidateFrameMix = %v, want ErrInvalidFrameMix", err)
			}
		})
	}
}

func TestFrameMixMean(t *testing.T) {
	// (7*64 + 4*570 + 1518) / 12
	if got, want := modtypes.FrameMixMean(modtypes.SimpleIMIX()), 4246.0/12; math.Abs(got-want) > 1e-12 {
		t.Errorf("Simple IMIX mean = %v, want %v", got, want)
	}
	if got := modtypes.FrameMixMean(nil); got != 0 {
		t.Errorf("empty mix mean = %v, want 0", got)
	}
}

func TestSupportsFrameMix(t *testing.T) {
	for testType, want := range map[string]bool{
		"rfc2544_throughput":      true,
		"rfc2544_latency":         true,
		"y1564":                   true,
		"y1564_config":            true,
		"y1564_perf":              true,
		"rfc2544_frame_loss":      false,
		"rfc2544_back_to_back":    false,
		"rfc2544_system_recovery": false,
		"rfc2544_reset":           false,
		"mef":                     false,
	} {
		if got := modtypes.SupportsFrameMix(testType); got != want {
			t.Errorf("SupportsFrameMix(%q) = %v, want %v", testType, got, want)
		}
	}
}

// The bounds have one definition, in include/rfc2544.h, whose fixed array the
// dataplane copies a mix into. Go mirrors them because modtypes builds without
// CGO, and nothing else would catch the two drifting.
func TestFrameMixBoundsMatchTheHeader(t *testing.T) {
	header, err := os.ReadFile(filepath.Join("..", "..", "..", "include", "rfc2544.h"))
	if err != nil {
		t.Fatalf("read header: %v", err)
	}
	for name, want := range map[string]int{
		"IMIX_MAX_ENTRIES":       modtypes.MaxFrameMixEntries,
		"IMIX_MAX_WEIGHT":        modtypes.MaxFrameMixWeight,
		"IMIX_MAX_FRAME_SIZE":    modtypes.MaxFrameMixSize,
		"RFC2544_MIN_FRAME_SIZE": modtypes.MinFrameMixSize,
	} {
		match := regexp.MustCompile(`(?m)^#define\s+` + name + `\s+(\d+)\s*$`).FindSubmatch(header)
		if match == nil {
			t.Errorf("%s not found in include/rfc2544.h", name)
			continue
		}
		if got, _ := strconv.Atoi(string(match[1])); got != want {
			t.Errorf("%s: header says %d, Go says %d", name, got, want)
		}
	}
}
