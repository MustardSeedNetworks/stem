// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"github.com/MustardSeedNetworks/stem/internal/report"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const usPerMs = 1000

// service is one stream of a service activation test, whichever standard's
// names its figures go by. Delays are in milliseconds.
type service struct {
	name             string
	targetMbps       float64
	sentMbps         float64
	backMbps         float64
	sent, back       uint64
	lossPct          float64
	delay, variation float64
	timed            bool // every frame that came back has a delay
	limits           dp.ServiceMarks
}

func y1564Limits(p *page) [3]*limit {
	return [3]*limit{
		{name: "flr", unit: unitPercent, decimals: lossDecimals, allowed: p.criteria["maxFlrPct"]},
		{name: "fd", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxFdMs"]},
		{name: "fdv", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxFdvMs"]},
	}
}

func mefLimits(p *page) [3]*limit {
	return [3]*limit{
		{name: "flr", unit: unitPercent, decimals: lossDecimals, allowed: p.criteria["maxFlrPct"]},
		{name: "mfd", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxMfdMs"]},
		{name: "fdr", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxFdrMs"]},
	}
}

// streams draws the service's streams against its limits.
func (p *page) streams(limits [3]*limit, columns [2]string, streams []service) {
	rows := make([]report.Row, 0, len(streams))
	for _, s := range streams {
		loss, mean, spread := marked(s.limits.Loss), marked(s.limits.Delay), marked(s.limits.DelayVariation)
		limits[0].add(s.lossPct, s.name, loss)
		delay, variation := p.say("none"), p.say("none")
		if s.timed {
			limits[1].add(s.delay, s.name, mean)
			limits[2].add(s.variation, s.name, spread)
			delay, variation = p.figure(s.delay, delayDecimals, up), p.figure(s.variation, delayDecimals, up)
		}
		rows = append(rows, p.row(max(loss, mean, spread), s.name, p.figure(s.targetMbps, rateDecimals, nearest),
			p.apart(s.sentMbps, s.targetMbps, rateDecimals, nearest),
			p.apart(s.backMbps, s.sentMbps, rateDecimals, down),
			p.count(s.sent), p.count(s.back), p.figure(s.lossPct, lossDecimals, up), delay, variation))
	}
	p.limits(limits[:]...)
	p.section.figure = p.say("figure.loss", "value", p.unit(p.figure(limits[0].worst, lossDecimals, up), unitPercent))
	p.table(p.say("table.streams"), rows, "stream", "targetMbps", "sentMbps", "backMbps",
		"sent", "back", "lossPct", columns[0], columns[1], "result")
	p.note(p.say("note.informationRate"))
}

// load names a stream by its share of the CIR and its frame size.
func (p *page) load(size string, pct float64) string {
	name := p.say("load", "pct", p.figure(pct, 0, nearest))
	if size == "" {
		return name
	}
	return size + ", " + name
}

func showY1564Config(p *page, rows []row) error {
	var streams []service
	var checks []report.Row
	var high float64
	excess, policing := false, false
	for _, r := range rows {
		m, err := decode[*dp.Y1564ConfigResult](r.data)
		if err != nil {
			return err
		}
		p.judge(r.size, m)
		for _, s := range m.Steps {
			streams = append(streams, y1564Stream(p.load(r.size, s.OfferedRatePct), s))
			high = max(high, s.PercentileErrorPct)
			p.repeated(p.load(r.size, s.OfferedRatePct), s.TargetRateMbps, s.FirstAttempt)
		}
		excess, policing = excess || m.Excess != nil, policing || m.Policing != nil
		checks = append(checks, p.rateCheck(r.size, "check.excess", m.Excess)...)
		checks = append(checks, p.rateCheck(r.size, "check.policing", m.Policing)...)
	}
	// A record holds the EIR that was asked for whether or not it was tested, so
	// the report speaks of it only by what was measured.
	p.field("field.excess", p.tested(excess))
	p.field("field.policing", p.tested(policing))
	p.streams(y1564Limits(p), [2]string{"fd", "fdv"}, streams)
	if len(checks) > 0 {
		p.table(p.say("table.aboveCIR"), checks,
			"check", "targetMbps", "sentMbps", "backMbps", "allowedMbps", "result")
	}
	p.percentileNote(high)
	return nil
}

// repeated says that the figures of a stream are those of its second attempt.
func (p *page) repeated(name string, targetMbps float64, first *dp.FirstAttempt) {
	if first == nil {
		return
	}
	p.note(p.say("note.repeated", "stream", name,
		"sent", p.unit(p.apart(first.OfferedRateMbps, targetMbps, rateDecimals, down), "mbps"),
		"target", p.unit(p.figure(targetMbps, rateDecimals, nearest), "mbps")))
}

func (p *page) tested(was bool) string {
	if was {
		return p.say("tested")
	}
	return p.say("notTested")
}

func y1564Stream(name string, s dp.Y1564StepResult) service {
	return service{
		name: name, targetMbps: s.TargetRateMbps, sentMbps: s.OfferedRateMbps, backMbps: s.ReceivedRateMbps,
		sent: s.FramesTx, back: s.FramesRx, lossPct: s.FLRPct,
		delay: s.FDAvgMs, variation: s.FDVMs, timed: s.DelayMeasured && s.FramesUntimed == 0, limits: s.Limits,
	}
}

// rateCheck is a stream above the CIR, or nothing when it did not run.
func (p *page) rateCheck(size, name string, c *dp.Y1564RateCheck) []report.Row {
	if c == nil {
		return nil
	}
	name = p.say(name)
	if size != "" {
		name = size + ", " + name
	}
	allowed := p.say("range", "low", p.figure(c.LowestPassingMbps, rateDecimals, nearest),
		"high", p.figure(c.HighestPassingMbps, rateDecimals, nearest))
	result := marked(c.Rate)
	if result == failed {
		p.misses = append(p.misses, miss{text: p.say("miss.rateCheck",
			"check", name, "back", p.unit(p.rateCheckBack(c), "mbps"), "allowed", allowed)})
	}
	p.repeated(name, c.TargetRateMbps, c.FirstAttempt)
	return []report.Row{p.row(result, name, p.figure(c.TargetRateMbps, rateDecimals, nearest),
		p.figure(c.OfferedRateMbps, rateDecimals, nearest), p.rateCheckBack(c), allowed)}
}

// rateCheckBack is the rate that came back, told apart from the bound it broke.
func (p *page) rateCheckBack(c *dp.Y1564RateCheck) string {
	if c.ReceivedRateMbps > c.HighestPassingMbps {
		return p.apart(c.ReceivedRateMbps, c.HighestPassingMbps, rateDecimals, up)
	}
	return p.apart(c.ReceivedRateMbps, c.LowestPassingMbps, rateDecimals, down)
}

const fullLoadPct = 100

func showY1564Perf(p *page, rows []row) error {
	var streams []service
	var high float64
	for _, r := range rows {
		m, err := decode[*dp.Y1564PerfResult](r.data)
		if err != nil {
			return err
		}
		p.judge(r.size, m)
		streams = append(streams, y1564Stream(p.load(r.size, fullLoadPct), dp.Y1564StepResult{
			TargetRateMbps: m.TargetRateMbps, OfferedRateMbps: m.OfferedRateMbps, ReceivedRateMbps: m.ReceivedRateMbps,
			FramesTx: m.FramesTx, FramesRx: m.FramesRx, FLRPct: m.FLRPct, FDAvgMs: m.FDAvgMs, FDVMs: m.FDVMs,
			FramesUntimed: m.FramesUntimed, DelayMeasured: m.DelayMeasured,
			Limits: m.Limits,
		}))
		high = max(high, m.PercentileErrorPct)
	}
	p.streams(y1564Limits(p), [2]string{"fd", "fdv"}, streams)
	p.percentileNote(high)
	return nil
}

func showMEFConfig(p *page, rows []row) error {
	var streams []service
	for _, r := range rows {
		m, err := decode[*dp.MEFConfigResult](r.data)
		if err != nil {
			return err
		}
		p.judge(r.size, m)
		for _, s := range m.Steps[:min(int(m.NumSteps), len(m.Steps))] {
			streams = append(streams, mefStream(p.load(r.size, float64(s.StepPct)), s))
			p.repeated(p.load(r.size, float64(s.StepPct)), s.TargetRateMbps, s.FirstAttempt)
		}
	}
	p.streams(mefLimits(p), [2]string{"mfd", "fdr"}, streams)
	return nil
}

func mefStream(name string, s dp.MEFStepResult) service {
	return service{
		name: name, targetMbps: s.TargetRateMbps, sentMbps: s.OfferedRateMbps, backMbps: s.ReceivedRateMbps,
		sent: s.FramesTx, back: s.FramesRx, lossPct: s.FLRPct,
		delay: s.MFDUs / usPerMs, variation: s.FDRUs / usPerMs, timed: s.FramesTimed > 0 && s.FramesUntimed == 0,
		limits: s.Limits,
	}
}

func showMEFPerf(p *page, rows []row) error {
	var streams []service
	for _, r := range rows {
		m, err := decode[*dp.MEFPerfResult](r.data)
		if err != nil {
			return err
		}
		p.judge(r.size, m)
		streams = append(streams, mefStream(p.load(r.size, fullLoadPct), dp.MEFStepResult{
			TargetRateMbps:   m.TargetRateMbps,
			OfferedRateMbps:  m.OfferedRateMbps,
			ReceivedRateMbps: m.ReceivedRateMbps,
			FramesTx:         m.FramesTx,
			FramesRx:         m.FramesRx,
			MFDUs:            m.MFDUs,
			FDRUs:            m.FDRUs,
			FramesTimed:      m.FramesTimed,
			FramesUntimed:    m.FramesUntimed,
			FLRPct:           m.FLRPct,
			Limits:           m.Limits,
		}))
	}
	p.streams(mefLimits(p), [2]string{"mfd", "fdr"}, streams)
	return nil
}
