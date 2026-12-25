// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
)

func TestTheMarksReachEveryTest(t *testing.T) {
	var ran []string
	for _, module := range services.GetAllModules() {
		for _, testType := range module.TestTypes() {
			if testType == "reflect" || testType == certify.TestTCPThroughput {
				continue
			}
			ran = append(ran, testType)
			req := requestFor(t, "-i", "eth0", "--peer", "192.0.2.1", "-t", testType, "--cir", "100",
				"--vlan", "100", "--vlan-priority", "5", "--vlan-source", "192.0.2.9", "--dscp", "0")
			sent, err := json.Marshal(req.Tests[0].Config)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(sent), `"vlanId":100,"vlanPriority":5,"vlanSource":"192.0.2.9","dscp":0`) {
				t.Errorf("%s is sent %s", testType, sent)
			}
		}
	}
	if len(ran) < 15 {
		t.Fatalf("only checked %v", ran)
	}
}

func TestATaggedSweepHasRoomForTheTag(t *testing.T) {
	args := []string{
		"-i",
		"eth0",
		"--peer",
		"192.0.2.1",
		"-t",
		"rfc2544_throughput",
		"--imix",
		"simple",
		"--vlan",
		"100",
	}
	cfg := requestFor(t, args...).Tests[0].Config.RFC2544
	if want := []uint32{68, 128, 256, 512, 1024, 1280, 1522}; !slices.Equal(cfg.FrameSizes, want) {
		t.Errorf("frame sizes %v, want %v", cfg.FrameSizes, want)
	}
	if cfg.Imix[0].Size != 68 || cfg.Imix[2].Size != 1522 {
		t.Errorf("IMIX %v", cfg.Imix)
	}
	cfg = requestFor(t, append(args, "--frame-sizes", "1518")...).Tests[0].Config.RFC2544
	if !slices.Equal(cfg.FrameSizes, []uint32{1518}) {
		t.Errorf("a size that was asked for became %v", cfg.FrameSizes)
	}
}

func TestWhatNoVLANCanBeIsRefused(t *testing.T) {
	for _, args := range [][]string{
		{"--vlan", "0"},
		{"--vlan", "blue"},
		{"--vlan", "70000"},
		{"--vlan-priority", "300"},
		{"--vlan-priority", "-1"},
		{"--dscp", "EF"},
		{"--dscp", "300"},
	} {
		if _, err := parseTestFlags(args); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	for _, mark := range []string{"--vlan", "--dscp"} {
		flags := parseTestFlagsOrFail(t, "-i", "eth0", mark, "40")
		_, err := buildStartRequest(flags, []string{certify.TestTCPThroughput}, nil, 1)
		if err == nil || !strings.Contains(err.Error(), "leave --vlan and --dscp out") {
			t.Errorf("%s: error %v: the TCP test would run without it", mark, err)
		}
	}
}
