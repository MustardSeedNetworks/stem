// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func TestParseFrameMix(t *testing.T) {
	tests := []struct {
		spec    string
		want    []modtypes.FrameMixEntry
		wantErr bool
	}{
		{spec: "none"},
		{spec: "simple", want: modtypes.SimpleIMIX()},
		{spec: " Simple ", want: modtypes.SimpleIMIX()},
		{
			spec: "128:4, 512:2,1518:1",
			want: []modtypes.FrameMixEntry{{Size: 128, Weight: 4}, {Size: 512, Weight: 2}, {Size: 1518, Weight: 1}},
		},
		{spec: "128", wantErr: true},
		{spec: "128:x", wantErr: true},
		{spec: "128:4,", wantErr: true},
		{spec: "-64:1", wantErr: true},
	}
	for _, tt := range tests {
		got, err := parseFrameMix(tt.spec)
		if (err != nil) != tt.wantErr {
			t.Errorf("parseFrameMix(%q) error = %v, wantErr %v", tt.spec, err, tt.wantErr)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("parseFrameMix(%q) = %v, want %v", tt.spec, got, tt.want)
		}
	}
}

// --imix sends the mix as IMIX to RFC 2544 throughput and latency and as
// EMIX to Y.1564, and leaves it off the tests the daemon would refuse it for,
// so a full suite with --imix still runs.
func TestIMIXFlagReachesTheTestsThatMeasureIt(t *testing.T) {
	flags, err := parseTestFlags([]string{"-i", "eth0", "--peer", "192.0.2.10", "--imix", "128:4,1518:1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []modtypes.FrameMixEntry{{Size: 128, Weight: 4}, {Size: 1518, Weight: 1}}
	tests := []string{"rfc2544_throughput", "rfc2544_back_to_back", "y1564", "mef"}
	req := buildStartRequest(flags, tests, []uint32{64}, 30)
	if got := req.Tests[0].Config.RFC2544.Imix; !reflect.DeepEqual(got, want) {
		t.Errorf("throughput IMIX = %v, want %v", got, want)
	}
	if got := req.Tests[1].Config.RFC2544.Imix; got != nil {
		t.Errorf("back-to-back carried IMIX %v", got)
	}
	if got := req.Tests[2].Config.Y1564.Emix; !reflect.DeepEqual(got, want) {
		t.Errorf("Y.1564 EMIX = %v, want %v", got, want)
	}
	if got := req.Tests[3].Config.Y1564.Emix; got != nil {
		t.Errorf("MEF carried EMIX %v", got)
	}

	if _, err = parseTestFlags([]string{"-i", "eth0", "--imix", "lots"}); err == nil {
		t.Error("--imix lots was accepted")
	}
}

// Y.1564 takes no frame sizes unless --frame-sizes is typed, so --imix alone
// makes its run the EMIX stream and nothing else; with --frame-sizes the
// sizes run first and the EMIX after them.
func TestY1564RunsTheEMIXAloneUnlessSizesAreTyped(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		wantSizes []uint32
	}{
		{"mix only", nil, nil},
		{"sizes then mix", []string{"--frame-sizes", "512"}, []uint32{512}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-i", "eth0", "--peer", "192.0.2.10", "--imix", "128:7,1518:1"}, tc.args...)
			flags, err := parseTestFlags(args)
			if err != nil {
				t.Fatal(err)
			}
			cfg := buildStartRequest(flags, []string{"y1564"}, parseFrameSizes(flags.frameSizes), 30).
				Tests[0].Config.Y1564
			if !reflect.DeepEqual(cfg.FrameSizes, tc.wantSizes) {
				t.Errorf("FrameSizes = %v, want %v", cfg.FrameSizes, tc.wantSizes)
			}
			if len(cfg.Emix) != 2 {
				t.Errorf("Emix = %v, want the two-entry mix", cfg.Emix)
			}
		})
	}
}

// A mix no selected test can measure would be dropped from every step; the
// CLI says so before a run that would quietly measure fixed sizes only.
func TestTestCmdRefusesAMixNoTestMeasures(t *testing.T) {
	var err error
	out := captureStderr(t, func() {
		err = testCmd([]string{"-i", "eth0", "--peer", "192.0.2.10", "-t", "rfc2544_back_to_back", "--imix", "simple"})
	})

	if err == nil {
		t.Fatal("testCmd with --imix and only back-to-back = nil error")
	}
	if !strings.Contains(out+err.Error(), "--imix needs a test that measures a mix") {
		t.Errorf("testCmd said %q / %v, which does not name the problem", out, err)
	}
}
