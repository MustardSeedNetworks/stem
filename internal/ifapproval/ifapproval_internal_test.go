// SPDX-License-Identifier: BUSL-1.1

package ifapproval

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/ifpolicy"
)

func ownStore(t *testing.T) Store {
	t.Helper()
	return Own(filepath.Join(t.TempDir(), FileName))
}

func TestOwnStoreApprovesAndWithdraws(t *testing.T) {
	store := ownStore(t)
	if names, err := store.Load(); err != nil || len(names) != 0 {
		t.Fatalf("a missing file approves %v (%v), want nothing", names, err)
	}
	for _, want := range []ifpolicy.Outcome{ifpolicy.Added, ifpolicy.Present} {
		got, err := store.Approve(t.Context(), "eth1")
		if err != nil || got != want {
			t.Fatalf("Approve = %s, %v; want %s", got, err, want)
		}
	}
	if ok, err := store.IsApproved("eth1"); err != nil || !ok {
		t.Fatalf("IsApproved(eth1) = %v, %v", ok, err)
	}
	if _, err := store.Remove("eth1"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := store.Remove("eth1"); !errors.Is(err, ifpolicy.ErrAbsent) {
		t.Fatalf("second Remove: %v, want ErrAbsent", err)
	}
	if ok, _ := store.IsApproved("eth1"); ok {
		t.Fatal("eth1 is still approved after Remove")
	}
}

// A malformed file approves nothing rather than whatever lines parse.
func TestMalformedFileApprovesNothing(t *testing.T) {
	store := ownStore(t)
	if err := os.WriteFile(store.Path(), []byte("eth1\neth1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IsApproved("eth1"); !errors.Is(err, ifpolicy.ErrMalformed) {
		t.Fatalf("IsApproved on a file listing eth1 twice: %v, want ErrMalformed", err)
	}
}

func TestCommandIsTheExactCommand(t *testing.T) {
	want := "sudo stem interface approve eth1"
	if runtime.GOOS == "windows" {
		want = "stem interface approve eth1"
	}
	if got := Command("eth1"); got != want {
		t.Fatalf("Command = %q, want %q", got, want)
	}
}

// Only the Linux package has the root helper to turn back on; everywhere the
// command remains.
func TestHelperHintNamesTheHelperOnLinuxOnly(t *testing.T) {
	hint := HelperHint("eth1")
	if (runtime.GOOS == "linux") != strings.Contains(hint, SocketUnit) {
		t.Fatalf("HelperHint = %q on %s", hint, runtime.GOOS)
	}
	if !strings.Contains(hint, "`stem interface approve eth1`") {
		t.Fatalf("HelperHint = %q does not name the command", hint)
	}
}

func TestDefaultPathIsTheOperatorsDirectory(t *testing.T) {
	want := map[string]string{
		"linux":  "/etc/stem/interfaces",
		"darwin": "/usr/local/stem/interfaces",
	}[runtime.GOOS]
	if want != "" && DefaultPath() != want {
		t.Fatalf("DefaultPath = %q, want %q", DefaultPath(), want)
	}
	if Installed().Path() != DefaultPath() {
		t.Fatal("the installed store does not read DefaultPath")
	}
}
