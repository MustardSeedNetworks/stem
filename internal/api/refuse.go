// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

// The names of the values that most texts have.
const (
	valueInterface = "interface"
	valueLimit     = "limit"
)

// refuse is a refusal that a person can meet. It carries its text in English and the code
// from which the page words it in its own language.
func refuse(code apierr.Code, why i18n.Refusal, values apierr.Values) *apierr.Error {
	return refuseFor(code, why.With(values))
}

// finding is one thing at fault behind a refusal, worded as a refusal is. Its text goes
// to the caller and not into the log.
func finding(why i18n.Refusal, values apierr.Values) apierr.Detail {
	return apierr.Detail{
		Reason: failed(why.With(values)).Message,
		Text:   &apierr.Text{Code: string(why), Values: values},
	}
}

// refuseFor refuses for a failure.
func refuseFor(code apierr.Code, why i18n.Failure) *apierr.Error {
	text := failed(why)
	return apierr.New(code, text.Message, text.Hint).WithText(string(why.Code), why.Values)
}
