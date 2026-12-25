// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/netif"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

func onVLAN100(sizes ...uint32) *TestConfig {
	return &TestConfig{RFC2544: &RFC2544TestConfig{
		VLANID: 100, VLANSource: "192.0.2.10", FrameSizes: sizes,
	}}
}

func refusedField(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	refusal, ok := errors.AsType[*apierr.Error](err)
	if !ok {
		t.Fatalf("%v is no answer of the API", err)
	}
	return refusal.Field
}

func TestMarksThatNoFrameCanCarryAreRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		marks MarkSettings
		want  string
	}{
		"none":                    {MarkSettings{}, ""},
		"complete":                {MarkSettings{4094, 7, "192.0.2.10", new(uint8(63))}, ""},
		"DSCP too high":           {MarkSettings{DSCP: new(uint8(64))}, "dscp"},
		"DSCP 0 alone":            {MarkSettings{DSCP: new(uint8(0))}, ""},
		"ID too high":             {MarkSettings{VLANID: 4095}, "vlanId"},
		"priority too high":       {MarkSettings{VLANID: 1, VLANPriority: 8}, "vlanPriority"},
		"priority without a VLAN": {MarkSettings{VLANPriority: 1}, "vlanPriority"},
		"address without a VLAN":  {MarkSettings{VLANSource: "192.0.2.10"}, "vlanSource"},
		"a name":                  {MarkSettings{VLANID: 1, VLANSource: "tester"}, "vlanSource"},
		"IPv6":                    {MarkSettings{VLANID: 1, VLANSource: "2001:db8::1"}, "vlanSource"},
		"a group":                 {MarkSettings{VLANID: 1, VLANSource: "224.0.0.1"}, "vlanSource"},
	} {
		if got := refusedField(t, checkMarks(tc.marks)); got != tc.want {
			t.Errorf("%s: refused for %q, want %q", name, got, tc.want)
		}
	}
}

func TestATaggedFrameNeedsRoomForItsTag(t *testing.T) {
	mix := []modtypes.FrameMixEntry{{Size: 64, Weight: 1}, {Size: 570, Weight: 1}}
	vlan := MarkSettings{VLANID: 100}
	for name, tc := range map[string]struct {
		testType string
		config   *TestConfig
		refused  bool
	}{
		"RFC 2544, 64":  {"rfc2544_throughput", onVLAN100(128, 64), true},
		"RFC 2544, 68":  {"rfc2544_throughput", onVLAN100(68, 1522), false},
		"IMIX":          {"rfc2544_throughput", &TestConfig{RFC2544: &RFC2544TestConfig{MarkSettings: vlan, Imix: mix}}, true},
		"Y.1564, 70":    {"y1564", &TestConfig{Y1564: &Y1564TestConfig{MarkSettings: vlan, FrameSizes: []uint32{70}}}, true},
		"Y.1564, 74":    {"y1564", &TestConfig{Y1564: &Y1564TestConfig{MarkSettings: vlan, FrameSizes: []uint32{74}}}, false},
		"RFC 2889, own": {"rfc2889_forwarding", &TestConfig{RFC2889: &RFC2889TestConfig{MarkSettings: vlan}}, false},
		"stream, 70":    {"custom_stream", &TestConfig{TrafficGen: &TrafficGenTestConfig{MarkSettings: vlan, FrameSize: 70}}, true},
		"segments":      {"pathcheck_rtt", &TestConfig{PathCheck: &PathCheckTestConfig{MarkSettings: vlan}}, false},
	} {
		err := validateTaggedSizes(RunPlanStep{TestType: tc.testType, Config: tc.config})
		if got := refusedField(t, err); (got == "frameSize") != tc.refused {
			t.Errorf("%s: refused for %q, want refused=%v", name, got, tc.refused)
		}
	}
}

// What cannot work is said before the start. Later it would look like a silent peer.
func TestTheWayToAVLANIsCheckedBeforeTheStart(t *testing.T) {
	none := func(uint16) (vlanInterface, error) { return vlanInterface{}, nil }
	port := vlanPort{name: "eth0", mtu: 1500, interfaceOn: none}
	joined := port
	on100 := func(on, hasAddress bool) vlanPort {
		joined.interfaceOn = func(id uint16) (vlanInterface, error) {
			return map[uint16]vlanInterface{100: {name: "eth0.100", on: on, hasAddress: hasAddress}}[id], nil
		}
		return joined
	}
	off, bare := on100(false, true), on100(true, false)
	joined = on100(true, true)
	service := port
	service.interfaceOn = func(uint16) (vlanInterface, error) { return vlanInterface{}, netif.ErrServiceVLAN }
	tagging := port
	tagging.tags = true
	noSource := &TestConfig{RFC2544: &RFC2544TestConfig{VLANID: 100, FrameSizes: []uint32{128}}}
	broadcast := &TestConfig{RFC2889: &RFC2889TestConfig{
		VLANID: 100, VLANSource: "192.0.2.10", FrameSize: 128,
	}}
	segments := &TestConfig{PathCheck: &PathCheckTestConfig{
		VLANID: 100, VLANSource: "192.0.2.10", MSS: 1460,
	}}
	tooLong := &TestConfig{PathCheck: &PathCheckTestConfig{
		VLANID: 100, VLANSource: "192.0.2.10", MSS: 1461,
	}}
	for name, tc := range map[string]struct {
		port     vlanPort
		testType string
		config   *TestConfig
		want     string
		says     string
	}{
		"no VLAN":                    {tagging, "rfc2544_latency", nil, "", ""},
		"address given":              {port, "rfc2544_latency", onVLAN100(1522), "", ""},
		"VLAN interface":             {joined, "rfc2544_latency", noSource, "", ""},
		"neither":                    {port, "rfc2544_latency", noSource, "vlanSource", "VLAN interface for VLAN 100 on eth0"},
		"interface off":              {off, "rfc2544_latency", noSource, "vlanSource", "Turn it on"},
		"interface without address":  {bare, "rfc2544_latency", noSource, "vlanSource", "Give it an IPv4 address"},
		"off, address given":         {off, "rfc2544_latency", onVLAN100(1522), "", ""},
		"off, paired":                {off, "rfc2889_broadcast", broadcast, "vlanId", "turn it on"},
		"without address, paired":    {bare, "rfc2889_broadcast", broadcast, "vlanId", "with an IPv4 address"},
		"802.1ad interface":          {service, "rfc2544_latency", noSource, "vlanId", "802.1Q interface for VLAN 100"},
		"802.1ad, address given":     {service, "rfc2544_latency", onVLAN100(1522), "", ""},
		"802.1ad, paired":            {service, "rfc2889_broadcast", broadcast, "vlanId", "802.1Q interface"},
		"on a VLAN interface":        {tagging, "rfc2544_latency", onVLAN100(128), "vlanId", "choose the port itself"},
		"paired, no VLAN interface":  {port, "rfc2889_broadcast", broadcast, "vlanId", "VLAN interface for VLAN 100"},
		"paired, VLAN interface":     {joined, "rfc2889_broadcast", broadcast, "", ""},
		"frame longer than the port": {port, "rfc2544_latency", onVLAN100(128, 1523), "frameSize", "MTU"},
		"segment that fits":          {port, "pathcheck_rtt", segments, "", ""},
		"segment that does not":      {port, "pathcheck_rtt", tooLong, "frameSize", "MTU"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.port.check(RunPlanStep{TestType: tc.testType, Config: tc.config})
			if got := refusedField(t, err); got != tc.want {
				t.Fatalf("refused for %q, want %q: %v", got, tc.want, err)
			}
			if refusal, ok := errors.AsType[*apierr.Error](err); ok && !strings.Contains(refusal.Hint, tc.says) {
				t.Errorf("hint %q does not say %q", refusal.Hint, tc.says)
			}
		})
	}
}

func TestAMissingAnswerNamesTheVLAN(t *testing.T) {
	step := RunPlanStep{TestType: "rfc2544_latency", Config: onVLAN100(128)}
	for _, err := range []error{
		dataplane.ErrNoFramesReturned, dataplane.ErrNoNeighbor,
		dataplane.ErrNoRoute, // Through this computer's own interface on the VLAN.
	} {
		if got := classifyRunFailure(err).onVLAN(step).Hint; !strings.Contains(got, "VLAN 100") {
			t.Errorf("%v: the hint does not name the VLAN: %s", err, got)
		}
	}
	untagged := RunPlanStep{TestType: "rfc2544_latency"}
	for _, same := range []struct {
		failure runFailure
		step    RunPlanStep
	}{{failed(i18n.CriteriaNotMet.Failure()), step}, {failed(i18n.NoReturn.Failure()), untagged}} {
		if got := same.failure.onVLAN(same.step); !reflect.DeepEqual(got, same.failure) {
			t.Errorf("%+v became %+v", same.failure, got)
		}
	}
}
