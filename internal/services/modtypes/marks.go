// SPDX-License-Identifier: BUSL-1.1

package modtypes

// A test decides once how a measurement stands to each of its limits. The verdict is
// worked out from these marks, and the page, the reports and the exports show them.
// None of them compares a figure with a limit again.

// MarkState is how a measurement stands to one limit.
type MarkState string

// The states of a mark.
const (
	Met       MarkState = "met"
	NotMet    MarkState = "notMet"
	NotJudged MarkState = "notJudged"
)

// MarkReason is why a limit was not judged.
type MarkReason string

// The reasons.
const (
	// SentTooLittle is a limit that was kept at less than the rate to test at.
	SentTooLittle MarkReason = "sentTooLittle"
	// ComputerBehind is a miss that a computer at one end, and not the path, could have
	// caused.
	ComputerBehind MarkReason = "computerBehind"
	// Unmeasured is a limit on something that was not, or not fully, measured.
	Unmeasured MarkReason = "notMeasured"
	// LinkSlower is a measurement of a link that became slower meanwhile.
	LinkSlower MarkReason = "linkSlower"
	// EndedInError is a measurement of a test that ended in an error.
	EndedInError MarkReason = "endedInError"
	// FarEndUnknown is a change that the far end, and not the path, could have made.
	FarEndUnknown MarkReason = "farEndUnknown"
)

// Mark is one decision. The zero value is none, which passes nothing.
type Mark struct {
	State  MarkState  `json:"state"`
	Reason MarkReason `json:"reason,omitempty"`
}

// Unjudged is a mark on a limit that was not judged.
func Unjudged(reason MarkReason) Mark { return Mark{State: NotJudged, Reason: reason} }

// Marked is a result with limits.
type Marked interface {
	LimitMarks() []*Mark
}

// TakeMarks leaves no limit of data judged, if it has any.
func TakeMarks(data any, reason MarkReason) {
	if marked, ok := data.(Marked); ok {
		for _, mark := range marked.LimitMarks() {
			*mark = Unjudged(reason)
		}
	}
}
