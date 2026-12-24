// SPDX-License-Identifier: BUSL-1.1

package modtypes

import (
	"cmp"
	"fmt"
	"slices"
)

// MaxDSCP is the highest DSCP value.
const MaxDSCP = 63

// DSCP is the class that a test's IP headers ask for. The zero value is no choice: the
// frames carry 0, and nothing is compared.
type DSCP struct {
	Chosen bool
	Value  uint8
	// KeptByFarEnd says that the far end is known to send the value back as it came.
	KeptByFarEnd bool
}

// DSCPCount is how many frames came back with a value.
type DSCPCount struct {
	Value  uint8  `json:"value"`
	Frames uint64 `json:"frames"`
}

// MarksSeen is what the frames that came back show of the marks they were sent with.
type MarksSeen struct {
	Tags TagsSeen
	// DSCP has each value that came back, those that were sent among them.
	DSCP []DSCPCount
}

// DSCPResult is what became of the DSCP value on a test's frames. A frame whose value
// changed counts as received.
type DSCPResult struct {
	Sent     uint8  `json:"sent"`
	Compared uint64 `json:"compared"`
	Changed  uint64 `json:"changed"`
	// CameBack has the other values that came back, the most frequent one first.
	CameBack []DSCPCount `json:"cameBack,omitempty"`
	Limit    Mark        `json:"limit"`
}

// TakeMark leaves the value unjudged, if there is one.
func (d *DSCPResult) TakeMark(reason MarkReason) {
	if d != nil {
		d.Limit = Unjudged(reason)
	}
}

// WithMarks adds what became of the marks that cfg asked for. It never improves a verdict.
func (r *Result) WithMarks(cfg *TestConfig, seen MarksSeen) *Result {
	return r.withTag(cfg.VLAN, seen.Tags).withDSCP(cfg.DSCP, seen.DSCP)
}

func (r *Result) withDSCP(dscp DSCP, seen []DSCPCount) *Result {
	if !dscp.Chosen {
		return r
	}
	result := DSCPResult{Sent: dscp.Value}
	for _, count := range seen {
		result.Compared += count.Frames
		if count.Value != dscp.Value {
			result.Changed += count.Frames
			result.CameBack = append(result.CameBack, count)
		}
	}
	sortByFrames(result.CameBack)
	result.Limit = changeMark(result.Compared, result.Changed, dscp.KeptByFarEnd)
	r.DSCP = &result
	r.lowerVerdict(result.Limit, result.change())
	return r
}

// changeMark is how a mark that should come back as it was sent did.
func changeMark(compared, changed uint64, keptByFarEnd bool) Mark {
	switch {
	case compared == 0:
		return Unjudged(Unmeasured)
	case changed == 0:
		return Mark{State: Met}
	case keptByFarEnd:
		return Mark{State: NotMet}
	default:
		return Unjudged(FarEndUnknown)
	}
}

// lowerVerdict takes a pass away for a limit that was not kept or not judged.
func (r *Result) lowerVerdict(limit Mark, reason string) {
	switch limit.State {
	case NotMet:
		if r.Verdict != VerdictError && r.Verdict != VerdictFail {
			r.Verdict, r.Reason = VerdictFail, reason
		}
	case NotJudged:
		if r.Verdict == VerdictPass {
			r.Verdict, r.Reason = VerdictInconclusive, reason
		}
	case Met:
	}
}

// CombineDSCP is what became of the value over several measurements of one test, nil
// without any. The worst of them decides.
func CombineDSCP(results ...*DSCPResult) *DSCPResult {
	var all *DSCPResult
	for _, result := range results {
		if result == nil {
			continue
		}
		if all == nil {
			all = &DSCPResult{Sent: result.Sent}
		}
		all.Compared += result.Compared
		all.Changed += result.Changed
		for _, count := range result.CameBack {
			at := slices.IndexFunc(all.CameBack, func(c DSCPCount) bool { return c.Value == count.Value })
			if at < 0 {
				all.CameBack = append(all.CameBack, count)
				continue
			}
			all.CameBack[at].Frames += count.Frames
		}
		all.Limit = worseMark(all.Limit, result.Limit)
	}
	if all != nil {
		sortByFrames(all.CameBack)
	}
	return all
}

func worseMark(a, b Mark) Mark {
	order := []MarkState{Met, NotJudged, NotMet}
	if slices.Index(order, b.State) > slices.Index(order, a.State) {
		return b
	}
	return a
}

func sortByFrames(counts []DSCPCount) {
	slices.SortFunc(counts, func(a, b DSCPCount) int {
		return cmp.Or(cmp.Compare(b.Frames, a.Frames), cmp.Compare(a.Value, b.Value))
	})
}

// change says what happened to the value, in words an operator can read.
func (d *DSCPResult) change() string {
	switch {
	case d.Compared == 0:
		return "no frame came back whose DSCP value could be compared"
	case len(d.CameBack) == 0:
		return ""
	case len(d.CameBack) == 1:
		return fmt.Sprintf("%d of %d frames sent with DSCP %d came back with %d",
			d.Changed, d.Compared, d.Sent, d.CameBack[0].Value)
	default:
		return fmt.Sprintf("%d of %d frames sent with DSCP %d came back with another value, most often %d",
			d.Changed, d.Compared, d.Sent, d.CameBack[0].Value)
	}
}
