// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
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

// The six RFC 2544 tests share one form, and not all of them use all of it.
// docs/PERFORMANCE_TESTING.md tells the operator which use what; this holds the
// code to that table. The recovery and reset tests read the search's settings
// through the throughput test they begin with.
func TestRFC2544TestsReadTheSettingsTheyDocument(t *testing.T) {
	core := withoutDefaultsAndLogs(readSource(t, "src/dataplane/common/core.c"))
	outage := withoutDefaultsAndLogs(readSource(t, "src/dataplane/common/outage.c"))
	settings := []string{"trial_duration_sec", "warmup_sec", "resolution_pct", "acceptable_loss"}
	for _, tc := range []struct {
		code, function string
		reads          []string
		calls          string
	}{
		{core, "throughput_search", settings, ""},
		{core, "latency_trial", []string{"trial_duration_sec", "warmup_sec"}, ""},
		{core, "cleanest_loss_trial", []string{"trial_duration_sec", "warmup_sec"}, ""},
		{core, "rfc2544_frame_loss_test", nil, "cleanest_loss_trial"},
		{outage, "rfc2544_back_to_back_test", nil, "trials"},
		{outage, "rfc2544_system_recovery_test", []string{"trial_duration_sec"}, "find_throughput"},
		{outage, "rfc2544_reset_test", nil, "find_throughput"},
	} {
		body := regexp.MustCompile(`(?s)\n[a-z ]*\b` + tc.function + `\([^;{]*\{.*?\n\}\n`).FindString(tc.code)
		if body == "" {
			t.Errorf("found no function %s", tc.function)
			continue
		}
		var reads []string
		for _, setting := range settings {
			if strings.Contains(body, "config."+setting) {
				reads = append(reads, setting)
			}
		}
		if !slices.Equal(reads, tc.reads) || !strings.Contains(body, tc.calls) {
			t.Errorf("%s reads %v and mentions %q: %t; want %v", tc.function, reads, tc.calls,
				strings.Contains(body, tc.calls), tc.reads)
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
