// SPDX-License-Identifier: BUSL-1.1

package i18n_test

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/language"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/report"
)

// everyReason is one of each, made as Stem makes it.
func everyReason() []i18n.Why {
	reasons := []i18n.Why{
		i18n.Untimed(3, 1000),
		i18n.DroppedHere(12),
		i18n.LostHere(1, 10),
		i18n.SentLess(2, 10),
		i18n.TimedAtLess(2, 10),
		i18n.AtLeast(812743.6),
		i18n.ServiceSentBelow(93.5, 100, false, 0),
		i18n.ServiceSentBelow(93.5, 100, true, 0),
		i18n.ServiceSentBelow(93.5, 100, false, 25.6),
		i18n.ServiceSentBelow(93.5, 100, true, 25.6),
		i18n.PathSentBelow(93.5, 100),
		i18n.LoadSentBelow(43.21, 50),
		i18n.LetThrough(125, 125, 110),
		i18n.HeldBack(125, 80, 100),
		i18n.BurstAt(71.5),
		i18n.BurstAtLeast(935.7),
		i18n.BurstHiddenByClocks(935.7),
		i18n.BurstsAgain(3),
		i18n.BurstLostEarly(3, 124),
		i18n.StillLosing(2, 5, 10),
		i18n.RecoveredIn(0.0123456),
		i18n.TagLost(4, 10, 100, 5, nil, false),
		i18n.TagLost(4, 10, 100, 5, &i18n.Tag{VLAN: 200}, false),
		i18n.TagLost(4, 10, 100, 5, &i18n.Tag{VLAN: 200, Service: true}, false),
		i18n.TagLost(4, 10, 100, 5, &i18n.Tag{VLAN: 200}, true),
		i18n.DSCPLost(4, 10, 46, 0, false),
		i18n.DSCPLost(4, 10, 46, 0, true),
	}
	for _, way := range []i18n.Way{i18n.Up, i18n.Down} {
		reasons = append(reasons,
			*way.Missed(i18n.TCPEfficiency, 90, 99.5),
			*way.Missed(i18n.TCPBufferDelay, 80, 50),
			*way.Missed(i18n.TCPTransferTime, 2.4, 1.2),
			*way.Unmeasured(i18n.TCPSenderUnmeasured),
			*way.Unmeasured(i18n.TCPNoRoundTrip),
			*way.SenderIdle(40),
			*way.BufferLimit(65536, 125000),
			*way.Held(i18n.TCPBufferHeld, 98, 125000),
			*way.Held(i18n.TCPReceiverHeld, 90, 31250),
			way.Lost(12.5, 0.1, 100),
			way.SentLess(61.2, 100),
			way.TwoWay(i18n.TwoWayNothing),
			way.TwoWay(i18n.TwoWayBursts),
			way.TwoWay(i18n.TwoWayReceiverDropped),
			way.TwoWay(i18n.TwoWayDropsUnknown),
			way.TwoWay(i18n.TwoWayAlone),
			way.TwoWay(i18n.TwoWayDelayUnknown),
			way.Slowed(1, 2),
		)
	}
	for _, plain := range []i18n.PlainReason{
		i18n.NoCriteria, i18n.ServiceMissed, i18n.LimitNotJudged, i18n.NoVerdict, i18n.NoTrials, i18n.StepNotSent,
		i18n.BurstLostInClocks,
		i18n.NothingReturned, i18n.BroadcastUnheard, i18n.NoPassingRate, i18n.LossTooHigh, i18n.HostLostAll,
		i18n.HostBehind, i18n.HostTooSlow, i18n.RecoveryPaused, i18n.NoOverload, i18n.NoReset, i18n.NotResumed, i18n.NoTagCompared,
		i18n.NoDSCPCompared, i18n.TCPNoData, i18n.TCPNoLimits, i18n.TwoWayUnsteady, i18n.TwoWayNoTime, i18n.RunCancelled, i18n.RunRoleChanged,
		i18n.RunStemStopped, i18n.RunProbeGivenUp, i18n.RunTokenRevoked, i18n.RunTokenExpired,
		i18n.CampaignCancelled, i18n.CampaignTestStopped, i18n.CampaignRevoked, i18n.CampaignExpired,
		i18n.CampaignStemStopped, i18n.CampaignNotQuiet, i18n.CampaignFault,
		i18n.CampaignStemWasOff, i18n.CampaignSignInChanged, i18n.CampaignRecovered, i18n.ResultNotKept,
	} {
		reasons = append(reasons, plain.Why())
	}
	return reasons
}

// A reason that Stem can give has a text in each language, which names the values it
// carries and no others.
func TestEveryReasonHasItsText(t *testing.T) {
	codes := declaredCodes(t, "reasons.go", "ReasonCode", "PlainReason")
	for _, code := range declaredCodes(t, "reasons.go", "TCPReason", "TwoWayReason") {
		codes = append(codes, code+string(i18n.Up), code+string(i18n.Down))
	}
	slices.Sort(codes)
	made := []string{"at_frame_size", "at_mix"} // around another reason
	for _, reason := range everyReason() {
		made = append(made, string(reason.Code))
	}
	slices.Sort(made)
	if !slices.Equal(codes, made) {
		t.Errorf("everyReason makes\n%q, want each code once:\n%q", made, codes)
	}
	for _, lang := range []string{"en", "es"} {
		data, err := os.ReadFile("locales/" + lang + "/reasons.json")
		if err != nil {
			t.Fatal(err)
		}
		var texts map[string]string
		if err = json.Unmarshal(data, &texts); err != nil {
			t.Fatal(err)
		}
		if known := slices.Sorted(maps.Keys(texts)); !slices.Equal(known, codes) {
			t.Errorf("%s has texts for\n%q, want\n%q", lang, known, codes)
		}
		for _, reason := range everyReason() {
			checkReasonText(t, lang, reason, texts[string(reason.Code)])
		}
	}
}

func checkReasonText(t *testing.T, lang string, reason i18n.Why, text string) {
	t.Helper()
	if strange := report.Unprintable(text); text == "" || len(strange) > 0 {
		t.Errorf("%s: the text %q of %s is empty or has characters that a report cannot print: %q",
			lang, text, reason.Code, strange)
	}
	if got, want := namedIn(text), slices.Sorted(maps.Keys(reason.Values)); !slices.Equal(got, want) {
		t.Errorf("%s: the text of %s names %q, and it carries %q", lang, reason.Code, got, want)
	}
	said, err := reason.Text(language.Make(lang))
	if err != nil || strings.ContainsAny(said, "{}") {
		t.Errorf("%s: %s says %q, %v", lang, reason.Code, said, err)
	}
}

func TestAReasonIsWordedInTheLanguage(t *testing.T) {
	at := i18n.NothingReturned.Why()
	at.FrameSize = 1518
	mixed := i18n.NothingReturned.Why()
	mixed.Mix = "IMIX"
	for name, tc := range map[string]struct {
		reason i18n.Why
		in     language.Tag
		want   string
	}{
		"rounded": {
			i18n.LoadSentBelow(43.268, 49.9), language.AmericanEnglish,
			"this computer sent 43.27% of line rate of the 49.9% target; the path met its limits at that load, " +
				"but was not tested at its target",
		},
		"Spanish writes a comma": {
			i18n.LoadSentBelow(43.268, 50), language.Spanish,
			"este equipo envió el 43,27 % de la tasa de línea, no el 50 % fijado como objetivo; la ruta cumplió sus " +
				"límites con esa carga, pero no se probó con la carga objetivo",
		},
		"a count above a million": {
			i18n.DroppedHere(12_345_678), language.AmericanEnglish,
			"this computer dropped 12345678 returned frames before Stem read them, so the losses are not all the device's",
		},
		"a time under a microsecond": {
			i18n.RecoveredIn(0.0000672043), language.AmericanEnglish,
			"no frame was lost after the rate dropped, so the device recovered within 0.0000672 ms; this computer " +
				"could not time it more closely",
		},
		"at a frame size": {
			at, language.Spanish, "tamaño de trama 1518: la prueba no recibió ninguna trama de vuelta del par",
		},
		"of a mix": {mixed, language.AmericanEnglish, "IMIX: the test received no frames back from the peer"},
	} {
		// As a record keeps it: a number comes back as a float64.
		data, err := json.Marshal(tc.reason)
		if err != nil {
			t.Fatal(err)
		}
		var kept i18n.Why
		if err = json.Unmarshal(data, &kept); err != nil {
			t.Fatal(err)
		}
		for _, reason := range []i18n.Why{tc.reason, kept} {
			if got, textErr := reason.Text(tc.in); textErr != nil || got != tc.want {
				t.Errorf("%s: %q, %v, want %q", name, got, textErr, tc.want)
			}
		}
	}
	if _, err := (i18n.Why{Code: "from_a_newer_stem"}).Text(language.Spanish); err == nil {
		t.Error("a code without a text has one")
	}
}

// A stored count comes back from JSON as a decimal, and a large one must not become 1.2e+08.
func TestAStoredReasonReadsAsItDidBefore(t *testing.T) {
	reasons := append(everyReason(),
		i18n.DroppedHere(123456789), i18n.Untimed(21000000, 4294967296), i18n.AtLeast(148809523.8),
		*i18n.Up.BufferLimit(4294967296, 125000000))
	for _, before := range reasons {
		stored, err := json.Marshal(before)
		if err != nil {
			t.Fatal(err)
		}
		var after i18n.Why
		if err = json.Unmarshal(stored, &after); err != nil {
			t.Fatal(err)
		}
		for _, in := range []language.Tag{language.AmericanEnglish, language.Spanish} {
			want, wantErr := before.Text(in)
			got, gotErr := after.Text(in)
			if wantErr != nil || gotErr != nil || got != want {
				t.Errorf("%s from storage: %q, want %q (%v, %v)", in, got, want, gotErr, wantErr)
			}
		}
	}
}

// The page and the reports word a stored reason each on their own. Both are held to the
// sentences of this file; the page's test is failureText.test.ts.
func TestTheReportsWordAStoredReasonAsThePageDoes(t *testing.T) {
	data, err := os.ReadFile("testdata/stored_reasons.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Why i18n.Why `json:"why"`
		En  string   `json:"en"`
		Es  string   `json:"es"`
	}
	if err = json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, tc := range cases {
		for in, want := range map[language.Tag]string{language.AmericanEnglish: tc.En, language.Spanish: tc.Es} {
			if got, textErr := tc.Why.Text(in); textErr != nil || got != want {
				t.Errorf("%s: %q, %v, want %q", in, got, textErr, want)
			}
		}
	}
}
