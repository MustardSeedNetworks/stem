// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"os"
	"path/filepath"
	"regexp"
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

// The updater refuses a release without the provenance under the name roots
// gives, so the release workflow must upload it under that one.
func TestReleaseWorkflowNamesTheProvenance(t *testing.T) {
	raw, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	want := updatepolicy.Product().Policy().ProvenanceAsset
	names := regexp.MustCompile(`[\w-]+\.intoto\.jsonl`).FindAllString(string(raw), -1)
	if len(names) == 0 {
		t.Error("release.yml uploads no provenance")
	}
	for _, name := range names {
		if name != want {
			t.Errorf("release.yml has the provenance as %s, and the updater looks for %s", name, want)
		}
	}
}
