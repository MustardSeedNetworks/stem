// SPDX-License-Identifier: BUSL-1.1

package i18n

// Cause is why something did not pass, did not start or ended early: a sentence in
// English and, where Stem has one, the code to word it in another language.
type Cause struct {
	Reason string `json:"reason,omitempty"`
	// Failure is the reason by its code when something failed, and Why when a test gave
	// it or somebody ended the run.
	Failure *Failure `json:"failure,omitempty"`
	Why     *Why     `json:"why,omitempty"`
}

// Cause is the reason that p names, as a cause.
func (p PlainReason) Cause() Cause {
	why := p.Why()
	return Cause{Reason: why.String(), Why: &why}
}
