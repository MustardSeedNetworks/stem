// SPDX-License-Identifier: BUSL-1.1

package certify_test

import (
	"context"
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

// The session of a TCP test opens before the test itself starts, and a Stop in
// between must not wait for a test that is not there yet.
func TestAStopBeforeTheTCPTestStartsIsKept(t *testing.T) {
	exec := certify.NewExecutorWithDataplane(&dataplane.Context{})
	started := false
	exec.UseTCPRunner(func(ctx context.Context, _ tcptest.Streams, _ tcptest.Config) (*tcptest.Result, error) {
		started = ctx.Err() == nil
		return &tcptest.Result{}, ctx.Err()
	})
	exec.Cancel()
	_, err := exec.Execute(certify.TestTCPThroughput, &modtypes.TestConfig{
		Params: map[string]any{certify.ParamPairedStreams: tcptest.Streams(noStreams{})},
	})
	if started || !errors.Is(err, context.Canceled) {
		t.Errorf("started = %v, err = %v; want the test stopped before it starts", started, err)
	}
}

// noStreams is a session that opens no connection.
type noStreams struct{ tcptest.Streams }
