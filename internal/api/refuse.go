// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// refuse is a refusal that a person can meet. It carries its text in English and the code
// from which the page words it in its own language.
func refuse(code apierr.Code, why i18n.Refusal, values apierr.Values) *apierr.Error {
	text, err := why.Text(values)
	if err != nil {
		logging.Error("a refusal has no text", "code", string(why), "error", err)
	}
	return apierr.New(code, text.Message, text.Hint).WithText(string(why), values)
}
