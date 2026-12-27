// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"
	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// newest is a source with one release, and a download that verifies.
type newest string

func (tag newest) Latest(context.Context) (string, error) { return string(tag), nil }

func (newest) Open(context.Context, string, string) (io.ReadCloser, error) {
	return nil, errors.New("not used")
}

func (newest) Fetch(_ context.Context, _ release.Source, tag, asset, dir string) (string, error) {
	path := filepath.Join(dir, asset)
	return path, os.WriteFile(path, []byte(tag), 0o600)
}

func (newest) Verify(string, string, string) error { return nil }

// noPackage installs nothing: only what the update does to the data counts here.
type noPackage struct{}

func (noPackage) Name() string { return "none" }

func (noPackage) Asset(version, _ string) (string, error) { return "stem-" + version, nil }

func (noPackage) Apply(context.Context, string) error { return nil }

func (noPackage) Reapply(context.Context, string) error { return nil }

func (noPackage) Stop(context.Context) error { return nil }

func (noPackage) Start(context.Context) error { return nil }

func (noPackage) Down(context.Context) (bool, error) { return false, nil }

func (noPackage) Restarts(context.Context) (int, error) { return 0, nil }

// updatable is a data directory, and Stem's update policy with the real updater.
type updatable struct {
	dir     string
	updater *update.Updater
	healthy bool
}

func newUpdatable(t *testing.T) *updatable {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "stem")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeResults(t, dir, "before the update")
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	// An update writes the installed program's folder out; it must not be this computer's.
	product := updatepolicy.Product()
	product.DarwinBinary, product.LaunchdLabel = filepath.Join(filepath.Dir(dir), "stem-program"), "stem.test"
	u := &updatable{dir: dir, healthy: true}
	u.updater = &update.Updater{
		Product: product, Verifier: newest("v0.2.0"), Source: newest("v0.2.0"), Method: noPackage{},
		DataDir: dir, LockDir: dir, DataDirTrust: trust, Running: "0.1.0", GOARCH: "amd64",
		Health: func(_ context.Context, version string) error {
			if version == "0.2.0" && !u.healthy {
				return errors.New("not healthy")
			}
			return nil
		},
		HealthTimeout: 50 * time.Millisecond,
		Log:           slog.New(slog.DiscardHandler),
	}
	return u
}

func (u *updatable) update(t *testing.T) {
	t.Helper()
	if got, err := u.updater.Run(t.Context()); err != nil || got != "0.2.0" {
		t.Fatalf("update = %q, %v", got, err)
	}
	u.updater.Running = "0.2.0"
	writeResults(t, u.dir, "after the update")
}

func (u *updatable) rollBack(t *testing.T) {
	t.Helper()
	if err := update.SaveRequest(u.dir, update.Request{
		Action: update.ActionRollback, Trigger: update.TriggerRequest, RequestedAt: time.Now(),
		By: "admin", Version: "0.1.0",
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := u.updater.Run(t.Context()); err != nil || got != "0.1.0" {
		t.Fatalf("rollback = %q, %v", got, err)
	}
	u.requireRestored(t)
}

// requireRestored proves that the data went back, or a license that stayed would
// say nothing.
func (u *updatable) requireRestored(t *testing.T) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(u.dir, "results"))
	if err != nil || string(got) != "before the update" {
		t.Fatalf("results = %q, %v; the data did not go back", got, err)
	}
}

func writeResults(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "results"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func useTrialAndRemoveIt(t *testing.T, mgr *license.Manager) {
	t.Helper()
	if res := mgr.StartTrial(); !res.Success {
		t.Fatal(res.Message)
	}
	if err := mgr.Deactivate(); err != nil {
		t.Fatal(err)
	}
}

func requireNoTrial(t *testing.T, when string, mgr *license.Manager) {
	t.Helper()
	if mgr.TrialAvailable() {
		t.Errorf("%s: a trial is offered again", when)
	}
	if res := mgr.StartTrial(); res.Success || res.Reason != fndlicense.ReasonTrialUsed {
		t.Errorf("%s: a new trial: %+v", when, res)
	}
}

// A trial that was removed stays used through an update, a rollback, and an update
// that failed and was undone.
func TestARemovedTrialStaysUsedThroughUpdates(t *testing.T) {
	issuer := licensetest.NewIssuer(t)

	t.Run("removed before the update", func(t *testing.T) {
		u := newUpdatable(t)
		useTrialAndRemoveIt(t, issuer.Manager(t, u.dir))
		u.update(t)
		requireNoTrial(t, "after the update", issuer.Manager(t, u.dir))
		u.rollBack(t)
		requireNoTrial(t, "after the rollback", issuer.Manager(t, u.dir))
	})
	t.Run("removed after the update", func(t *testing.T) {
		u := newUpdatable(t)
		u.update(t)
		useTrialAndRemoveIt(t, issuer.Manager(t, u.dir))
		u.rollBack(t)
		requireNoTrial(t, "after the rollback", issuer.Manager(t, u.dir))
	})
	t.Run("the update fails", func(t *testing.T) {
		u := newUpdatable(t)
		useTrialAndRemoveIt(t, issuer.Manager(t, u.dir))
		u.healthy = false
		if _, err := u.updater.Run(t.Context()); err == nil {
			t.Fatal("the update did not fail")
		}
		u.requireRestored(t)
		requireNoTrial(t, "after the failed update", issuer.Manager(t, u.dir))
	})
}

// A key entered after a removal is in force after a rollback, whether the update was
// installed before the removal or after it.
func TestARollbackKeepsAKeyEnteredAfterARemoval(t *testing.T) {
	issuer := licensetest.NewIssuer(t)
	key := issuer.Key(t, license.TierProfessional, time.Time{})
	for name, removedFirst := range map[string]bool{"removed before the update": true, "removed after the update": false} {
		t.Run(name, func(t *testing.T) {
			u := newUpdatable(t)
			if removedFirst {
				useTrialAndRemoveIt(t, issuer.Manager(t, u.dir))
			}
			u.update(t)
			if !removedFirst {
				useTrialAndRemoveIt(t, issuer.Manager(t, u.dir))
			}
			if res := issuer.Manager(t, u.dir).Activate(key); !res.Success {
				t.Fatal(res.Message)
			}
			u.rollBack(t)
			mgr := issuer.Manager(t, u.dir)
			if state := mgr.GetState(); !mgr.IsActivated() || state.LicenseKey != key ||
				license.EffectiveTier(mgr) != license.TierProfessional {
				t.Errorf("the key is gone after the rollback: %v, %v", mgr.LoadStatus(), mgr.LoadError())
			}
		})
	}
}
