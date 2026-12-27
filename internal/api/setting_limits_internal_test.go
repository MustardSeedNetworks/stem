// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// ruledElsewhere is for numbers with rules of their own, in frame_size.go, marks.go and
// test_settings.go.
func ruledElsewhere(name string) bool {
	return slices.Contains([]string{"frameSize", "vlanId", "vlanPriority", "cbs", "ebs"}, name)
}

// linkDecides is for the defaults that the link has a say in too.
func linkDecides(name string) bool {
	return slices.Contains([]string{"cir", "targetRateMbps", "upMbps", "downMbps"}, name)
}

func jsonName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	return name
}

func numbersOf(block reflect.Type) []string {
	var names []string
	for _, field := range reflect.VisibleFields(block) {
		kind := field.Type
		if kind.Kind() == reflect.Pointer && jsonName(field) != "dscp" {
			kind = kind.Elem()
		}
		if kind.ConvertibleTo(reflect.TypeFor[float64]()) {
			names = append(names, jsonName(field))
		}
	}
	return names
}

func TestEveryNumberOfEveryBlockHasARange(t *testing.T) {
	limits := modtypes.SettingLimits()
	blocks := reflect.TypeFor[TestConfig]()
	if len(limits) != blocks.NumField() {
		t.Errorf("%d blocks have ranges, want %d", len(limits), blocks.NumField())
	}
	for field := range blocks.Fields() {
		block := jsonName(field)
		numbers := numbersOf(field.Type.Elem())
		for _, name := range numbers {
			limit, limited := limits[block][name]
			if limited == ruledElsewhere(name) {
				t.Errorf("%s.%s: has a range = %t", block, name, limited)
			}
			if limited && (limit.Default == nil) != linkDecides(name) {
				t.Errorf("%s.%s: default = %v", block, name, limit.Default)
			}
		}
		for name := range limits[block] {
			if !slices.Contains(numbers, name) {
				t.Errorf("%s.%s has a range and is no setting", block, name)
			}
		}
	}
}

func requestWith(testType, config string) string {
	return fmt.Sprintf(`{"tests":[{"testType":%q,"config":%s}]}`, testType, config)
}

func text(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) }

// everySetting calls check for each number that each test uses.
func everySetting(t *testing.T, check func(t *testing.T, testType, block, name string, limit modtypes.SettingLimit)) {
	t.Helper()
	for _, testType := range slices.Sorted(maps.Keys(modtypes.TestSettings())) {
		block := settingsBlock(testType)
		limits := modtypes.SettingLimits()[block]
		if limits == nil {
			t.Errorf("%s has no block", testType)
		}
		for _, name := range slices.Sorted(maps.Keys(limits)) {
			if modtypes.UsesSetting(testType, name) {
				t.Run(testType+"/"+name, func(t *testing.T) { check(t, testType, block, name, limits[name]) })
			}
		}
	}
}

// insideAndOutside is numbers that limit allows, and ones that it does not.
func insideAndOutside(limit modtypes.SettingLimit) ([]float64, []float64) {
	allowed, refused := []float64{limit.Min, limit.Max}, []float64{-1, limit.Max * 1.001, limit.Max + 1}
	if limit.Whole {
		refused = append(refused, limit.Min+0.5)
	}
	switch {
	case limit.Min == 0:
	case limit.Zero:
		allowed, refused = append(allowed, 0), append(refused, limit.Min/2)
	default:
		refused = append(refused, limit.Min/2, 0)
	}
	return allowed, refused
}

func TestEverySettingIsHeldToItsRange(t *testing.T) {
	everySetting(t, func(t *testing.T, testType, block, name string, limit modtypes.SettingLimit) {
		answer := func(value float64) string {
			w := httptest.NewRecorder()
			body := requestWith(testType, fmt.Sprintf(`{%q:{%q:%s}}`, block, name, text(value)))
			var request TestStartRequest
			decodeTests(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), &request)
			return w.Body.String()
		}
		allowed, refused := insideAndOutside(limit)
		for _, value := range allowed {
			if got := answer(value); got != "" {
				t.Errorf("%g is refused: %s", value, got)
			}
		}
		for _, value := range refused {
			got := answer(value)
			for _, want := range []string{`"field":"` + name + `"`, text(limit.Min), text(limit.Max), limit.Unit} {
				if !strings.Contains(got, want) {
					t.Errorf("%g is answered with %q, which lacks %q", value, got, want)
				}
			}
		}
	})
}

// modulesGet is what the modules get to run body with.
func modulesGet(t *testing.T, body string) []*modtypes.TestConfig {
	t.Helper()
	completed, err := completeTests([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var request TestStartRequest
	if err = json.Unmarshal(completed, &request); err != nil {
		t.Fatal(err)
	}
	configs, err := ModuleConfigsForTest(request.Tests[0])
	if err != nil {
		t.Fatal(err)
	}
	return configs
}

// leftOut is a request for testType with nothing said about name, in every way to do that.
func settingLeftOut(testType, block, name string) map[string]string {
	return map[string]string{
		"an empty block": requestWith(testType, fmt.Sprintf(`{%q:{}}`, block)),
		"a null":         requestWith(testType, fmt.Sprintf(`{%q:{%q:null}}`, block, name)),
		"no block":       requestWith(testType, `{}`),
		"a null block":   requestWith(testType, fmt.Sprintf(`{%q:null}`, block)),
		"no config":      fmt.Sprintf(`{"tests":[{"testType":%q}]}`, testType),
		"a null config":  requestWith(testType, `null`),
	}
}

// The same test must give the same result from the API as from the page, whose forms
// send every setting.
func TestASettingLeftOutIsItsDefault(t *testing.T) {
	everySetting(t, func(t *testing.T, testType, block, name string, limit modtypes.SettingLimit) {
		if limit.Default == nil {
			return // TestARunKeepsTheRateThatItsLinkGaveIt
		}
		written := modulesGet(t, requestWith(testType, fmt.Sprintf(`{%q:{%q:%s}}`, block, name, *limit.Default)))
		for from, body := range settingLeftOut(testType, block, name) {
			if got := modulesGet(t, body); !reflect.DeepEqual(got, written) {
				t.Errorf("%s runs with %+v, want %+v", from, got[0], written[0])
			}
		}
		other := limit.Max
		if testType == "rfc2889_broadcast" || name == "minRTTMs" {
			other = limit.Min + 1 // One has to fit its session, the other the highest RTT.
		}
		if text(other) == limit.Default.String() {
			other = limit.Min
		}
		changed := modulesGet(t, requestWith(testType, fmt.Sprintf(`{%q:{%q:%s}}`, block, name, text(other))))
		if reflect.DeepEqual(changed, written) {
			t.Errorf("%s does not reach the module", name)
		}
	})
}

// Go's decoder takes a name in another case, and the last of two of the same name. Either
// could carry a number past its range.
func TestANameThatIsNotExactlyOneSettingIsRefused(t *testing.T) {
	for field, body := range map[string]string{
		"speed":      requestWith("rfc2544_throughput", `{"rfc2544":{"speed":1}}`),
		"rfc9999":    requestWith("rfc2544_throughput", `{"rfc9999":{}}`),
		"Resolution": requestWith("rfc2544_throughput", `{"rfc2544":{"Resolution":0}}`),
		"RFC2544":    requestWith("rfc2544_throughput", `{"RFC2544":{"resolution":0}}`),
		"Config":     `{"tests":[{"testType":"rfc2544_throughput","Config":{"rfc2544":{"resolution":0}}}]}`,
		"TestType":   `{"tests":[{"TestType":"rfc2544_throughput"}]}`,
		"resolution": requestWith("rfc2544_throughput", `{"rfc2544":{"resolution":0,"resolution":0.1}}`),
		"rfc2544":    requestWith("rfc2544_throughput", `{"rfc2544":{"warmup":1},"rfc2544":{}}`),
		"testType":   `{"tests":[{"testType":"rfc2544_latency","testType":"rfc2544_throughput"}]}`,
		"tests":      `{"tests":[],"tests":[{"testType":"rfc2544_throughput"}]}`,
		"Tests":      `{"Tests":[{"testType":"rfc2544_throughput"}]}`,
	} {
		w := httptest.NewRecorder()
		var request TestStartRequest
		if decodeTests(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), &request) ||
			!strings.Contains(w.Body.String(), `"field":"`+field+`"`) {
			t.Errorf("%s is answered with %q", body, w.Body)
		}
	}
}

// A rate that nobody chose depends on the link, and the run's record has to say which it was.
func TestARunKeepsTheRateThatItsLinkGaveIt(t *testing.T) {
	s, iface := linkTestServer(t)
	const sizes = `{"y1564":{"frameSizes":[1518,128]}}`
	for _, tc := range []struct {
		testType, config string
		mbps, want       float64
	}{
		{"y1564_config", `{}`, 1000, 100},
		{"y1564_config", `{}`, 10, 9.86},  // 1518 of 1538 bytes
		{"y1564_config", sizes, 10, 8.64}, // 128 of 148 bytes: one rate for both sizes
		{"mef", sizes, 10, 8.64},
		{"y1564_perf", `{"y1564":{"cir":5}}`, 10, 5},
		{"pathcheck_throughput", `{}`, 1000, 100},
		{"pathcheck_throughput", `{}`, 10, 9.49}, // 1460 of 1538 bytes
		{"pathcheck_throughput", `{"pathCheck":{"targetRateMbps":0}}`, 10, 0},
	} {
		completed, err := completeTests([]byte(requestWith(tc.testType, tc.config)))
		if err != nil {
			t.Fatal(err)
		}
		var request TestStartRequest
		if err = json.Unmarshal(completed, &request); err != nil {
			t.Fatal(err)
		}
		plan, err := planRun(request)
		if err != nil {
			t.Fatal(err)
		}
		s.UseLineRateForTest(uint64(tc.mbps * 1e6))
		request.Interface = iface
		if _, _, err = s.checkRun(request, plan.Steps); err != nil {
			t.Fatalf("%s %s: %v", tc.testType, tc.config, err)
		}
		if err = checkLoads(plan.Steps, iface, linkspeed.Speed{Mbps: tc.mbps}); err != nil {
			t.Errorf("%s %s with its rate: %v", tc.testType, tc.config, err)
		}
		var got float64
		if config := plan.Steps[0].Config; config.Y1564 != nil {
			got = config.Y1564.CIR
		} else {
			got = *config.PathCheck.TargetRateMbps
		}
		if got != tc.want {
			t.Errorf("%s %s on %g Mbps records %g Mbps, want %g", tc.testType, tc.config, tc.mbps, got, tc.want)
		}
		if again, _ := json.Marshal(request); strings.Contains(string(again), "9.86") {
			t.Error("the request itself was changed")
		}
	}
}

// The most streams a session allows follows from the most a test can ask for.
func TestTheStreamLimitsAgree(t *testing.T) {
	limits := modtypes.SettingLimits()
	if limits["rfc6349"]["streams"].Max != maxStreams || limits["pathCheck"]["parallelStreams"].Max != maxStreams {
		t.Errorf("the streams' ranges do not end at %d", maxStreams)
	}
}
