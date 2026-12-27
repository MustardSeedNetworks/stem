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

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

func refusalTexts(t *testing.T, lang string) map[string]i18n.Text {
	t.Helper()
	data, err := os.ReadFile("locales/" + lang + "/refusals.json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]i18n.Text
	if err = json.Unmarshal(data, &texts); err != nil {
		t.Fatal(err)
	}
	return texts
}

// A refusal has a message and a hint in each language, and they name the same values. That
// the values are the ones a handler gives, a test of the API checks.
func TestEveryRefusalHasItsTexts(t *testing.T) {
	codes := append(declaredCodes(t, "refusals.go", "Refusal"), apierr.TextCodes()...)
	slices.Sort(codes)
	english := refusalTexts(t, "en")
	for _, lang := range []string{"en", "es"} {
		texts := refusalTexts(t, lang)
		if known := slices.Sorted(maps.Keys(texts)); !slices.Equal(known, codes) {
			t.Errorf("%s has texts for\n%q, want\n%q", lang, known, codes)
		}
		for code, text := range texts {
			if !strings.HasSuffix(text.Message, ".") || !strings.HasSuffix(text.Hint, ".") {
				t.Errorf("%s: %s lacks a message or a hint that ends with a full stop: %+v", lang, code, text)
			}
			want := namedIn(english[code].Message + english[code].Hint)
			if got := namedIn(text.Message + text.Hint); !slices.Equal(got, want) {
				t.Errorf("%s: the texts of %s name %q, and in English %q", lang, code, got, want)
			}
		}
	}
}

// The shared code sends some refusals itself, with values that Stem does not choose. A text
// that names another would show a gap.
func TestTheTextsOfTheSharedRefusalsNameWhatIsSent(t *testing.T) {
	sent := map[string][]string{
		apierr.TextInternalFault:   {"request"},
		apierr.TextCSRFUnavailable: {"request"},
		apierr.TextMoreFindings:    {"count"},
	}
	texts := refusalTexts(t, "en")
	for _, code := range apierr.TextCodes() {
		if got := namedIn(texts[code].Message + texts[code].Hint); !slices.Equal(got, sent[code]) {
			t.Errorf("the text of %s names %q, and %q is sent", code, got, sent[code])
		}
	}
}

func TestARefusalNamesItsValues(t *testing.T) {
	refusal := i18n.RefusedInterfaceMissing.With(map[string]any{"interface": "{{interface}}<b>"})
	for tag, want := range map[language.Tag]string{
		language.AmericanEnglish: "Interface {{interface}}<b> does not exist on this host.",
		language.Spanish:         "La interfaz {{interface}}<b> no existe en este equipo.",
	} {
		if text, err := refusal.Text(tag); err != nil || text.Message != want {
			t.Errorf("%s: text = %q, %v, want %q", tag, text.Message, err, want)
		}
	}
	if _, err := i18n.Refusal("from_a_newer_stem").With(nil).Text(language.Spanish); err == nil {
		t.Error("a code without a text gives no error")
	}
}

// A page looks a code up in both lists.
func TestNoRefusalHasTheCodeOfAFailure(t *testing.T) {
	failures := append(declaredCodes(t, "failures.go", "Code"), declaredCodes(t, "failures.go", "Plain")...)
	if len(failures) == 0 {
		t.Fatal("no failure found")
	}
	for _, code := range append(declaredCodes(t, "refusals.go", "Refusal"), apierr.TextCodes()...) {
		if slices.Contains(failures, code) {
			t.Errorf("%s is the code of a failure too", code)
		}
	}
}
