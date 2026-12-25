// SPDX-License-Identifier: BUSL-1.1

package dataplane_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A reflector answers the signatures in STEM_TEST_SIGNATURES, on the MSN profile
// too. A test whose frames carry another one gets nothing back, so each signature
// that a test master uses must be in it. The broadcast ones are the exception: a
// reflector answers those only in a paired session.
func TestEverySignatureStemSendsIsAnswered(t *testing.T) {
	const root = "../../.."
	name := regexp.MustCompile(`\b[A-Z0-9_]+_SIGNATURE\b`)
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	_, list, found := strings.Cut(
		read(filepath.Join(root, "include/stem_signatures.h")),
		"#define STEM_TEST_SIGNATURES(X)",
	)
	if !found {
		t.Fatal("stem_signatures.h does not define STEM_TEST_SIGNATURES")
	}
	answered := append(name.FindAllString(list, -1), "BROADCAST_SIGNATURE", "BROADCAST_ANSWER_SIGNATURE")

	used := 0
	for _, dir := range []string{"src/dataplane", "internal/services/orchestrator/dataplane"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !slices.Contains([]string{".c", ".h", ".go"}, filepath.Ext(path)) {
				return err
			}
			for _, signature := range name.FindAllString(read(path), -1) {
				used++
				if !slices.Contains(answered, signature) {
					t.Errorf("%s sends %s, which is not in STEM_TEST_SIGNATURES", path, signature)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if used == 0 {
		t.Error("found no signature in the test master's code")
	}
}
