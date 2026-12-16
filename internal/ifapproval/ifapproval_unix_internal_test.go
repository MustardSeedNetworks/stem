// SPDX-License-Identifier: BUSL-1.1

//go:build unix

package ifapproval

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"
)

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
