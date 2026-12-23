// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every exported field in this package's types has a JSON name of its own: they
// are what requests and answers are made of. The casing is the json-casing
// check's.
func TestEveryAPIFieldHasAJSONName(t *testing.T) {
	// These never leave the process.
	internalOnly := []string{"ListenAddr", "OperationBodies", "runFailure", "runPlan"}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	structs := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			spec, ok := node.(*ast.TypeSpec)
			if !ok {
				return true
			}
			body, isStruct := spec.Type.(*ast.StructType)
			if !isStruct || slices.Contains(internalOnly, spec.Name.Name) {
				return true
			}
			structs++
			for _, name := range fieldsWithoutJSONName(body) {
				t.Errorf("%s: %s.%s has no JSON name", entry.Name(), spec.Name.Name, name)
			}
			return true
		})
	}
	if structs < 50 {
		t.Errorf("found %d structs, so this no longer reads the package", structs)
	}
}

func fieldsWithoutJSONName(body *ast.StructType) []string {
	var names []string
	for _, field := range body.Fields.List {
		if field.Tag != nil && strings.Contains(field.Tag.Value, `json:"`) {
			continue
		}
		for _, name := range field.Names {
			if name.IsExported() {
				names = append(names, name.Name)
			}
		}
	}
	return names
}
