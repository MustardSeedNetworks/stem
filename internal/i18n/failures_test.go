// SPDX-License-Identifier: BUSL-1.1

package i18n_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/report"
)

// everyFailure is one of each, made as Stem makes it.
func everyFailure() []i18n.Failure {
	failures := []i18n.Failure{
		i18n.NoReturn.Failure().OnVLAN(100),
		i18n.NoNeighbor.Failure().OnVLAN(100),
		i18n.LinkFellTo(1000, 100),
		i18n.NoLinkFor(10),
		i18n.OtherReflectorAt("192.0.2.10"),
		i18n.NotReachedAt("192.0.2.10:3842"),
		i18n.NotReachedAt("192.0.2.10:3842").OnVLAN(100),
		i18n.NoInterfaceOnVLAN("eth0", 100),
		i18n.OverRate(100),
		i18n.PortHeldAtReflector(3843),
		i18n.NothingReached(3843),
		i18n.NothingBackFrom(3843),
		i18n.UnderRate(0.001),
		i18n.OverLink(2500),
		i18n.OverSharedLink(1000),
		i18n.OverTime(2.5),
		i18n.OverBroadcastTrial(180, 2),
		i18n.OverBroadcastWarmup(181),
		i18n.OverStreams(8),
		i18n.OutsideLimit("resolution", false, 0.01, 10, "%"),
		i18n.OutsideLimit("trials", true, 1, 100, ""),
		i18n.OverWindow(false, 212992, 4194304),
		i18n.OverWindow(true, 212992, 4194304),
		i18n.AnswersOnPort(4000, 3842),
		i18n.AnswersOnlyVendor("00:c0:17", "eth1"),
		i18n.AddressTakenBy("192.0.2.20", "00:c0:17:01:02:03"),
		i18n.RecordedBy("0.55.0"),
		i18n.CannotReadSettings("/var/lib/stem/reflector.json", "permission denied"),
		i18n.DamagedSettings("/var/lib/stem/reflector.json"),
		i18n.LaterSettings("/var/lib/stem/reflector.json"),
	}
	for _, plain := range []i18n.Plain{
		i18n.TestFailed, i18n.InternalFault, i18n.CriteriaNotMet, i18n.NothingSent, i18n.NoReturn,
		i18n.NoNeighbor, i18n.NoRoute, i18n.NoBroadcast, i18n.NotPromiscuous,
		i18n.LinkDropped, i18n.PortGone, i18n.PortOff, i18n.LinkLost,
		i18n.ProgramRemoved, i18n.DeviceChanged, i18n.NoIPv4, i18n.Refused, i18n.RefusedCode,
		i18n.RefusedBusy, i18n.RefusedEnding, i18n.RefusedIdle, i18n.RefusedLinkUnknown, i18n.SessionLost,
		i18n.SessionRevoked, i18n.SessionStopped, i18n.SessionExceeded, i18n.SessionLink,
		i18n.SendsNothing, i18n.TwoTags, i18n.TrialOverLink, i18n.FarEndFailed, i18n.AnswersNetAlly, i18n.AnswersOthers,
	} {
		failures = append(failures, plain.Failure())
	}
	return failures
}

// declaredCodes are the constants in file of the types that kinds names.
func declaredCodes(t *testing.T, name string, kinds ...string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok || len(spec.Values) != 1 {
			return true
		}
		if kind, named := spec.Type.(*ast.Ident); named && slices.Contains(kinds, kind.Name) {
			code, unquoteErr := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			if unquoteErr != nil {
				t.Fatal(unquoteErr)
			}
			codes = append(codes, code)
		}
		return true
	})
	return codes
}

// A failure that Stem can report has a message and a hint in each language, and both
// name the values it carries and no others.
func TestEveryFailureHasItsTexts(t *testing.T) {
	codes := declaredCodes(t, "failures.go", "Code", "Plain")
	slices.Sort(codes)
	var made []string
	for _, failure := range everyFailure() {
		made = append(made, string(failure.Code))
	}
	slices.Sort(made)
	if !slices.Equal(codes, made) {
		t.Errorf("everyFailure makes\n%q, want each code once:\n%q", made, codes)
	}
	for _, lang := range []string{"en", "es"} {
		data, err := os.ReadFile("locales/" + lang + "/failures.json")
		if err != nil {
			t.Fatal(err)
		}
		var texts map[string]i18n.Text
		if err = json.Unmarshal(data, &texts); err != nil {
			t.Fatal(err)
		}
		if known := slices.Sorted(maps.Keys(texts)); !slices.Equal(known, codes) {
			t.Errorf("%s has texts for\n%q, want\n%q", lang, known, codes)
		}
		for _, failure := range everyFailure() {
			checkText(t, lang, failure, texts[string(failure.Code)])
		}
	}
}

// namedIn are the values that text names.
func namedIn(text string) []string {
	named := map[string]bool{}
	for _, found := range regexp.MustCompile(`\{\{(\w+)`).FindAllStringSubmatch(text, -1) {
		named[found[1]] = true
	}
	return slices.Sorted(maps.Keys(named))
}

func checkText(t *testing.T, lang string, failure i18n.Failure, text i18n.Text) {
	t.Helper()
	if text.Message == "" || text.Hint == "" {
		t.Errorf("%s: %s lacks a message or a hint: %+v", lang, failure.Code, text)
	}
	// Pages and reports put the hint right behind the message.
	if !strings.HasSuffix(text.Message, ".") || !strings.HasSuffix(text.Hint, ".") {
		t.Errorf("%s: a text of %s does not end with a full stop: %+v", lang, failure.Code, text)
	}
	if strange := report.Unprintable(text.Message + text.Hint); len(strange) > 0 {
		t.Errorf("%s: the texts of %s have characters that a report cannot print: %q", lang, failure.Code, strange)
	}
	if got, want := namedIn(
		text.Message+text.Hint,
	), slices.Sorted(
		maps.Keys(failure.Values),
	); !slices.Equal(
		got,
		want,
	) {
		t.Errorf("%s: the texts of %s name %q, and it carries %q", lang, failure.Code, got, want)
	}
}

func TestAFailureIsWordedInTheLanguage(t *testing.T) {
	for name, tc := range map[string]struct {
		failure i18n.Failure
		in      language.Tag
		want    string
	}{
		"English": {
			i18n.OverTime(2.5), language.AmericanEnglish,
			"This test could take longer than the 2.5 minutes the reflector allows.",
		},
		"Spanish writes a comma": {
			i18n.OverTime(2.5), language.Spanish,
			"Esta prueba podría durar más de los 2,5 minutos que permite el reflector.",
		},
		"a large number": {
			i18n.OverRate(10000), language.Spanish,
			"Esta prueba envía a la tasa de línea y el reflector permite 10000 Mbps.",
		},
		"a small number": {
			i18n.UnderRate(0.001), language.Spanish,
			"La tasa de la ruta está por debajo de 0,001 Mbps, la más baja a la que puede enviar el reflector.",
		},
		"a port is not grouped": {
			i18n.AnswersOnPort(40000, 3842), language.AmericanEnglish,
			"The reflector answers on UDP port 40000, and this test sends to port 3842.",
		},
		"a value is not read as a text": {
			i18n.OtherReflectorAt("{{address}}<b>"), language.AmericanEnglish,
			"The reflector at {{address}}<b> is not the one you paired with.",
		},
	} {
		// As a record keeps it: a number comes back as a float64.
		data, err := json.Marshal(tc.failure)
		if err != nil {
			t.Fatal(err)
		}
		var kept i18n.Failure
		if err = json.Unmarshal(data, &kept); err != nil {
			t.Fatal(err)
		}
		for _, failure := range []i18n.Failure{tc.failure, kept} {
			if got, textErr := failure.Text(tc.in); textErr != nil || got.Message != tc.want {
				t.Errorf("%s: %q, %v, want %q", name, got.Message, textErr, tc.want)
			}
		}
	}
	if _, err := (i18n.Failure{Code: "from_a_newer_stem"}).Text(language.Spanish); err == nil {
		t.Error("a code without a text has one")
	}
}
