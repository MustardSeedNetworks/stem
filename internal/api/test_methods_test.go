// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// methodParts are what docs/TEST_METHODS.md says of every test.
func methodParts() []string {
	return []string{"Sends", "Measures", "Formula", "Verdict", "Not", "Standard"}
}

// methodSections is each section of the document, by the test type it names.
func methodSections(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../../docs/TEST_METHODS.md")
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile("(?m)^### `([a-z0-9_]+)`$")
	text := string(data)
	found := heading.FindAllStringSubmatchIndex(text, -1)
	sections := make(map[string]string, len(found))
	for i, at := range found {
		end := len(text)
		if i+1 < len(found) {
			end = found[i+1][0]
		}
		sections[text[at[2]:at[3]]] = text[at[1]:end]
	}
	return sections
}

// Everything said about a test, in the product or about it, comes from
// docs/TEST_METHODS.md, so each test has a complete section there, a removed one
// has none, and a section claims a verdict only when the code gives one
// (D-STEM-152).
func TestEveryTestTypeHasADocumentedMethod(t *testing.T) {
	sections := methodSections(t)
	for testType, outcome := range verdictCases() {
		section, ok := sections[testType]
		if !ok {
			t.Errorf("docs/TEST_METHODS.md has no section for %s", testType)
			continue
		}
		delete(sections, testType)
		for _, part := range methodParts() {
			if !strings.Contains(section, "\n- **"+part+":** ") {
				t.Errorf("%s: the section has no %q", testType, part)
			}
		}
		if givesPass := strings.Contains(section, "- **Verdict:** passes when"); givesPass != (outcome.passed != nil) {
			t.Errorf("%s: the section says it can pass: %t; the code: %t", testType, givesPass, outcome.passed != nil)
		}
	}
	for testType := range sections {
		t.Errorf("docs/TEST_METHODS.md describes %s, which is not a test type", testType)
	}
}
