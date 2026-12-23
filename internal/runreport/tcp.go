// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

func tcpSettings() []setting {
	return []setting{
		{block: "rfc6349", name: "bottleneckMbps", unit: "mbps", zero: "setting.lineRate"},
		{block: "rfc6349", name: "streams", unit: "none", zero: defaultSetting},
		{block: "rfc6349", name: "windowBytes", unit: "bytes", zero: "setting.systemChoice"},
		{block: "rfc6349", name: "duration", label: "durationEachWay", unit: seconds, zero: defaultSetting},
	}
}

func showTCP(p *page, rows []row) error {
	m, err := single[*tcptest.Result](rows)
	if err != nil {
		return err
	}
	p.placed = "miss.way"
	p.tcpLimits(m)

	both := func(name string, value func(tcptest.Direction) string) report.Row {
		return report.Row{Cells: []string{p.say("figure." + name), value(m.Upstream), value(m.Downstream)}}
	}
	sender := func(value func(tcptest.Direction) string) func(tcptest.Direction) string {
		return func(d tcptest.Direction) string {
			if !d.SenderMeasured {
				return p.say("notMeasured")
			}
			return value(d)
		}
	}
	goodput := func(d tcptest.Direction) string {
		return p.unit(p.apart(d.GoodputMbps, d.AchievableMbps, rateDecimals, down), "mbps")
	}
	pct := func(value float64, round rounding) string {
		return p.unit(p.figure(value, rateDecimals, round), "percent")
	}
	p.section.figure = p.say("figure.tcp", "up", goodput(m.Upstream), "down", goodput(m.Downstream))
	p.table(p.say("table.measured"), []report.Row{
		both("goodput", goodput),
		both("achievable", func(d tcptest.Direction) string {
			return p.unit(p.figure(d.AchievableMbps, rateDecimals, nearest), "mbps")
		}),
		both("transferTimeRatio", func(d tcptest.Direction) string {
			if d.GoodputMbps <= 0 {
				return p.say("notMeasured")
			}
			return p.apart(d.TransferTimeRatio, 1, rateDecimals, up)
		}),
		both("efficiency", sender(func(d tcptest.Direction) string { return pct(d.EfficiencyPct, down) })),
		both("sentAgain", sender(func(d tcptest.Direction) string {
			return p.unit(p.count(d.RetransmittedBytes), "bytes")
		})),
		both("tcpLoadedRTT", func(d tcptest.Direction) string {
			return p.milliseconds(d.LoadedRTTMs, d.RTTSamples > 0)
		}),
		both("bufferDelay", func(d tcptest.Direction) string {
			if d.RTTSamples == 0 {
				return p.say("notMeasured")
			}
			return pct(d.BufferDelayPct, up)
		}),
		both("windowHeld", sender(func(d tcptest.Direction) string { return pct(d.WindowLimitedPct, up) })),
		both("bufferHeld", sender(func(d tcptest.Direction) string { return pct(d.BufferLimitedPct, up) })),
		both("tcpWindow", func(d tcptest.Direction) string { return p.unit(p.count(d.BDPBytes), "bytes") }),
	}, "what", "toReflector", "fromReflector")

	p.note(p.say("note.tcpBaseline", "value", p.milliseconds(m.BaselineRTTMs, true)))
	if m.Upstream.Note != "" || m.Downstream.Note != "" {
		p.note(p.say("note.aboveAchievable"))
	}
	p.note(p.say("note.pairedReflector"))
	return nil
}

// tcpLimits draws the limits the operator gave, as RFC 6349 has none.
func (p *page) tcpLimits(m *tcptest.Result) {
	ratio := &limit{
		name:     "transferTimeRatio",
		unit:     "none",
		decimals: rateDecimals,
		allowed:  p.criteria["maxTransferTimeRatio"],
	}
	efficiency := &limit{
		name:     "efficiency",
		unit:     "percent",
		decimals: rateDecimals,
		allowed:  p.criteria["minEfficiencyPct"],
		atLeast:  true,
	}
	delay := &limit{
		name:     "bufferDelay",
		unit:     "percent",
		decimals: rateDecimals,
		allowed:  p.criteria["maxBufferDelayPct"],
	}

	upExplained, downExplained := m.Explained(ratio.allowed)
	both := m.Upstream.SenderMeasured && m.Downstream.SenderMeasured
	bothTimed := m.Upstream.RTTSamples > 0 && m.Downstream.RTTSamples > 0
	for _, way := range []struct {
		tcptest.Direction

		name      string
		explained string
	}{
		{m.Upstream, "column.toReflector", upExplained},
		{m.Downstream, "column.fromReflector", downExplained},
	} {
		at := lowerFirst(p.say(way.name))
		ratio.add(
			way.TransferTimeRatio,
			at,
			p.outcomeOf(way.TransferTimeRatio <= ratio.allowed, false, way.explained != ""),
		)
		if way.SenderMeasured {
			efficiency.add(way.EfficiencyPct, at, p.outcomeOf(way.EfficiencyPct >= efficiency.allowed, !both, false))
		}
		if way.RTTSamples > 0 {
			delay.add(way.BufferDelayPct, at, p.outcomeOf(way.BufferDelayPct <= delay.allowed, !bothTimed, false))
		}
	}
	var given []*limit
	for _, l := range []*limit{ratio, efficiency, delay} {
		if l.allowed > 0 {
			given = append(given, l)
		}
	}
	if len(given) > 0 {
		p.limits(given...)
	}
	if len(p.misses) == 0 {
		return // the verdict gives the reason itself
	}
	for _, text := range []string{upExplained, downExplained} {
		if text != "" {
			p.note(p.recordedReason(text))
		}
	}
}
