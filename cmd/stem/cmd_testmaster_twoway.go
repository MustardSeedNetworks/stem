// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
)

// twoWayBlock is the two-way test's settings in setting_limits.json.
const twoWayBlock = "twoWay"

var errOneFrameSize = errors.New("two_way_throughput sends one frame size in each run\n" +
	"Next step: pass one with --frame-sizes, such as --frame-sizes 1518, or leave it out")

// twoWayFlags are the rate and the allowed loss of each direction.
func twoWayFlags(fs *flag.FlagSet) *api.TwoWayTestConfig {
	var twoWay api.TwoWayTestConfig
	const rate = ", in Mbps of whole frames, for two_way_throughput; 100, or less on a slow link, when left out"
	fs.Float64Var(&twoWay.UpMbps, "rate-up", 0, "Rate to the reflector"+rate)
	fs.Float64Var(&twoWay.DownMbps, "rate-down", 0, "Rate from the reflector"+rate)
	fs.Float64Var(&twoWay.MaxLossUpPct, "max-loss-up", 0, "Allowed loss % to the reflector, for two_way_throughput")
	fs.Float64Var(
		&twoWay.MaxLossDownPct,
		"max-loss-down",
		0,
		"Allowed loss % from the reflector, for two_way_throughput",
	)
	return &twoWay
}

// sayHowLongATwoWayTestTakes says before the run what --duration alone would hide.
func sayHowLongATwoWayTestTakes(w io.Writer, tests []string) {
	if slices.Contains(tests, certify.TestTwoWay) {
		_, _ = fmt.Fprintln(w, "two_way_throughput repeats a trial of that duration at lower rates "+
			"when a direction loses too much, so it can take up to an hour.")
	}
}
