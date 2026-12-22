// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	say("# "+doc.Title, doc.Subtitle)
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
		for _, language := range []runreport.Language{runreport.English, runreport.Spanish} {
			t.Run(name+"_"+string(language), func(t *testing.T) {
				t.Parallel()
				doc := build(t, record(t, tests...), language)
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
			r.Steps[3].FLRPct, r.Steps[3].FLRPass, r.Steps[3].StepPass, r.ServicePass = 0.5, false, false, false
			r.Steps[3].HostExplains = true
		}, "INCONCLUSIVE", []string{"0.5000 % | Inconclusive"}, []string{"| Fail"}},
		{"a load that was not reached", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].OfferedRateMbps, r.Steps[3].GeneratorLimited = 90, true
		}, "INCONCLUSIVE", []string{"1518 bytes, 100 % of CIR | 100.00 | 90.00", "but was not tested at its target"}, nil},
		{"a delay that was not taken", func(r *dp.Y1564ConfigResult) {
			r.Steps[3].FramesUntimed, r.Steps[3].FramesTimed = 1, 494070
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
			r.Steps[3].FLRPct, r.Steps[3].FLRPass, r.Steps[3].StepPass, r.ServicePass = 0.010004, false, false, false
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

	tests := []struct {
		name   string
		stored runstore.Record
		want   error
	}{
		{"a figure is missing", edit(`"FLRPct":0,`, ``), runreport.ErrOtherVersion},
		{
			"a figure this version does not write",
			edit(`"FLRPct":0,`, `"FLRPct":0,"Jitter":1,`),
			runreport.ErrOtherVersion,
		},
		{
			"a test this version does not run",
			edit(`"testType":"y1564_config"`, `"testType":"rfc6349_throughput"`),
			runreport.ErrOtherVersion,
		},
		{"a pass its tests do not bear out", inconsistent, runreport.ErrInconsistent},
		{"a reflector's run", reflector, runreport.ErrNotReportable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := runreport.Build(tt.stored, options(runreport.English)); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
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
