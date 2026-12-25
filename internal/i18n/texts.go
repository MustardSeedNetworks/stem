// SPDX-License-Identifier: BUSL-1.1

// Package i18n holds what Stem says in more than one language. The page reads the same
// files.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// maxDecimals is how far a number is written out where its text does not say, as the
// page does.
const maxDecimals = 3

// placeholder is a value in a text: {{name}}, or for a number as the language writes it,
// but without thousands separators, {{name, number(useGrouping: false)}}, to so many
// decimals at most with {{name, number(useGrouping: false; maximumFractionDigits: 2)}}.
// That is how the page's own library reads it.
var placeholder = regexp.MustCompile(
	`\{\{(\w+)(, number\(useGrouping: false(?:; maximumFractionDigits: (\d+))?\))?\}\}`)

// noTextError is a code that a language has no text for.
type noTextError struct {
	code string
	in   language.Tag
}

func (e *noTextError) Error() string { return fmt.Sprintf("%q has no text in %s", e.code, e.in) }

// readTexts reads the file name of a language.
func readTexts[Code ~string, Text any](files embed.FS, name string, in language.Tag) (map[Code]Text, error) {
	base, _ := in.Base()
	data, err := files.ReadFile("locales/" + base.String() + "/" + name + ".json")
	if err != nil {
		return nil, err
	}
	var texts map[Code]Text
	if err = json.Unmarshal(data, &texts); err != nil {
		return nil, fmt.Errorf("read %s in %s: %w", name, in, err)
	}
	return texts, nil
}

// fill puts values into text.
func fill(text string, values map[string]any, in language.Tag) string {
	return placeholder.ReplaceAllStringFunc(text, func(found string) string {
		parts := placeholder.FindStringSubmatch(found)
		value, ok := values[parts[1]]
		if !ok {
			return found
		}
		if parts[2] == "" {
			return fmt.Sprint(value)
		}
		decimals, err := strconv.Atoi(parts[3])
		if err != nil {
			decimals = maxDecimals
		}
		return message.NewPrinter(in).Sprint(
			number.Decimal(value, number.MaxFractionDigits(decimals), number.NoSeparator()))
	})
}
