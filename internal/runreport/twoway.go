// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"math"
	"strconv"

	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/twoway"
)

const noticedDecimals = 2

func twoWaySettings() []setting {
	return []setting{
		{block: "twoWay", name: "upMbps", unit: "mbps", zero: defaultSetting},
		{block: "twoWay", name: "downMbps", unit: "mbps", zero: defaultSetting},
		{block: "twoWay", name: "frameSize", unit: "bytes", zero: defaultSetting},
		{block: "twoWay", name: "duration", label: "trialTime", unit: seconds, zero: defaultSetting},
	}
}

func showTwoWay(p *page, rows []row) error {
	m, err := single[*twoway.RatePair](rows)
	if err != nil {
		return err
	}
	p.limits(
		lossLimit("lossToReflector", m.Up),
		lossLimit("lossFromReflector", m.Down),
	)
	p.twoWayRates(p.say("table.atRatesEntered"), &m.Up.Asked, &m.Down.Asked)
	held := func(r *twoway.Rate) string { return p.unit(p.figure(r.Mbps, rateDecimals, down), "mbps") }
	switch {
	case m.Up.Held == nil || m.Down.Held == nil:
		p.section.figure = p.say("figure.noPair")
		if m.Up.Unconfirmed != nil && m.Down.Unconfirmed != nil {
			title := "table.heldUnconfirmed"
			if m.Up.Unconfirmed.Seconds >= twoway.ConfirmSeconds {
				title = "table.heldNoHigher"
			}
			p.twoWayRates(p.say(title, "seconds", strconv.Itoa(m.Up.Unconfirmed.Seconds)),
				m.Up.Unconfirmed, m.Down.Unconfirmed)
		}
	case m.Up.Held.Mbps == m.Up.Asked.Mbps && m.Down.Held.Mbps == m.Down.Asked.Mbps:
		p.section.figure = p.say("figure.tcp", "up", held(m.Up.Held), "down", held(m.Down.Held))
	default:
		p.section.figure = p.say("figure.tcp", "up", held(m.Up.Held), "down", held(m.Down.Held))
		p.twoWayRates(p.say("table.heldTogether"), m.Up.Held, m.Down.Held)
	}
	if m.NotFound != nil && m.Judge().Verdict == modtypes.VerdictFail { // Otherwise the verdict gives it.
		p.note(p.say("note.noLowerRates", "why", p.reasonFor(nil, said{why: m.NotFound})))
	}
	if m.SharedCapacity {
		p.note(p.say("note.sharedCapacity"))
	}
	if m.NoticedPct > 0 {
		p.note(p.say("note.twoWayNoticed", "pct", p.figure(m.NoticedPct, noticedDecimals, up)))
	}
	if m.Repeated > 0 {
		p.note(p.say("note.twoWayRepeated", "count", p.count(uint64(m.Repeated))))
	}
	p.note(p.say("note.informationRate"))
	p.note(p.say("note.pairedReflector"))
	return nil
}

func lossLimit(name string, c twoway.Course) *limit {
	l := &limit{name: name, unit: unitPercent, decimals: lossDecimals, allowed: c.MaxLossPct}
	l.add(c.Asked.LossPct, "", marked(c.Loss))
	return l
}

// twoWayRates is what both directions did in one trial.
func (p *page) twoWayRates(title string, toReflector, fromReflector *twoway.Rate) {
	both := func(name string, value func(*twoway.Rate) string) report.Row {
		return report.Row{Cells: []string{p.say("figure." + name), value(toReflector), value(fromReflector)}}
	}
	mbps := func(value func(*twoway.Rate) float64) func(*twoway.Rate) string {
		return func(r *twoway.Rate) string { return p.unit(p.figure(value(r), rateDecimals, nearest), "mbps") }
	}
	frames := func(value func(*twoway.Rate) uint64) func(*twoway.Rate) string {
		return func(r *twoway.Rate) string { return p.count(value(r)) }
	}
	p.table(title, []report.Row{
		both("pathTarget", mbps(func(r *twoway.Rate) float64 { return r.Mbps })),
		both("pathSent", mbps(func(r *twoway.Rate) float64 { return r.SentMbps })),
		both("rateArrived", mbps(func(r *twoway.Rate) float64 { return r.DeliveredMbps })),
		both("measuredTime", func(r *twoway.Rate) string { return strconv.Itoa(r.Seconds) + " s" }),
		both("framesSent", frames(func(r *twoway.Rate) uint64 { return r.Sent })),
		both("framesNotSent", frames(func(r *twoway.Rate) uint64 { return r.NotSent })),
		both("framesArrived", frames(func(r *twoway.Rate) uint64 { return r.Received })),
		both(
			"lossPct",
			func(r *twoway.Rate) string { return p.unit(p.figure(r.LossPct, lossDecimals, up), unitPercent) },
		),
		both("receiverDropped", func(r *twoway.Rate) string {
			if r.ReceiverDropped == nil {
				return p.say("notKnown")
			}
			return p.count(*r.ReceiverDropped)
		}),
		both("delayGrowth", func(r *twoway.Rate) string {
			if r.DelayGrowthMs == nil {
				return p.say("notKnown")
			}
			return p.unit(p.figure(math.Round(*r.DelayGrowthMs), 0, nearest), "ms") // Less says nothing.
		}),
	}, "what", "toReflector", "fromReflector")
}
