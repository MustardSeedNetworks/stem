// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"github.com/MustardSeedNetworks/stem/internal/report"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// Decimals of the figures in a report. A value that would read as 0, or as its
// limit, gets more.
const (
	rateDecimals  = 2
	lossDecimals  = 4
	delayDecimals = 2
)

// unitPercent is the unit of a share, in the catalog.
const unitPercent = "percent"

const nsPerUs = 1000

// frame is a row's name: its size in the step, or the one measured.
func (p *page) frame(r row, size uint32) string {
	if r.size != "" || size == 0 {
		return r.size
	}
	return p.bytes(size)
}

// rate is a figure that is a lower bound when this computer set it.
func (p *page) rate(value float64, decimals int, lowerBound bool) string {
	return p.bound(p.figure(value, decimals, down), lowerBound)
}

func (p *page) bound(text string, lowerBound bool) string {
	if lowerBound {
		return p.say("atLeast", "value", text)
	}
	return text
}

func showThroughput(p *page, rows []row) error {
	var table []report.Row
	for _, r := range rows {
		m, err := decode[*dp.ThroughputResultCLI](r.data)
		if err != nil {
			return err
		}
		name := p.frame(r, m.FrameSize)
		result := p.verdictOf(r)
		if m.OfferedRatePct <= 0 || m.MaxRatePPS <= 0 {
			none := p.say("noneFound")
			table = append(table, p.row(result, name, none, none, none))
			continue
		}
		pct := p.bound(p.apart(m.MaxRatePct, fullLoadPct, rateDecimals, down), m.GeneratorLimited)
		table = append(table, p.row(result, name, pct,
			p.rate(m.MaxRateMbps, rateDecimals, m.GeneratorLimited), p.rate(m.MaxRatePPS, 0, m.GeneratorLimited)))
		if len(rows) == 1 {
			p.section.figure = p.unit(pct, "lineRate")
		}
	}
	if len(rows) > 1 {
		p.section.figure = p.say("figure.sizes", "count", p.count(uint64(len(rows))))
	}
	p.field("field.acceptableLoss", p.unit(p.figure(p.criteria["maxLossPct"], lossDecimals, nearest), unitPercent))
	p.table("", table, "frame", "linePct", "frameMbps", "fps", "result")
	return nil
}

func showLatency(p *page, rows []row) error {
	var table []report.Row
	var untimed uint64
	var high, hostMean, hostMax float64
	short := false
	for _, r := range rows {
		levels, err := decode[dp.LatencyResults](r.data)
		if err != nil {
			return err
		}
		for _, m := range levels {
			cells := []string{p.frame(r, m.FrameSize), p.figure(m.LoadPct, 0, nearest), p.count(m.Latency.Count)}
			for _, ns := range []float64{
				m.Latency.MinNs, m.Latency.AvgNs, m.Latency.MaxNs, m.Latency.MeanDeviationNs,
				m.Latency.P99Ns, m.Latency.P999Ns,
			} {
				if m.Latency.Count == 0 {
					cells = append(cells, p.say("none"))
					continue
				}
				cells = append(cells, p.figure(ns/nsPerUs, delayDecimals, up))
			}
			table = append(table, report.Row{Cells: cells})
			untimed += m.Latency.Untimed
			high = max(high, m.Latency.PercentileErrorPct)
			hostMean, hostMax = max(hostMean, m.HostMeanNs), max(hostMax, m.HostMaxNs)
			short = short || m.SentShort
			if m.Latency.Count > 0 && len(rows) == 1 && len(levels) == 1 {
				p.section.figure = p.say("figure.meanDelay", "value",
					p.unit(p.figure(m.Latency.AvgNs/nsPerUs, delayDecimals, up), "us"))
			}
		}
	}
	p.table(p.say("table.delayUs"), table,
		"frame", "loadPct", "timed", "min", "mean", "max", "meanDeviation", "p99", "p999")
	if hostMax > 0 {
		p.note(p.say("note.hostDelay",
			"mean", p.unit(p.figure(hostMean/nsPerUs, delayDecimals, up), "us"),
			"max", p.unit(p.figure(hostMax/nsPerUs, delayDecimals, up), "us")))
	}
	p.shortNote(short)
	p.percentileNote(high)
	p.untimedNote(untimed)
	return nil
}

func (p *page) percentileNote(high float64) {
	if high > 0 {
		p.note(p.say("note.percentile", "value", p.unit(p.figure(high, rateDecimals, up), unitPercent)))
	}
}

func (p *page) shortNote(short bool) {
	if short {
		p.note(p.say("note.sentShort"))
	}
}

func (p *page) untimedNote(untimed uint64) {
	if untimed > 0 {
		p.note(p.say("note.untimed", "count", p.count(untimed)))
	}
}

func showFrameLoss(p *page, rows []row) error {
	var table []report.Row
	hostLoss, short := false, false
	for _, r := range rows {
		loads, err := decode[dp.FrameLossResults](r.data)
		if err != nil {
			return err
		}
		for _, m := range loads {
			table = append(table, report.Row{Cells: []string{
				p.frame(r, m.FrameSize), p.figure(m.OfferedPct, rateDecimals, nearest),
				p.apart(m.SentPct, m.OfferedPct, rateDecimals, down),
				p.count(m.FramesTx), p.count(m.FramesRx), p.figure(m.LossPct, lossDecimals, up),
				p.figure(m.HostLossPct, lossDecimals, down),
			}})
			hostLoss = hostLoss || m.HostLossPct > 0
			short = short || m.SentShort
		}
	}
	p.table("", table, "frame", "loadLinePct", "sentLinePct", "sent", "back", "lossPct", "hostLossPct")
	if hostLoss {
		p.note(p.say("note.hostLoss"))
	}
	p.shortNote(short)
	return nil
}

func showBackToBack(p *page, rows []row) error {
	var table []report.Row
	for _, r := range rows {
		m, err := decode[*dp.BackToBackResultCLI](r.data)
		if err != nil {
			return err
		}
		mean, shortest, longest := p.say("noneFound"), p.say("noneFound"), p.say("noneFound")
		if !m.GeneratorLimited && m.FramesReceived > 0 {
			longestTried := m.LongestTriedFrames > 0 && m.MeanBurstFrames >= float64(m.LongestTriedFrames)
			bound := longestTried || m.LowerBound || m.HostDrops > 0
			mean = p.rate(m.MeanBurstFrames, 0, bound)
			shortest, longest = p.bound(p.count(m.MinBurstFrames), bound), p.bound(p.count(m.MaxBurstFrames), bound)
			if len(rows) == 1 {
				p.section.figure = p.say("figure.burst", "value", mean)
			}
		}
		counted := p.count(uint64(m.Trials))
		if m.TrialsWithout > 0 {
			counted = p.say("countOf", "count", counted, "of", p.count(uint64(m.Trials)+uint64(m.TrialsWithout)))
		}
		table = append(table, report.Row{Cells: []string{
			p.frame(r, m.FrameSize), mean, shortest, longest, counted,
			p.count(m.FramesSent), p.count(m.FramesReceived),
		}})
	}
	p.table("", table, "frame", "meanBurst", "minBurst", "maxBurst", "trials", "sent", "back")
	return nil
}

func showRecovery(p *page, rows []row) error {
	var table []report.Row
	paused := false
	for _, r := range rows {
		m, err := decode[*dp.RecoveryResultCLI](r.data)
		if err != nil {
			return err
		}
		mean, shortest, longest := p.say("noneFound"), p.say("noneFound"), p.say("noneFound")
		// The device's own recovery was seen only if it was overloaded, by a
		// stream this computer could send and whose answers it read.
		overloaded := m.ThroughputPct > 0 && m.OverloadRatePct > m.ThroughputPct
		paused = paused || m.Paused
		if overloaded && !m.GeneratorLimited && !m.Paused && m.FramesReceived > 0 && m.HostDrops == 0 {
			unfinished := m.Unrecovered > 0
			mean, longest = p.recovery(m.RecoveryTimeMs, m, unfinished), p.recovery(m.RecoveryMaxMs, m, unfinished)
			shortest = p.recovery(m.RecoveryMinMs, m, m.Unrecovered == m.Trials)
			if len(rows) == 1 {
				p.section.figure = p.say("figure.recovery", "value", p.unit(mean, "ms"))
			}
		}
		table = append(table, report.Row{Cells: []string{
			p.frame(
				r,
				m.FrameSize,
			),
			p.figure(m.ThroughputPct, rateDecimals, down),
			p.figure(m.OverloadRatePct, rateDecimals, nearest),
			p.figure(
				m.ReducedRatePct,
				rateDecimals,
				nearest,
			),
			mean,
			shortest,
			longest,
			p.figure(m.ResolutionMs, delayDecimals, up),
		}})
	}
	p.table(
		"",
		table,
		"frame",
		"throughputPct",
		"overloadPct",
		"reducedPct",
		"meanMs",
		"minMs",
		"maxMs",
		"resolutionMs",
	)
	p.note(p.say("note.recovery"))
	if paused {
		p.note(p.say("note.paused"))
	}
	return nil
}

// recovery is a recovery time. One of 0 means only that it was shorter than the
// time between two frames.
func (p *page) recovery(ms float64, m *dp.RecoveryResultCLI, unfinished bool) string {
	if ms == 0 && !unfinished {
		return p.say("atMost", "value", p.figure(m.ResolutionMs, delayDecimals, up))
	}
	return p.bound(p.figure(ms, delayDecimals, up), unfinished)
}

func showReset(p *page, rows []row) error {
	var table []report.Row
	for _, r := range rows {
		m, err := decode[*dp.ResetResultCLI](r.data)
		if err != nil {
			return err
		}
		seen, gap := p.say("no"), p.say("noneFound")
		if m.ResetSeen && !m.GeneratorLimited && m.HostDrops == 0 {
			seen, gap = p.say("yes"), p.bound(p.figure(m.LongestGapMs, delayDecimals, up), !m.Resumed)
			if len(rows) == 1 {
				p.section.figure = p.say("figure.stopped", "value", p.unit(gap, "ms"))
			}
		}
		table = append(table, report.Row{Cells: []string{
			p.frame(r, m.FrameSize), p.figure(m.ThroughputPct, rateDecimals, down), seen, gap,
			p.figure(m.ResolutionMs, delayDecimals, up), p.count(m.FramesSent), p.count(m.FramesLost),
		}})
	}
	p.table("", table, "frame", "throughputPct", "resetSeen", "stoppedMs", "resolutionMs", "sent", "lost")
	p.note(p.say("note.reset"))
	return nil
}
