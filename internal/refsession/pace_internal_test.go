// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

// Both ends of a session hold to the same smallest rate.
func TestARateIsPacedOrRefused(t *testing.T) {
	const piece = 64 << 10
	limits := Limits{RateMbps: 400_000, Duration: time.Hour, Streams: 1}
	for name, tc := range map[string]struct {
		rate   float64
		reason Reason // "" when a session may have it
		waits  bool   // for a piece that is not due yet
	}{
		"not a number":         {math.NaN(), ReasonRateLow, false},
		"infinite":             {math.Inf(1), ReasonRateLow, false},
		"infinite, below none": {math.Inf(-1), ReasonRateLow, false},
		"negative":             {-1, ReasonRateLow, false},
		"none":                 {0, ReasonRateLow, false},
		"the smallest number":  {5e-324, ReasonRateLow, false},
		"very small":           {1e-12, ReasonRateLow, false},
		"just too small":       {math.Nextafter(MinRateMbps, 0), ReasonRateLow, false},
		"the smallest rate":    {MinRateMbps, "", true},
		"the largest rate":     {400_000, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			request := Request{Test: TestTCP, Duration: time.Minute, RateMbps: tc.rate, Streams: 1}
			reason, limit, ok := limits.check(request)
			if reason != tc.reason || ok != (tc.reason == "") || !ok && limit != MinRateMbps {
				t.Errorf("a session is answered %q, %g, %t; want %q", reason, limit, ok, tc.reason)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			err := (&Session{Request: request}).Pace(ctx, piece)
			switch {
			case tc.reason != "":
				if !errors.Is(err, errPace) {
					t.Errorf("Pace = %v, want a refusal", err)
				}
			case tc.waits:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("Pace = %v, want it still waiting", err)
				}
			case err != nil:
				t.Errorf("Pace = %v, want the piece to go at once", err)
			}
		})
	}
}

func TestAWaitThatNoClockHoldsIsRefused(t *testing.T) {
	s := &Session{Request: Request{RateMbps: MinRateMbps}}
	if err := s.Pace(t.Context(), math.MaxUint64); !errors.Is(err, errPace) {
		t.Errorf("Pace = %v, want a refusal", err)
	}
}
