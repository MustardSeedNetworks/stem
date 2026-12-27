// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"strconv"

	"github.com/invopop/jsonschema"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// The generated JSON Schemas (docs/schemas/api, and the TypeScript the UI
// reads through ui/src/types/generated) come from reflection over these
// structs, which loses two things Go cannot express in a field's type: a
// string that is really a closed set of constants, and a pointer that the
// encoder writes as JSON null. Both are narrowed here, from the constants
// themselves, so adding a status constant cannot leave a TypeScript union
// silently short.

// nullable widens a property to accept the JSON null a nil pointer encodes to.
func nullable(schema *jsonschema.Schema, property, jsonType string) {
	prop, ok := schema.Properties.Get(property)
	if !ok {
		return
	}
	prop.Type = ""
	prop.OneOf = []*jsonschema.Schema{{Type: jsonType}, {Type: "null"}}
}

// oneOfConstants restricts a property to the given values.
func oneOfConstants(schema *jsonschema.Schema, property string, values ...string) {
	prop, ok := schema.Properties.Get(property)
	if !ok {
		return
	}
	prop.Enum = make([]any, 0, len(values))
	for _, value := range values {
		prop.Enum = append(prop.Enum, value)
	}
}

// JSONSchemaExtend narrows the reflected schema for Stats.
func (Stats) JSONSchemaExtend(schema *jsonschema.Schema) {
	oneOfConstants(schema, "testStatus",
		statusIdle, statusStarting, statusRunning, statusCompleted,
		statusError, statusStopped, statusCancelled,
	)
	nullable(schema, "currentTest", "string")
	nullable(schema, "estimatedRemainingSeconds", "integer")
}

// JSONSchemaExtend narrows the reflected schema for RunPlanStep.
func (RunPlanStep) JSONSchemaExtend(schema *jsonschema.Schema) {
	oneOfConstants(schema, "status",
		stepPending, stepRunning, stepPassed, stepFailed, stepInconclusive, stepNotJudged, stepSkipped, statusCancelled,
	)
}

// withLimits gives the settings of a block their ranges, and says what one that is left
// out stands for. A setting that 0 turns off
// starts at 0, which leaves out the gap between 0 and its smallest value.
func withLimits(schema *jsonschema.Schema, block string) {
	number := func(value float64) json.Number {
		return json.Number(strconv.FormatFloat(value, 'f', -1, 64))
	}
	for name, limit := range modtypes.SettingLimits()[block] {
		if limit.Zero {
			limit.Min = 0
		}
		if prop, ok := schema.Properties.Get(name); ok {
			prop.Minimum, prop.Maximum = number(limit.Min), number(limit.Max)
			if limit.Default != nil {
				prop.Default = *limit.Default
			}
		}
	}
}

// JSONSchemaExtend adds the ranges of the settings.
func (RFC2544TestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "rfc2544") }

// JSONSchemaExtend adds the ranges of the settings.
func (RFC2889TestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "rfc2889") }

// JSONSchemaExtend adds the ranges of the settings.
func (RFC6349TestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "rfc6349") }

// JSONSchemaExtend adds the ranges of the settings.
func (TwoWayTestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "twoWay") }

// JSONSchemaExtend adds the ranges of the settings.
func (PathCheckTestConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	withLimits(schema, "pathCheck")
}

// JSONSchemaExtend adds the ranges of the settings.
func (Y1564TestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "y1564") }

// JSONSchemaExtend adds the ranges of the settings.
func (ProbeTestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "probe") }

// JSONSchemaExtend adds the ranges of the settings.
func (TSNTestConfig) JSONSchemaExtend(schema *jsonschema.Schema) { withLimits(schema, "tsn") }

// JSONSchemaExtend adds the ranges of the settings.
func (TrafficGenTestConfig) JSONSchemaExtend(schema *jsonschema.Schema) {
	withLimits(schema, "trafficGen")
}

// JSONSchemaExtend narrows the reflected schema for LicenseStatus.
func (LicenseStatus) JSONSchemaExtend(schema *jsonschema.Schema) {
	reasons := license.Reasons()
	names := make([]string, len(reasons))
	for i, reason := range reasons {
		names[i] = string(reason)
	}
	oneOfConstants(schema, "reason", names...)
	// The page has a name for each feature.
	if features, ok := schema.Properties.Get("features"); ok {
		for _, feature := range license.ProFeatures() {
			features.Items.Enum = append(features.Items.Enum, feature)
		}
	}
}
