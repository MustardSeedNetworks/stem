// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

// settingBlock is one block of a test step's config: a value for every field a
// run may set, another value for each, and the test types that read the block.
type settingBlock struct {
	base    map[string]any
	changed map[string]any
	tests   []string
	// refusedBy says which fields the API refuses, with a reason, for each test
	// type that could not honor them.
	refusedBy map[string][]string
}

// settingBlocks are blocksWithoutMarks, with the settings that all but the TCP test share.
func settingBlocks() map[string]settingBlock {
	blocks := blocksWithoutMarks()
	for name, block := range blocks {
		if name == "rfc6349" {
			continue
		}
		maps.Copy(block.base, map[string]any{"vlanId": 100})
		maps.Copy(block.changed, map[string]any{
			"vlanId": 101, "vlanPriority": 5, "vlanSource": "192.0.2.10", "dscp": 46,
		})
	}
	return blocks
}

func blocksWithoutMarks() map[string]settingBlock {
	mix := []any{map[string]any{"size": 128, "weight": 1}, map[string]any{"size": 512, "weight": 1}}
	return map[string]settingBlock{
		"rfc2544": {
			base: map[string]any{
				"duration": 10, "frameSizes": []any{128}, "resolution": 1.0, "maxLoss": 0.0, "warmup": 2,
				"stepSize": 10.0,
			},
			changed: map[string]any{
				"duration": 11, "frameSizes": []any{256}, "imix": mix, "resolution": 2.0, "maxLoss": 0.5, "warmup": 3,
				"trials": 4, "stepSize": 20.0,
			},
			tests: []string{
				"rfc2544_throughput", "rfc2544_latency", "rfc2544_frame_loss", "rfc2544_back_to_back",
				"rfc2544_system_recovery", "rfc2544_reset",
			},
			refusedBy: map[string][]string{
				"rfc2544_throughput": {"trials"},
				"rfc2544_latency":    {"trials"},
				"rfc2544_frame_loss": {"trials"},
				"rfc2544_reset":      {"trials"},
			},
		},
		"rfc2889": {
			base:    map[string]any{"frameSize": 128, "duration": 10, "warmup": 2, "acceptableLoss": 0.0},
			changed: map[string]any{"frameSize": 256, "duration": 11, "warmup": 3, "acceptableLoss": 0.5},
			tests:   []string{"rfc2889_forwarding", "rfc2889_broadcast"},
		},
		"rfc6349": {
			base: map[string]any{
				"bottleneckMbps": 100.0, "streams": 1, "duration": 10, "windowBytes": 65536,
				"maxTransferTimeRatio": 1.5, "minEfficiencyPct": 90.0, "maxBufferDelayPct": 50.0,
			},
			changed: map[string]any{
				"bottleneckMbps": 200.0, "streams": 2, "duration": 11, "windowBytes": 131072,
				"maxTransferTimeRatio": 1.6, "minEfficiencyPct": 91.0, "maxBufferDelayPct": 51.0,
			},
			tests: []string{"rfc6349_throughput"},
		},
		"twoWay": {
			base: map[string]any{
				"upMbps":         10.0,
				"downMbps":       5.0,
				"maxLossUpPct":   0.4,
				"maxLossDownPct": 0.0,
				"frameSize":      128,
				"duration":       10,
			},
			changed: map[string]any{
				"upMbps":         11.0,
				"downMbps":       6.0,
				"maxLossUpPct":   0.1,
				"maxLossDownPct": 0.5,
				"frameSize":      256,
				"duration":       11,
			},
			tests: []string{"two_way_throughput"},
		},
		"pathCheck": {
			base: map[string]any{
				"targetRateMbps": 10.0, "minRTTMs": 0.0, "maxRTTMs": 50.0, "rwndSize": 65535, "duration": 10,
				"parallelStreams": 1, "mss": 1460,
			},
			changed: map[string]any{
				"targetRateMbps": 11.0, "minRTTMs": 1.0, "maxRTTMs": 51.0, "rwndSize": 65536, "duration": 11,
				"parallelStreams": 2, "mss": 1400,
			},
			tests: []string{"pathcheck_throughput", "pathcheck_rtt"},
		},
		"y1564": {
			base: map[string]any{
				"cir": 10.0, "frameSizes": []any{128}, "configStepDuration": 10, "perfTestDuration": 20,
				"flrThreshold": 0.0, "fdThreshold": 10.0, "fdvThreshold": 5.0,
			},
			changed: map[string]any{
				"cir": 11.0, "frameSizes": []any{256}, "emix": mix, "configStepDuration": 11, "perfTestDuration": 21,
				"flrThreshold": 0.1, "fdThreshold": 11.0, "fdvThreshold": 6.0,
				"eir": 5.0, "policing": true, "cbs": 12, "ebs": 12,
			},
			tests: []string{"y1564_config", "y1564_perf", "y1564", "mef_config", "mef_perf", "mef"},
			refusedBy: map[string][]string{
				"y1564_config": {"cbs", "ebs"},
				"y1564":        {"cbs", "ebs"},
				"y1564_perf":   {"cbs", "ebs", "eir", "policing"},
				"mef_config":   {"cbs", "ebs", "eir", "policing"},
				"mef_perf":     {"cbs", "ebs", "eir", "policing"},
				"mef":          {"cbs", "ebs", "eir", "policing"},
			},
		},
		"probe": {
			base:    map[string]any{"frameSize": 128, "count": 10, "intervalMs": 100},
			changed: map[string]any{"frameSize": 256, "count": 11, "intervalMs": 101},
			tests:   []string{"udp_probe"},
		},
		"tsn": {
			base: map[string]any{
				"duration": 10, "warmup": 2, "frameSize": 128, "maxLatencyNs": 1000, "maxMeanDeviationNs": 100,
				"maxLossPct": 0.0,
			},
			changed: map[string]any{
				"duration": 11, "warmup": 3, "frameSize": 256, "maxLatencyNs": 1001, "maxMeanDeviationNs": 101,
				"maxLossPct": 0.5,
			},
			tests: []string{"tsn_latency"},
		},
		"trafficGen": {
			base:    map[string]any{"frameSize": 128, "ratePct": 10.0, "duration": 10, "warmup": 2, "streamId": 1},
			changed: map[string]any{"frameSize": 256, "ratePct": 11.0, "duration": 11, "warmup": 3, "streamId": 2},
			tests:   []string{"custom_stream"},
		},
	}
}

// TestEverySettingReachesTheDataplane changes one setting at a time and
// compares everything the module hands the dataplane. A setting that changes
// nothing was accepted and ignored (stem#1759, stem#2523).
func TestEverySettingReachesTheDataplane(t *testing.T) {
	for name, block := range settingBlocks() {
		for _, testType := range block.tests {
			t.Run(testType, func(t *testing.T) {
				if unread := unreadSettings(t, testType, name, block); len(unread) > 0 {
					t.Errorf("settings that change nothing = %v, want none", unread)
				}
			})
		}
	}
}

func unreadSettings(t *testing.T, testType, name string, block settingBlock) []string {
	t.Helper()
	var unread []string
	for field, value := range block.changed {
		switch {
		case slices.Contains(block.refusedBy[testType], field):
			checkRefused(t, testType, name, field, value, block.base)
		case frameMixUnsupported(testType, field):
		case !settingChangesTheRun(t, testType, name, field, value, block.base):
			unread = append(unread, field)
		}
	}
	slices.Sort(unread)
	return unread
}

// Every field of every block is in the table above, every test type reads one
// block, and no field is unread by all the types of its block.
func TestSettingTableIsComplete(t *testing.T) {
	var covered []string
	for field := range reflect.TypeFor[api.TestConfig]().Fields() {
		name := jsonName(field)
		block, ok := settingBlocks()[name]
		if !ok {
			t.Errorf("config block %q has no entry", name)
			continue
		}
		covered = append(covered, block.tests...)
		for _, setting := range reflect.VisibleFields(field.Type.Elem()) {
			if !setting.Anonymous {
				checkSettingCovered(t, name, jsonName(setting), block)
			}
		}
	}
	for testType := range verdictCases() {
		if !slices.Contains(covered, testType) {
			t.Errorf("test type %q reads no block in the table", testType)
		}
	}
}

// The table of used settings has every test type and names only settings of its
// block. A test uses none that the API refuses for it, and every other setting of
// a block is used by one of its tests at least.
func TestTheSettingsTableFitsTheConfigBlocks(t *testing.T) {
	table := modtypes.TestSettings()
	for name, block := range settingBlocks() {
		var used []string
		for _, testType := range block.tests {
			checkUsedSettings(t, testType, table[testType], block)
			used = append(used, table[testType]...)
			delete(table, testType)
		}
		for setting := range block.changed {
			if !slices.Contains(used, setting) && !slices.Contains(refusedEverywhere(), name+"."+setting) {
				t.Errorf("no test uses %s.%s", name, setting)
			}
		}
	}
	for testType := range table {
		t.Errorf("the table has %s, which is no test type", testType)
	}
}

func checkUsedSettings(t *testing.T, testType string, used []string, block settingBlock) {
	t.Helper()
	if len(used) == 0 {
		t.Errorf("%s is not in the table", testType)
	}
	for _, setting := range used {
		if _, ok := block.changed[setting]; !ok || slices.Contains(block.refusedBy[testType], setting) {
			t.Errorf("%s cannot use %s", testType, setting)
		}
	}
}

func checkSettingCovered(t *testing.T, blockName, setting string, block settingBlock) {
	t.Helper()
	if _, listed := block.changed[setting]; !listed {
		t.Errorf("%s.%s has no entry", blockName, setting)
	}
	if slices.Contains(refusedEverywhere(), blockName+"."+setting) {
		return
	}
	if !slices.ContainsFunc(block.tests, func(testType string) bool {
		return !slices.Contains(block.refusedBy[testType], setting)
	}) {
		t.Errorf("every test refuses %s.%s", blockName, setting)
	}
}

// refusedEverywhere are fields the API keeps only to refuse them by name: a
// bandwidth profile's parts that Stem does not test (stem#2523).
func refusedEverywhere() []string { return []string{"y1564.cbs", "y1564.ebs"} }

func jsonName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	return name
}

func frameMixUnsupported(testType, field string) bool {
	switch field {
	case "imix":
		return testType != "rfc2544_throughput" && testType != "rfc2544_latency"
	case "emix":
		return !strings.HasPrefix(testType, "y1564")
	default:
		return false
	}
}

func checkRefused(t *testing.T, testType, block, field string, value any, base map[string]any) {
	t.Helper()
	if _, err := api.ModuleConfigsForTest(settingStep(t, testType, block, with(base, field, value))); err == nil {
		t.Errorf("%s.%s was accepted, and nothing uses it", block, field)
	}
}

func settingChangesTheRun(
	t *testing.T, testType, block, field string, value any, base map[string]any,
) bool {
	t.Helper()
	return !reflect.DeepEqual(
		givenToTheDataplane(t, settingStep(t, testType, block, base)),
		givenToTheDataplane(t, settingStep(t, testType, block, with(base, field, value))),
	)
}

type noStreams struct{}

func (noStreams) Key() refsession.FrameKey { return refsession.FrameKey{} }

func (noStreams) OpenStream(context.Context, func(syscall.RawConn) error) (net.Conn, error) {
	return nil, net.ErrClosed
}

func with(base map[string]any, field string, value any) map[string]any {
	changed := maps.Clone(base)
	changed[field] = value
	return changed
}

func settingStep(t *testing.T, testType, block string, settings map[string]any) api.TestStepRequest {
	t.Helper()
	body, err := json.Marshal(map[string]any{"testType": testType, "config": map[string]any{block: settings}})
	if err != nil {
		t.Fatal(err)
	}
	var step api.TestStepRequest
	if err = json.Unmarshal(body, &step); err != nil {
		t.Fatal(err)
	}
	return step
}

// givenToTheDataplane runs step through its module's own executor and returns
// all it handed the dataplane, for every size and mix, with the criteria the
// result states.
func givenToTheDataplane(t *testing.T, step api.TestStepRequest) []any {
	t.Helper()
	configs, err := api.ModuleConfigsForTest(step)
	if err != nil {
		t.Fatalf("%s: %v", step.TestType, err)
	}
	outcome := verdictCases()[step.TestType]
	measurement := outcome.passed
	if measurement == nil {
		measurement = outcome.ungraded
	}
	if step.TestType == certify.TestTwoWay {
		measurement = twoWayPath{sent: 1, arrived: 0.997} // The limit on this loss decides which trials follow.
	}

	var given []any
	for _, cfg := range configs {
		farEnd := new(scriptedFarEnd)
		dataplane := &scriptedDataplane{measurement: measurement, farEnd: farEnd}
		executor, execErr := dataplane.executor(services.GetModuleForTest(step.TestType).Name())
		if execErr != nil {
			t.Fatal(execErr)
		}
		cfg.Params[certify.ParamPairedSession] = refsession.FrameKey{1} // the daemon opens the session
		cfg.Params[certify.ParamPairedStreams] = noStreams{}
		cfg.Params[certify.ParamPairedFarEnd] = twoway.Reflector(farEnd)
		if _, execErr = executor.Execute(step.TestType, cfg); execErr != nil {
			t.Fatalf("%s: %v", step.TestType, execErr)
		}
		given = append(given, fmt.Sprintf("%+v", dataplane.given))
	}
	return given
}
