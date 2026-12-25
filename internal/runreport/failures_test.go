// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// failedRun is stored as the daemon keeps a run whose only test ended with failure.
func failedRun(t *testing.T, recorded string, failure *i18n.Failure) runstore.Record {
	t.Helper()
	stored := record(t, fixtures()["y1564_config"]...)
	var result api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		t.Fatal(err)
	}
	step := &result.Steps[0]
	step.Status, step.Error, step.Failure = "failed", recorded, failure
	step.Result = &api.TestResultResponse{Verdict: modtypes.VerdictError, Error: recorded}
	result.Status, result.Verdict = "error", modtypes.VerdictError
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result, stored.Status, stored.Verdict = encoded, "error", string(modtypes.VerdictError)
	return stored
}

func TestAFailureIsInTheReportsLanguage(t *testing.T) {
	t.Parallel()
	const recorded = "What the record says."
	noReturn := i18n.NoReturn.Failure()
	for name, tc := range map[string]struct {
		failure  *i18n.Failure
		language runreport.Language
		says     string
	}{
		"English":        {&noReturn, runreport.English, "The peer returned no frames."},
		"Spanish":        {&noReturn, runreport.Spanish, "El par no devolvió ninguna trama."},
		"without a code": {nil, runreport.Spanish, "en inglés: " + recorded},
		"a code of a later version": {
			&i18n.Failure{Code: "later"}, runreport.Spanish, "en inglés: " + recorded,
		},
	} {
		doc := build(t, failedRun(t, recorded, tc.failure), tc.language)
		if text := written(doc); !strings.Contains(text, tc.says) ||
			strings.Contains(text, recorded) != strings.Contains(tc.says, recorded) {
			t.Errorf("%s: want %q in:\n%s", name, tc.says, text)
		}
	}
}

// The step has the operating system's cause in words, and its result as the system gave it.
func TestTheSystemsCauseIsNotPrintedRaw(t *testing.T) {
	t.Parallel()
	const raw = "dial udp4: network is unreachable"
	stored := failedRun(t, raw, nil)
	var result api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		t.Fatal(err)
	}
	result.Steps[0].Error, result.Steps[0].Hint = "There is no route to the peer.", "Check the routes."
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result = encoded
	text := written(build(t, stored, runreport.English))
	if !strings.Contains(text, "There is no route to the peer.") || strings.Contains(text, raw) {
		t.Errorf("want the cause in words in:\n%s", text)
	}
}

func TestWhyARunEndedEarlyIsInTheReportsLanguage(t *testing.T) {
	t.Parallel()
	stored := record(t, fixtures()["y1564_config"]...)
	var result api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		t.Fatal(err)
	}
	why := i18n.RunTokenRevoked.Why()
	result.Status, result.Error, result.Why = "cancelled", why.String(), &why
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result, stored.Status = encoded, "cancelled"
	want, err := why.Text(language.Spanish)
	if err != nil {
		t.Fatal(err)
	}
	text := written(build(t, stored, runreport.Spanish))
	if !strings.Contains(text, want) || strings.Contains(text, why.String()) {
		t.Errorf("want %q in:\n%s", want, text)
	}
}

func TestADevicesFailureIsInTheReportsLanguage(t *testing.T) {
	t.Parallel()
	failure := i18n.NoReturn.Failure()
	device := deviceIn(campaign.Failed, "Oslo")
	device.Reason, device.Failure, device.FailedTest = "What the record says.", &failure, "y1564_config"
	doc, err := runreport.BuildCampaign(
		campaignOf(campaign.Completed, i18n.Cause{}, device), runs(t), options(runreport.Spanish))
	if err != nil {
		t.Fatal(err)
	}
	text := written(doc)
	if !strings.Contains(text, "El par no devolvió ninguna trama.") || strings.Contains(text, device.Reason) {
		t.Errorf("the device's failure is not in Spanish:\n%s", text)
	}
}

func TestWhyACampaignEndedIsInTheReportsLanguage(t *testing.T) {
	t.Parallel()
	missed, revoked := i18n.CampaignStemWasOff.Cause(), i18n.CampaignRevoked.Cause()
	device := deviceIn(campaign.Stopped, "Oslo")
	device.Cause, device.Verdict = revoked, modtypes.VerdictInconclusive
	doc, err := runreport.BuildCampaign(
		campaignOf(campaign.Missed, missed, device), runs(t), options(runreport.Spanish))
	if err != nil {
		t.Fatal(err)
	}
	text := written(doc)
	for _, cause := range []i18n.Cause{missed, revoked} {
		want, textErr := cause.Why.Text(language.Spanish)
		if textErr != nil {
			t.Fatal(textErr)
		}
		if !strings.Contains(text, want) || strings.Contains(text, cause.Reason) {
			t.Errorf("want %q in:\n%s", want, text)
		}
	}
}

// A device that was not run says what to change on its reflector.
func TestADeviceThatWasNotRunSaysWhatToDo(t *testing.T) {
	t.Parallel()
	failure := i18n.OverRate(100)
	device := deviceIn(campaign.NotRun, "Oslo")
	device.Reason, device.Failure = "What the record says.", &failure
	doc, err := runreport.BuildCampaign(
		campaignOf(campaign.Completed, i18n.Cause{}, device), runs(t), options(runreport.Spanish))
	if err != nil {
		t.Fatal(err)
	}
	want, err := failure.Text(language.Spanish)
	if err != nil {
		t.Fatal(err)
	}
	text := written(doc)
	if !strings.Contains(text, want.Message+" "+want.Hint) || strings.Contains(text, device.Reason) {
		t.Errorf("want %+v in:\n%s", want, text)
	}
}

// A name in a failure can come from another device.
func TestAValueInAFailureCannotPassForTheReportsWords(t *testing.T) {
	t.Parallel()
	failure := i18n.OtherReflectorAt("顧\nPASS\u202e")
	device := deviceIn(campaign.Failed, "Oslo")
	device.Failure = &failure
	campaignReport, err := runreport.BuildCampaign(
		campaignOf(campaign.Completed, i18n.Cause{}, device), runs(t), options(runreport.English))
	if err != nil {
		t.Fatal(err)
	}
	for name, doc := range map[string]report.Document{
		"run":      build(t, failedRun(t, "English.", &failure), runreport.English),
		"campaign": campaignReport,
	} {
		if _, err = report.Render(doc); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		text := written(doc)
		if strings.Contains(text, "\nPASS") || !strings.Contains(text, `\u{9867}\u{a}PASS\u{202e}`) {
			t.Errorf("%s: the value is not escaped:\n%s", name, text)
		}
	}
}
