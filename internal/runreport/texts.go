// SPDX-License-Identifier: BUSL-1.1

package runreport

import (
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"

	"github.com/MustardSeedNetworks/stem/docs"
	"github.com/MustardSeedNetworks/stem/internal/report"
)

// Language is a language a report can be written in.
type Language string

// Stem's two languages.
const (
	English Language = "en"
	Spanish Language = "es"
)

//go:embed locales/*.json
var locales embed.FS

// texts is everything a report says, in one language. A text that is missing is
// remembered, and the report refused, so none is ever signed with a gap in it.
type texts struct {
	language Language
	locale   language.Tag
	words    map[string]string
	methods  *methods
	printer  *message.Printer
	missing  []string
}

func newTexts(in Language) (*texts, error) {
	source, tag := docs.TestMethods, language.AmericanEnglish
	switch in {
	case English:
	case Spanish:
		source, tag = docs.TestMethodsSpanish, language.Spanish
	default:
		return nil, fmt.Errorf("a report cannot be written in %q", in)
	}
	data, err := locales.ReadFile("locales/" + string(in) + ".json")
	if err != nil {
		return nil, err
	}
	t := &texts{language: in, locale: tag, methods: parseMethods(source), printer: message.NewPrinter(tag)}
	if err = json.Unmarshal(data, &t.words); err != nil {
		return nil, fmt.Errorf("read the %s report texts: %w", in, err)
	}
	return t, nil
}

func (t *texts) lack(what string) string {
	if !slices.Contains(t.missing, what) {
		t.missing = append(t.missing, what)
	}
	return ""
}

func (t *texts) err() error {
	if len(t.missing) == 0 {
		return nil
	}
	return fmt.Errorf("the %s report has no text for %s", t.language, strings.Join(t.missing, ", "))
}

// say is the text named key, with each {{name}} replaced by the value that
// follows name in values.
func (t *texts) say(key string, values ...string) string {
	text, ok := t.words[key]
	if !ok {
		return t.lack(key)
	}
	for i := 1; i < len(values); i += 2 {
		text = strings.ReplaceAll(text, "{{"+values[i-1]+"}}", values[i])
	}
	return text
}

// method is one part of what docs/TEST_METHODS.md says of a test.
func (t *texts) method(testType, part string) string {
	text, ok := t.methods.tests[testType][part]
	if !ok {
		return t.lack("the " + part + " of " + testType)
	}
	return t.named(text)
}

// common is one thing docs/TEST_METHODS.md says of every test.
func (t *texts) common(part string) string {
	text, ok := t.methods.common[part]
	if !ok {
		return t.lack(part)
	}
	return t.named(text)
}

// named puts tests' names where the document has their types in code marks.
func (t *texts) named(text string) string {
	parts := strings.Split(text, "`")
	for i := 1; i < len(parts); i += 2 {
		if _, isTest := t.methods.tests[parts[i]]; isTest {
			parts[i] = t.say("test." + parts[i])
		}
	}
	return sentence(strings.Join(parts, ""))
}

// stored is a text from the run's record, made safe to print: a character that
// the fonts lack, or that would move what follows it, is written as its code.
// What was recorded stays reportable, and nothing in it is lost or hidden.
func (t *texts) stored(text string) string { return report.Escape(text) }

// sentence gives text a capital and a full stop.
func sentence(text string) string {
	text = strings.TrimSpace(text)
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return ""
	}
	text = string(unicode.ToUpper(first)) + text[size:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}

// maxDecimals bounds how far a figure is written out to keep it apart from one
// it must not be mistaken for.
const maxDecimals = 9

// rounding is which way a figure may be rounded. A measurement is never rounded
// to look better than it was.
type rounding int

const (
	nearest rounding = iota // what was asked for or sent
	up                      // a loss or a delay
	down                    // a rate, or a share that came back
)

// figure writes value with decimals places, or as many more as it takes for a
// value that is not 0 not to read as 0. Only 0 itself is written "0".
func (t *texts) figure(value float64, decimals int, round rounding) string {
	return t.apart(value, 0, decimals, round)
}

// apart writes value so that it does not read the same as other, unless it is.
// A loss just within its limit must not look as if it were on it.
func (t *texts) apart(value, other float64, decimals int, round rounding) string {
	if value == 0 {
		return "0"
	}
	text := t.fixed(rounded(value, decimals, round), decimals)
	for places := decimals + 1; value != other && places <= maxDecimals; places++ {
		if text != t.fixed(other, places-1) && text != t.fixed(0, places-1) {
			break
		}
		text = t.fixed(rounded(value, places, round), places)
	}
	return text
}

// rounded is value at decimals places. A value already there, but for the
// last bits of its binary form, is left alone.
func rounded(value float64, decimals int, round rounding) float64 {
	const base, noise = 10, 1e-9
	scale := math.Pow(base, float64(decimals))
	scaled := value * scale
	whole := math.Round(scaled)
	if math.Abs(scaled-whole) > noise*math.Max(1, math.Abs(scaled)) {
		switch round {
		case up:
			whole = math.Ceil(scaled)
		case down:
			whole = math.Floor(scaled)
		case nearest:
		}
	}
	return whole / scale
}

func (t *texts) fixed(value float64, decimals int) string {
	return t.printer.Sprint(number.Decimal(value,
		number.MinFractionDigits(decimals), number.MaxFractionDigits(decimals)))
}

// bytes is a frame or packet size, which nobody writes with a separator.
func (t *texts) bytes(size uint32) string {
	return t.unit(strconv.FormatUint(uint64(size), 10), "bytes")
}

func (t *texts) count(n uint64) string { return t.printer.Sprint(number.Decimal(n)) }

func (t *texts) unit(value, unit string) string { return t.say("unit."+unit, "value", value) }

// list joins items as a sentence does.
func (t *texts) list(items []string) string {
	last := len(items) - 1
	if last < 1 {
		return strings.Join(items, "")
	}
	return t.say("list.last", "first", strings.Join(items[:last], ", "), "last", items[last])
}
