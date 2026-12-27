// SPDX-License-Identifier: BUSL-1.1

package storedfile

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Full reports a write that found no room: a full disk or a used-up quota.
func Full(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}
