// SPDX-License-Identifier: BUSL-1.1

package i18n_test

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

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
	codes := declaredCodes(t, "refusals.go", "Refusal")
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

func TestARefusalNamesItsValues(t *testing.T) {
	text, err := i18n.RefusedInterfaceMissing.Text(map[string]any{"interface": "{{interface}}<b>"})
	if err != nil || text.Message != "Interface {{interface}}<b> does not exist on this host." {
		t.Errorf("text = %q, %v", text.Message, err)
	}
	if _, err = i18n.Refusal("from_a_newer_stem").Text(nil); err == nil {
		t.Error("a code without a text gives no error")
	}
}
