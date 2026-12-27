// SPDX-License-Identifier: BUSL-1.1

package api_test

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

	"github.com/MustardSeedNetworks/stem/internal/i18n"
)

// inEnglishOnly are the functions with a refusal that only a program can cause. It has no
// code, and its text stays in English.
// The page words the license refusals in it by the reason beside the text.
func inEnglishOnly() []string {
	return []string{
		"activationRefused",    // always with a reason
		"checkNamedOnce",       // a request no page writes
		"checkSpelling",        // a request no page writes
		"handleModuleByName",   // the page asks for no module by a name of its own
		"handleRuns",           // a query the page writes itself
		"handleUnknownAddress", // an address no page asks for
		"mapAuthError",         // an Authorization header that no browser sends
		"notSaved",             // always with a reason
		"planRun",              // the page offers only tests there are, and starts none without one
		"refuseFor",            // makes the refusals that have one
		"refuseForStatus",      // always with a reason
		"savedWithError",       // always with a reason
		"unusableMix",          // the page checks the sizes of a mix, and offers one only where it runs
		"validateStruct",       // the shape of a request
	}
}

// notWordedYet is how many refusals of a file have no code yet. A new one gets a code, so a
// number here only goes down.
func notWordedYet() map[string]int {
	return map[string]int{}
}

type refusalCall struct {
	file, in string
	call     *ast.CallExpr
}

// callsIn finds the calls in this package's code for which is says yes, and the function
// each is in.
func callsIn(t *testing.T, is func(*ast.CallExpr) bool) []refusalCall {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var calls []refusalCall
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		for _, decl := range file.Decls {
			in := ""
			if fn, ok := decl.(*ast.FuncDecl); ok {
				in = fn.Name.Name
			}
			ast.Inspect(decl, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok && is(call) {
					calls = append(calls, refusalCall{file: name, in: in, call: call})
				}
				return true
			})
		}
	}
	return calls
}

func selects(expr ast.Expr, pkg string) (string, bool) {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	from, ok := selector.X.(*ast.Ident)
	return selector.Sel.Name, ok && from.Name == pkg
}

// A refusal that a person can meet is made by refuse, so that the page can word it.
func TestRefusalsHaveACode(t *testing.T) {
	bare := map[string]int{}
	var english []string
	for _, found := range callsIn(t, func(call *ast.CallExpr) bool {
		if name, ok := selects(call.Fun, "setupcode"); ok && name == "Unavailable" {
			return true // roots' own words
		}
		name, ok := selects(call.Fun, "apierr")
		return ok && slices.Contains([]string{"New", "Wrap", "Invalid"}, name)
	}) {
		if slices.Contains(inEnglishOnly(), found.in) {
			english = append(english, found.in)
			continue
		}
		bare[found.file]++
	}
	if want := notWordedYet(); !maps.Equal(bare, want) {
		t.Errorf("refusals without a code:\n%v, want\n%v\nMake a refusal with refuse, "+
			"or name its function in inEnglishOnly if only a program can cause it.", bare, want)
	}
	slices.Sort(english)
	if english = slices.Compact(english); !slices.Equal(english, inEnglishOnly()) {
		t.Errorf("functions that refuse in English only: %q, want %q", english, inEnglishOnly())
	}
}

// What refuse is given are the values that the text names.
func TestRefusalsCarryTheirValues(t *testing.T) {
	codes := refusalCodes(t)
	data, err := os.ReadFile("../i18n/locales/en/refusals.json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]i18n.Text
	if err = json.Unmarshal(data, &texts); err != nil {
		t.Fatal(err)
	}
	made := map[string]bool{}
	for _, found := range callsIn(t, func(call *ast.CallExpr) bool {
		fn, ok := call.Fun.(*ast.Ident)
		return ok && slices.Contains([]string{"refuse", "refused", "finding"}, fn.Name)
	}) {
		why, values := found.call.Args[len(found.call.Args)-2], found.call.Args[len(found.call.Args)-1]
		name, ok := selects(why, "i18n")
		if !ok {
			continue // a text chosen elsewhere
		}
		made[name] = true
		given := keysOf(t, values)
		text := texts[codes[name]]
		var named []string
		for _, match := range regexp.MustCompile(`\{\{(\w+)`).FindAllStringSubmatch(text.Message+text.Hint, -1) {
			named = append(named, match[1])
		}
		slices.Sort(named)
		if named = slices.Compact(named); !slices.Equal(given, named) {
			t.Errorf("%s: %s gets the values %q, and its text names %q", found.file, name, given, named)
		}
	}
	if len(made) == 0 {
		t.Error("no refusal found")
	}
}

// keysOf are the sorted keys of a literal map, and none for nil.
func keysOf(t *testing.T, values ast.Expr) []string {
	t.Helper()
	literal, ok := values.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var keys []string
	for _, element := range literal.Elts {
		switch key := element.(*ast.KeyValueExpr).Key.(type) {
		case *ast.BasicLit:
			name, err := strconv.Unquote(key.Value)
			if err != nil {
				t.Fatal(err)
			}
			keys = append(keys, name)
		case *ast.Ident: // valueLimit is "limit".
			keys = append(keys, strings.ToLower(strings.TrimPrefix(key.Name, "value")))
		}
	}
	slices.Sort(keys)
	return keys
}

// refusalCodes are the codes of i18n by the name of their constant.
func refusalCodes(t *testing.T) map[string]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../i18n/refusals.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	ast.Inspect(file, func(node ast.Node) bool {
		if spec, ok := node.(*ast.ValueSpec); ok && len(spec.Values) == 1 {
			code, unquoteErr := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			if unquoteErr != nil {
				t.Fatal(unquoteErr)
			}
			codes[spec.Names[0].Name] = code
		}
		return true
	})
	return codes
}

// The words of roots are in English only.
func TestOSCausesComeThroughOSCause(t *testing.T) {
	for _, found := range callsIn(t, func(call *ast.CallExpr) bool {
		name, ok := selects(call.Fun, "classify")
		return ok && name == "Cause"
	}) {
		if found.in != "osCause" {
			t.Errorf("%s: %s calls classify.Cause; use osCause", found.file, found.in)
		}
	}
}
