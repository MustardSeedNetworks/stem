// SPDX-License-Identifier: BUSL-1.1

package runreport_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/docs"
)

func locale(t *testing.T, name string) map[string]string {
	t.Helper()
	data, err := os.ReadFile("locales/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]string
	if err = json.Unmarshal(data, &texts); err != nil {
		t.Fatal(err)
	}
	return texts
}

func TestBothLanguagesHaveTheSameTexts(t *testing.T) {
	t.Parallel()
	english, spanish := locale(t, "en"), locale(t, "es")
	if a, b := slices.Sorted(maps.Keys(english)), slices.Sorted(maps.Keys(spanish)); !slices.Equal(a, b) {
		t.Fatalf("the texts differ:\n%v\n%v", a, b)
	}
	placeholder := regexp.MustCompile(`\{\{[a-z]+\}\}`)
	for key := range english {
		a, b := placeholder.FindAllString(english[key], -1), placeholder.FindAllString(spanish[key], -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s takes %v in English and %v in Spanish", key, a, b)
		}
	}
}

// methodItems is the headings and the names of the items of a method document,
// in order.
func methodItems(document string) []string {
	return regexp.MustCompile("(?m)^(### `[a-z0-9_]+`$|- \\*\\*[^*]+\\*\\*)").FindAllString(document, -1)
}

// The Spanish text names the English one it was made from, so a change to the
// English fails here until the translation is brought up to date.
func TestSpanishMethodsFollowTheEnglish(t *testing.T) {
	t.Parallel()
	english, spanish := methodItems(docs.TestMethods), methodItems(docs.TestMethodsSpanish)
	if len(english) == 0 || !slices.Equal(english, spanish) {
		t.Errorf("the documents differ in their parts:\n%v\n%v", english, spanish)
	}
	sum := sha256.Sum256([]byte(docs.TestMethods))
	if want := hex.EncodeToString(sum[:]); !strings.Contains(docs.TestMethodsSpanish, want) {
		t.Errorf("docs/TEST_METHODS.es.md does not translate the current TEST_METHODS.md. "+
			"Bring it up to date, then record SHA-256 %s in it.", want)
	}
}
