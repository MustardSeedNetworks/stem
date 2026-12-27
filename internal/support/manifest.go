// SPDX-License-Identifier: BUSL-1.1

package support

import (
	"errors"
	"fmt"
	"io"

	"github.com/MustardSeedNetworks/roots/pkg/supportbundle"

	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

// backupManifestName is the first member of every backup.
const backupManifestName = "backup.json"

const maxBackupManifestBytes = 4 << 10

// LeftOut is how many files were left out of a backup.
type LeftOut struct {
	// Runs and campaigns that Stem could not read: a later version wrote them, or they are
	// damaged.
	Runs      int `json:"runs"`
	Campaigns int `json:"campaigns"`
	// SetAside are files that Stem had set aside, and that did not fit. The newest are kept.
	SetAside int `json:"setAside"`
	// License is that the license file is of no use on the computer the backup is of: it
	// belongs to another one, or it is damaged. Its key can be entered again.
	License bool `json:"license"`
	// OldLicenses are license files that Stem had set aside when a key was entered.
	OldLicenses int `json:"oldLicenses"`
}

// backupManifest numbers the layout of a backup. It has no time in it: two backups of
// unchanged state are the same.
//
// Its number goes up when that of any file in a backup does: a restore then refuses as a
// whole what this version could not use. A test holds the numbers side by side.
type backupManifest struct {
	LeftOut LeftOut `json:"leftOut"`
}

func backupManifestKind() storedfile.Kind { return storedfile.First(maxBackupManifestBytes) }

// ErrLaterBackup reports a backup that a later version of Stem made.
var ErrLaterBackup = errors.New("a later version of Stem made this backup: restore it with that version")

// readBackupManifest reads the first member of an archive.
func readBackupManifest(first supportbundle.Entry) (LeftOut, error) {
	if first.Name != backupManifestName {
		return LeftOut{}, fmt.Errorf("%w: it does not begin with %s: a version before backups had a number made it, "+
			"or it is no stem backup", supportbundle.ErrArchive, backupManifestName)
	}
	data, err := io.ReadAll(io.LimitReader(first.Body, maxBackupManifestBytes+1))
	if err != nil {
		return LeftOut{}, err
	}
	manifest, err := storedfile.Decode[backupManifest](backupManifestKind(), backupManifestName, data)
	switch {
	case storedfile.Later(err):
		return LeftOut{}, ErrLaterBackup
	case err != nil:
		return LeftOut{}, fmt.Errorf("%w: %w", supportbundle.ErrArchive, err)
	}
	return manifest.LeftOut, nil
}
