// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route/openapi"
	"github.com/invopop/jsonschema"
	"gopkg.in/yaml.v3"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

const (
	schemaRefs   = "#/components/schemas/"
	apiTokenAuth = "ApiToken"
	jsonContent  = "application/json"
)

// describe adds to the hand-written source what the Go code knows about each
// operation: the token scope it needs, and the schemas of its bodies.
func describe(source []byte, routes []route.Policy, bodies map[string]api.OperationBodies) ([]byte, error) {
	var doc map[string]map[string]any
	if err := yaml.Unmarshal(source, &doc); err != nil {
		return nil, fmt.Errorf("parsing source: %w", err)
	}
	operations := doc["operations"]
	schemas := map[string]any{}
	undescribed := maps.Clone(bodies)
	for _, policy := range routes {
		if policy.Hidden {
			continue
		}
		for _, method := range policy.Methods {
			key := method + " " + policy.Path
			operation, _ := operations[key].(map[string]any)
			if operation == nil {
				operation = map[string]any{}
				operations[key] = operation
			}
			describeAccess(operation, policy, method)
			body, ok := bodies[key]
			if !ok {
				continue
			}
			delete(undescribed, key)
			if err := describeBodies(operation, body, schemas); err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	if len(undescribed) > 0 {
		return nil, fmt.Errorf("bodies are given for routes the registry does not serve: %s",
			strings.Join(slices.Sorted(maps.Keys(undescribed)), ", "))
	}
	if err := describeMeasurements(schemas); err != nil {
		return nil, err
	}
	components, ok := doc["preamble"]["components"].(map[string]any)
	if !ok {
		return nil, errors.New("the source preamble has no components")
	}
	components["schemas"] = schemas
	return yaml.Marshal(doc)
}

// describeMeasurements says what the data of a result can be, which its Go type
// leaves open: what one test measured or, from a step that ran at several frame
// sizes, a row for each.
func describeMeasurements(schemas map[string]any) error {
	var measured []any
	for _, result := range dataplane.Results() {
		schema, err := schemaOf(result, false, schemas)
		if err != nil {
			return err
		}
		measured = append(measured, schema)
	}
	rows, err := schemaOf([]api.FrameSizeResult{}, false, schemas)
	if err != nil {
		return err
	}
	for of, data := range map[string][]any{
		reflect.TypeFor[api.FrameSizeResult]().Name():    measured,
		reflect.TypeFor[api.TestResultResponse]().Name(): append(slices.Clone(measured), rows),
	} {
		schema, _ := schemas[of].(map[string]any)
		properties, _ := schema["properties"].(map[string]any)
		if _, ok := properties["data"]; !ok {
			return fmt.Errorf("%s has no data to describe", of)
		}
		properties["data"] = map[string]any{"anyOf": data}
	}
	return nil
}

// describeAccess says what an API token needs for one operation. The registrar
// documents the browser's half: the session and its CSRF token.
func describeAccess(operation map[string]any, policy route.Policy, method string) {
	var access string
	switch scope := api.TokenScope(policy.Scope, method); {
	case policy.Scope == api.ScopePublic:
		access = "Needs no sign-in."
	case scope == string(apitoken.Read):
		access = "API tokens: scope `read` or `run`."
	case scope == string(apitoken.Run):
		access = "API tokens: scope `run`."
	default:
		access = "API tokens are refused."
	}
	if text, _ := operation["description"].(string); text != "" {
		access = strings.TrimSpace(text) + "\n\n" + access
	}
	operation["description"] = access

	if api.TokenScope(policy.Scope, method) == "" || policy.Scope == api.ScopePublic {
		return
	}
	session := map[string]any{openapi.BearerAuth: []any{}}
	if policy.CSRF && method != http.MethodGet {
		session[openapi.CSRFToken] = []any{}
	}
	operation["security"] = []any{session, map[string]any{apiTokenAuth: []any{}}}
}

func describeBodies(operation map[string]any, body api.OperationBodies, schemas map[string]any) error {
	if body.Request != nil {
		// What a client may leave out is not told by the Go type: a field without
		// omitempty is one the daemon always writes, not one it asks for.
		schema, err := schemaOf(body.Request, true, schemas)
		if err != nil {
			return err
		}
		operation["requestBody"] = map[string]any{"required": true, "content": jsonOf(schema)}
	}
	success := map[string]any{"description": http.StatusText(body.Status)}
	if body.File != "" {
		success["content"] = map[string]any{body.File: map[string]any{}}
	}
	if body.Answer != nil {
		schema, err := schemaOf(body.Answer, false, schemas)
		if err != nil {
			return err
		}
		success["content"] = jsonOf(schema)
	}
	operation["responses"] = map[string]any{strconv.Itoa(body.Status): success}
	return nil
}

func jsonOf(schema any) map[string]any {
	return map[string]any{jsonContent: map[string]any{"schema": schema}}
}

// schemaOf is the schema of a Go value. The named types it uses are added to
// schemas and referred to. The types within a request are named apart: the same
// settings come back in a result, where none of them is left out.
func schemaOf(value any, request bool, schemas map[string]any) (any, error) {
	root := reflect.TypeOf(value)
	reflector := &jsonschema.Reflector{Anonymous: true, RequiredFromJSONSchemaTags: request, Mapper: rawValue}
	if request {
		reflector.Namer = func(t reflect.Type) string {
			if t == root || t.Name() == "" {
				return t.Name()
			}
			return t.Name() + "Input"
		}
	}
	encoded, err := json.Marshal(reflector.ReflectFromType(root))
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err = json.Unmarshal(
		[]byte(strings.ReplaceAll(string(encoded), `"#/$defs/`, `"`+schemaRefs)),
		&schema,
	); err != nil {
		return nil, err
	}
	definitions, _ := schema["$defs"].(map[string]any)
	delete(schema, "$defs")
	delete(schema, "$schema")
	for name, definition := range definitions {
		if known, ok := schemas[name]; ok && !reflect.DeepEqual(known, definition) {
			return nil, fmt.Errorf("two different types are called %s", name)
		}
		schemas[name] = definition
	}
	return schema, nil
}

// rawValue describes the values the daemon passes on as raw JSON: the result in a
// stored run, which is what /api/v1/test/result answers, and the plan of a
// campaign, which is the steps its request named.
func rawValue(t reflect.Type) *jsonschema.Schema {
	switch t {
	case reflect.TypeFor[json.RawMessage]():
		return &jsonschema.Schema{Ref: schemaRefs + reflect.TypeFor[api.TestResultResponse]().Name()}
	case reflect.TypeFor[campaign.Plan]():
		step := schemaRefs + reflect.TypeFor[api.TestStepRequest]().Name() + "Input"
		return &jsonschema.Schema{Type: "array", Items: &jsonschema.Schema{Ref: step}}
	default:
		return nil
	}
}
