// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"path/filepath"
	"slices"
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
		"api-tokens", ifapproval.FileName,
	} {
		if !slices.Contains(product.KeepOnRollback, name) {
			t.Errorf("%s goes back to an older state when an update is undone", name)
		}
	}
}
