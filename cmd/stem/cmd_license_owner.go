// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"errors"
	"fmt"
	"os"
)

// licenseWriteAction is what the CLI must do before a license write it makes
// itself, with no daemon running, into the packaged data directory.
type licenseWriteAction int

const (
	// writeAsIs: the file will be owned by whoever the data directory is owned
	// by, or there is no packaged directory to match.
	writeAsIs licenseWriteAction = iota
	// writeAsOwner: root takes on the directory owner's identity first, so the
	// file is the service account's own, written with that account's authority
	// and no more.
	writeAsOwner
	// writeRefused: neither root nor the owner; a write would leave a file the
	// service cannot read, or land somewhere else, so nothing is written.
	writeRefused
)

var (
	errDataDirOwner = errors.New(
		"run as root or as the stem user: the data directory belongs to the account that runs the service",
	)
	errLicenseLinked = errors.New("is a symbolic link or not a regular file, refusing to write through it")
)

// decideLicenseWrite is the whole ownership rule. euid is the caller's user id
// and dirOwner the data directory's. It is only consulted where file owners are
// user ids: macOS (daemon and data directory both root's) and Windows
// (SYSTEM and Administrators, which the DACL already settles) reach here with
// matching or no owner, so they never switch identity.
func decideLicenseWrite(euid, dirOwner int) licenseWriteAction {
	if euid == dirOwner {
		return writeAsIs
	}
	if euid == 0 {
		return writeAsOwner
	}
	return writeRefused
}

// actAsDataDirOwner is called before the CLI writes into the packaged data
// directory itself, with no daemon running. It refuses a caller who could not
// leave files the service can read, and becomes the directory's owner when that
// caller is root, for the rest of the process.
func actAsDataDirOwner(dataDir string) error {
	ids, known := licenseOwnership(dataDir)
	if !known {
		return nil
	}
	switch decideLicenseWrite(ids.euid, ids.uid) {
	case writeRefused:
		return fmt.Errorf("%w (%s is owned by user id %d)", errDataDirOwner, dataDir, ids.uid)
	case writeAsOwner:
		return becomeUser(ids.uid, ids.gid)
	case writeAsIs:
	}
	return nil
}

// prepareLicenseWrite is called before the CLI writes the license itself: it
// takes on the data directory's owner (actAsDataDirOwner) and refuses a link or
// irregular file at the license path.
func prepareLicenseWrite(path, dataDir string) error {
	if err := actAsDataDirOwner(dataDir); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s %w", path, errLicenseLinked)
	}
	return nil
}
