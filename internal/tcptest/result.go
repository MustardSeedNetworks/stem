// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

const (
	// ethernetOverhead is what Ethernet adds to an IP packet on the wire: the
	// header, the FCS, the preamble and the gap (RFC 6349 section 4.1.1).
	ethernetOverhead = 38
	// ethernetMTU stands in where the operating system does not say the path's.
	ethernetMTU = 1500
	// ethernetMSS leaves room for the TCP timestamps every current system sends.
	ethernetMSS = 1448

	bitsPerByte    = 8
	bitsPerMegabit = 1e6
	percent        = 100

	// busyEnough is how much of the time the sender must have had data on its way.
	// Below it the computer, not the path, set the pace.
	busyEnough = 95

	method = "TCP by the operating system at both ends (RFC 6349), each direction by itself. All connections of a " +
		"direction start together. Goodput is what the receiving programs got, from the first start to the last " +
		"end. Retransmissions and round trips under load are the sending system's own counts. The baseline is the " +
		"lowest round trip of an idle connection."
)

// Result is one run.
type Result struct {
	BaselineRTTMs  float64   `json:"baselineRTTMs"`
	BottleneckMbps float64   `json:"bottleneckMbps"`
	Streams        int       `json:"streams"`
	WindowBytes    uint32    `json:"windowBytes"` // what was asked for; 0 is the operating system's choice
	Upstream       Direction `json:"upstream"`
	Downstream     Direction `json:"downstream"`
	Limits         Limits    `json:"-"` // stated as the result's criteria
	Method         string    `json:"method"`
}

// Direction is what TCP carried one way.
type Direction struct {
	GoodputMbps float64 `json:"goodputMbps"`
	// AchievableMbps is the most TCP can carry at the bottleneck's rate, after the
	// headers of every segment.
	AchievableMbps float64 `json:"achievableMbps"`
	// TransferTimeRatio is the time the data took over the time it would take at
	// the achievable rate.
	TransferTimeRatio float64 `json:"transferTimeRatio"`
	// Note explains a goodput above the achievable rate; it is absent otherwise.
	Note string `json:"note,omitempty"`
	// BDPBytes is the bandwidth-delay product: the window, over all streams, that
	// TCP needs to fill the path.
	BDPBytes uint64 `json:"bdpBytes"`

	// SenderMeasured is false where the sender's operating system does not say
	// what follows.
	SenderMeasured     bool    `json:"senderMeasured"`
	EfficiencyPct      float64 `json:"efficiencyPct"`
	RetransmittedBytes uint64  `json:"retransmittedBytes"`
	RTTSamples         int     `json:"rttSamples"` // round trips under load; without any, the next two are 0
	LoadedRTTMs        float64 `json:"loadedRTTMs"`
	BufferDelayPct     float64 `json:"bufferDelayPct"`
	MSS                uint32  `json:"mss"`
	PathMTU            uint32  `json:"pathMTU"`
	// BusyPct is how much of the time data was on its way. The next two are how
	// much of that the receive window or the send buffer held TCP back.
	BusyPct          float64 `json:"busyPct"`
	WindowLimitedPct float64 `json:"windowLimitedPct"`
	BufferLimitedPct float64 `json:"bufferLimitedPct"`

	// SendBufferBytes is what the sending system let all the connections hold of what
	// they send, its own bookkeeping included. SendBufferAtLimit is that none of them
	// could get more. ReceiveWindowBytes is the window they were given together, on
	// average over the time that it held them back.
	SendBufferBytes    uint64 `json:"sendBufferBytes"`
	SendBufferAtLimit  bool   `json:"sendBufferAtLimit"`
	ReceiveWindowBytes uint64 `json:"receiveWindowBytes"`

	PerStream []StreamResult `json:"perStream"`

	// Marks are how the direction stands to the operator's limits.
	Marks Marks `json:"limits"`
}

// Marks has a mark for each limit that was given.
type Marks struct {
	TransferTimeRatio modtypes.Mark `json:"transferTimeRatio,omitzero"`
	Efficiency        modtypes.Mark `json:"efficiency,omitzero"`
	BufferDelay       modtypes.Mark `json:"bufferDelay,omitzero"`
}

// StreamResult is one connection's.
type StreamResult struct {
	GoodputMbps   float64 `json:"goodputMbps"`
	EfficiencyPct float64 `json:"efficiencyPct"`
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func share(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return percent * part / whole
}

func mbps(bytes uint64, took time.Duration) float64 {
	if took <= 0 {
		return 0
	}
	return float64(bytes) * bitsPerByte / bitsPerMegabit / took.Seconds()
}

// direction works out RFC 6349's figures for all of a direction's connections. Their
// goodput together is over the time from when the first of them began to when the last
// one ended.
func direction(moved []transfer, baseline time.Duration, config Config) Direction {
	var (
		all        sent
		bytes      uint64
		began, end time.Duration
		untimed    uint64 // what the first read of the earliest connection brought
		buffers    uint64
		windows    uint64
		d          = Direction{
			SenderMeasured:    true,
			SendBufferAtLimit: len(moved) > 0,
			MSS:               ethernetMSS,
			PathMTU:           ethernetMTU,
		}
	)
	for i, t := range moved {
		if i == 0 || t.received.Began < began {
			began, untimed = t.received.Began, t.received.First
		}
		end = max(end, t.received.Began+t.received.Took)
		bytes += t.received.Bytes
		all.add(t.sent)
		d.SendBufferAtLimit = d.SendBufferAtLimit && t.sent.Capped
		buffers, windows = buffers+uint64(t.sent.Buffer), windows+uint64(t.sent.PeerWindow)
		d.SenderMeasured = d.SenderMeasured && t.sent.Measured
		d.PerStream = append(d.PerStream, StreamResult{
			GoodputMbps:   mbps(t.received.Bytes-min(t.received.First, t.received.Bytes), t.received.Took),
			EfficiencyPct: efficiency(t.sent.Bytes, t.sent.Retransmitted),
		})
		if t.sent.Measured {
			d.MSS, d.PathMTU = t.sent.MSS, t.sent.PathMTU
		}
	}
	d.GoodputMbps = mbps(bytes-min(untimed, bytes), end-began)
	d.AchievableMbps = config.BottleneckMbps * float64(d.MSS) / float64(d.PathMTU+ethernetOverhead)
	if d.GoodputMbps > 0 {
		d.TransferTimeRatio = d.AchievableMbps / d.GoodputMbps
	}
	if d.GoodputMbps > d.AchievableMbps {
		d.Note = fmt.Sprintf("More arrived than a link of %g Mbps carries. The path is faster than entered, "+
			"or its limit counts fewer bytes of each frame, as traffic shapers do.", config.BottleneckMbps)
	}
	d.BDPBytes = uint64(config.BottleneckMbps * bitsPerMegabit * baseline.Seconds() / bitsPerByte)
	if !d.SenderMeasured {
		return d
	}
	d.EfficiencyPct, d.RetransmittedBytes = efficiency(all.Bytes, all.Retransmitted), all.Retransmitted
	d.RTTSamples = all.Samples
	if all.Samples > 0 {
		average := all.RTTTotal / time.Duration(all.Samples)
		d.LoadedRTTMs = ms(average)
		d.BufferDelayPct = share(float64(average-baseline), float64(baseline))
	}
	d.SendBufferBytes, d.ReceiveWindowBytes = buffers, windows
	d.BusyPct = min(percent, share(float64(all.Busy), float64(all.Took)))
	d.WindowLimitedPct = share(float64(all.WindowLimited), float64(all.Busy))
	d.BufferLimitedPct = share(float64(all.BufferLimited), float64(all.Busy))
	return d
}

func (s *sent) add(next sent) {
	s.Bytes += next.Bytes
	s.Retransmitted += next.Retransmitted
	s.RTTTotal += next.RTTTotal
	s.Samples += next.Samples
	s.Busy += next.Busy
	s.WindowLimited += next.WindowLimited
	s.BufferLimited += next.BufferLimited
	s.Took += next.Took
}

// efficiency is RFC 6349 section 4.2's: the share of the bytes sent that were not
// sent again.
func efficiency(out, again uint64) float64 { return share(float64(out-min(again, out)), float64(out)) }

func (r *Result) ways() [2]way {
	const master, reflector = "this computer", "the reflector"
	return [2]way{
		{r.Upstream, r.BaselineRTTMs, "To the reflector", master, reflector},
		{r.Downstream, r.BaselineRTTMs, "From the reflector", reflector, master},
	}
}

// Explained says, to the reflector and from it, what a computer and not the path did
// to cause a transfer time ratio above limit. It is empty where the path did, or where
// the ratio is within limit.
func (r *Result) Explained(limit float64) (string, string) {
	var said [2]string
	for i, w := range r.ways() {
		if text := w.explanation(limit); text != "" && w.TransferTimeRatio > limit {
			said[i] = w.name + ", " + text
		}
	}
	return said[0], said[1]
}

// LimitMarks are the marks of the limits that were given.
func (r *Result) LimitMarks() []*modtypes.Mark {
	var marks []*modtypes.Mark
	for _, d := range []*Direction{&r.Upstream, &r.Downstream} {
		for _, mark := range []*modtypes.Mark{&d.Marks.TransferTimeRatio, &d.Marks.Efficiency, &d.Marks.BufferDelay} {
			if *mark != (modtypes.Mark{}) {
				marks = append(marks, mark)
			}
		}
	}
	return marks
}

// mark decides how both directions stand to the operator's limits.
func (r *Result) mark() {
	ways := r.ways()
	r.Upstream.Marks, r.Downstream.Marks = r.Limits.mark(ways[0]), r.Limits.mark(ways[1])
}

func (l Limits) mark(w way) Marks {
	against := func(met bool) modtypes.Mark {
		if met {
			return modtypes.Mark{State: modtypes.Met}
		}
		return modtypes.Mark{State: modtypes.NotMet}
	}
	var marks Marks
	if l.MaxTransferTimeRatio > 0 {
		marks.TransferTimeRatio = against(w.TransferTimeRatio <= l.MaxTransferTimeRatio)
		if marks.TransferTimeRatio.State == modtypes.NotMet && w.explanation(l.MaxTransferTimeRatio) != "" {
			marks.TransferTimeRatio = modtypes.Unjudged(modtypes.ComputerBehind)
		}
	}
	if l.MinEfficiencyPct > 0 {
		marks.Efficiency = modtypes.Unjudged(modtypes.Unmeasured)
		if w.SenderMeasured {
			marks.Efficiency = against(w.EfficiencyPct >= l.MinEfficiencyPct)
		}
	}
	if l.MaxBufferDelayPct > 0 {
		marks.BufferDelay = modtypes.Unjudged(modtypes.Unmeasured)
		if w.SenderMeasured && w.RTTSamples > 0 {
			marks.BufferDelay = against(w.BufferDelayPct <= l.MaxBufferDelayPct)
		}
	}
	return marks
}

// Judge judges both directions by the marks.
func (r *Result) Judge() modtypes.Judgement {
	ways := r.ways()
	for _, w := range ways {
		if w.GoodputMbps <= 0 {
			return modtypes.NotMeasured("no data arrived in one direction")
		}
	}
	if r.Limits == (Limits{}) {
		return modtypes.Inconclusive("RFC 6349 sets no limits, and none was given")
	}
	doubt := ""
	for _, w := range ways {
		if missed := r.Limits.missed(w); missed != "" {
			return modtypes.Fail(w.name + ", " + missed)
		}
		if unsure := r.Limits.unsure(w); unsure != "" && doubt == "" {
			doubt = w.name + ", " + unsure
		}
	}
	if doubt != "" {
		return modtypes.Inconclusive(doubt)
	}
	return modtypes.Pass()
}

// way is a direction and the computers at its ends.
type way struct {
	Direction

	baselineRTTMs float64

	name, sender, receiver string
}

// missed is the limit that a direction missed.
func (l Limits) missed(w way) string {
	switch {
	case w.Marks.Efficiency.State == modtypes.NotMet:
		return fmt.Sprintf("TCP efficiency was %.2f%%, below %g%%", w.EfficiencyPct, l.MinEfficiencyPct)
	case w.Marks.BufferDelay.State == modtypes.NotMet:
		return fmt.Sprintf("buffer delay was %.0f%%, above %g%%", w.BufferDelayPct, l.MaxBufferDelayPct)
	case w.Marks.TransferTimeRatio.State == modtypes.NotMet:
		return fmt.Sprintf("the transfer took %.2f times the ideal, above %g",
			w.TransferTimeRatio, l.MaxTransferTimeRatio)
	default:
		return ""
	}
}

// unsure is why a direction cannot be said to meet its limits.
func (l Limits) unsure(w way) string {
	unmeasured := w.Marks.Efficiency.Reason == modtypes.Unmeasured || w.Marks.BufferDelay.Reason == modtypes.Unmeasured
	switch {
	case w.Marks.TransferTimeRatio.Reason == modtypes.ComputerBehind:
		return w.explanation(l.MaxTransferTimeRatio)
	case unmeasured && !w.SenderMeasured:
		return w.sender + " cannot measure efficiency or buffer delay, so those limits were not judged"
	case unmeasured:
		return "no round trip under load was measured, so buffer delay was not judged; run the test for longer"
	default:
		return ""
	}
}

// explanation is what a computer did to cause a transfer time ratio above limit, or
// nothing when the path did.
func (w way) explanation(limit float64) string {
	if w.SenderMeasured && w.BusyPct < busyEnough {
		return fmt.Sprintf("%s had data on its way for only %.0f%% of the time, so the path was not tested",
			w.sender, w.BusyPct)
	}
	return w.heldBack(limit)
}

// heldBack says what a computer's own buffer or window did, when that is enough to
// explain a transfer time ratio above limit. One that is large enough for the path
// explains nothing, however full it was: a queue in a slow path fills both.
func (w way) heldBack(limit float64) string {
	const bookkeeping = 2 // Linux counts its own in a buffer: up to about as much as the data
	smallBuffer := w.tooSmall(w.SendBufferBytes/bookkeeping, limit)
	if smallBuffer && w.SendBufferAtLimit {
		return fmt.Sprintf(
			"the send buffer of %s is at its limit of %d bytes, which is too small for this rate and round "+
				"trip, so the path was not tested to its limit; %s",
			w.sender,
			w.SendBufferBytes,
			w.advice(),
		)
	}
	var byBuffer, byWindow float64
	if smallBuffer {
		byBuffer = w.BufferLimitedPct
	}
	if w.tooSmall(w.ReceiveWindowBytes, limit) {
		byWindow = w.WindowLimitedPct
	}
	held := min(byBuffer+byWindow, percent)
	if held <= 0 || w.TransferTimeRatio*(1-held/percent) > limit {
		return ""
	}
	what, whose, pct := "send buffer", w.sender, byBuffer
	if byWindow > byBuffer {
		what, whose, pct = "receive window", w.receiver, byWindow
	}
	return fmt.Sprintf("the %s of %s held TCP back for %.0f%% of the time, so the path was not tested to its limit; %s",
		what, whose, pct, w.advice())
}

// tooSmall says whether so many bytes on their way at once could not reach the rate
// that limit asks for. It goes by the round trip of the idle path. The one under load
// also holds the time spent in the path's own queues.
func (w way) tooSmall(bytes uint64, limit float64) bool {
	return mbps(bytes, time.Duration(w.baselineRTTMs*float64(time.Millisecond))) < w.AchievableMbps/limit
}

func (w way) advice() string {
	return fmt.Sprintf("set a TCP window of at least %d bytes, or raise that computer's own limit for TCP buffers",
		w.windowNeeded())
}

// windowNeeded is each connection's share of the bandwidth-delay product.
func (d Direction) windowNeeded() uint64 {
	streams := uint64(max(1, len(d.PerStream)))
	return (d.BDPBytes + streams - 1) / streams
}
