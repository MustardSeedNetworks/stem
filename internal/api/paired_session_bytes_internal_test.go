// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

// The rate is for whoever sends to keep, and the session's end does not rest on it.
func TestAReflectorThatSendsTooMuchEndsTheSession(t *testing.T) {
	const atRate = 1000 // bytes a millisecond, at 8 Mbps
	for name, tc := range map[string]struct {
		everyMs uint64
		want    refsession.Reason
	}{
		"ten times the rate": {10 * atRate, refsession.ReasonExceeded},
		"half the rate":      {atRate / 2, ""},
	} {
		sends := func(ctx context.Context, s *refsession.Session) {
			began, sent := time.Now(), uint64(0)
			for ctx.Err() == nil {
				due := uint64(time.Since(began).Milliseconds()) * tc.everyMs
				s.Sent.Add(due - sent)
				sent = due
				time.Sleep(time.Millisecond)
			}
		}
		opened := func(t *testing.T, request refsession.Request) *refsession.Client {
			t.Helper()
			code := pairedSending(
				t,
				&broadcastReflector{stopped: true},
				1000,
				func(ctx context.Context, s *refsession.Session, _ net.Conn) { sends(ctx, s) },
				func(ctx context.Context, s *refsession.Session, _ refsession.Trial, listening func()) refsession.TrialCounts {
					listening()
					sends(ctx, s)
					return refsession.TrialCounts{}
				},
			)
			request.Duration, request.RateMbps = time.Minute, 8
			client, err := refsession.Open(t.Context(), code, request)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = client.Close() })
			return client
		}
		endsFor := func(t *testing.T, client *refsession.Client) {
			t.Helper()
			select {
			case <-client.Done():
			case <-time.After(1500 * time.Millisecond):
			}
			if client.Why() != tc.want {
				t.Errorf("the session ended for %q, want %q", client.Why(), tc.want)
			}
		}
		t.Run("two ways, "+name, func(t *testing.T) {
			client := opened(t, refsession.Request{
				Test: refsession.TestTwoWay, TwoWay: &refsession.TwoWay{UpMbps: 8, FrameSize: 1518, Seconds: 5},
			})
			trial := refsession.Trial{Number: 1, UpMbps: 8, DownMbps: 8, Seconds: 5}
			// The session may end before StartTrial returns.
			if err := client.StartTrial(t.Context(), trial); err != nil && client.Why() == "" {
				t.Fatal(err)
			}
			endsFor(t, client)
		})
		t.Run("TCP, "+name, func(t *testing.T) {
			client := opened(t, refsession.Request{Test: refsession.TestTCP, Streams: 1})
			stream, err := client.OpenStream(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stream.Close() }()
			endsFor(t, client)
		})
	}
}

// A reflector that paces itself has no reason to catch up after a pause. The answers to
// broadcast frames come when the frames do, and the path can hold those up.
func TestWhatAPauseSavesUp(t *testing.T) {
	const second = 1_000_000 // bytes, at 8 Mbps
	began := time.Now()
	for name, tc := range map[string]struct {
		looks          []uint64 // the bytes sent by the end of each second
		tcp, broadcast int      // the look that finds too many, or -1
	}{
		"at the rate":             {[]uint64{second, 2 * second, 3 * second, 4 * second}, -1, -1},
		"a second's worth more":   {[]uint64{2 * second, 3 * second, 4 * second}, -1, -1},
		"more than that":          {[]uint64{2*second + 1}, 0, 0},
		"a little more each time": {[]uint64{1_400_000, 2_800_000, 4_200_000}, 2, 2},
		"two seconds' at once":    {[]uint64{0, 0, 0, 2 * second}, -1, -1},
		"three seconds' at once":  {[]uint64{0, 0, 0, 3 * second}, 3, -1},
		"more than the session's": {[]uint64{0, 0, 0, 5*second + 1}, 3, 3},
	} {
		for test, want := range map[refsession.Test]int{
			refsession.TestTCP: tc.tcp, refsession.TestBroadcast: tc.broadcast,
		} {
			a := newAllowance(&refsession.Session{Started: began, Request: refsession.Request{Test: test, RateMbps: 8}})
			ended := -1
			for i, sent := range tc.looks {
				if !a.covers(sent, began.Add(time.Duration(i+1)*time.Second)) {
					ended = i
					break
				}
			}
			if ended != want {
				t.Errorf("%s, %s: ended at look %d, want %d", test, name, ended, want)
			}
		}
	}
}
