// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// Undoing an update must not undo who may sign in. The names are the daemon's
// own, so one that moves is noticed here.
func TestUndoingAnUpdateKeepsWhoMaySignIn(t *testing.T) {
	product := updatepolicy.Product()
	if err := product.Validate(); err != nil {
		t.Fatal(err)
	}
	paths, err := auth.PathsFor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		filepath.Base(paths.Store), filepath.Base(paths.Setup), filepath.Base(paths.Recovery),
		"api-tokens", "campaigns", ifapproval.FileName,
	} {
		if !slices.Contains(product.KeepOnRollback, name) {
			t.Errorf("%s goes back to an older state when an update is undone", name)
		}
	}
}

// StartTrigger runs the task by the name the MSI gives it, in CI and in the release.
func TestTheInstallerNamesTheTask(t *testing.T) {
	want := "update-task-name: " + updatepolicy.WindowsUpdateTask + "\n"
	for _, workflow := range []string{"ci.yml", "release.yml"} {
		raw, err := os.ReadFile("../../.github/workflows/" + workflow)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s does not build the MSI with %q", workflow, want)
		}
	}
}
