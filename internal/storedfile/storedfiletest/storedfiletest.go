// SPDX-License-Identifier: BUSL-1.1

// Package storedfiletest damages the files Stem keeps, for the tests of what reads them.
package storedfiletest

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Refused makes of valid, a file in format 1, each kind of file that Stem must refuse.
func Refused(tb testing.TB, valid []byte) map[string][]byte {
	tb.Helper()
	number := []byte(`"format":1`)
	if bytes.Count(valid, number) != 1 {
		tb.Fatalf("not a file in format 1: %s", valid)
	}
	with := func(other string) []byte { return bytes.Replace(valid, number, []byte(other), 1) }
	return map[string][]byte{
		"empty":            nil,
		"half":             valid[:len(valid)/2],
		"not JSON":         []byte("format=1"),
		"two objects":      append(bytes.Clone(valid), valid...),
		"no number":        with(`"no_format":1`),
		"a wrong number":   with(`"format":0`),
		"a text as number": with(`"format":"1"`),
		"a later version":  with(`"format":2`),
		"an unknown field": with(`"format":1,"added_by_hand":true`),
	}
}

// RefusedAt is [Refused] of the file at path.
func RefusedAt(tb testing.TB, path string) map[string][]byte {
	tb.Helper()
	valid, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return Refused(tb, valid)
}

// Put writes content over the file at path.
func Put(tb testing.TB, path string, content []byte) {
	tb.Helper()
	if err := os.WriteFile(path, content, 0o600); err != nil {
		tb.Fatal(err)
	}
}

// Unchanged fails the test unless the file at path still holds content.
func Unchanged(tb testing.TB, path string, content []byte) {
	tb.Helper()
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, content) {
		tb.Errorf("the refused file is now %q, %v; want %q", now, err, content)
	}
}

// SetAside fails the test unless content is kept beside the file at path.
func SetAside(tb testing.TB, path string, content []byte) {
	tb.Helper()
	kept, err := filepath.Glob(path + ".unread-*")
	if err != nil || len(kept) != 1 {
		tb.Fatalf("kept beside the new file: %v, %v; want one", kept, err)
	}
	Unchanged(tb, kept[0], content)
}
