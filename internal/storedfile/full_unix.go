// SPDX-License-Identifier: BUSL-1.1

//go:build unix

package storedfile

import (
	"errors"

	"golang.org/x/sys/unix"
)

// Full reports a write that found no room: a full disk or a used-up quota.
func Full(err error) bool { return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT) }
