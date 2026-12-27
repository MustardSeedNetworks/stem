// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"errors"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// TestTheUpdaterOnThisHost asks the real system for what the package installs to
// start the updater. CI sets STEM_TEST_UPDATER where no Stem is installed;
// TestUpdateReplacesTheInstalledPackage asks where it is.
func TestTheUpdaterOnThisHost(t *testing.T) {
	if os.Getenv("STEM_TEST_UPDATER") != "missing" {
		t.Skip("set STEM_TEST_UPDATER=missing where no Stem is installed")
	}
	err := checkUpdater(t)
	name := map[string]string{
		"linux": "stem-update.path", "darwin": "com.stem.update", "windows": updatepolicy.WindowsUpdateTask,
	}[runtime.GOOS]
	down, ok := errors.AsType[*update.StarterError](err)
	if !ok || down.State != update.StarterMissing || down.Name != name {
		t.Fatalf("Check() = %v, want %s missing", err, name)
	}
	if runtime.GOOS != "windows" {
		return
	}
	// A task that is not there cannot be started either, and the page shows both commands.
	err = update.NewStarter(updatepolicy.Product(), slog.New(slog.DiscardHandler)).Start(t.Context())
	down, ok = errors.AsType[*update.StarterError](err)
	if !ok || down.State != update.StarterFailed || down.Fix == "" || down.Log == "" {
		t.Fatalf("Start() = %+v, want failed with both commands", err)
	}
}

func checkUpdater(t *testing.T) error {
	t.Helper()
	var log strings.Builder
	err := update.NewStarter(updatepolicy.Product(), slog.New(slog.NewTextHandler(&log, nil))).Check(t.Context())
	if log.Len() > 0 {
		t.Errorf("the system gave no answer: %s", log.String())
	}
	return err
}
