// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

func requestFor(t *testing.T, args ...string) api.TestStartRequest {
	t.Helper()
	flags := parseTestFlagsOrFail(t, args...)
	seconds, err := validateDuration(flags.duration)
	if err != nil {
		t.Fatalf("validateDuration: %v", err)
	}
	tests := strings.Split(flags.testTypes, ",")
	return startRequest(t, flags, tests, parseFrameSizes(flags.frameSizes), seconds)
}

// The Y.1564 example in docs/PERFORMANCE_TESTING.md must produce a request the
// daemon accepts: no frame size below the 70-byte extended-format minimum.
func TestDocumentedY1564CommandBuildsALegalRequest(t *testing.T) {
	doc, err := os.ReadFile("../../docs/PERFORMANCE_TESTING.md")
	if err != nil {
		t.Fatalf("read docs: %v", err)
	}
	var command string
	for line := range strings.SplitSeq(string(doc), "\n") {
		if strings.HasPrefix(line, "stem test ") && strings.Contains(line, "-t y1564") {
			command = line
			break
		}
	}
	if command == "" {
		t.Fatal("no `stem test ... -t y1564` example found in docs/PERFORMANCE_TESTING.md")
	}

	req := requestFor(t, strings.Fields(command)[2:]...)
	cfg := req.Tests[0].Config.Y1564
	if cfg == nil {
		t.Fatal("no Y.1564 config block in the request")
	}
	for _, size := range cfg.FrameSizes {
		if size < api.MinExtendedFrameSize {
			t.Errorf("Y.1564 frame size %d is below the %d-byte minimum", size, api.MinExtendedFrameSize)
		}
	}
}

func TestFrameSizesFlowOnlyToTestsThatShareTheFlagExplicitly(t *testing.T) {
	ladder := []uint32{64, 128, 256, 512, 1024, 1280, 1518}
	tests := []struct {
		name     string
		testType string
		extra    []string
		want     []uint32
	}{
		{"rfc2544 default ladder", "rfc2544_throughput", nil, ladder},
		{"rfc2544 explicit", "rfc2544_throughput", []string{"--frame-sizes", "512"}, []uint32{512}},
		{"y1564 default is its own", "y1564", nil, nil},
		{"y1564 explicit", "y1564", []string{"--frame-sizes", "512"}, []uint32{512}},
		{"y1564 explicit below minimum", "y1564", []string{"--frame-sizes", "64"}, []uint32{64}},
		{"y1564 explicit ladder", "y1564", []string{"--frame-sizes", "64,128,256,512,1024,1280,1518"}, ladder},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-i", "eth0", "--peer", "192.0.2.1", "-t", tc.testType}, tc.extra...)
			cfg := requestFor(t, args...).Tests[0].Config
			var got []uint32
			switch {
			case cfg.RFC2544 != nil:
				got = cfg.RFC2544.FrameSizes
			case cfg.Y1564 != nil:
				got = cfg.Y1564.FrameSizes
			default:
				t.Fatal("no config block")
			}
			if len(got) != len(tc.want) {
				t.Fatalf("frame sizes = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("frame sizes = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// Test types the flags do not configure carry no config block at all, so the
// shared --frame-sizes default cannot reach them.
func TestOtherTestTypesCarryNoFrameSizeConfig(t *testing.T) {
	for _, testType := range []string{"probe", "tsn_latency", "rfc2889_forwarding"} {
		req := requestFor(t, "-i", "eth0", "--peer", "192.0.2.1", "-t", testType)
		if cfg := req.Tests[0].Config; cfg != nil {
			t.Errorf("%s: got config block %+v, want none", testType, cfg)
		}
	}
}

func startRequest(
	t *testing.T,
	flags *testCmdFlags,
	tests []string,
	sizes []uint32,
	seconds uint32,
) api.TestStartRequest {
	t.Helper()
	req, err := buildStartRequest(flags, tests, sizes, seconds)
	if err != nil {
		t.Fatal(err)
	}
	return req
}
