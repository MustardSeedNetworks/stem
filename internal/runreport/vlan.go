// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"strconv"

	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

func (t *texts) tag(tag modtypes.Tag) string {
	name := "vlan.tag"
	if tag.Service {
		name = "vlan.serviceTag"
	}
	return t.say(name, "id", strconv.Itoa(int(tag.ID)), "priority", strconv.Itoa(int(tag.Priority)))
}

// vlan draws what became of the VLAN tag. It is a limit of the whole test, so it
// takes no part in the verdict of one of its phases.
func (p *page) vlan(tag modtypes.TagResult) {
	back := p.tag(tag.Sent)
	switch {
	case tag.Compared == 0:
		back = p.say("notMeasured")
	case tag.Changed > 0 && tag.CameBack == nil:
		back = p.say("vlan.none")
	case tag.Changed > 0:
		back = p.tag(*tag.CameBack)
		if tag.CameBackInner != nil {
			back = p.say("vlan.two", "outer", back, "inner", p.tag(*tag.CameBackInner))
		}
	}
	changed := p.say("vlan.changed", "changed", p.figure(float64(tag.Changed), 0, nearest),
		"compared", p.figure(float64(tag.Compared), 0, nearest))
	result := marked(tag.Limit)
	p.table(p.say("table.vlan"), []report.Row{{
		Cells:  []string{p.tag(tag.Sent), back, changed, p.outcome(result)},
		Failed: result == failed,
	}}, "tagSent", "tagBack", "tagChanged", "result")
	if tag.Limit.Reason == modtypes.FarEndUnknown {
		p.note(p.say("vlan.farEndUnknown"))
	}
	if result == failed {
		p.misses = append(p.misses, miss{text: p.say("miss.vlan", "changed", changed, "back", back)})
	}
}
