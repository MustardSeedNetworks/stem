// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// dscpValuesNamed is how many of the values that came back the report names: a table cell
// with every one of them cannot be read.
const dscpValuesNamed = 5

// dscp draws what became of the DSCP value: like the VLAN tag, a limit of the whole test.
func (p *page) dscp(value modtypes.DSCPResult) {
	sent := strconv.Itoa(int(value.Sent))
	back := make([]string, 0, len(value.CameBack))
	for _, count := range value.CameBack[:min(len(value.CameBack), dscpValuesNamed)] {
		back = append(back, p.say("dscp.back", "value", strconv.Itoa(int(count.Value)),
			"frames", p.figure(float64(count.Frames), 0, nearest)))
	}
	cameBack := strings.Join(back, ", ")
	if more := len(value.CameBack) - dscpValuesNamed; more > 0 {
		cameBack = p.say("dscp.more", "values", cameBack, "count", strconv.Itoa(more))
	}
	switch {
	case value.Compared == 0:
		cameBack = p.say("notMeasured")
	case value.Changed == 0:
		cameBack = sent
	}
	changed := p.say("vlan.changed", "changed", p.figure(float64(value.Changed), 0, nearest),
		"compared", p.figure(float64(value.Compared), 0, nearest))
	result := marked(value.Limit)
	p.table(p.say("table.dscp"), []report.Row{{
		Cells:  []string{sent, cameBack, changed, p.outcome(result)},
		Failed: result == failed,
	}}, "dscpSent", "dscpBack", "tagChanged", "result")
	if value.Changed > 0 {
		p.note(p.say("dscp.direction"))
	}
	if value.Limit.Reason == modtypes.FarEndUnknown {
		p.note(p.say("dscp.farEndUnknown"))
	}
	if result == failed {
		p.misses = append(p.misses, miss{text: p.say("miss.dscp", "changed", changed, "sent", sent, "back", cameBack)})
	}
}
