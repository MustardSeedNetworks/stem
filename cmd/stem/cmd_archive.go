// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
)

// archiveStamp is the timestamp in a default archive name.
const archiveStamp = "20060102T150405Z"

// createArchive creates the output file for a backup or bundle and returns its
// path. Both carry credentials, so only the operator and the system's
// administrators can open it, whatever the directory grants, and output must not
// exist: overwriting an earlier archive on a typo would destroy the only copy.
// Without an output it goes to the current directory, named by prefix and the time,
// with a number behind it if another took the name in that second.
func createArchive(output, prefix string, now time.Time) (*os.File, string, error) {
	if output == "" {
		stem := prefix + "-" + now.UTC().Format(archiveStamp)
		file, path, err := securedir.CreateNextFile(stem, ".tar.gz", serviceDirs().all())
		if err != nil {
			return nil, "", fmt.Errorf("create %s.tar.gz: %w", stem, err)
		}
		return file, path, nil
	}
	file, err := securedir.CreateFile(output, serviceDirs().all())
	if err != nil {
		return nil, "", fmt.Errorf("create %s: %w", output, err)
	}
	return file, output, nil
}

// writeArchive creates the archive that createArchive names, fills it with write
// and returns its path. A half-written archive is removed on failure: an operator
// must never keep a truncated backup believing it complete.
func writeArchive(output, prefix string, now time.Time, write func(*os.File) error) (string, error) {
	file, path, err := createArchive(output, prefix, now)
	if err != nil {
		return "", err
	}
	if writeErr := write(file); writeErr != nil {
		_ = file.Close()
		_ = removeArchive(path)
		return "", writeErr
	}
	if closeErr := file.Close(); closeErr != nil {
		_ = removeArchive(path)
		return "", fmt.Errorf("close %s: %w", path, closeErr)
	}
	return path, nil
}

func removeArchive(path string) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return root.Remove(filepath.Base(path))
}

// openArchive opens an archive to read, through an [os.Root] on its directory.
func openArchive(path string) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("open the directory for %s: %w", path, err)
	}
	defer func() { _ = root.Close() }()

	file, err := root.Open(filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return file, nil
}
