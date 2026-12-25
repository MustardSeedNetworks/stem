// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const dataplaneDir = "../../../../"

func readSource(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(dataplaneDir + path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// structFields are the names of the fields of a C typedef struct.
func structFields(t *testing.T, header, name string) []string {
	t.Helper()
	body := regexp.MustCompile(`(?s)typedef struct \{((?:[^}]|\}\s*\w+\[)*?)\} ` + name + `;`).
		FindStringSubmatch(header)
	if body == nil {
		t.Fatalf("rfc2544.h has no struct %s", name)
	}
	comments := regexp.MustCompile(`(?s)/\*.*?\*/`)
	var fields []string
	for _, m := range regexp.MustCompile(`(\w+)(?:\[\w+\])?;`).FindAllStringSubmatch(
		comments.ReplaceAllString(body[1], ""), -1) {
		fields = append(fields, m[1])
	}
	return fields
}

// readsField reports whether code uses the field for more than setting its
// default or logging it.
func readsField(code, field string) bool {
	for _, m := range regexp.MustCompile(`(?:->|\.)`+field+`\b(\s*=[^=])?`).FindAllStringSubmatch(code, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}

func withoutDefaultsAndLogs(code string) string {
	code = regexp.MustCompile(`(?s)\nvoid \w+_default_\w+\([^{]*\{.*?\n\}\n`).ReplaceAllString(code, "\n")
	return regexp.MustCompile(`(?s)\b\w+_log\([^;]*;`).ReplaceAllString(code, "")
}

// Every setting a test's C config carries must be read by the test. The EIR,
// CBS and EBS reached the dataplane and stopped there (stem#2523).
func TestDataplaneReadsEverySetting(t *testing.T) {
	header := readSource(t, "include/rfc2544.h")
	for _, tc := range []struct{ config, source string }{
		{"rfc2889_config_t", "src/dataplane/common/rfc2889.c"},
		{"pathcheck_config_t", "src/dataplane/common/pathcheck.c"},
		{"probe_config_t", "src/dataplane/common/probe.c"},
		{"tsn_config_t", "src/dataplane/common/tsn.c"},
		{"mef_config_t", "src/dataplane/common/mef.c"},
		{"mef_sla_t", "src/dataplane/common/mef.c"},
		{"y1564_sla_t", "src/dataplane/common/y1564.c"},
	} {
		code := withoutDefaultsAndLogs(readSource(t, tc.source))
		for _, field := range structFields(t, header, tc.config) {
			if !readsField(code, field) {
				t.Errorf("%s never reads %s.%s", tc.source, tc.config, field)
			}
		}
	}
}

// cFunctions are the bodies of the functions in the C sources of the tests.
func cFunctions(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(dataplaneDir + "src/dataplane/common/*.c")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no C sources: %v", err)
	}
	comments := regexp.MustCompile(`(?s)/\*.*?\*/`)
	function := regexp.MustCompile(`(?ms)^(?:static )?[a-z][\w ]*?[ *](\w+)\([^;{]*?\)\n\{\n(.*?)^\}`)
	bodies := make(map[string]string)
	for _, path := range paths {
		code := comments.ReplaceAllString(readSource(t, strings.TrimPrefix(path, dataplaneDir)), "")
		for _, m := range function.FindAllStringSubmatch(withoutDefaultsAndLogs(code), -1) {
			bodies[m[1]] = m[2]
		}
	}
	return bodies
}

// withCallees is the body of a function and of all it calls.
func withCallees(functions map[string]string, name string, seen map[string]bool) string {
	if seen[name] || functions[name] == "" {
		return ""
	}
	seen[name] = true
	var all strings.Builder
	all.WriteString(functions[name])
	for _, call := range regexp.MustCompile(`\b(\w+)\(`).FindAllStringSubmatch(functions[name], -1) {
		all.WriteString(withCallees(functions, call[1], seen))
	}
	return all.String()
}

// methodCode is the C code that a method of Context runs, itself or through other methods:
// the latency test searches for the throughput first.
func methodCode(t *testing.T, functions map[string]string) func(method string) string {
	t.Helper()
	files, err := filepath.Glob("dataplane*.go")
	if err != nil {
		t.Fatal(err)
	}
	method := regexp.MustCompile(`(?ms)^func \(c \*Context\) (\w+)\([^{]*\{\n(.*?)^\}`)
	methods := make(map[string]string)
	for _, file := range files {
		if file == "dataplane_stub.go" || strings.HasSuffix(file, "_test.go") {
			continue
		}
		for _, m := range method.FindAllStringSubmatch(readSource(t, "internal/services/orchestrator/dataplane/"+file), -1) {
			methods[m[1]] = m[2]
		}
	}
	call := regexp.MustCompile(`\b(c|C)\.(\w+)\(`)
	return func(name string) string {
		var all strings.Builder
		seenC, seenGo := make(map[string]bool), map[string]bool{name: true}
		for next := []string{name}; len(next) > 0; next = next[1:] {
			for _, m := range call.FindAllStringSubmatch(methods[next[0]], -1) {
				if m[1] == "C" {
					all.WriteString(withCallees(functions, m[2], seenC))
				} else if !seenGo[m[2]] {
					seenGo[m[2]] = true
					next = append(next, m[2])
				}
			}
		}
		return all.String()
	}
}

// Tests of one family share a form, a config and much of their code, and not
// all of them use all of it. The table that the forms show is held here to what
// each measurement reads. The frame sizes are arguments, one call for each,
// and so is the duration of the Y.1564 performance test.
func TestTheSettingsTableIsWhatEachMeasurementReads(t *testing.T) {
	const config = `(?:config|cfg|sla)(?:->|\.)`
	rfc2544 := map[string]string{
		"duration": config + "trial_duration_sec", "warmup": config + "warmup_sec",
		"resolution": config + "resolution_pct", "maxLoss": config + "acceptable_loss",
		"stepSize": config + "loss_step_pct", "trials": `< trials\b`,
	}
	pathCheck := map[string]string{
		"targetRateMbps": config + "target_rate_mbps", "mss": config + "mss",
		"minRTTMs": config + "min_rtt_ms", "maxRTTMs": config + "max_rtt_ms",
		"rwndSize": config + "rwnd_size", "parallelStreams": config + "parallel_streams",
		"duration": config + "test_duration_sec",
	}
	y1564 := map[string]string{
		"cir": config + "cir_mbps", "eir": config + "eir_mbps", "policing": `\bpolicing\b`,
		"flrThreshold": config + "flr_threshold_pct", "fdThreshold": config + "fd_threshold_ms",
		"fdvThreshold": config + "fdv_threshold_ms", "configStepDuration": config + "step_duration_sec",
	}
	mef := map[string]string{
		"cir": config + "cir_kbps", "flrThreshold": config + "flr_threshold_pct",
		"fdThreshold": config + "mfd_threshold_us", "fdvThreshold": config + "fdr_threshold_us",
		"configStepDuration": config + "config_test_duration_sec",
		"perfTestDuration":   config + "perf_test_duration_sec",
	}
	code := methodCode(t, cFunctions(t))
	for _, tc := range []struct {
		testType, method string
		settings         map[string]string
	}{
		{"rfc2544_throughput", "RunThroughputTest", rfc2544},
		{"rfc2544_latency", "RunLatencyTest", rfc2544},
		{"rfc2544_frame_loss", "RunFrameLossTest", rfc2544},
		{"rfc2544_back_to_back", "RunBackToBackTest", rfc2544},
		{"rfc2544_system_recovery", "RunSystemRecoveryTest", rfc2544},
		{"rfc2544_reset", "RunResetTest", rfc2544},
		{"pathcheck_throughput", "RunPathCheckThroughputTest", pathCheck},
		{"pathcheck_rtt", "RunPathCheckRTTTest", pathCheck},
		{"y1564_config", "RunY1564ConfigTest", y1564},
		{"y1564_perf", "RunY1564PerfTest", y1564},
		{"mef_config", "RunMEFConfigTest", mef},
		{"mef_perf", "RunMEFPerfTest", mef},
	} {
		measurement := code(tc.method)
		if measurement == "" {
			t.Errorf("found no C code that %s runs", tc.method)
		}
		for setting, reads := range tc.settings {
			read := regexp.MustCompile(reads).MatchString(measurement)
			if used := modtypes.UsesSetting(tc.testType, setting); used != read {
				t.Errorf("%s: the table says it uses %s = %t, and %s reads it = %t",
					tc.testType, setting, used, tc.method, read)
			}
		}
	}
}

// The layer between the modules and the C code must use what it is given: the
// back-to-back test took its trials as an unnamed parameter and dropped them
// (stem#2550).
func TestDataplaneMethodsUseEveryArgument(t *testing.T) {
	files, err := filepath.Glob("dataplane*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no dataplane files: %v", err)
	}
	method := regexp.MustCompile(`func \(c \*Context\) (Run\w+|Set\w+)\(([^)]*)\)`)
	for _, file := range files {
		if file == "dataplane_stub.go" || strings.HasSuffix(file, "_test.go") {
			continue // The stub has no dataplane to hand anything to.
		}
		for _, m := range method.FindAllStringSubmatch(readSource(t, "internal/services/orchestrator/dataplane/"+file), -1) {
			for argument := range strings.SplitSeq(m[2], ",") {
				if strings.HasPrefix(strings.TrimSpace(argument), "_") {
					t.Errorf("%s: %s ignores an argument: (%s)", file, m[1], m[2])
				}
			}
		}
	}
}
