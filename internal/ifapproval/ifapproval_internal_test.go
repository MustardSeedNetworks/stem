// SPDX-License-Identifier: BUSL-1.1

package ifapproval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"
)

func ownStore(t *testing.T) Store {
	t.Helper()
	return Own(filepath.Join(t.TempDir(), FileName))
}

func TestOwnStoreApprovesAndWithdraws(t *testing.T) {
	store := ownStore(t)
	if names, err := store.Approved(); err != nil || len(names) != 0 {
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

// A daemon that does not own the file records through the helper and turns
// each answer into an outcome or a typed error.
func TestApproveThroughTheHelper(t *testing.T) {
	notOwned := ifpolicy.TrustUID(uint32(os.Geteuid()) + 1)
	tests := []struct {
		name        string
		helper      sender
		wantOutcome ifpolicy.Outcome
		wantErr     error
		wantRefusal ifpolicy.Verdict
	}{
		{name: "no helper", wantErr: ErrNeedsOperator},
		{
			name: "helper unavailable",
			helper: func(context.Context, ifpolicy.Request[string]) (ifpolicy.Reply, error) {
				return ifpolicy.Reply{}, ifpolicy.ErrUnavailable
			},
			wantErr: ErrNeedsOperator,
		},
		{
			name: "added",
			helper: func(_ context.Context, req ifpolicy.Request[string]) (ifpolicy.Reply, error) {
				if req.Verb != ifpolicy.VerbAdd || req.Entry != "eth1" {
					t.Errorf("request = %+v, want add eth1", req)
				}
				return ifpolicy.Reply{Verdict: ifpolicy.VerdictAdded}, nil
			},
			wantOutcome: ifpolicy.Added,
		},
		{
			name: "refused",
			helper: func(context.Context, ifpolicy.Request[string]) (ifpolicy.Reply, error) {
				return ifpolicy.Reply{Verdict: ifpolicy.VerdictNotFound, Message: "no eth1"}, nil
			},
			wantRefusal: ifpolicy.VerdictNotFound,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := Store{
				file:   newFile(filepath.Join(t.TempDir(), FileName), notOwned),
				helper: tc.helper,
			}
			if store.Writable() {
				t.Fatal("the store is writable; the test needs one this process does not own")
			}
			got, err := store.Approve(t.Context(), "eth1")
			checkApproval(t, got, err, tc.wantOutcome, tc.wantErr, tc.wantRefusal)
		})
	}
}

func checkApproval(
	t *testing.T,
	got ifpolicy.Outcome,
	err error,
	wantOutcome ifpolicy.Outcome,
	wantErr error,
	wantRefusal ifpolicy.Verdict,
) {
	t.Helper()
	switch {
	case wantErr != nil:
		if !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
	case wantRefusal != "":
		refused, ok := errors.AsType[*RefusedError](err)
		if !ok || refused.Reply.Verdict != wantRefusal {
			t.Fatalf("err = %v, want a %s refusal", err, wantRefusal)
		}
	default:
		if err != nil || got != wantOutcome {
			t.Fatalf("Approve = %s, %v; want %s", got, err, wantOutcome)
		}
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
	if hint := HelperHint(); (runtime.GOOS == "linux") != strings.Contains(hint, SocketUnit) {
		t.Fatalf("HelperHint = %q on %s", hint, runtime.GOOS)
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
