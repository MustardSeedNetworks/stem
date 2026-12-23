// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
)

func TestEveryTokenOperationIsDescribed(t *testing.T) {
	bodies := api.Bodies()
	for operation := range tokenRoutesAllowed() {
		if body, ok := bodies[operation]; !ok || body.Status == 0 {
			t.Errorf("%s is open to API tokens and its answer is not in Bodies()", operation)
		}
	}
}

// published is docs/openapi.yaml, which clients are written against.
type published struct {
	compiler *jsonschema.Compiler
	untried  map[string]api.OperationBodies
}

const publishedURL = "https://stem.test/openapi.json"

func openPublished(t *testing.T) *published {
	t.Helper()
	source, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var document any
	if err = yaml.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	closeAnswers(document)
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := jsonschema.UnmarshalJSON(strings.NewReader(string(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err = compiler.AddResource(publishedURL, parsed); err != nil {
		t.Fatal(err)
	}
	return &published{compiler: compiler, untried: maps.Clone(api.Bodies())}
}

// closeAnswers makes every object of the document refuse fields it does not name.
// The published one lets clients expect more of an answer; here a field that is
// sent and not described has to fail.
func closeAnswers(node any) {
	switch node := node.(type) {
	case map[string]any:
		if _, object := node["properties"].(map[string]any); object {
			if _, says := node["additionalProperties"]; !says {
				node["additionalProperties"] = false
			}
		}
		for _, child := range node {
			closeAnswers(child)
		}
	case []any:
		for _, child := range node {
			closeAnswers(child)
		}
	}
}

// refused holds that an operation refuses body with status, as it is described.
func (p *published) refused(t *testing.T, s *api.Server, token, operation, id, body string, status int) {
	t.Helper()
	method, path, _ := strings.Cut(operation, " ")
	w := withToken(t, s, token, method, strings.ReplaceAll(path, "{id}", id), body)
	if w.Code != status {
		t.Errorf("%s: status %d, want %d: %s", operation, w.Code, status, w.Body)
		return
	}
	p.check(
		t,
		fmt.Sprintf("%s: the refusal %d", operation, status),
		w.Body.String(),
		"paths",
		path,
		strings.ToLower(method),
		"responses",
		strconv.Itoa(status),
		"content",
		"application/json",
		"schema",
	)
}

// check holds one JSON body against the schema at the end of path.
func (p *published) check(t *testing.T, what, body string, path ...string) {
	t.Helper()
	escape := strings.NewReplacer("~", "~0", "/", "~1", "{", "%7B", "}", "%7D")
	pointer := make([]string, len(path))
	for i, part := range path {
		pointer[i] = escape.Replace(part)
	}
	schema, err := p.compiler.Compile(publishedURL + "#/" + strings.Join(pointer, "/"))
	if err != nil {
		t.Fatalf("%s: the published schema: %v", what, err)
	}
	value, err := jsonschema.UnmarshalJSON(strings.NewReader(body))
	if err != nil {
		t.Fatalf("%s: not JSON: %v\n%s", what, err, body)
	}
	if err = schema.Validate(value); err != nil {
		t.Errorf("%s does not match docs/openapi.yaml: %v\n%s", what, err, body)
	}
}

// call sends one operation with an API token and checks its body and its answer.
func (p *published) call(t *testing.T, s *api.Server, token, operation, id, body string) string {
	t.Helper()
	method, path, _ := strings.Cut(operation, " ")
	at := []string{"paths", path, strings.ToLower(method)}
	content := []string{"content", "application/json", "schema"}
	if body != "" {
		p.check(t, operation+": the request", body, append(append(at[:3:3], "requestBody"), content...)...)
	}
	target := strings.ReplaceAll(path, "{id}", id)
	if operation == "GET /api/v1/runs" {
		target += "?results=true"
	}
	w := withToken(t, s, token, method, target, body)
	if want := api.Bodies()[operation].Status; w.Code != want {
		t.Fatalf("%s: status %d, want %d: %s", operation, w.Code, want, w.Body)
	}
	delete(p.untried, operation)
	if w.Code == http.StatusNoContent {
		if w.Body.Len() != 0 {
			t.Errorf("%s: 204 with a body: %s", operation, w.Body)
		}
		return ""
	}
	if file := api.Bodies()[operation].File; file != "" {
		if got := w.Header().Get("Content-Type"); got != file {
			t.Errorf("%s: Content-Type %q, want %q", operation, got, file)
		}
		return ""
	}
	p.check(t, operation, w.Body.String(),
		append(append(at[:3:3], "responses", strconv.Itoa(w.Code)), content...)...)
	return w.Body.String()
}

// describeCampaigns saves devices and tests them as a script does.
func describeCampaigns(t *testing.T, doc *published) {
	t.Helper()
	b := newCampaignBench(t)
	token, _ := newToken(t, b.s, apitoken.Run)
	var saved device.Device
	answer := doc.call(t, b.s, token, "POST /api/v1/devices", "", `{"name":"Lab","address":"192.0.2.9","port":3842}`)
	if err := json.Unmarshal([]byte(answer), &saved); err != nil {
		t.Fatal(err)
	}
	doc.call(t, b.s, token, "PUT /api/v1/devices/{id}", saved.ID, `{"name":"Shed","address":"192.0.2.9","port":3842}`)
	doc.call(t, b.s, token, "GET /api/v1/devices", "", "")
	doc.call(t, b.s, token, "POST /api/v1/devices/{id}/probe", saved.ID, fmt.Sprintf(`{"interface":%q}`, b.iface))

	start := func() string {
		var c campaign.Campaign
		if err := json.Unmarshal([]byte(doc.call(
			t, b.s, token, "POST /api/v1/campaigns", "", b.body(t, b.ids[:2], throughputRun))), &c); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	ended := start()
	b.ended(t, ended)
	doc.call(t, b.s, token, "GET /api/v1/campaigns", "", "")
	doc.call(t, b.s, token, "GET /api/v1/campaigns/{id}", ended, "")
	doc.call(t, b.s, token, "POST /api/v1/campaigns/{id}/report", ended, plainReport)
	b.hold("192.0.2.1")
	doc.call(t, b.s, token, "POST /api/v1/campaigns/{id}/cancel", start(), "")
	doc.call(t, b.s, token, "DELETE /api/v1/devices/{id}", saved.ID, "")
}

// TestAnswersMatchThePublishedDescription uses the API as a script does and
// holds every answer against docs/openapi.yaml.
func TestAnswersMatchThePublishedDescription(t *testing.T) {
	doc := openPublished(t)
	s, jwt, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return &planExecutor{}, nil })
	token, _ := newToken(t, s, apitoken.Run)

	// Before anything has run, too: what is empty is described as well.
	results := []string{"GET /api/v1/stats", "GET /api/v1/test/result", "GET /api/v1/runs"}
	for _, operation := range results {
		doc.call(t, s, token, operation, "", "")
	}

	start := `{"interface":"` + iface + `","peer":"192.0.2.9","tests":[` +
		`{"testType":"rfc2544_throughput","config":{"rfc2544":{"frameSizes":[64,1518],"duration":1}}},` +
		`{"testType":"rfc2544_latency"}]}`
	var started api.TestStartResponse
	answer := doc.call(t, s, token, "POST /api/v1/test/start", "", start)
	if err := json.Unmarshal([]byte(answer), &started); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, s, jwt, "error") // the second test fails on purpose
	for _, operation := range results {
		doc.call(t, s, token, operation, "", "")
	}
	describeCampaigns(t, doc)
	for operation := range doc.untried {
		if strings.HasPrefix(operation, http.MethodGet) {
			doc.call(t, s, token, operation, started.SuiteID, "")
		}
	}

	running, _, _ := tokenRun(t, time.Hour, true)
	stopper, _ := newToken(t, running, apitoken.Run)
	doc.call(t, running, stopper, "POST /api/v1/test/stop", "", "")

	// A report needs a run that measured something.
	measuring, admin, measured := reportServer(t, throughput)
	reader, _ := newToken(t, measuring, apitoken.Read)
	run := runOnce(t, measuring, admin, measured, "rfc2544_throughput")
	doc.call(t, measuring, reader, "POST /api/v1/runs/{id}/report", run, plainReport)

	for operation := range doc.untried {
		t.Errorf("%s is described and was not tried", operation)
	}
}
