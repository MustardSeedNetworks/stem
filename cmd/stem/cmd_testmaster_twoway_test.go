// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
)

func TestEachDirectionsRateAndLossReachTheTest(t *testing.T) {
	args := []string{
		"-i", "eth0", "--peer", "192.0.2.1", "-t", "two_way_throughput", "-d", "20",
		"--rate-up", "100", "--rate-down", "20", "--max-loss-up", "0.5", "--max-loss-down", "1",
	}
	want := api.TwoWayTestConfig{UpMbps: 100, DownMbps: 20, MaxLossUpPct: 0.5, MaxLossDownPct: 1, Duration: 20}
	if got := requestFor(t, args...).Tests[0].Config.TwoWay; got == nil || *got != want {
		t.Errorf("sent %+v, want %+v", got, want)
	}
	want.FrameSize = 512
	if got := requestFor(t, append(args, "--frame-sizes", "512")...).Tests[0].Config.TwoWay; got == nil ||
		*got != want {
		t.Errorf("sent %+v, want %+v", got, want)
	}
}

func TestARequestThatCannotBeBuiltSaysWhy(t *testing.T) {
	for want, args := range map[string][]string{
		"sends one frame size":        {"-t", "two_way_throughput", "--frame-sizes", "512,1518"},
		"leave --vlan and --dscp out": {"-t", "rfc6349_throughput", "--vlan", "5"},
	} {
		var err error
		said := captureStderr(t, func() { err = testCmd(append(args, "-i", "eth0", "--peer", "192.0.2.10")) })
		if err == nil || !strings.Contains(said, want) {
			t.Errorf("%v: error %v, said %q; want %q", args, err, said, want)
		}
	}
}

func TestATwoWaySettingOutOfRangeIsRefused(t *testing.T) {
	for _, flag := range []string{"--rate-up", "--rate-down", "--max-loss-up", "--max-loss-down"} {
		if _, err := parseTestFlags([]string{flag, "-1"}); err == nil {
			t.Errorf("%s -1 was accepted", flag)
		}
	}
}

func TestATwoWayTestSaysHowLongItCanTake(t *testing.T) {
	for want, tests := range map[bool][]string{
		true: {"rfc2544_latency", "two_way_throughput"}, false: {"rfc2544_latency"},
	} {
		var said bytes.Buffer
		sayHowLongATwoWayTestTakes(&said, tests)
		if got := strings.Contains(said.String(), "up to an hour"); got != want {
			t.Errorf("%v: said %q", tests, said.String())
		}
	}
}
