// SPDX-License-Identifier: BUSL-1.1

package ifapproval

import (
	"fmt"
	"os"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
)

// Like Stem's main: on Windows an approvals file whose owner is the
// administrator's own account is refused.
func TestMain(m *testing.M) {
	if err := securedir.OwnFilesAsAdministrators(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
