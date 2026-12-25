// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/hostservice"
	"github.com/MustardSeedNetworks/roots/pkg/update"
)

func TestWebStatusSaysWhenToTryAgain(t *testing.T) {
	halfReplaced := fmt.Errorf("start: %w", update.ErrStateMixed)
	moved := fmt.Errorf("start: %w", hostservice.ErrMovedData)
	for name, tc := range map[string]struct {
		err  error
		job  string
		want int
	}{
		"half-replaced data under launchd": {halfReplaced, "com.stem", exitOK},
		"half-replaced data by hand":       {halfReplaced, "", webNeedsOperator},
		"in another job":                   {halfReplaced, "com.stem.update", webNeedsOperator},
		"moved data under launchd":         {moved, "com.stem", exitOK},
		"moved data under systemd":         {moved, "", webNeedsOperator},
		"any other error":                  {errors.New("listen: address in use"), "", exitError},
		"any other error under launchd":    {errors.New("listen: address in use"), "com.stem", exitError},
	} {
		t.Run(name, func(t *testing.T) {
			if got := webStatus(tc.err, tc.job); got != tc.want {
				t.Errorf("webStatus = %d, want %d", got, tc.want)
			}
		})
	}
}
