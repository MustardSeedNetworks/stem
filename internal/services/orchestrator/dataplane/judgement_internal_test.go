// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The dataplane applies these limits and the results report them, from two
// languages; they must be the same numbers.
func TestDataplaneLimitsMatchTheHeader(t *testing.T) {
	t.Parallel()
	header, err := os.ReadFile("../../../../include/rfc2544.h")
	if err != nil {
		t.Fatal(err)
	}
	for macro, want := range map[string]float64{
		"RFC6349_MIN_THROUGHPUT_PCT":     RFC6349MinThroughputPct,
		"RFC6349_MIN_TCP_EFFICIENCY_PCT": RFC6349MinTCPEfficiencyPct,
		"RFC2889_LEARNING_MAX_LOSS_PCT":  RFC2889LearningMaxLossPct,
		"RFC2544_RECOVERY_LIMIT_SEC":     RecoveryLimitSec,
		"RFC2544_RESET_LIMIT_SEC":        ResetLimitSec,
	} {
		match := regexp.MustCompile(`#define ` + macro + `\s+([0-9.]+)`).FindSubmatch(header)
		if match == nil {
			t.Errorf("rfc2544.h does not define %s", macro)
			continue
		}
		if got, parseErr := strconv.ParseFloat(string(match[1]), 64); parseErr != nil || got != want {
			t.Errorf("%s = %s in the header, %v in Go", macro, match[1], want)
		}
	}
}
