// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"cmp"
	"slices"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// outcome is how a measurement stands against a limit. A larger one is worse,
// and the worst of several is theirs.
type outcome int

const (
	met outcome = iota
	// unsure is a limit met at less than the load it was set for, or missed by
	// no more than this computer could have caused.
	unsure
	notJudged
	failed
)

func (t *texts) outcome(o outcome) string {
	switch o {
	case met:
		return t.say("result.pass")
	case unsure:
		return t.say("result.inconclusive")
	case failed:
		return t.say("result.fail")
	case notJudged:
	}
	return t.say("result.notJudged")
}

// outcomeOf is the outcome of a limit the test marked passed or not. short is a
// test that got less than its load, explained a miss this computer could have
// caused.
func (p *page) outcomeOf(passed, short, explained bool) outcome {
	switch {
	case !p.judged:
		return notJudged
	case passed && short, !passed && explained:
		return unsure
	case passed:
		return met
	default:
		return failed
	}
}

// marked is how the test marked a limit.
func marked(m modtypes.Mark) outcome {
	switch {
	case m.State == modtypes.Met:
		return met
	case m.State == modtypes.NotMet:
		return failed
	case m.Reason == modtypes.SentTooLittle, m.Reason == modtypes.ComputerBehind:
		return unsure
	default:
		return notJudged
	}
}

func (p *page) row(o outcome, cells ...string) report.Row {
	p.worst = max(p.worst, o)
	return report.Row{Cells: append(cells, p.outcome(o)), Failed: o == failed}
}

// limit is one criterion of a service and how the measurements stand to it.
type limit struct {
	name     string // of its texts
	unit     string
	allowed  float64
	decimals int
	atLeast  bool // a minimum, not a maximum

	worst   float64
	at      string
	result  outcome
	present bool
}

// add takes a measurement of the limit, made at the load or frame size at.
func (l *limit) add(value float64, at string, result outcome) {
	worse := value > l.worst
	if l.atLeast {
		worse = value < l.worst
	}
	// The figure shown is the worst one with the worst result, so that a failure
	// is never shown beside a figure that met the limit.
	if !l.present || result > l.result || result == l.result && worse {
		l.worst, l.at, l.result, l.present = value, at, result, true
	}
}

// addMeasured takes a measurement, or that there is none of it.
func (l *limit) addMeasured(measured bool, value float64, at string, result outcome) {
	if measured {
		l.add(value, at, result)
		return
	}
	l.result = max(l.result, result)
}

// miss is a limit that was not met, for the reason of a failed verdict.
type miss struct {
	text string
	at   string
}

// limits draws the criteria against the worst measurement of each.
func (p *page) limits(all ...*limit) {
	var rows []report.Row
	for _, l := range all {
		allowed, worst := p.unit(p.figure(l.allowed, l.decimals, nearest), l.unit), p.say("notMeasured")
		if l.present {
			round := up
			if l.atLeast {
				round = down
			}
			worst = p.unit(p.apart(l.worst, l.allowed, l.decimals, round), l.unit)
		} else {
			l.result = notJudged
		}
		if l.result == met && len(p.gaps) > 0 {
			l.result = unsure // it was not checked at every frame size
		}
		rows = append(rows, p.row(l.result, p.say("limit."+l.name), allowed, worst))
		if l.result == failed {
			p.misses = append(p.misses, miss{at: l.at, text: p.say("miss."+l.name, "worst", worst, "allowed", allowed)})
		}
	}
	p.table(p.say("table.limits"), rows, "limit", "allowed", "worst", "result")
}

// missed says which limits were missed, by how much and where.
func (p *page) missed() string {
	var places []string
	texts := map[string][]string{}
	for _, m := range p.misses {
		if !slices.Contains(places, m.at) {
			places = append(places, m.at)
		}
		texts[m.at] = append(texts[m.at], m.text)
	}
	var sentences []string
	for _, place := range places {
		text := p.list(texts[place])
		if place != "" {
			text = p.say(cmp.Or(p.placed, "miss.at"), "what", text, "where", place)
		}
		sentences = append(sentences, sentence(text))
	}
	return strings.Join(sentences, " ")
}
