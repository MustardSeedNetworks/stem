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
// that a test master uses must be in it. Three are the exception, and must stay out of
// it: a reflector answers a broadcast frame only in a paired session and never an
// answer to one, and in a two-way test each end sends frames of its own.
func TestEverySignatureStemSendsIsAnswered(t *testing.T) {
	const root = "../../.."
	header := filepath.Join(root, "include/stem_signatures.h")
	_, list, found := strings.Cut(readFile(t, header), "#define STEM_TEST_SIGNATURES(X)")
	if !found {
		t.Fatal("stem_signatures.h does not define STEM_TEST_SIGNATURES")
	}
	answered := signatureName.FindAllString(list, -1)
	known := slices.Clone(answered)
	for _, signature := range []string{"BROADCAST_SIGNATURE", "BROADCAST_ANSWER_SIGNATURE", "TWOWAY_SIGNATURE"} {
		if slices.Contains(answered, signature) {
			t.Errorf("every reflector would answer %s", signature)
		}
		known = append(known, signature)
	}

	used := 0
	for _, dir := range []string{"src/dataplane", "internal/services/orchestrator/dataplane"} {
		for path, signatures := range signaturesBelow(t, filepath.Join(root, dir)) {
			used += len(signatures)
			for _, signature := range signatures {
				if !slices.Contains(known, signature) {
					t.Errorf("%s sends %s, which is not in STEM_TEST_SIGNATURES", path, signature)
				}
			}
		}
	}
	if used == 0 {
		t.Error("found no signature in the test master's code")
	}
}

var signatureName = regexp.MustCompile(`\b[A-Z0-9_]+_SIGNATURE\b`)

// signaturesBelow is what each C and Go file below dir names.
func signaturesBelow(t *testing.T, dir string) map[string][]string {
	t.Helper()
	named := map[string][]string{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err == nil && slices.Contains([]string{".c", ".h", ".go"}, filepath.Ext(path)) {
			named[path] = signatureName.FindAllString(readFile(t, path), -1)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return named
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
