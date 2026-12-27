// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runreport"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/services"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	dp "github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

func options(language runreport.Language) runreport.Options {
	return runreport.Options{
		Language:    language,
		Fingerprint: "AA:BB:CC",
		Job: runreport.Job{
			Customer:   "Example Clinic",
			Site:       "Riverside",
			Circuit:    "EX-10452",
			Technician: "A. Example",
		},
	}
}

func build(t *testing.T, stored runstore.Record, language runreport.Language) report.Document {
	t.Helper()
	doc, err := runreport.Build(stored, options(language))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// written is a report as text: everything it says, in the order it says it.
func written(doc report.Document) string {
	var b strings.Builder
	say := func(parts ...string) {
		b.WriteString(strings.TrimRight(strings.Join(parts, " | "), " |#") + "\n")
	}
	verdict := func(v *report.Verdict) {
		if v != nil {
			say("["+[]string{"inconclusive", "pass", "fail"}[v.Outcome]+"] "+v.Label, v.Reason)
		}
	}
	say("# " + doc.Title)
	verdict(doc.Verdict)
	for _, section := range doc.Sections {
		say("\n## " + section.Heading)
		verdict(section.Verdict)
		for _, field := range section.Fields {
			say(field.Label + ": " + field.Value)
		}
		for _, table := range section.Tables {
			say("\n### " + table.Title)
			say(table.Columns...)
			for _, row := range table.Rows {
				say(row.Cells...)
			}
		}
		for _, paragraph := range section.Paragraphs {
			say("\n" + paragraph)
		}
	}
	say("\n"+doc.Footer, doc.PageLabel(1, 2))
	return b.String()
}

// checkGolden compares a report with the one kept for it. Run with
// STEM_UPDATE_GOLDEN=1 to rewrite those, then read the change.
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".txt")
	if os.Getenv("STEM_UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the report changed; got:\n%s", got)
	}
}

func TestGoldenReports(t *testing.T) {
	t.Parallel()
	for name, tests := range fixtures() {
		stored := record(t, tests...) // Once: it judges the measurements, which both languages share.
		for _, language := range []runreport.Language{runreport.English, runreport.Spanish} {
			t.Run(name+"_"+string(language), func(t *testing.T) {
				t.Parallel()
				doc := build(t, stored, language)
				if _, err := report.Render(doc); err != nil {
					t.Errorf("the report cannot be printed: %v", err)
				}
				checkGolden(t, name+"."+string(language), written(doc))
			})
		}
	}
}

// Every test Stem runs can be reported, with its method text, in both
// languages: a missing text fails the report.
func TestEveryTestTypeHasAGoldenReport(t *testing.T) {
	t.Parallel()
	var covered []string
	for _, tests := range fixtures() {
		for _, test := range tests {
			covered = append(covered, test.testType)
		}
	}
	for _, module := range services.GetAllModules() {
		for _, testType := range module.TestTypes() {
			if testType != "reflect" && !slices.Contains(covered, testType) {
				t.Errorf("%s has no golden report", testType)
			}
		}
	}
}

// stored returns the run of one Y.1564 configuration test.
func y1564Run(t *testing.T, result *dp.Y1564ConfigResult) runstore.Record {
	t.Helper()
	return record(t, measured{
		testType: "y1564_config", config: y1564(0), criteria: y1564Criteria(), sizes: []sized{size(1518, result)},
	})
}

func TestReportIsNeverStrongerThanItsRecord(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*dp.Y1564ConfigResult)
		label  string
		want   []string // in the report
		absent []string // from the report
	}{
		{"a miss this computer could have caused", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FLRPct, r.Steps[3].HostExplains = 0.5, true
			r.Steps[3].Limits.Loss = modtypes.Unjudged(modtypes.ComputerBehind)
		}, "INCONCLUSIVE", []string{"0.5000 % | Inconclusive"}, []string{"| Fail"}},
		{"a load that was not reached", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].OfferedRateMbps, r.Steps[3].GeneratorLimited = 90, true
			r.Steps[3].Limits = allLimits(sentTooLittle())
		}, "INCONCLUSIVE", []string{"1518 bytes, 100 % of CIR | 100.00 | 90.00", "but was not tested at its target"}, nil},
		{"a load that was reached the second time", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FirstAttempt = &dp.FirstAttempt{OfferedRateMbps: 98.6}
		}, "PASS", []string{"1518 bytes, 100 % of CIR: this computer sent only 98.60 Mbit/s of 100.00 Mbit/s at first."}, nil},
		{"a check above the CIR that was repeated", func(r *dp.Y1564ConfigResult) {
			r.Excess = &dp.Y1564RateCheck{
				TargetRateMbps: 150, OfferedRateMbps: 150, ReceivedRateMbps: 150, LowestPassingMbps: 99.99,
				HighestPassingMbps: 150, FramesTx: 10, FramesRx: 10, Rate: modtypes.Mark{State: modtypes.Met},
				FirstAttempt: &dp.FirstAttempt{OfferedRateMbps: 147},
			}
		}, "PASS", []string{"this computer sent only 147.00 Mbit/s of 150.00 Mbit/s at first."}, nil},
		{"a delay that was not taken", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FramesUntimed, r.Steps[3].FramesTimed = 1, 494070
			r.Steps[3].Limits.Delay = modtypes.Unjudged(modtypes.Unmeasured)
			r.Steps[3].Limits.DelayVariation = modtypes.Unjudged(modtypes.Unmeasured)
		}, "ERROR", []string{"Not judged"}, []string{"| Pass"}},
		{"a loss too small for the usual decimals", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FLRPct = 0.0000021
		}, "PASS", []string{"0.0001 %"}, nil},
		{"a loss just within its limit", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FLRPct = 0.009998
		}, "PASS", []string{"0.0100 % | 0.009998 % | Pass"}, nil},
		{"a rate just short of what was sent", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].ReceivedRateMbps = 99.99997
		}, "PASS", []string{"100.00 | 100.00 | 99.99 |"}, nil},
		{"a loss just above its limit", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FLRPct, r.Steps[3].Limits.Loss = 0.010004, missed()
		}, "FAIL", []string{"0.0100 % | 0.0101 % | Fail"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := y1564Config()
			tt.change(result)
			doc := build(t, y1564Run(t, result), runreport.English)
			text := written(doc)
			if doc.Verdict.Label != tt.label || (doc.Verdict.Outcome == report.Pass) != (tt.label == "PASS") {
				t.Errorf("verdict = %+v, want %s", doc.Verdict, tt.label)
			}
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("the report does not say %q:\n%s", want, text)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(text, absent) {
					t.Errorf("the report says %q:\n%s", absent, text)
				}
			}
		})
	}
}

// A run that was cut short is not a pass, whatever it had measured by then.
func TestStoppedRunIsNotAPass(t *testing.T) {
	t.Parallel()
	for status, label := range map[string]string{"stopped": "STOPPED", "cancelled": "CANCELLED"} {
		stored := y1564Run(t, y1564Config())
		stored.Status = status
		stored.Result = json.RawMessage(strings.Replace(string(stored.Result), `{"status"`,
			`{"error":"the operator ended the run","status"`, 1))
		doc := build(t, stored, runreport.English)
		if doc.Verdict.Outcome == report.Pass || doc.Verdict.Label != label ||
			doc.Verdict.Reason != "The operator ended the run." {
			t.Errorf("a %s run reads %+v", status, doc.Verdict)
		}
	}
}

// An EIR that was set and not tested must not read as one that was.
func TestReportSpeaksOnlyOfAMeasuredEIR(t *testing.T) {
	t.Parallel()
	text := written(build(t, record(t, fixtures()["y1564_config"]...), runreport.English))
	if !strings.Contains(text, "EIR: Not tested in this run") || strings.Contains(text, "20.00") {
		t.Errorf("the report speaks of an EIR nothing measured:\n%s", text)
	}
}

func TestBuildRefusesARecordItCannotRead(t *testing.T) {
	t.Parallel()
	edit := func(old, replacement string) runstore.Record {
		stored := y1564Run(t, y1564Config())
		changed := strings.Replace(string(stored.Result), old, replacement, 1)
		if changed == string(stored.Result) {
			t.Fatalf("the record has no %s", old)
		}
		stored.Result = json.RawMessage(changed)
		return stored
	}
	inconsistent := y1564Run(t, y1564Missing())
	inconsistent.Verdict = string(modtypes.VerdictPass)
	reflector := y1564Run(t, y1564Config())
	reflector.Result = json.RawMessage(`{"status":"completed","testType":"reflect"}`)

	contradictory := edit(`"loss":{"state":"met"}`, `"loss":{"state":"notMet"}`)
	probe := fixtures()["udp_probe"][0]
	unmeasured := record(t, probe)
	var result api.TestResultResponse
	if err := json.Unmarshal(unmeasured.Result, &result); err != nil {
		t.Fatal(err)
	}
	result.Verdict, result.Steps[0].Status = modtypes.VerdictPass, "passed"
	result.Steps[0].Result.Verdict, result.Steps[0].Result.Data = modtypes.VerdictPass, nil
	unmeasured.Verdict = string(modtypes.VerdictPass)
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	unmeasured.Result = encoded
	throughput := fixtures()["rfc2544_throughput"][0]
	throughput.config = rfc2544(64, 512, 1518)
	throughput.sizes = []sized{throughput.sizes[1], throughput.sizes[1]}
	throughput.sizes[0].FrameSize = 64
	sizeLeftOut := record(t, throughput)
	service := fixtures()["y1564"][0]
	service.sizes = []sized{phaseSize(1518, y1564Phases(passes, notRun))}
	halfRun := record(t, service)
	otherNames := record(t, service)
	otherNames.Result = json.RawMessage(strings.Replace(string(otherNames.Result), `"config":{"serviceId"`,
		`"Config":{"serviceId"`, 1))
	noHalves := record(t, service)
	noHalves.Result = json.RawMessage(regexp.MustCompile(`"data":\{"config":.*?\]\}\}`).
		ReplaceAllString(string(noHalves.Result), `"data":{}`))
	judgedBefore := y1564Run(t, y1564Config())
	judgedBefore.LimitMarks = false
	oversized := y1564Run(t, y1564Config())
	oversized.Result = append(oversized.Result, bytes.Repeat([]byte(" "), 1<<20)...)

	tests := []struct {
		name   string
		stored runstore.Record
		want   error
	}{
		{"a verdict of an earlier version", judgedBefore, runreport.ErrOtherVersion},
		{"a figure is missing", edit(`"flrPct":0,`, ``), runreport.ErrOtherVersion},
		{"a figure without a value", edit(`"flrPct":0,`, `"flrPct":null,`), runreport.ErrOtherVersion},
		{"the parts of a service under other names", otherNames, runreport.ErrOtherVersion},
		{"a service with neither of its parts", noHalves, runreport.ErrOtherVersion},
		{
			"a figure this version does not write",
			edit(`"flrPct":0,`, `"flrPct":0,"Jitter":1,`),
			runreport.ErrOtherVersion,
		},
		{
			"a test this version does not run",
			edit(`"testType":"y1564_config"`, `"testType":"rfc6349_throughput"`),
			runreport.ErrOtherVersion,
		},
		{"a pass its tests do not bear out", inconsistent, runreport.ErrInconsistent},
		{
			"a pass with no result for one of its sizes",
			edit(`"frameSizes":[1518]`, `"frameSizes":[512,1518]`),
			runreport.ErrInconsistent,
		},
		{
			"a pass of a step that is not recorded as passed",
			edit(`"status":"passed"`, `"status":"running"`),
			runreport.ErrInconsistent,
		},
		{"a throughput pass with no result for one of its sizes", sizeLeftOut, runreport.ErrInconsistent},
		{"a pass that measured nothing", unmeasured, runreport.ErrInconsistent},
		{"a pass of a service whose performance test did not run", halfRun, runreport.ErrInconsistent},
		{"a pass of a service with a limit it missed", contradictory, runreport.ErrInconsistent},
		{"a reflector's run", reflector, runreport.ErrNotReportable},
		{"more results than a report can hold", oversized, runreport.ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, buildErr := runreport.Build(tt.stored, options(runreport.English)); !errors.Is(buildErr, tt.want) {
				t.Errorf("err = %v, want %v", buildErr, tt.want)
			}
		})
	}
}

// Only a run whose every test that measured something came after a proof knows which
// reflector was there.
func TestReportSaysHowSureItIsOfTheReflector(t *testing.T) {
	t.Parallel()
	broadcast, probe := fixtures()["rfc2889_broadcast"][0], fixtures()["udp_probe"][0]
	tcp, twoWay := fixtures()["rfc6349_throughput"][0], fixtures()["two_way_throughput"][0]
	failed := record(t, broadcast)
	failed.Verdict = string(modtypes.VerdictError)
	noData := regexp.MustCompile(`"data":\{.*?\}`).ReplaceAllString(string(failed.Result), `"data":null`)
	failed.Result = json.RawMessage(strings.NewReplacer(
		`"verdict":"pass"`, `"verdict":"error"`, `"status":"passed"`, `"status":"failed"`).Replace(noData))
	// As a build from before the proof stored it: the certificate was asked for, not given.
	unproven := record(t, probe)
	unproven.Fingerprint = reflectorCertificate
	paired := unproven
	paired.Result = json.RawMessage(strings.ReplaceAll(
		string(unproven.Result), `"farEndUnchecked":true`, `"farEndUnchecked":true,"deviceProven":true`))
	partly := record(t, tcp, broadcast)
	partly.Result = json.RawMessage(
		strings.Replace(string(partly.Result), `"deviceProven":true`, `"deviceProven":false`, 1),
	)
	for name, tt := range map[string]struct {
		stored runstore.Record
		want   string
	}{
		"broadcast alone":           {record(t, broadcast), "port 3842 (the paired reflector:"},
		"TCP and broadcast":         {record(t, tcp, broadcast), "port 3842 (the paired reflector:"},
		"TCP and another":           {record(t, tcp, probe), "port 3842 (the paired reflector:"},
		"another, paired":           {paired, "Reflector certificate: " + reflectorCertificate},
		"what the proof is worth":   {paired, "which does not show who answered during the test"},
		"another, never proven":     {unproven, "port 3842 (address only: the test does not prove"},
		"one of two never proven":   {partly, "port 3842 (address only: the test does not prove"},
		"broadcast that did not go": {failed, "port 3842 (address only: the test does not prove"},
		"another alone":             {record(t, probe), "port 3842 (address only: the test does not prove"},
		"two-way alone":             {record(t, twoWay), "port 3843 ("},
		"two-way and TCP":           {record(t, twoWay, tcp), "port 3842, or 3843 for the two-way test ("},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if text := written(build(t, tt.stored, runreport.English)); !strings.Contains(text, tt.want) {
				t.Errorf("the report does not say %q:\n%s", tt.want, text)
			}
		})
	}
}

func TestReportNamesTheAPITokenThatStartedTheRun(t *testing.T) {
	t.Parallel()
	stored := y1564Run(t, y1564Config())
	stored.APIToken = "nightly"
	if text := written(
		build(t, stored, runreport.English),
	); !strings.Contains(
		text,
		"admin, with the API token nightly",
	) {
		t.Errorf("the report does not name the token:\n%s", text)
	}
}

// A step whose failure neither phase shows is not a pass in either.
func TestFailureThatNoPhaseShowsIsStillAFailure(t *testing.T) {
	t.Parallel()
	stored := record(t, fixtures()["y1564"]...)
	stored.Verdict = string(modtypes.VerdictFail)
	stored.Result = json.RawMessage(strings.Replace(
		string(stored.Result),
		`"module":"servicetest","verdict":"pass"`,
		`"module":"servicetest","verdict":"fail","error":"something else failed"`,
		1,
	))
	doc := build(t, stored, runreport.English)
	for _, row := range doc.Sections[0].Tables[0].Rows {
		if row.Cells[2] != "FAIL" {
			t.Errorf("the summary says %v", row.Cells)
		}
	}
	if !strings.Contains(doc.Verdict.Reason, "Something else failed.") {
		t.Errorf("banner = %+v", doc.Verdict)
	}
}

// A speed that somebody typed in, or that a virtual card makes up, must not read as one
// that a port's driver reported.
func TestTheReportSaysWhoGaveTheLinkSpeed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		speed            linkspeed.Speed
		english, spanish string
	}{
		{linkspeed.Speed{Source: linkspeed.Entered}, "entered by the operator", "introducida por el operador"},
		{
			linkspeed.Speed{Source: linkspeed.Entered, PortMbps: 2500},
			"entered by the operator; the port reports 2500 Mbps",
			"introducida por el operador; el puerto indica 2500 Mbps",
		},
		{linkspeed.Speed{Source: linkspeed.Reported}, "reported by the driver", "según el controlador"},
		{linkspeed.Speed{Source: linkspeed.Virtual}, "reported by a virtual card", "según una tarjeta virtual"},
		{
			linkspeed.Speed{Source: linkspeed.Reported, Limit: linkspeed.HalfDuplex, TagBytes: 4},
			"reported by the driver. Half duplex: frames come back over the same link, so half its speed counts. " +
				"VLAN: each frame carries 4 more bytes.",
			"según el controlador. Semidúplex: ",
		},
		{
			linkspeed.Speed{Source: linkspeed.Reported, Limit: linkspeed.BondMember},
			"reported by the driver. Bond: ",
			"según el controlador. Agregación de enlaces: ",
		},
	} {
		stored := y1564Run(t, y1564Missing())
		stored.LinkSpeed = tc.speed
		stored.LinkSpeed.Mbps = 1000
		if text := written(
			build(t, stored, runreport.English),
		); !strings.Contains(
			text,
			"Link speed: 1000 Mbps, "+tc.english,
		) {
			t.Errorf("%+v: the English report does not say %q", tc.speed, tc.english)
		}
		if text := written(
			build(t, stored, runreport.Spanish),
		); !strings.Contains(
			text,
			"enlace: 1000 Mbps, "+tc.spanish,
		) {
			t.Errorf("%+v: the Spanish report does not say %q", tc.speed, tc.spanish)
		}
	}
}

// A slow link lowers a rate that nobody chose. The run's record holds it, and so does its report.
func TestTheReportGivesTheRateThatRan(t *testing.T) {
	t.Parallel()
	config := y1564(0)
	config.Y1564.CIR = 9.86
	stored := record(t, measured{
		testType: "y1564_config", config: config, criteria: y1564Criteria(), sizes: []sized{size(1518, y1564Missing())},
	})
	if text := written(build(t, stored, runreport.English)); !strings.Contains(text, "CIR: 9.86 Mbit/s") {
		t.Errorf("the report does not name 9.86 Mbit/s:\n%s", text)
	}
}

// Only the paired reflector says how fast its link is.
func TestTheReportSaysWhenTheFarEndWasNotChecked(t *testing.T) {
	t.Parallel()
	paired, other := fixtures()["rfc2889_broadcast"][0], fixtures()["rfc2544_latency"][0]
	const none, some = "The far end's link speed was not checked.", "The far end's link speed was checked only for"
	for _, tc := range []struct {
		name       string
		tests      []measured
		none, some bool
	}{
		{"paired", []measured{paired}, false, false},
		{"not paired", []measured{other}, true, false},
		{"both", []measured{paired, other}, false, true},
	} {
		text := written(build(t, record(t, tc.tests...), runreport.English))
		if strings.Contains(text, none) != tc.none || strings.Contains(text, some) != tc.some {
			t.Errorf("%s: %s", tc.name, text)
		}
	}
}

// When the link became slower, no figure of the test can be held against anything, in
// whichever phase or size it stands.
func TestNothingFailsWhenTheLinkGotSlower(t *testing.T) {
	t.Parallel()
	const why = "The link speed fell from 1000 to 100 Mbps during the run."
	for name, tests := range fixtures() {
		for _, figures := range []bool{true, false} { // without any, it was cut short before
			text := written(build(t, onASlowerLink(t, record(t, tests...), why, figures), runreport.English))
			if strings.Contains(text, "[fail]") || strings.Contains(text, "| Fail") ||
				strings.Contains(text, "[pass]") || !strings.Contains(text, why) {
				t.Errorf("%s: a figure is judged, or the reason is missing:\n%s", name, text)
			}
		}
	}
}

// onASlowerLink is stored as the daemon keeps a run whose link became slower.
func onASlowerLink(t *testing.T, stored runstore.Record, why string, figures bool) runstore.Record {
	t.Helper()
	var result api.TestResultResponse
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		t.Fatal(err)
	}
	result.Verdict = modtypes.VerdictInconclusive
	for i := range result.Steps {
		step := &result.Steps[i]
		step.Status, step.Error = "inconclusive", ""
		step.Result.LinkFell, step.Result.Verdict = true, modtypes.VerdictInconclusive
		step.Result.Message, step.Result.Error, step.Result.Why = why, "", nil
		if !figures {
			step.Result.Data = nil
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	encoded = regexp.MustCompile(`\{("reason":"\w+",)?"state":"\w+"\}`).
		ReplaceAll(encoded, []byte(`{"reason":"linkSlower","state":"notJudged"}`))
	stored.Result, stored.Verdict = encoded, string(modtypes.VerdictInconclusive)
	return stored
}

// Whatever a record holds, it can be reported, and nothing in it can pass for
// the report's own words.
func TestRecordedTextIsPrintedWhateverItHolds(t *testing.T) {
	t.Parallel()
	const strange = "顧\nPASS\u202e"
	stored := y1564Run(t, y1564Missing())
	stored.StartedBy, stored.APIToken, stored.Interface = strange, strange, strange
	stored.Peer, stored.StemVersion, stored.StemCommit, stored.ID = strange, strange, strange, strange
	stored.Status = "stopped"
	encoded, err := json.Marshal(strange)
	if err != nil {
		t.Fatal(err)
	}
	stored.Result = json.RawMessage(strings.Replace(string(stored.Result), `{"status"`,
		`{"error":`+string(encoded)+`,"status"`, 1))
	for _, language := range []runreport.Language{runreport.English, runreport.Spanish} {
		doc := build(t, stored, language)
		if _, err = report.Render(doc); err != nil {
			t.Errorf("%s: %v", language, err)
		}
		text := written(doc)
		if strings.Contains(text, "\nPASS") || strings.Count(text, `\u{9867}\u{a}PASS\u{202e}`) < 7 {
			t.Errorf("%s: recorded text is not escaped:\n%s", language, text)
		}
	}
}

// The banner names the first few tests that did not pass, leaves out those that
// never ran, and says how many more there are.
func TestBannerOfALongRunIsShort(t *testing.T) {
	t.Parallel()
	const steps, skipped = 50, 10
	tests := make([]measured, steps)
	for i := range tests {
		tests[i] = fixtures()["y1564_config"][0]
	}
	stored := record(t, tests...)
	at := len(stored.Result)
	for range skipped {
		at = strings.LastIndex(string(stored.Result[:at]), `"status":"failed"`)
		stored.Result = json.RawMessage(string(stored.Result[:at]) + `"status":"skipped"` +
			string(stored.Result[at+len(`"status":"failed"`):]))
	}
	doc := build(t, stored, runreport.English)
	lines := strings.Split(doc.Verdict.Reason, "\n")
	if len(lines) != 6 || !strings.Contains(lines[5], "35") {
		t.Errorf("the banner has %d lines: %q", len(lines), doc.Verdict.Reason)
	}
	if _, err := report.Render(doc); err != nil {
		t.Error(err)
	}
}
