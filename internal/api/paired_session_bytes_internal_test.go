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
		t.Run(name, func(t *testing.T) {
			code := pairedStreams(t, &broadcastReflector{stopped: true}, 1000,
				func(ctx context.Context, s *refsession.Session, _ net.Conn) {
					began, sent := time.Now(), uint64(0)
					for ctx.Err() == nil {
						due := uint64(time.Since(began).Milliseconds()) * tc.everyMs
						s.Sent.Add(due - sent)
						sent = due
						time.Sleep(time.Millisecond)
					}
				})
			client, err := refsession.Open(t.Context(), code, refsession.Request{
				Test: refsession.TestTCP, Duration: time.Minute, RateMbps: 8, Streams: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			stream, err := client.OpenStream(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stream.Close() }()
			select {
			case <-client.Done():
			case <-time.After(1500 * time.Millisecond):
			}
			if client.Why() != tc.want {
				t.Errorf("the session ended for %q, want %q", client.Why(), tc.want)
			}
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
