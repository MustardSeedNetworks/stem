// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/update"
)

func TestWebStatusTellsLaunchdWhenToTryAgain(t *testing.T) {
	halfReplaced := fmt.Errorf("start: %w", update.ErrStateMixed)
	for name, tc := range map[string]struct {
		err  error
		job  string
		want int
	}{
		"half-replaced data under launchd": {halfReplaced, "com.stem", exitOK},
		"half-replaced data by hand":       {halfReplaced, "", exitError},
		"in another job":                   {halfReplaced, "com.stem.update", exitError},
		"any other error under launchd":    {errors.New("listen: address in use"), "com.stem", exitError},
	} {
		t.Run(name, func(t *testing.T) {
			if got := webStatus(tc.err, tc.job); got != tc.want {
				t.Errorf("webStatus = %d, want %d", got, tc.want)
			}
		})
	}
}
