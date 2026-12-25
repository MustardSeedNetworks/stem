// SPDX-License-Identifier: BUSL-1.1

package certify

import (
	"context"
	"errors"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

// TCP sends again what a lost link cost it, so a short loss would only read as a slow path.
func TestATCPTestThatLosesItsLinkIsNotMeasured(t *testing.T) {
	broken := errors.New("connection reset by peer")
	for name, tc := range map[string]struct {
		portError, tcpError error
		want                error
	}{
		"kept its link":         {nil, nil, nil},
		"lost it for a moment":  {dataplane.ErrLinkLost, nil, dataplane.ErrLinkLost},
		"broke for want of it":  {dataplane.ErrLinkLost, broken, dataplane.ErrLinkLost},
		"broke for another one": {nil, broken, broken},
	} {
		t.Run(name, func(t *testing.T) {
			exec := NewExecutorWithDataplane(&dataplane.Context{})
			ran := false
			exec.watchPort = func() func() error {
				if ran {
					t.Error("the watch began after the test")
				}
				return func() error { return tc.portError }
			}
			exec.UseTCPRunner(func(context.Context, tcptest.Streams, tcptest.Config) (*tcptest.Result, error) {
				ran = true
				return &tcptest.Result{}, tc.tcpError
			})
			_, err := exec.Execute(TestTCPThroughput, &modtypes.TestConfig{
				Params: map[string]any{ParamPairedStreams: tcptest.Streams(struct{ tcptest.Streams }{})},
			})
			if !errors.Is(err, tc.want) {
				t.Errorf("error %v, want %v", err, tc.want)
			}
		})
	}
}
