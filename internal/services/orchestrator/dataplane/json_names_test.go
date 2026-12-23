// SPDX-License-Identifier: BUSL-1.1

package dataplane_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
)

// A result's data goes out in API answers, exports and backups as it is, so
// each of its fields has a camelCase JSON name of its own. Without one, the name
// would be the Go field's, and renaming the field would break whoever reads it.
func TestEveryMeasurementFieldHasAJSONName(t *testing.T) {
	results := []modtypes.Judged{
		&dataplane.ThroughputResultCLI{},
		dataplane.LatencyResults{},
		dataplane.FrameLossResults{},
		&dataplane.BackToBackResultCLI{}, &dataplane.RecoveryResultCLI{}, &dataplane.ResetResultCLI{},
		&dataplane.Y1564ConfigResult{}, &dataplane.Y1564PerfResult{}, &dataplane.Y1564FullResult{},
		&dataplane.MEFConfigResult{}, &dataplane.MEFPerfResult{}, &dataplane.MEFFullResult{},
		&dataplane.RFC2889ForwardingResult{}, &dataplane.RFC2889BroadcastResult{},
		&dataplane.PathThroughputResult{}, &dataplane.PathRTTResult{},
		&dataplane.TSNLatencyResult{}, &dataplane.TrafficGenResult{}, &dataplane.ProbeResult{},
	}
	listed := map[string]bool{}
	seen := map[reflect.Type]bool{}
	for _, result := range results {
		typ := reflect.TypeOf(result)
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		listed[typ.Name()] = true
		requireJSONNames(t, typ, seen)
	}
	if got, want := slices.Sorted(maps.Keys(listed)), judgedTypes(t); !slices.Equal(got, want) {
		t.Errorf("this test looks at %v\nbut the package's results are %v", got, want)
	}
}

func requireJSONNames(t *testing.T, typ reflect.Type, seen map[reflect.Type]bool) {
	t.Helper()
	containers := []reflect.Kind{reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map}
	if slices.Contains(containers, typ.Kind()) {
		requireJSONNames(t, typ.Elem(), seen)
		return
	}
	if typ.Kind() != reflect.Struct || seen[typ] {
		return
	}
	seen[typ] = true
	camelCase := regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
	for field := range typ.Fields() {
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		// An embedded struct has no name of its own: its fields stand among the others.
		inlined := field.Anonymous && name == ""
		if name != "-" && !inlined && !camelCase.MatchString(name) {
			t.Errorf("%s.%s has the JSON name %q, want one in camelCase", typ.Name(), field.Name, name)
		}
		requireJSONNames(t, field.Type, seen)
	}
}

// judgedTypes are the package's types with a Judge method, which is what makes
// one a result's data.
func judgedTypes(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		for _, decl := range file.Decls {
			method, ok := decl.(*ast.FuncDecl)
			if !ok || method.Recv == nil || method.Name.Name != "Judge" {
				continue
			}
			receiver := method.Recv.List[0].Type
			if star, isPointer := receiver.(*ast.StarExpr); isPointer {
				receiver = star.X
			}
			if name, isName := receiver.(*ast.Ident); isName {
				names = append(names, name.Name)
			}
		}
	}
	slices.Sort(names)
	return names
}
