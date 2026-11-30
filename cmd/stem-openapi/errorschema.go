// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"encoding/json"
	"fmt"

	"github.com/MustardSeedNetworks/foundation/pkg/apierr"
	"github.com/invopop/jsonschema"
)

// errorSchema renders apierr.Body — the fleet error shape (ADR-0006) every
// handler failure and every Registrar refusal produces — as an OpenAPI schema object,
// reflected from the Go type so the document cannot describe fields the daemon
// does not send.
func errorSchema() (map[string]any, error) {
	reflector := &jsonschema.Reflector{
		ExpandedStruct:            true,
		DoNotReference:            true,
		AllowAdditionalProperties: true,
	}
	schema := reflector.Reflect(&apierr.Body{})

	// Round-trip through JSON so the result is plain maps: OpenAPI 3.0 shares
	// JSON Schema's object vocabulary, and yaml.Marshal needs a value it can
	// walk rather than the reflector's ordered-map types.
	data, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("marshalling the error schema: %w", err)
	}
	var out map[string]any
	if unmarshalErr := json.Unmarshal(data, &out); unmarshalErr != nil {
		return nil, fmt.Errorf("unmarshalling the error schema: %w", unmarshalErr)
	}
	// $schema and $id describe the JSON Schema document, not the type; an
	// OpenAPI components entry carries neither.
	delete(out, "$schema")
	delete(out, "$id")
	return out, nil
}
