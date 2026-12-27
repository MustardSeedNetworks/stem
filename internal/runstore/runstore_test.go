// SPDX-License-Identifier: BUSL-1.1

package runstore_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

func open(t *testing.T, dir string) (*runstore.Store, error) {
	t.Helper()
	trust, err := auth.Trust(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	return runstore.Open(dir, trust)
}

func mustOpen(t *testing.T, dir string) *runstore.Store {
	t.Helper()
	s, err := open(t, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

func record(n int) runstore.Record {
	return runstore.Record{
		ID:          fmt.Sprintf("stem-0a-%d", n),
		TestType:    "rfc2544_throughput",
		Status:      "completed",
		CompletedAt: time.Date(2026, 12, 22, 22, n, 0, 0, time.UTC),
		Result:      json.RawMessage(fmt.Sprintf(`{"bytes":9007199254740993,"n":%d}`, n)),
	}
}

func add(t *testing.T, s *runstore.Store, r runstore.Record) {
	t.Helper()
	save, err := s.Add(r)
	if err != nil {
		t.Fatalf("Add(%s): %v", r.ID, err)
	}
	if err = save(); err != nil {
		t.Fatalf("save %s: %v", r.ID, err)
	}
}

func ids(s *runstore.Store) []string {
	var got []string
	for _, r := range s.List() {
		got = append(got, r.ID)
	}
	return got
}

func TestARunSurvivesReopeningExactly(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "runs")
	add(t, mustOpen(t, dir), record(1))

	reopened := mustOpen(t, dir)
	got, err := reopened.Get("stem-0a-1")
	if err != nil {
		t.Fatal(err)
	}
	// The result is kept as bytes: a counter past 2^53 must not be rounded.
	if string(got.Result) != `{"bytes":9007199254740993,"n":1}` || !got.CompletedAt.Equal(record(1).CompletedAt) {
		t.Errorf("reopened record = %+v, result %s", got.Run, got.Result)
	}
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(filepath.Join(dir, "stem-0a-1.json"))
		if statErr != nil {
			t.Fatal(statErr)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("file mode %o, want 600", info.Mode().Perm())
		}
	}
}

func TestTheRunPastTheLimitRemovesTheOldest(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "runs")
	mustOpen(t, dir)
	for n := range runstore.Limit {
		data, err := storedfile.Encode(storedfile.First(runstore.MaxFileBytes), record(n))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, record(n).ID+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := mustOpen(t, dir)
	if got := ids(s); len(got) != runstore.Limit {
		t.Fatalf("%d runs before the limit is passed, want %d", len(got), runstore.Limit)
	}
	add(t, s, record(runstore.Limit))

	for name, store := range map[string]*runstore.Store{"live": s, "reopened": mustOpen(t, dir)} {
		got := ids(store)
		if len(got) != runstore.Limit || got[0] != fmt.Sprintf("stem-0a-%d", runstore.Limit) ||
			got[len(got)-1] != "stem-0a-1" {
			t.Errorf("%s: %d runs, %s … %s", name, len(got), got[0], got[len(got)-1])
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "stem-0a-0.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the oldest run's file is still there: %v", err)
	}
}

func TestARunIsReadableBeforeItIsWritten(t *testing.T) {
	t.Parallel()
	s := mustOpen(t, filepath.Join(t.TempDir(), "runs"))
	save, err := s.Add(record(1))
	if err != nil {
		t.Fatal(err)
	}
	if got, getErr := s.Get("stem-0a-1"); getErr != nil || len(got.Result) == 0 {
		t.Fatalf("Get before save = %+v, %v", got, getErr)
	}
	if err = s.Delete("stem-0a-1"); err != nil {
		t.Fatal(err)
	}
	if err = save(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get("stem-0a-1"); !errors.Is(err, runstore.ErrNotFound) {
		t.Errorf("a run deleted before its write came back: %v", err)
	}
}

func TestDeleteAndClear(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "runs")
	s := mustOpen(t, dir)
	for n := range 3 {
		add(t, s, record(n))
	}
	if err := s.Delete("stem-0a-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("stem-0a-1"); !errors.Is(err, runstore.ErrNotFound) {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}
	if got := ids(mustOpen(t, dir)); len(got) != 2 || got[0] != "stem-0a-2" || got[1] != "stem-0a-0" {
		t.Errorf("after Delete: %v", got)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if live, reopened := ids(s), ids(mustOpen(t, dir)); len(live)+len(reopened) != 0 {
		t.Errorf("after Clear: live %v, reopened %v", live, reopened)
	}
}

func TestARefusedFileCostsOnlyItsRun(t *testing.T) {
	t.Parallel()
	source := filepath.Join(t.TempDir(), "runs")
	add(t, mustOpen(t, source), record(2))
	for name, content := range storedfiletest.RefusedAt(t, filepath.Join(source, "stem-0a-2.json")) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "runs")
			add(t, mustOpen(t, dir), record(1))
			path := filepath.Join(dir, "stem-0a-2.json")
			storedfiletest.Put(t, path, content)
			s, err := open(t, dir)
			if err == nil || !strings.Contains(err.Error(), "stem-0a-2") {
				t.Errorf("Open = %v, want the run named", err)
			}
			if got := ids(s); len(got) != 1 || got[0] != "stem-0a-1" || s.Unread() != 1 {
				t.Errorf("runs = %v and %d left out, want the readable one and 1", got, s.Unread())
			}
			add(t, s, record(3))
			if err = s.Clear(); err != nil {
				t.Fatal(err)
			}
			storedfiletest.Unchanged(t, path, content)
		})
	}
}

func TestAnUnusableDirectoryStillKeepsRunsInMemory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "runs")
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := open(t, dir)
	if err == nil {
		t.Fatal("Open accepted a file as its directory")
	}
	save, err := s.Add(record(1))
	if err != nil {
		t.Fatal(err)
	}
	if err = save(); err == nil {
		t.Error("the failed write was not reported")
	}
	if _, err = s.Get("stem-0a-1"); err != nil {
		t.Errorf("the unwritten run is not readable: %v", err)
	}
}

func TestAnIDThatIsNotAFileNameIsRefused(t *testing.T) {
	t.Parallel()
	s := mustOpen(t, filepath.Join(t.TempDir(), "runs"))
	for _, id := range []string{"", "../auth/credentials", "a/b", "A", "a.json"} {
		r := record(1)
		r.ID = id
		if _, err := s.Add(r); err == nil {
			t.Errorf("Add accepted ID %q", id)
		}
		if _, err := s.Get(id); !errors.Is(err, runstore.ErrNotFound) {
			t.Errorf("Get(%q) = %v, want ErrNotFound", id, err)
		}
	}
}
