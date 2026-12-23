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
	name               string
	targetMbps         float64
	sentMbps           float64
	backMbps           float64
	sent, back         uint64
	lossPct            float64
	delay, variation   float64
	timed              bool // every frame that came back has a delay
	loss, mean, spread outcome
	overall            outcome
}

func y1564Limits(p *page) [3]*limit {
	return [3]*limit{
		{name: "flr", unit: "percent", decimals: lossDecimals, allowed: p.criteria["maxFlrPct"]},
		{name: "fd", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxFdMs"]},
		{name: "fdv", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxFdvMs"]},
	}
}

func mefLimits(p *page) [3]*limit {
	return [3]*limit{
		{name: "flr", unit: "percent", decimals: lossDecimals, allowed: p.criteria["maxFlrPct"]},
		{name: "mfd", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxMfdMs"]},
		{name: "fdr", unit: "ms", decimals: delayDecimals, allowed: p.criteria["maxFdrMs"]},
	}
}

// streams draws the service's streams against its limits.
func (p *page) streams(limits [3]*limit, columns [2]string, streams []service) {
	rows := make([]report.Row, 0, len(streams))
	for _, s := range streams {
		limits[0].add(s.lossPct, s.name, s.loss)
		delay, variation := p.say("none"), p.say("none")
		if s.timed {
			limits[1].add(s.delay, s.name, s.mean)
			limits[2].add(s.variation, s.name, s.spread)
			delay, variation = p.figure(s.delay, delayDecimals, up), p.figure(s.variation, delayDecimals, up)
		}
		rows = append(rows, p.row(s.overall, s.name, p.figure(s.targetMbps, rateDecimals, nearest),
			p.apart(s.sentMbps, s.targetMbps, rateDecimals, nearest),
			p.apart(s.backMbps, s.sentMbps, rateDecimals, down),
			p.count(s.sent), p.count(s.back), p.figure(s.lossPct, lossDecimals, up), delay, variation))
	}
	p.limits(limits[:]...)
	p.section.figure = p.say("figure.loss", "value", p.unit(p.figure(limits[0].worst, lossDecimals, up), "percent"))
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
			streams = append(streams, p.y1564Stream(p.load(r.size, s.OfferedRatePct), s))
			high = max(high, s.PercentileErrorPct)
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

func (p *page) tested(was bool) string {
	if was {
		return p.say("tested")
	}
	return p.say("notTested")
}

func (p *page) y1564Stream(name string, s dp.Y1564StepResult) service {
	timed := s.DelayMeasured && s.FramesUntimed == 0
	delays := func(passed bool) outcome {
		if !timed {
			return notJudged
		}
		return p.outcomeOf(passed, s.GeneratorLimited, s.HostExplains)
	}
	overall := p.outcomeOf(s.StepPass, s.GeneratorLimited, s.HostExplains)
	if !timed {
		overall = max(overall, notJudged)
	}
	return service{
		name:       name,
		targetMbps: s.TargetRateMbps,
		sentMbps:   s.OfferedRateMbps,
		backMbps:   s.ReceivedRateMbps,
		sent:       s.FramesTx,
		back:       s.FramesRx,
		lossPct:    s.FLRPct,
		delay:      s.FDAvgMs,
		variation:  s.FDVMs,
		timed:      timed,
		loss: p.outcomeOf(
			s.FLRPass,
			s.GeneratorLimited,
			s.HostExplains,
		),
		mean:    delays(s.FDPass),
		spread:  delays(s.FDVPass),
		overall: overall,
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
	result := p.outcomeOf(c.Passed, c.GeneratorLimited, c.HostExplains)
	if result == failed {
		p.misses = append(p.misses, miss{text: p.say("miss.rateCheck",
			"check", name, "back", p.unit(p.rateCheckBack(c), "mbps"), "allowed", allowed)})
	}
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
		streams = append(streams, p.y1564Stream(p.load(r.size, fullLoadPct), dp.Y1564StepResult{
			TargetRateMbps: m.TargetRateMbps, OfferedRateMbps: m.OfferedRateMbps, ReceivedRateMbps: m.ReceivedRateMbps,
			GeneratorLimited: m.GeneratorLimited, HostExplains: m.HostExplains,
			FramesTx: m.FramesTx, FramesRx: m.FramesRx, FLRPct: m.FLRPct, FDAvgMs: m.FDAvgMs, FDVMs: m.FDVMs,
			FramesUntimed: m.FramesUntimed, DelayMeasured: m.DelayMeasured,
			FLRPass: m.FLRPass, FDPass: m.FDPass, FDVPass: m.FDVPass, StepPass: m.ServicePass,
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
			streams = append(streams, p.mefStream(p.load(r.size, float64(s.StepPct)), s))
		}
	}
	p.streams(mefLimits(p), [2]string{"mfd", "fdr"}, streams)
	return nil
}

// mefStream is a step of a MEF test. A step's record says only whether it
// passed, so each limit is compared here, as the test compared it.
func (p *page) mefStream(name string, s dp.MEFStepResult) service {
	timed := s.FramesTimed > 0 && s.FramesUntimed == 0
	against := func(value float64, limit string, needsDelay bool) outcome {
		if needsDelay && !timed {
			return notJudged
		}
		return p.outcomeOf(s.Passed || value <= p.criteria[limit], s.GeneratorLimited, s.HostExplains)
	}
	overall := p.outcomeOf(s.Passed, s.GeneratorLimited, s.HostExplains)
	if !timed {
		overall = max(overall, notJudged)
	}
	return service{
		name: name, targetMbps: s.TargetRateMbps, sentMbps: s.OfferedRateMbps, backMbps: s.ReceivedRateMbps,
		sent: s.FramesTx, back: s.FramesRx, lossPct: s.FLRPct,
		delay: s.MFDUs / usPerMs, variation: s.FDRUs / usPerMs, timed: timed,
		loss:   against(s.FLRPct, "maxFlrPct", false),
		mean:   against(s.MFDUs/usPerMs, "maxMfdMs", true),
		spread: against(s.FDRUs/usPerMs, "maxFdrMs", true), overall: overall,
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
		streams = append(streams, p.mefStream(p.load(r.size, fullLoadPct), dp.MEFStepResult{
			TargetRateMbps:   m.TargetRateMbps,
			OfferedRateMbps:  m.OfferedRateMbps,
			ReceivedRateMbps: m.ReceivedRateMbps,
			GeneratorLimited: m.GeneratorLimited,
			HostExplains:     m.HostExplains,
			FramesTx:         m.FramesTx,
			FramesRx:         m.FramesRx,
			MFDUs:            m.MFDUs,
			FDRUs:            m.FDRUs,
			FramesTimed:      m.FramesTimed,
			FramesUntimed:    m.FramesUntimed,
			FLRPct:           m.FLRPct,
			Passed:           m.OverallPassed,
		}))
	}
	p.streams(mefLimits(p), [2]string{"mfd", "fdr"}, streams)
	return nil
}
