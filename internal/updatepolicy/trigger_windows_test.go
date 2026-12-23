// SPDX-License-Identifier: BUSL-1.1

package updatepolicy_test

import (
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

// A machine that runs the tests has no `Stem Update` task, so asking Windows to
// run it has to fail. Success would mean that nothing was asked.
func TestStartTriggerRunsTheTask(t *testing.T) {
	if err := updatepolicy.StartTrigger(t.Context()); err == nil {
		t.Fatal("StartTrigger succeeded without the task")
	}
}
