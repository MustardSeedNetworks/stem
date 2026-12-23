// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if math.Abs(got-want) > within {
		t.Errorf("%s = %g, want %g", what, got, want)
	}
}

// The worked examples of RFC 6349, with its 40 bytes of TCP and IP headers.
func TestTheFiguresOfRFC6349(t *testing.T) {
	const mss, mtu = 1460, 1500
	one := func(s sent, r received) []transfer {
		s.Measured, s.MSS, s.PathMTU = true, mss, mtu
		return []transfer{{sent: s, received: r}}
	}

	// Section 4.1.1: 949.2 Mbps is the most TCP carries on gigabit Ethernet.
	// Section 3.3.1: its bandwidth-delay product at 1 ms is 125 KB.
	gig := direction(one(sent{}, received{Bytes: 1, Took: 1}), time.Millisecond, Config{BottleneckMbps: 1000})
	near(t, "achievable", gig.AchievableMbps, 949.28, 0.1)
	near(t, "BDP", float64(gig.BDPBytes), 125_000, 0)

	// Section 4.1.2: 100 MB on each of 5 connections in 12 s, on a 500 Mbps
	// service, is about 1.5 times the ideal.
	five := make([]transfer, 0, 5)
	for range 5 {
		five = append(five, one(sent{}, received{Bytes: 100_000_000, Took: 12 * time.Second})...)
	}
	shared := direction(five, 5*time.Millisecond, Config{BottleneckMbps: 500})
	near(t, "transfer time ratio", shared.TransferTimeRatio, 1.42, 0.01)
	near(t, "goodput", shared.GoodputMbps, 333.33, 0.01)

	// Section 4.2.1: 2,000 of 102,000 bytes sent again is 98.03 %. Section 4.3.1:
	// 25 ms idle and 32 ms loaded is 28 %.
	loaded := direction(one(
		sent{Bytes: 102_000, Retransmitted: 2_000, RTTTotal: 64 * time.Millisecond, Samples: 2},
		received{Bytes: 100_000, Took: time.Second},
	), 25*time.Millisecond, Config{BottleneckMbps: 100})
	near(t, "efficiency", loaded.EfficiencyPct, 98.04, 0.01)
	near(t, "buffer delay", loaded.BufferDelayPct, 28, 1e-9)
}

func TestTheVerdict(t *testing.T) {
	good := Direction{
		GoodputMbps:       94,
		TransferTimeRatio: 1.01,
		SenderMeasured:    true,
		AchievableMbps:    95,
		EfficiencyPct:     99.9,
		BufferDelayPct:    10,
		BusyPct:           100,
		RTTSamples:        10,
		BDPBytes:          125_000,

		SendBufferBytes:    4_000_000,
		ReceiveWindowBytes: 3_000_000,
	}
	with := func(change func(*Direction)) Direction {
		d := good
		change(&d)
		return d
	}
	all := Limits{MaxTransferTimeRatio: 1.2, MinEfficiencyPct: 99, MaxBufferDelayPct: 50}
	for name, tc := range map[string]struct {
		limits Limits
		down   Direction
		want   modtypes.Verdict
		reason string
	}{
		"every limit met":     {all, good, modtypes.VerdictPass, ""},
		"no limits":           {Limits{}, good, modtypes.VerdictInconclusive, "none was given"},
		"too slow":            {all, with(func(d *Direction) { d.TransferTimeRatio = 2 }), modtypes.VerdictFail, "2.00 times the ideal"},
		"too much sent again": {all, with(func(d *Direction) { d.EfficiencyPct = 90 }), modtypes.VerdictFail, "90.00%"},
		"queues fill":         {all, with(func(d *Direction) { d.BufferDelayPct = 80 }), modtypes.VerdictFail, "buffer delay"},
		"the computer was too slow": {
			all, with(func(d *Direction) { d.TransferTimeRatio, d.BusyPct = 2, 40 }), modtypes.VerdictInconclusive, "40%",
		},
		"the computer was slow and the path lost data": {
			all, with(func(d *Direction) { d.TransferTimeRatio, d.BusyPct, d.EfficiencyPct = 2, 40, 90 }),
			modtypes.VerdictFail, "efficiency",
		},
		"a limit nothing measured": {
			all, with(func(d *Direction) { *d = Direction{GoodputMbps: 94, TransferTimeRatio: 1.01} }),
			modtypes.VerdictInconclusive, "cannot measure",
		},
		"only a limit that was measured": {
			Limits{MaxTransferTimeRatio: 1.2},
			with(func(d *Direction) { *d = Direction{GoodputMbps: 94, TransferTimeRatio: 1.01} }), modtypes.VerdictPass, "",
		},
		"the round trip was never sampled": {
			all, with(func(d *Direction) { d.RTTSamples, d.BufferDelayPct = 0, 0 }),
			modtypes.VerdictInconclusive, "run the test for longer",
		},
		"never sampled, and no limit on it": {
			Limits{MaxTransferTimeRatio: 1.2}, with(func(d *Direction) { d.RTTSamples = 0 }), modtypes.VerdictPass, "",
		},
		"a computer that was not busy, and a transfer within its limit": {
			all, with(func(d *Direction) { d.BusyPct = 40 }), modtypes.VerdictPass, "",
		},
		"a slow path from a sender that measures nothing": {
			Limits{MaxTransferTimeRatio: 1.2},
			with(func(d *Direction) {
				*d = Direction{GoodputMbps: 40, AchievableMbps: 95, TransferTimeRatio: 2.4, BDPBytes: d.BDPBytes}
			}),
			modtypes.VerdictFail, "2.40 times the ideal",
		},
		"the sender's buffer held TCP back": {
			all, with(func(d *Direction) {
				d.TransferTimeRatio, d.BufferLimitedPct, d.SendBufferBytes = 2.3, 98, 60_000
			}), modtypes.VerdictInconclusive,
			"From the reflector, the send buffer of the reflector held TCP back for 98% of the time, so the path was not " +
				"tested to its limit; set a TCP window of at least 125000 bytes",
		},
		"the receiver's window held TCP back": {
			all, with(func(d *Direction) {
				d.TransferTimeRatio, d.WindowLimitedPct, d.PerStream = 2.3, 90, make([]StreamResult, 4)
				d.ReceiveWindowBytes = 60_000
			}),
			modtypes.VerdictInconclusive, "the receive window of this computer held TCP back for 90% of the time, so the path was " +
				"not tested to its limit; set a TCP window of at least 31250 bytes",
		},
		"a slow path's queue filled a window that is large enough": {
			all, with(func(d *Direction) {
				d.TransferTimeRatio, d.WindowLimitedPct, d.LoadedRTTMs = 2.1, 90, 80
			}),
			modtypes.VerdictFail, "2.10 times the ideal",
		},
		"a slow path's queue filled a buffer that is large enough": {
			all, with(func(d *Direction) {
				d.TransferTimeRatio, d.BufferLimitedPct, d.LoadedRTTMs = 2.1, 90, 80
			}),
			modtypes.VerdictFail, "2.10 times the ideal",
		},
		"the sender's buffer is as large as it gets": { // Linux counts no time for it
			all, with(func(d *Direction) {
				d.TransferTimeRatio, d.SendBufferBytes, d.SendBufferAtLimit = 4.2, 65_536, true
			}),
			modtypes.VerdictInconclusive, "From the reflector, the send buffer of the reflector is at its limit of 65536 bytes, " +
				"which is too small for this rate and round trip",
		},
		"the sender's buffer is small and still growing": {
			all, with(func(d *Direction) { d.TransferTimeRatio, d.SendBufferBytes = 4.2, 65_536 }),
			modtypes.VerdictFail, "4.20 times the ideal",
		},
		"only half of the buffer is data": {
			all, with(func(d *Direction) {
				d.TransferTimeRatio, d.SendBufferBytes, d.SendBufferAtLimit = 1.9, 150_000, true
			}),
			modtypes.VerdictInconclusive, "at its limit of 150000 bytes",
		},
		// Measured: 100 Mbps and 40 ms, entered as 200 Mbps, with one connection. The queue
		// took the round trip to 219 ms and the buffer to Linux's limit.
		"the path is half as fast as entered": {
			all, with(func(d *Direction) {
				d.AchievableMbps, d.GoodputMbps, d.TransferTimeRatio, d.LoadedRTTMs = 188, 89, 2.1, 219
				d.SendBufferBytes, d.SendBufferAtLimit = 4_194_304, true
			}),
			modtypes.VerdictFail, "2.10 times the ideal",
		},
		"the buffer explains only a part of it": {
			all, with(func(d *Direction) { d.TransferTimeRatio, d.BufferLimitedPct, d.SendBufferBytes = 3, 20, 60_000 }), modtypes.VerdictFail,
			"3.00 times the ideal",
		},
		"the buffer held TCP back and the path lost data": {
			all, with(func(d *Direction) { d.TransferTimeRatio, d.BufferLimitedPct, d.EfficiencyPct = 2, 98, 90 }),
			modtypes.VerdictFail, "efficiency",
		},
		"nothing arrived": {all, Direction{}, modtypes.VerdictError, "no data"},
	} {
		t.Run(name, func(t *testing.T) {
			r := &Result{BaselineRTTMs: 10, Upstream: good, Downstream: tc.down, Limits: tc.limits}
			r.mark()
			got := r.Judge()
			if got.Verdict != tc.want || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("judged %q %q, want %q with %q", got.Verdict, got.Reason, tc.want, tc.reason)
			}
		})
	}
}

// A result above what the entered rate allows says why. Linux's tbf set to 50 Mbps
// counts 1514 of the 1538 bytes that a full frame takes, so it lets 47.8 Mbps of data
// through where a link of 50 Mbps carries 47.1.
func TestAResultAboveTheRateSaysWhy(t *testing.T) {
	at := func(goodput float64) Direction {
		return direction([]transfer{{
			sent:     sent{Measured: true, MSS: 1448, PathMTU: 1500, Bytes: 1, Busy: 1, Took: 1},
			received: received{Bytes: uint64(goodput * 1e6 / 8), Took: time.Second},
		}}, time.Millisecond, Config{BottleneckMbps: 50})
	}
	if d := at(47); d.Note != "" {
		t.Errorf("47 Mbps: %q", d.Note)
	}
	if d := at(50 * 1448.0 / 1514); d.Note == "" || d.TransferTimeRatio >= 1 {
		t.Errorf("a shaped 50 Mbps gives %+v, want the reason", d)
	}
}

// The first read took a time nobody measured, so its bytes are not in the rate.
func TestTheFirstReadIsNotInTheRate(t *testing.T) {
	got, _, err := receive(io.MultiReader(strings.NewReader("first"), strings.NewReader("then")), time.Now(), nil)
	if err != nil || got.Bytes != 9 || got.First != 5 {
		t.Errorf("%+v, %v; want 9 bytes, 5 of them with the first read", got, err)
	}
	d := direction([]transfer{{received: received{Bytes: 1_000_000, First: 500_000, Took: time.Second}}},
		time.Millisecond, Config{BottleneckMbps: 10})
	near(t, "goodput", d.GoodputMbps, 4, 1e-9)
}

// Connections that did not run at the same time did not share the path, and their rate
// together is not the sum of their rates.
func TestTheRateIsOverTheWholeTransfer(t *testing.T) {
	const each = 2_500_000 // 20 Mbps for a second
	transfers := func(apart time.Duration) []transfer {
		var all []transfer
		for i := range 16 {
			all = append(all, transfer{
				received: received{Bytes: each, Began: 5*time.Second + time.Duration(i)*apart, Took: time.Second},
			})
		}
		return all
	}
	for apart, want := range map[time.Duration]float64{0: 320, 100 * time.Millisecond: 128, time.Second: 20} {
		d := direction(transfers(apart), time.Millisecond, Config{BottleneckMbps: 1000})
		near(t, "goodput of streams "+apart.String()+" apart", d.GoodputMbps, want, 1e-9)
		near(t, "goodput of one", d.PerStream[3].GoodputMbps, 20, 1e-9)
	}
}

// The send buffer is at its limit only when no connection could get a larger one.
func TestTheBuffersAreThoseOfAllConnections(t *testing.T) {
	of := func(capped ...bool) Direction {
		var all []transfer
		for _, c := range capped {
			all = append(all, transfer{
				sent:     sent{Measured: true, Buffer: 65_536, Capped: c, PeerWindow: 10_000},
				received: received{Bytes: 1, Took: 1},
			})
		}
		return direction(all, time.Millisecond, Config{BottleneckMbps: 10})
	}
	if d := of(true, true); !d.SendBufferAtLimit || d.SendBufferBytes != 131_072 || d.ReceiveWindowBytes != 20_000 {
		t.Errorf("both at their limit: %+v", d)
	}
	if d := of(true, false); d.SendBufferAtLimit {
		t.Errorf("one could still grow: %+v", d)
	}
}
