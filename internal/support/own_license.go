// SPDX-License-Identifier: BUSL-1.1

package support

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	fnd "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

// errOnlyLicense reports an archive with a license and nothing else, which stays out.
var errOnlyLicense = errors.New("nothing to restore: the backup holds only a license that does not work here, " +
	"and this computer's license stays")

// LoadLicense reads the license in dir with the trust that the data directory needs: root
// has to trust the service account there. It must not write.
type LoadLicense func(dir string) (*license.Manager, error)

// ownLicense is what stage has to know to leave this computer's license alone.
type ownLicense struct {
	file    []byte // nil if there is none to keep
	load    LoadLicense
	scratch string // a directory only this account can change, for a look at the archive's
	// replaced is that the archive's, which works here and is another one, takes its place.
	replaced bool
	// foreign is that the archive's belongs to another computer, and there is none to keep.
	foreign bool
	// unchecked is that nobody could tell whose the archive's is, and there is none to keep.
	unchecked bool
}

// readOwnLicense finds a license that belongs to this computer. An expired one does, and so
// does one that a later version wrote. A damaged one is no loss.
func readOwnLicense(root *os.Root, dataDir, scratch string, load LoadLicense) (*ownLicense, error) {
	own := &ownLicense{load: load, scratch: scratch}
	manager, err := load(dataDir)
	if err != nil {
		return nil, fmt.Errorf("check the license on this computer: %w", err)
	}
	if status := manager.LoadStatus(); status == fnd.StatusMissing || status == fnd.StatusMalformed {
		return own, nil
	}
	own.file, err = readForBackup(root, license.FileName)
	if errors.Is(err, fs.ErrNotExist) { // the manager could not look into the directory
		return own, nil
	}
	return own, err
}

// better returns the content of an archived file to put in the place of what is here. It
// reports false for a license that gives nothing on this computer, which has its own.
func (o *ownLicense) better(name string, archived io.Reader) (io.Reader, bool, error) {
	if name != license.FileName {
		return archived, true, nil
	}
	data, err := io.ReadAll(archived) // supportbundle bounds it
	if err != nil {
		return nil, false, err
	}
	if bytes.Equal(data, o.file) {
		return bytes.NewReader(data), true, nil
	}
	works, foreign, err := o.look(data)
	if o.file == nil {
		// There is nothing to lose here, and the rest of the backup is needed.
		if o.foreign, o.unchecked = foreign, err != nil; o.unchecked {
			logging.Warn("the license in the backup could not be checked",
				"event", "restore.license_unchecked", "error", err)
		}
		return bytes.NewReader(data), true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("could not check the license in the backup: %w", err)
	}
	o.replaced = works
	return bytes.NewReader(data), works, nil
}

// look reports whether the license file data gives anything on this computer, and whether
// it was made on another one.
func (o *ownLicense) look(data []byte) (bool, bool, error) {
	dir, err := os.MkdirTemp(o.scratch, "license-")
	if err != nil {
		return false, false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err = os.WriteFile(filepath.Join(dir, license.FileName), data, archiveFileMode); err != nil {
		return false, false, err
	}
	manager, err := o.load(dir)
	if err != nil {
		return false, false, err
	}
	if manager.LoadStatus() == fnd.StatusUnreadable && !storedfile.Later(manager.LoadError()) {
		return false, false, manager.LoadError()
	}
	reject, rejected := errors.AsType[*fnd.RejectError](manager.LoadError())
	foreign := rejected && reject.Reason == fnd.ReasonWrongDevice
	return manager.IsActivated() || manager.IsTrialValid(), foreign, nil
}
