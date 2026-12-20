// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"reflect"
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

// --imix sends the mix as IMIX to RFC 2544 and as EMIX to Y.1564; the daemon
// decides whether each test can run it.
func TestIMIXFlagReachesBothBlocks(t *testing.T) {
	flags, err := parseTestFlags([]string{"-i", "eth0", "--peer", "192.0.2.10", "--imix", "128:4,1518:1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []modtypes.FrameMixEntry{{Size: 128, Weight: 4}, {Size: 1518, Weight: 1}}
	req := buildStartRequest(flags, []string{"rfc2544_throughput", "y1564"}, []uint32{64}, 30)
	if got := req.Tests[0].Config.RFC2544.Imix; !reflect.DeepEqual(got, want) {
		t.Errorf("RFC 2544 IMIX = %v, want %v", got, want)
	}
	if got := req.Tests[1].Config.Y1564.Emix; !reflect.DeepEqual(got, want) {
		t.Errorf("Y.1564 EMIX = %v, want %v", got, want)
	}

	if _, err = parseTestFlags([]string{"-i", "eth0", "--imix", "lots"}); err == nil {
		t.Error("--imix lots was accepted")
	}
}
