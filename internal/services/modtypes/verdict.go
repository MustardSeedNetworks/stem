// SPDX-License-Identifier: BUSL-1.1

package modtypes

import (
	"slices"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

// Verdict is what a finished test concluded. The zero value is not a verdict:
// a result that carries it is reported as an error, never as a pass.
type Verdict string

// The verdicts, as they appear on the wire.
const (
	// VerdictPass is a measurement that met its acceptance criteria.
	VerdictPass Verdict = "pass"
	// VerdictFail is a measurement that missed its acceptance criteria.
	VerdictFail Verdict = "fail"
	// VerdictInconclusive is a run that judged nothing: a measurement with no
	// acceptance criteria, or a run stopped before it finished.
	VerdictInconclusive Verdict = "inconclusive"
	// VerdictError is a run that did not measure.
	VerdictError Verdict = "error"
	// VerdictNotJudged stands for the verdict that an earlier version gave a stored run
	// or a test in it. No test ends with it.
	VerdictNotJudged Verdict = "notJudged"
)

// Judgement is a verdict and, unless it is a pass, the reason for it.
type Judgement struct {
	Verdict Verdict
	Reason  i18n.Why
}

// Judged is a measurement that can say whether it passed. Executors hand every
// dataplane result on as a Judged, so a result type without a judgement does
// not compile.
type Judged interface {
	Judge() Judgement
}

// Pass judges a measurement that met its acceptance criteria.
func Pass() Judgement { return Judgement{Verdict: VerdictPass} }

// Fail judges a measurement that missed its acceptance criteria.
func Fail(reason i18n.Why) Judgement { return Judgement{Verdict: VerdictFail, Reason: reason} }

// Inconclusive judges a measurement nothing can be concluded from.
func Inconclusive(reason i18n.Why) Judgement {
	return Judgement{Verdict: VerdictInconclusive, Reason: reason}
}

// NotMeasured judges a run that produced no measurement.
func NotMeasured(reason i18n.Why) Judgement {
	return Judgement{Verdict: VerdictError, Reason: reason}
}

// Criteria are the limits a measurement was judged against, by name. The name
// carries the unit and whether the limit is a maximum or a minimum.
type Criteria map[string]float64

// NewResult is the result of a test that ran to its end, with the verdict its
// own measurement gives. criteria is nil for a test that has none.
func NewResult(testType, module string, criteria Criteria, data Judged) *Result {
	judgement := data.Judge()
	result := &Result{TestType: testType, ModuleName: module, Criteria: criteria, Data: data}
	result.judged(judgement)
	return result
}

// judged gives the result a verdict, with its reason unless it is a pass.
func (r *Result) judged(as Judgement) {
	r.Verdict, r.Reason, r.Why = as.Verdict, "", nil
	if as.Verdict != VerdictPass {
		r.Reason, r.Why = as.Reason.String(), &as.Reason
	}
}

// NewErrorResult is the result of a test that could not run.
func NewErrorResult(testType, module string, err error) *Result {
	return &Result{
		TestType:   testType,
		ModuleName: module,
		Verdict:    VerdictError,
		Reason:     err.Error(),
	}
}

// OverallVerdict is the verdict of a run made of several: the worst of them,
// so it is a pass only when every part passed. No parts, or a part with no
// verdict, is not a pass.
func OverallVerdict(parts ...Verdict) Verdict {
	switch {
	case len(parts) == 0:
		return VerdictInconclusive
	case slices.ContainsFunc(parts, func(v Verdict) bool { return !v.known() || v == VerdictError }):
		return VerdictError
	case slices.Contains(parts, VerdictFail):
		return VerdictFail
	case slices.Contains(parts, VerdictInconclusive):
		return VerdictInconclusive
	default:
		return VerdictPass
	}
}

func (v Verdict) known() bool {
	switch v {
	case VerdictPass, VerdictFail, VerdictInconclusive, VerdictError:
		return true
	case VerdictNotJudged:
	}
	return false
}
