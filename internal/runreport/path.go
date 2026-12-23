// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"github.com/MustardSeedNetworks/stem/internal/report"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// single decodes the measurement of a test that makes one.
func single[T any](rows []row) (T, error) {
	if len(rows) != 1 {
		var none T
		return none, ErrOtherVersion
	}
	return decode[T](rows[0].data)
}

// figures draws a table of named values.
func (p *page) figures(pairs ...[2]string) {
	rows := make([]report.Row, 0, len(pairs))
	for _, pair := range pairs {
		rows = append(rows, report.Row{Cells: []string{p.say("figure." + pair[0]), pair[1]}})
	}
	p.table(p.say("table.measured"), rows, "what", "value")
}

func showForwarding(p *page, rows []row) error {
	m, err := single[*dp.RFC2889ForwardingResult](rows)
	if err != nil {
		return err
	}
	p.figures(p.forwardingRates(m)...)
	p.fullLoadDoubt(m)
	return nil
}

// showBroadcast shows the rates of broadcast frames as those of a forwarding
// test, and then the delay of single ones.
func showBroadcast(p *page, rows []row) error {
	m, err := single[*dp.RFC2889BroadcastResult](rows)
	if err != nil {
		return err
	}
	delay := func(us float64) string {
		if m.LatencyFrames == 0 {
			return p.say("notMeasured")
		}
		return p.unit(p.figure(us, delayDecimals, up), "us")
	}
	p.figures(append(p.forwardingRates(&m.RFC2889ForwardingResult),
		[2]string{"singleFrames", p.count(uint64(m.LatencyFrames))},
		[2]string{"rttShortest", delay(m.LatencyMinUs)},
		[2]string{"rttMean", delay(m.LatencyAvgUs)},
		[2]string{"rttMax", delay(m.LatencyMaxUs)},
	)...)
	p.fullLoadDoubt(&m.RFC2889ForwardingResult)
	p.note(p.say("note.pairedReflector"))
	return nil
}

func (p *page) forwardingRates(m *dp.RFC2889ForwardingResult) [][2]string {
	none := p.say("noneFound")
	fps, pct, mbps := none, none, none
	if m.ThroughputFps > 0 {
		fps = p.rate(m.ThroughputFps, 0, m.GeneratorLimited)
		pct = p.unit(p.bound(p.apart(m.ThroughputPct, fullLoadPct, rateDecimals, down), m.GeneratorLimited), "percent")
		mbps = p.unit(p.rate(m.ThroughputMbps, rateDecimals, m.GeneratorLimited), "mbps")
		p.section.figure = p.unit(p.rate(m.ThroughputPct, rateDecimals, m.GeneratorLimited), "lineRate")
	}
	offered := func(fps, load float64) string {
		return p.say("forwarding", "fps", p.figure(fps, 0, down), "load", p.figure(load, 0, nearest))
	}
	p.field("field.acceptableLoss", p.unit(p.figure(p.criteria["maxLossPct"], lossDecimals, nearest), "percent"))
	return [][2]string{
		{"throughputFps", fps},
		{"throughputPct", pct},
		{"throughputWire", mbps},
		{"maxForwarding", offered(m.MaxForwardingFps, m.MaxForwardingOfferedFps)},
		{"fullLoad", offered(m.FullLoadForwardingFps, m.FullLoadOfferedFps)},
	}
}

func (p *page) fullLoadDoubt(m *dp.RFC2889ForwardingResult) {
	if m.GeneratorLimited {
		p.note(p.say("note.fullLoadDoubt"))
	}
}

func rttLimits(p *page, m *dp.PathRTTResult) []*limit {
	low := &limit{name: "minRtt", unit: "ms", decimals: delayDecimals, allowed: p.criteria["minRttMs"], atLeast: true}
	high := &limit{name: "maxRtt", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxRttMs"]}
	if m.RTTSamples > 0 && m.Untimed == 0 {
		low.add(m.RTTMinMs, "", p.outcomeOf(m.RTTMinMs >= low.allowed, false, false))
		high.add(m.RTTMinMs, "", p.outcomeOf(m.RTTMinMs <= high.allowed, false, false))
	}
	return []*limit{low, high}
}

func (p *page) milliseconds(value float64, measured bool) string {
	if !measured {
		return p.say("notMeasured")
	}
	return p.unit(p.figure(value, delayDecimals, up), "ms")
}

func showPathRTT(p *page, rows []row) error {
	m, err := single[*dp.PathRTTResult](rows)
	if err != nil {
		return err
	}
	timed := m.RTTSamples > 0
	p.section.figure = p.say("figure.baseline", "value", p.milliseconds(m.RTTMinMs, timed))
	p.limits(rttLimits(p, m)...)
	window := p.say("notMeasured")
	if timed {
		window = p.unit(p.count(m.BDPBytes), "bytes")
	}
	p.figures(
		[2]string{"rttMin", p.milliseconds(m.RTTMinMs, timed)},
		[2]string{"rttMean", p.milliseconds(m.RTTAvgMs, timed)},
		[2]string{"rttMax", p.milliseconds(m.RTTMaxMs, timed)},
		[2]string{"window", window},
		[2]string{"packet", p.bytes(m.PacketBytes)},
		[2]string{"framesSent", p.count(m.FramesTx)},
		[2]string{"framesTimed", p.count(m.RTTSamples)},
	)
	p.untimedNote(m.Untimed)
	return nil
}

func showPathThroughput(p *page, rows []row) error {
	m, err := single[*dp.PathThroughputResult](rows)
	if err != nil {
		return err
	}
	const percent = 100
	target := p.criteria["minOfTargetPct"] / percent * m.TargetRateMbps
	rate := &limit{name: "pathRate", unit: "mbps", decimals: rateDecimals, allowed: target, atLeast: true}
	rate.add(
		m.DeliveredRateMbps,
		"",
		p.outcomeOf(m.RatePassed, m.GeneratorLimited, m.HostExplains || m.GeneratorLimited),
	)
	delivery := &limit{
		name: "delivery", unit: "percent", decimals: rateDecimals, allowed: p.criteria["minDeliveryPct"], atLeast: true,
	}
	delivery.add(m.DeliveryPct, "", p.outcomeOf(m.DeliveryPassed, m.GeneratorLimited, m.HostExplains))
	limits := []*limit{rate, delivery}
	if m.WindowLimitMbps > 0 {
		window := &limit{name: "window", unit: "mbps", decimals: rateDecimals, allowed: target, atLeast: true}
		window.add(m.WindowLimitMbps, "", p.outcomeOf(m.WindowPassed, false, false))
		limits = append(limits, window)
	}
	p.limits(append(limits, rttLimits(p, &m.Path)...)...)
	p.section.figure = p.unit(p.apart(m.DeliveredRateMbps, m.TargetRateMbps, rateDecimals, down), "mbps")
	p.figures(
		[2]string{"pathTarget", p.unit(p.figure(m.TargetRateMbps, rateDecimals, nearest), "mbps")},
		[2]string{"pathSent", p.unit(p.figure(m.OfferedRateMbps, rateDecimals, nearest), "mbps")},
		[2]string{"pathBack", p.unit(p.apart(m.DeliveredRateMbps, m.TargetRateMbps, rateDecimals, down), "mbps")},
		[2]string{"framesSent", p.count(m.FramesTx)},
		[2]string{"framesBack", p.count(m.FramesRx)},
		[2]string{"rttMin", p.milliseconds(m.Path.RTTMinMs, m.Path.RTTSamples > 0)},
		[2]string{"rttLoaded", p.milliseconds(m.LoadedRTTAvgMs, m.LoadedRTTAvgMs > 0)},
	)
	p.note(p.say("note.segmentRate"))
	p.untimedNote(m.Path.Untimed)
	return nil
}

func showProbe(p *page, rows []row) error {
	m, err := single[*dp.ProbeResult](rows)
	if err != nil {
		return err
	}
	delay := func(us float64) string { return p.milliseconds(us/usPerMs, m.RTTSamples > 0) }
	p.section.figure = p.say("figure.loss", "value", p.unit(p.figure(m.LossPct, lossDecimals, up), "percent"))
	p.figures(
		[2]string{"framesSent", p.count(m.FramesSent)},
		[2]string{"framesBack", p.count(m.FramesReceived)},
		[2]string{"lossPct", p.unit(p.figure(m.LossPct, lossDecimals, up), "percent")},
		[2]string{"rttShortest", delay(m.RTTMinUs)},
		[2]string{"rttMean", delay(m.RTTAvgUs)},
		[2]string{"rttMax", delay(m.RTTMaxUs)},
		[2]string{"rttRange", delay(m.RTTRangeUs)},
	)
	p.untimedNote(m.Untimed)
	return nil
}

func showTSN(p *page, rows []row) error {
	m, err := single[*dp.TSNLatencyResult](rows)
	if err != nil {
		return err
	}
	timed := m.Samples > 0 && m.Untimed == 0
	delay := &limit{
		name:     "maxDelay",
		unit:     "us",
		decimals: delayDecimals,
		allowed:  p.criteria["maxLatencyNs"] / nsPerUs,
	}
	deviation := &limit{
		name: "meanDeviation", unit: "us", decimals: delayDecimals, allowed: p.criteria["maxMeanDeviationNs"] / nsPerUs,
	}
	if timed {
		delay.add(m.LatencyMaxNs/nsPerUs, "", p.outcomeOf(m.LatencyPassed, m.GeneratorLimited, m.HostExplains))
		deviation.add(
			m.MeanDeviationNs/nsPerUs,
			"",
			p.outcomeOf(m.MeanDeviationPassed, m.GeneratorLimited, m.HostExplains),
		)
	}
	loss := &limit{name: "loss", unit: "percent", decimals: lossDecimals, allowed: p.criteria["maxLossPct"]}
	loss.add(m.LossPct, "", p.outcomeOf(m.LossPassed, m.GeneratorLimited, m.HostExplains))
	p.limits(delay, deviation, loss)

	us := func(ns float64) string {
		if m.Samples == 0 {
			return p.say("notMeasured")
		}
		return p.unit(p.figure(ns/nsPerUs, delayDecimals, up), "us")
	}
	p.section.figure = p.say("figure.maxDelay", "value", us(m.LatencyMaxNs))
	p.figures(
		[2]string{"loadTarget", p.unit(p.figure(m.TargetLoadPct, rateDecimals, nearest), "lineRate")},
		[2]string{"loadSent", p.unit(p.apart(m.OfferedLoadPct, m.TargetLoadPct, rateDecimals, down), "lineRate")},
		[2]string{"framesSent", p.count(m.FramesTx)},
		[2]string{"framesBack", p.count(m.FramesRx)},
		[2]string{"delayMin", us(m.LatencyMinNs)},
		[2]string{"delayMean", us(m.LatencyAvgNs)},
		[2]string{"delayMax", us(m.LatencyMaxNs)},
		[2]string{"delay99", us(m.Latency99Ns)},
		[2]string{"delay999", us(m.Latency999Ns)},
	)
	p.percentileNote(m.PercentileErrorPct)
	p.untimedNote(m.Untimed)
	return nil
}

func showCustomStream(p *page, rows []row) error {
	m, err := single[*dp.TrafficGenResult](rows)
	if err != nil {
		return err
	}
	p.section.figure = p.say("figure.loss", "value", p.unit(p.figure(m.LossPct, lossDecimals, up), "percent"))
	p.figures(
		[2]string{"framesSent", p.count(m.PacketsSent)},
		[2]string{"framesBack", p.count(m.PacketsRecv)},
		[2]string{"lossPct", p.unit(p.figure(m.LossPct, lossDecimals, up), "percent")},
		[2]string{"sendRate", p.unit(p.figure(m.AchievedMbps, rateDecimals, down), "mbps")},
		[2]string{"sendFps", p.figure(m.AchievedPPS, 0, down)},
		[2]string{"sendTime", p.unit(p.figure(m.ElapsedSec, rateDecimals, nearest), seconds)},
	)
	return nil
}
