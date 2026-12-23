// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"regexp"
	"strings"
)

// methods is docs/TEST_METHODS.md, or its translation, taken apart. The
// translation keeps the English names of the parts.
type methods struct {
	common map[string]string            // by name, such as "Round trips"
	tests  map[string]map[string]string // by test type, then part, such as "Sends"
}

// parseMethods reads the document's "- **Name:** text" items: those under a
// "### `test_type`" heading belong to that test, and those before the first one
// to every test. A line indented by two spaces continues the item above it.
func parseMethods(document string) *methods {
	heading := regexp.MustCompile("^### `([a-z0-9_]+)`$")
	item := regexp.MustCompile(`^- \*\*([^*]+?)[:.]\*\* (.+)$`)
	m := &methods{common: map[string]string{}, tests: map[string]map[string]string{}}
	parts, name := m.common, ""
	for line := range strings.Lines(document) {
		line = strings.TrimRight(line, "\n")
		if found := heading.FindStringSubmatch(line); found != nil {
			parts, name = map[string]string{}, ""
			m.tests[found[1]] = parts
			continue
		}
		if found := item.FindStringSubmatch(line); found != nil {
			name = found[1]
			parts[name] = found[2]
			continue
		}
		if more, continues := strings.CutPrefix(line, "  "); continues && name != "" {
			parts[name] += " " + more
			continue
		}
		name = ""
	}
	return m
}
