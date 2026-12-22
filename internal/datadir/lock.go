// SPDX-License-Identifier: BUSL-1.1

// Package datadir locks the daemon's data directory without taking files away
// from the account that runs the service.
package datadir

import (
	"errors"
	"fmt"

	"github.com/MustardSeedNetworks/roots/pkg/instance"
)

// Acquire takes the instance lock on dir. Root may take it on a directory
// that belongs to the service account (stem backup, stem restore), and a lock
// file root creates there would be one the service cannot open, so it could
// not start: the file is handed to the directory's owner.
func Acquire(dir string) (*instance.Lock, error) {
	lock, err := instance.Acquire(dir)
	if err != nil {
		return nil, err
	}
	if err = handToOwner(dir, instance.LockFileName); err != nil {
		return nil, errors.Join(fmt.Errorf("give the instance lock to the service account: %w", err), lock.Release())
	}
	return lock, nil
}
