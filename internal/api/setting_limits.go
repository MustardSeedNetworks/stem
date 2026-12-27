// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/services/certify"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// decodeTests is decodeJSONStrict for a request that carries tests. It checks the
// numbers of their settings and fills in those left out before Go's types take them:
// there, a setting that was left out and a 0 that was sent look the same.
func decodeTests(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodySize+1))
	limit := int64(maxRequestBodySize)
	if err == nil && int64(len(body)) <= limit {
		body, err = completeTests(body)
		limit = max(limit, int64(len(body))) // What is filled in does not count.
	}
	if err != nil {
		writeError(w, r, err)
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return decodeJSONStrict(w, r, dst, limit)
}

// object is a JSON object whose members nobody has looked at yet.
type object = map[string]json.RawMessage

func parse[T any](data []byte) (T, bool) {
	var parsed T
	return parsed, json.Unmarshal(data, &parsed) == nil
}

// completeTests is body with every setting that its tests use, or an error for a
// number outside its range. What is not a request at all comes back as it is, for the
// decoder that follows to refuse.
func completeTests(body []byte) ([]byte, error) {
	if err := checkNamedOnce(body); err != nil {
		return nil, err
	}
	request, ok := parse[object](body)
	if !ok {
		return body, nil
	}
	if err := checkSpelling(request, "tests"); err != nil {
		return nil, err
	}
	tests, ok := parse[[]object](request["tests"])
	if !ok {
		return body, nil
	}
	for _, test := range tests {
		if err := completeTest(test); err != nil {
			return nil, err
		}
	}
	completed, err := json.Marshal(tests)
	if err != nil {
		return nil, fmt.Errorf("complete the tests: %w", err)
	}
	request["tests"] = completed
	return json.Marshal(request)
}

func completeTest(test object) error {
	if err := checkSpelling(test, "testType", "config"); err != nil {
		return err
	}
	testType, ok := parse[string](test["testType"])
	if !ok {
		return nil
	}
	config, ok := parse[map[string]object]([]byte(cmp.Or(string(test["config"]), "null")))
	if !ok {
		return nil
	}
	if err := checkLimits(config); err != nil {
		return err
	}
	block := settingsBlock(testType)
	if block == "" {
		return nil
	}
	if config == nil {
		config = make(map[string]object)
	}
	config[block] = withDefaults(testType, block, config[block])
	completed, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("complete the settings of %s: %w", testType, err)
	}
	test["config"] = completed
	return nil
}

// checkNamedOnce refuses a body that names a member twice. Go's decoder would take the
// last one without a word.
func checkNamedOnce(body []byte) error {
	_, err := jsontext.NewDecoder(bytes.NewReader(body)).ReadValue()
	syntax, ok := errors.AsType[*jsontext.SyntacticError](err)
	if !ok || !errors.Is(err, jsontext.ErrDuplicateName) {
		return nil
	}
	name := syntax.JSONPointer.LastToken()
	return apierr.Invalid(name, "The request names "+name+" twice in one place.", "Send it once.")
}

// checkSpelling refuses a member that is one of names but for its case. Go's decoder
// would take it for that one, past the checks here.
func checkSpelling[V any](members map[string]V, names ...string) error {
	for _, member := range slices.Sorted(maps.Keys(members)) {
		for _, name := range names {
			if member != name && strings.EqualFold(member, name) {
				return apierr.Invalid(member,
					"The request has a field this endpoint does not accept: "+member+".",
					"Write it as "+name+".")
			}
		}
	}
	return nil
}

func checkLimits(config map[string]object) error {
	limits := modtypes.SettingLimits()
	if err := checkSpelling(config, slices.Collect(maps.Keys(limits))...); err != nil {
		return err
	}
	for _, block := range slices.Sorted(maps.Keys(config)) {
		if err := checkSpelling(config[block], slices.Collect(maps.Keys(limits[block]))...); err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(config[block])) {
			var value *float64 // nil for a null, which is a setting left out
			limit, limited := limits[block][name]
			if limited && json.Unmarshal(config[block][name], &value) == nil && value != nil && !limit.Allows(*value) {
				return outsideLimit(name, limit)
			}
		}
	}
	return nil
}

func withDefaults(testType, block string, settings object) object {
	if settings == nil {
		settings = make(object)
	}
	for name, limit := range modtypes.SettingLimits()[block] {
		given := settings[name] != nil && string(settings[name]) != "null"
		if !given && limit.Default != nil && modtypes.UsesSetting(testType, name) {
			settings[name] = json.RawMessage(*limit.Default)
		}
	}
	return settings
}

// settingsBlock is the block of TestConfig that testType reads, or empty.
func settingsBlock(testType string) string {
	switch {
	case IsRFC2544Test(testType):
		return "rfc2544"
	case isRFC2889Test(testType):
		return "rfc2889"
	case testType == certify.TestTCPThroughput:
		return "rfc6349"
	case testType == certify.TestTwoWay:
		return "twoWay"
	case isPathCheckTest(testType):
		return "pathCheck"
	case IsServiceActivationTest(testType):
		return "y1564"
	case isProbeTest(testType):
		return "probe"
	case isTSNTest(testType):
		return "tsn"
	case isTrafficGenTest(testType):
		return "trafficGen"
	default:
		return ""
	}
}

func outsideLimit(name string, limit modtypes.SettingLimit) error {
	why := limit.Failure(name)
	text := failed(why)
	return apierr.Wrap(&failureError{failure: why, cause: "a setting is outside its range"},
		apierr.InvalidInput, text.Message, text.Hint).WithField(name)
}
