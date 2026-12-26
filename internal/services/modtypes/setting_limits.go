// SPDX-License-Identifier: BUSL-1.1

package modtypes

import (
	_ "embed" // The table is a file so that the web UI can read it too.
	"encoding/json"
	"fmt"
	"math"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

//go:embed setting_limits.json
var settingLimitsJSON []byte

// SettingLimit is the range of one number in a test's config.
type SettingLimit struct {
	// Default is what a setting that is left out stands for, as the form shows it. It is
	// absent where the link decides too: such a test sends no more than the link carries.
	Default *json.Number `json:"default"`

	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Whole bool    `json:"whole"`
	Unit  string  `json:"unit"`
	// Zero is set where 0, although below Min, turns the setting off.
	Zero bool `json:"zero"`
}

// SettingLimits is the range and the default of every number in a test's config, by its block and
// its name there. The API and the web UI's forms allow exactly these. The frame
// sizes and marks have rules of their own.
func SettingLimits() map[string]map[string]SettingLimit {
	var limits map[string]map[string]SettingLimit
	if err := json.Unmarshal(settingLimitsJSON, &limits); err != nil {
		panic(fmt.Sprintf("setting_limits.json, built into this program, cannot be read: %v", err))
	}
	return limits
}

// Allows reports whether value is in the range.
func (l SettingLimit) Allows(value float64) bool {
	return value == 0 && l.Zero ||
		value >= l.Min && value <= l.Max && (!l.Whole || value == math.Trunc(value))
}

// Failure is a value of setting that the limit does not allow.
func (l SettingLimit) Failure(setting string) i18n.Failure {
	return i18n.OutsideLimit(setting, l.Whole, l.Min, l.Max, l.Unit)
}
