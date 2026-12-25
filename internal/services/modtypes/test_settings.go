// SPDX-License-Identifier: BUSL-1.1

package modtypes

import (
	_ "embed" // The table is a file so that the web UI can read it too.
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed test_settings.json
var testSettingsJSON []byte

// TestSettings is every test type with the settings it uses, by their names in
// the run plan's config. The forms of the web UI show exactly these.
func TestSettings() map[string][]string {
	var settings map[string][]string
	if err := json.Unmarshal(testSettingsJSON, &settings); err != nil {
		panic(fmt.Sprintf("test_settings.json, built into this program, cannot be read: %v", err))
	}
	return settings
}

// UsesSetting reports whether testType uses the setting.
func UsesSetting(testType, setting string) bool {
	return slices.Contains(TestSettings()[testType], setting)
}
