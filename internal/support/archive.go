// SPDX-License-Identifier: BUSL-1.1

// Package support implements the operator-facing recovery and diagnostics
// surfaces: a backup of the daemon's state, its restore, and a support bundle
// that carries diagnostics with every credential removed.
//
// A backup carries the files the daemon itself keeps in its data directory and
// nothing it regenerates: the administrator credential store (the sealed
// account and the key that opens it), the reflector and update settings, the
// device list, the TLS pair, the report signing key, the activation state and the run
// history. The published descriptor stays out: the daemon writes it at every start. So do
// the files it cannot use, except those that were set aside. The instance lock, the run lock and the first-run and recovery
// tokens stay out, both ways. They belong to a running process or grant access
// by themselves, and a backup that carried them would turn a stolen archive
// into a stolen admin session. So do the API tokens: an old list would bring a
// revoked one back, so a restore removes every token and new ones are created.
package support

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/fileformat"
	"github.com/MustardSeedNetworks/roots/pkg/instance"
	fnd "github.com/MustardSeedNetworks/roots/pkg/license"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/supportbundle"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/report"
	"github.com/MustardSeedNetworks/stem/internal/runstore"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/updatepolicy"
)

var (
	// ErrNothingToBackUp reports a data directory with no stem state in it,
	// which almost always means the wrong directory was named.
	ErrNothingToBackUp = errors.New("no stem state found")

	// ErrEmptyArchive reports an archive that holds no stem state to restore.
	ErrEmptyArchive = errors.New("archive holds no stem state")

	// ErrDaemonRunning reports a restore refused because a daemon holds the
	// data directory.
	ErrDaemonRunning = errors.New("the daemon is running")
)

// stateFiles are the single files a backup carries, relative to the data
// directory.
func stateFiles() []string {
	return []string{
		license.FileName,
		SignIn,
		"auth/credential.key",
		ReflectorSettings,
		pairing.File,
		update.SettingsName,
		device.FileName,
		linkspeed.FileName,
		report.KeyRelPath,
	}
}

// SignIn is the file of the administrator's account, whose key lies beside it.
const SignIn = "auth/credentials.sealed"

// ReflectorSettings is the file of the reflector's settings.
const ReflectorSettings = "reflector.json"

// MaxReflectorBytes bounds that file; a real one is a few hundred bytes.
const MaxReflectorBytes = 64 << 10

// stateDir is the one directory a backup carries recursively: the daemon's
// own TLS pair.
const stateDir = "certs"

// tlsKey is the daemon's private key. On Windows only the service may read it,
// and the daemon replaces the pair when it finds a key anyone else can.
const tlsKey = stateDir + "/server.key"

// archiveFileMode is what every file is restored as. The data directory is the
// service account's alone, and the daemon refuses a descriptor or credential
// anyone else could read, so a mode wider than this would break the restored
// daemon rather than make the archive more portable.
const archiveFileMode = 0o600

// What a restore will expand, so a crafted archive cannot fill the disk. A
// real backup holds a handful of files, each well under a megabyte, and the
// runs, a few kilobytes per test each. Backup keeps to the same limits, so that
// what it writes can be restored.
const (
	megabyte      = 1 << 20
	maxAsides     = 100
	maxAsideBytes = 16 * megabyte
	maxEntries    = 257 + device.MaxDevices + maxAsides + runstore.Limit + campaign.Limit
	maxEntryBytes = runstore.MaxFileBytes
	maxRunBytes   = 512 * megabyte
	maxTotalBytes = 64*megabyte + maxAsideBytes + maxRunBytes + campaign.Limit*campaign.MaxFileBytes
)

// managed reports whether name, a slash-separated path relative to the data
// directory, is part of what a backup carries.
func managed(name string) bool {
	return isSettings(name) || isSettings(setAsideFrom(name)) ||
		strings.HasPrefix(name, stateDir+"/") || isRun(name) || isCampaign(name)
}

func isSettings(name string) bool {
	return slices.Contains(stateFiles(), name) || isDevicePairing(name)
}

// setAsideFrom is the file that Stem set aside as name, or "". A person may still want it,
// so a backup carries it like the original.
func setAsideFrom(name string) string {
	return parseAside(name).original
}

// aside is a file that was set aside, by its name.
type aside struct {
	name, original string
	when           string
	number         int // of the files that were set aside in one second
}

// asideName is a name that fileformat gives.
var asideName = regexp.MustCompile(`^(.+)` + regexp.QuoteMeta(fileformat.UnreadMark) + `(\d{8}T\d{6}Z)(?:-(\d+))?$`)

func parseAside(name string) aside {
	parts := asideName.FindStringSubmatch(name)
	if parts == nil {
		return aside{}
	}
	number, _ := strconv.Atoi(parts[3]) // the first has none
	return aside{name: name, original: parts[1], when: parts[2], number: number}
}

// asideLimit is the most that the kind of file that original is can hold.
func asideLimit(original string) int64 {
	switch {
	case original == ReflectorSettings:
		return MaxReflectorBytes
	case isPairing(original):
		return pairing.MaxFileBytes
	case original == device.FileName:
		return device.MaxFileBytes
	case original == linkspeed.FileName:
		return linkspeed.MaxFileBytes
	default:
		return megabyte // more than roots keeps in any of its files
	}
}

// isPairing reports a file with a key or a secret of a pairing in it.
func isPairing(name string) bool {
	if original := setAsideFrom(name); original != "" {
		name = original
	}
	return name == pairing.File || isDevicePairing(name)
}

func isDevicePairing(name string) bool {
	file, inDevices := strings.CutPrefix(name, pairing.DevicesDir+"/")
	return inDevices && pairing.IsDeviceFile(file)
}

func isRun(name string) bool {
	file, inRuns := strings.CutPrefix(name, runstore.DirName+"/")
	return inRuns && runstore.IsFile(file)
}

func isCampaign(name string) bool {
	file, inCampaigns := strings.CutPrefix(name, campaign.DirName+"/")
	return inCampaigns && campaign.IsFile(file)
}

// openDataDir opens the data directory as an [os.Root] without following a
// link at its own name: the root is opened on the parent and the base name is
// checked with Lstat, so a data directory that has been swapped for a symlink
// is refused rather than followed to wherever it points.
func openDataDir(dataDir string) (*os.Root, error) {
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", dataDir, err)
	}
	parent, err := os.OpenRoot(filepath.Dir(absolute))
	if err != nil {
		return nil, fmt.Errorf("open the parent of %s: %w", dataDir, err)
	}
	defer func() { _ = parent.Close() }()

	info, err := parent.Lstat(filepath.Base(absolute))
	switch {
	case err != nil:
		return nil, fmt.Errorf("data directory %s: %w", dataDir, err)
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, fmt.Errorf("data directory %s is a symbolic link; name the directory itself", dataDir)
	case !info.IsDir():
		return nil, fmt.Errorf("data directory %s is not a directory", dataDir)
	}
	root, err := parent.OpenRoot(filepath.Base(absolute))
	if err != nil {
		return nil, fmt.Errorf("open data directory: %w", err)
	}
	return root, nil
}

// holdDataDir takes the instance lock the daemon holds for its whole life. A
// copy taken under a running daemon is not a backup, and a restore under one
// replaces files it holds open, so both refuse.
func holdDataDir(dataDir, action string) (*instance.Lock, error) {
	lock, err := instance.Acquire(dataDir)
	if err != nil {
		if held, isHeld := errors.AsType[*instance.HeldError](err); isHeld {
			return nil, fmt.Errorf("%w (%w): stop it before %s", ErrDaemonRunning, held, action)
		}
		return nil, err
	}
	return lock, nil
}

// Backup writes the daemon's state under dataDir into w as a gzipped tar. The
// daemon must not be running.
//
// The archive is deterministic: entries come in lexical order and carry no
// modification time or owner, so two backups of unchanged state are
// byte-identical.
//
// Settings that Stem cannot read stop the backup, because the restored daemon could not use
// them either. Runs and campaigns that it cannot read are left out and counted, and so is a
// license: its key can be entered again, and who has moved to another computer still needs
// a backup.
func Backup(dataDir string, checks Checks, w io.Writer) (LeftOut, error) {
	var left LeftOut
	if err := update.CheckState(updatepolicy.Product(), dataDir); err != nil {
		return left, err
	}
	root, err := openDataDir(dataDir)
	if err != nil {
		return left, err
	}
	defer func() { _ = root.Close() }()

	lock, err := holdDataDir(dataDir, "backing up")
	if err != nil {
		return left, err
	}
	defer func() { _ = lock.Release() }()

	names, err := presentState(root)
	if err != nil {
		return left, err
	}
	names, noLicense, err := usable(root, dataDir, names, checks)
	if err != nil {
		return left, err
	}
	if len(names) == 0 {
		return left, fmt.Errorf("%w in %s", ErrNothingToBackUp, dataDir)
	}
	asides, unfit, err := setAside(root)
	if err != nil {
		return left, err
	}
	runs, unreadRuns, err := presentRuns(root)
	if err != nil {
		return left, err
	}
	campaigns, unreadCampaigns, err := presentCampaigns(root)
	if err != nil {
		return left, err
	}
	left = LeftOut{Runs: unreadRuns, Campaigns: unreadCampaigns, SetAside: unfit, License: noLicense}
	manifest, err := storedfile.Encode(backupManifestKind(), backupManifest{LeftOut: left})
	if err != nil {
		return left, err
	}
	names = slices.Concat(names, asides, runs, campaigns)
	slices.Sort(names)
	if err = checkFits(root, dataDir, names, int64(len(manifest))); err != nil {
		return left, err
	}

	backup := supportbundle.NewBackup(w)
	if err = backup.Add(backupManifestName, manifest); err != nil {
		return left, err
	}
	for _, name := range names {
		if addErr := backup.AddFile(name, root, name); addErr != nil {
			return left, addErr
		}
	}
	return left, backup.Close()
}

// Checks tell whether a daemon could use the content of a file, by the file's name. They are
// for the files that this package cannot read itself.
type Checks map[string]func(data []byte) error

// checkFits refuses what Restore would not take. That needs files in certs, or pairings,
// that Stem did not make.
func checkFits(root *os.Root, dataDir string, names []string, size int64) error {
	for _, name := range names {
		info, err := root.Lstat(name)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", name, err)
		}
		if info.Size() > maxEntryBytes {
			return fmt.Errorf("no backup was made: %s takes %d MB, and a restore takes at most %d MB for a file",
				filepath.Join(dataDir, filepath.FromSlash(name)), info.Size()/megabyte, maxEntryBytes/megabyte)
		}
		size += info.Size()
	}
	if len(names)+1 > maxEntries || size > maxTotalBytes {
		return fmt.Errorf(
			"no backup was made: it would hold %d files and %d MB, and a restore takes at most %d and %d MB. "+
				"Move files that are not Stem's out of %s, then run this again",
			len(names)+1,
			size/megabyte,
			maxEntries,
			maxTotalBytes/megabyte,
			dataDir,
		)
	}
	return nil
}

// usable refuses settings that a daemon could not use after a restore. It leaves out such a
// license, which it reports.
func usable(root *os.Root, dataDir string, names []string, checks Checks) ([]string, bool, error) {
	noLicense := false
	kept := make([]string, 0, len(names))
	for _, name := range names {
		check, given := checks[name]
		switch {
		case given:
		case name == update.SettingsName:
			check = func([]byte) error {
				_, err := update.LoadSettings(dataDir)
				return err
			}
		case name == device.FileName:
			check = device.CheckFile
		case name == linkspeed.FileName:
			check = linkspeed.CheckFile
		case isPairing(name):
			check = func(data []byte) error { return pairing.CheckFile(name, data) }
		default:
			kept = append(kept, name)
			continue
		}
		data, err := readForBackup(root, name)
		if err != nil {
			return nil, false, err
		}
		if err = check(data); err == nil {
			kept = append(kept, name)
			continue
		}
		if name == license.FileName && !storedfile.Later(err) {
			noLicense = true
			continue
		}
		way := "Put a good copy in its place, or move it away and set up in Stem what it held"
		if storedfile.Later(err) {
			way = "Make the backup with that version, or move the file away"
		}
		return nil, false, fmt.Errorf("no backup was made, because Stem cannot use %s (%w). %s, then run this again",
			filepath.Join(dataDir, filepath.FromSlash(name)), err, way)
	}
	return kept, noLicense, nil
}

// readForBackup reads a file of the state, also a key that is kept from Administrators.
func readForBackup(root *os.Root, name string) ([]byte, error) {
	file, err := securedir.OpenForBackup(root, name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxEntryBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return data, nil
}

// setAside lists the settings that Stem set aside because it could not read them, as far as a
// backup has room for them: the newest first. It counts the others.
func setAside(root *os.Root) ([]string, int, error) {
	dirs := []string{pairing.DevicesDir}
	for _, name := range stateFiles() {
		dirs = append(dirs, path.Dir(name))
	}
	slices.Sort(dirs)
	var found []aside
	for _, dir := range slices.Compact(dirs) {
		files, err := fs.ReadDir(root.FS(), dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, 0, fmt.Errorf("list %s: %w", dir, err)
		}
		for _, file := range files {
			if a := parseAside(path.Join(dir, file.Name())); file.Type().IsRegular() && isSettings(a.original) {
				found = append(found, a)
			}
		}
	}
	slices.SortFunc(found, func(a, b aside) int {
		return cmp.Or(cmp.Compare(b.when, a.when), cmp.Compare(b.number, a.number), cmp.Compare(a.name, b.name))
	})
	var names []string
	var size int64
	for _, a := range found {
		info, err := root.Lstat(a.name)
		if err != nil {
			return nil, 0, fmt.Errorf("inspect %s: %w", a.name, err)
		}
		if len(names) == maxAsides || info.Size() > asideLimit(a.original) || size+info.Size() > maxAsideBytes {
			logging.Warn("a file that was set aside does not fit in the backup",
				"event", "backup.aside_left_out", "name", a.name, "bytes", info.Size())
			continue
		}
		size += info.Size()
		names = append(names, a.name)
	}
	return names, len(found) - len(names), nil
}

// presentRuns lists the stored runs, and counts those that Stem cannot read.
func presentRuns(root *os.Root) ([]string, int, error) {
	files, err := fs.ReadDir(root.FS(), runstore.DirName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("list the run history: %w", err)
	}
	unread := 0
	var names []string
	var size int64
	for _, file := range files {
		if !file.Type().IsRegular() || !runstore.IsFile(file.Name()) {
			continue
		}
		info, infoErr := file.Info()
		if infoErr != nil {
			return nil, 0, fmt.Errorf("inspect the run history: %w", infoErr)
		}
		name := runstore.DirName + "/" + file.Name()
		data, readErr := readForBackup(root, name)
		if readErr != nil {
			return nil, 0, readErr
		}
		if runstore.CheckFile(file.Name(), data) != nil {
			unread++
			continue
		}
		size += info.Size()
		names = append(names, name)
	}
	if size > maxRunBytes {
		return nil, 0, fmt.Errorf("the run history takes %d MB and a backup holds at most %d MB of it: "+
			"export the largest runs from Results and delete them there", size/megabyte, maxRunBytes/megabyte)
	}
	return names, unread, nil
}

// isScheduled reports whether the campaign in data has yet to start. An old
// backup would bring back one that was cancelled since, and it would then run.
func isScheduled(data []byte) bool {
	var c struct {
		Status campaign.Status `json:"status"`
	}
	// A damaged one cannot start.
	_ = json.Unmarshal(data, &c)
	return c.Status == campaign.Scheduled
}

// presentCampaigns lists the stored campaigns that have started, and counts those that Stem
// cannot read. Their number and size are bounded by the store.
func presentCampaigns(root *os.Root) ([]string, int, error) {
	files, err := fs.ReadDir(root.FS(), campaign.DirName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("list the campaigns: %w", err)
	}
	unread := 0
	var names []string
	for _, file := range files {
		if !file.Type().IsRegular() || !campaign.IsFile(file.Name()) {
			continue
		}
		name := campaign.DirName + "/" + file.Name()
		data, readErr := readForBackup(root, name)
		if readErr != nil {
			return nil, 0, readErr
		}
		status, checkErr := campaign.ReadFile(file.Name(), data)
		switch {
		case checkErr != nil:
			unread++
		case status != campaign.Scheduled:
			names = append(names, name)
		}
	}
	return names, unread, nil
}

// presentState lists the files of the managed set that exist, in the order
// they are archived.
func presentState(root *os.Root) ([]string, error) {
	var names []string
	for _, name := range stateFiles() {
		info, err := root.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, fmt.Errorf("inspect %s: %w", name, err)
		case info.Mode().IsRegular():
			names = append(names, name)
		}
	}

	walkErr := fs.WalkDir(root.FS(), stateDir, func(name string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist) && name == stateDir:
			return fs.SkipAll
		case err != nil:
			return err
		case entry.Type().IsRegular() && !supportbundle.SideFile(name):
			// A link or device in certs/ is skipped, never followed.
			names = append(names, name)
		}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("list %s: %w", stateDir, walkErr)
	}
	paired, err := devicePairings(root)
	if err != nil {
		return nil, err
	}
	names = append(names, paired...)
	slices.Sort(names)
	return names, nil
}

// devicePairings lists the test master's copies of its reflectors' codes.
func devicePairings(root *os.Root) ([]string, error) {
	files, err := fs.ReadDir(root.FS(), pairing.DevicesDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list the pairings: %w", err)
	}
	var names []string
	for _, file := range files {
		if file.Type().IsRegular() && pairing.IsDeviceFile(file.Name()) {
			names = append(names, pairing.DevicesDir+"/"+file.Name())
		}
	}
	return names, nil
}

// Restored is what a restore did.
type Restored struct {
	// Previous is where the state before the restore is kept.
	Previous string
	// Pairing means the archive held a reflector's pairing. The computer it came
	// from may still answer to the same code.
	Pairing bool
	// Skipped are the pairing files in the archive that Stem does not know and
	// left out.
	Skipped []string
	// LeftOut is what the backup was made without.
	LeftOut LeftOut
	// KeptLicense means this computer's own license stayed: the archive held none that
	// works here.
	KeptLicense bool
	// ReplacedLicense means the archive's license took the place of another one that
	// belongs to this computer.
	ReplacedLicense bool
}

// Restore replaces the daemon's state under dataDir with the archive read from
// r, and returns where the previous state was kept. The archive's runs and
// campaigns are added to those already there: they are records of measurements, and one made since
// the backup is as good as the ones in it. The daemon trims the history to its
// limit when it starts.
//
// The daemon must not be running: the instance lock the daemon holds for its
// whole life is taken here and kept until the restore ends, so a daemon cannot
// start halfway through either. The archive is read and staged in full before
// any live file is touched, and the staged files replace the live ones as one
// change that is undone if any step fails. The previous state is copied beside
// the data directory first.
func Restore(r io.Reader, dataDir string, now time.Time, load LoadLicense) (Restored, error) {
	root, err := openDataDir(dataDir)
	if err != nil {
		return Restored{}, fmt.Errorf("%w: restore into the directory the service uses", err)
	}
	defer func() { _ = root.Close() }()

	lock, err := holdDataDir(dataDir, "restoring")
	if err != nil {
		return Restored{}, err
	}
	defer func() { _ = lock.Release() }()

	// The service's trust for the service's directory, whoever restores into it.
	trust, err := auth.Trust(dataDir)
	if err != nil {
		return Restored{}, err
	}
	// Finishing a cut-off update would replace what was restored.
	if err = updatepolicy.RefuseUnsettled(dataDir, trust); err != nil {
		return Restored{}, err
	}

	previous := freeName(filepath.Clean(dataDir) + ".pre-restore-" + now.UTC().Format("20060102T150405Z"))
	// The copy is there to be put back by hand, and API tokens never come back.
	if copyErr := update.CopyState(dataDir, previous, apitoken.DirName); copyErr != nil {
		_ = os.RemoveAll(previous)
		return Restored{}, fmt.Errorf("keep a copy of the current state: %w", copyErr)
	}

	var staged supportbundle.Swap
	defer staged.Abort()
	own, err := readOwnLicense(root, dataDir, previous, load)
	if err != nil {
		_ = os.RemoveAll(previous)
		return Restored{}, err
	}
	taken, err := stage(r, root, &staged, trust, own)
	if err != nil {
		_ = os.RemoveAll(previous)
		return Restored{}, err
	}
	present := taken.names
	if taken.keptLicense || taken.leftOut.License {
		present = append(present, license.FileName)
	}
	if removeErr := removeStale(root, &staged, present); removeErr != nil {
		_ = os.RemoveAll(previous)
		return Restored{}, removeErr
	}
	if dropErr := dropAPITokens(root, &staged); dropErr != nil {
		_ = os.RemoveAll(previous)
		return Restored{}, dropErr
	}
	if commitErr := staged.Commit(); commitErr != nil {
		return Restored{
			Previous: previous,
		}, fmt.Errorf(
			"%w (the state before the restore is kept at %s)",
			commitErr,
			previous,
		)
	}
	return Restored{
		Previous: previous, Pairing: slices.Contains(taken.names, pairing.File),
		Skipped: taken.skipped, LeftOut: taken.leftOut, KeptLicense: taken.keptLicense, ReplacedLicense: own.replaced,
	}, nil
}

// campaignBody is the body of entry, and whether it is a campaign that has yet to
// start.
func campaignBody(entry supportbundle.Entry) (io.Reader, bool, error) {
	if !isCampaign(entry.Name) {
		return entry.Body, false, nil
	}
	data, err := io.ReadAll(entry.Body)
	return bytes.NewReader(data), err == nil && isScheduled(data), err
}

// asideHere reports a set-aside file that this computer has under the same name. It stays:
// it may be another one, and nobody would look for it in the state before the restore.
func asideHere(root *os.Root, name string) (bool, error) {
	if setAsideFrom(name) == "" {
		return false, nil
	}
	_, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err == nil {
		logging.Info("a set-aside file in the backup has the name of one on this computer, which stays",
			"event", "restore.set_aside_kept", "name", name)
	}
	return err == nil, err
}

// archived is what stage found in an archive.
type archived struct {
	names   []string // taken
	skipped []string
	leftOut LeftOut
	// keptLicense is that the license of this computer stays.
	keptLicense bool
}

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
	if name != license.FileName || o.file == nil {
		return archived, true, nil
	}
	data, err := io.ReadAll(archived) // supportbundle bounds it
	if err != nil {
		return nil, false, err
	}
	if !bytes.Equal(data, o.file) {
		if o.replaced, err = o.works(data); err != nil {
			return nil, false, fmt.Errorf("could not check the license in the backup: %w", err)
		}
		if !o.replaced {
			return nil, false, nil
		}
	}
	return bytes.NewReader(data), true, nil
}

// works reports whether the license file data gives anything on this computer.
func (o *ownLicense) works(data []byte) (bool, error) {
	dir, err := os.MkdirTemp(o.scratch, "license-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err = os.WriteFile(filepath.Join(dir, license.FileName), data, archiveFileMode); err != nil {
		return false, err
	}
	manager, err := o.load(dir)
	if err != nil {
		return false, err
	}
	if manager.LoadStatus() == fnd.StatusUnreadable && !storedfile.Later(manager.LoadError()) {
		return false, manager.LoadError()
	}
	return manager.IsActivated() || manager.IsTrialValid(), nil
}

// stage reads the archive into swap. A member
// that is not part of a stem backup refuses the archive, whether it is hostile
// or merely not a stem backup. A pairing file Stem does not know is left out.
func stage(
	r io.Reader, root *os.Root, swap *supportbundle.Swap, trust securedir.Options, own *ownLicense,
) (archived, error) {
	var found archived
	begun, empty := false, ErrEmptyArchive
	limits := supportbundle.Limits{Entries: maxEntries, EntryBytes: maxEntryBytes, TotalBytes: maxTotalBytes}
	err := supportbundle.Read(r, limits, func(entry supportbundle.Entry) error {
		if !begun {
			begun = true
			var err error
			found.leftOut, err = readBackupManifest(entry)
			return err
		}
		if !managed(entry.Name) {
			if pairing.InDir(entry.Name) {
				found.skipped = append(found.skipped, entry.Name)
				return nil // nothing would read it, and it may hold a secret
			}
			return fmt.Errorf("%w: %s is not part of a stem backup", supportbundle.ErrArchive, entry.Name)
		}
		body, waiting, readErr := campaignBody(entry)
		if readErr != nil || waiting {
			return readErr // a backup holds none that waits, and it would run
		}
		if kept, keptErr := asideHere(root, entry.Name); keptErr != nil || kept {
			return keptErr
		}
		body, better, licenseErr := own.better(entry.Name, body)
		if licenseErr != nil || !better {
			empty = errOnlyLicense
			return licenseErr
		}
		found.names = append(found.names, entry.Name)
		return stageFile(root, swap, trust, entry.Name, body)
	})
	if err != nil {
		return archived{}, err
	}
	if len(found.names) == 0 {
		return archived{}, empty
	}
	found.keptLicense = own.file != nil && !slices.Contains(found.names, license.FileName)
	return found, nil
}

func stageFile(root *os.Root, swap *supportbundle.Swap, trust securedir.Options, name string, body io.Reader) error {
	if name != tlsKey && !isPairing(name) {
		return swap.Write(root, name, body, archiveFileMode)
	}
	if err := swap.WriteKey(root, name, body, trust); err != nil || name != pairing.File {
		return err
	}
	mark, err := pairing.RestoredMark()
	if err != nil {
		return err
	}
	return swap.WriteKey(root, pairing.RestoredFile, bytes.NewReader(mark), trust)
}

// dropAPITokens marks the API tokens for removal, also those that were set aside. They were
// created for the state being replaced.
func dropAPITokens(root *os.Root, swap *supportbundle.Swap) error {
	files, err := fs.ReadDir(root.FS(), apitoken.DirName)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("list the API tokens: %w", err)
	}
	for _, file := range files {
		name := apitoken.DirName + "/" + file.Name()
		if name != apitoken.RelPath && setAsideFrom(name) != apitoken.RelPath {
			continue
		}
		if err = swap.Remove(root, name); err != nil {
			return fmt.Errorf("remove the API tokens: %w", err)
		}
	}
	return nil
}

// removeStale marks for removal the managed files the archive does not carry,
// so the restored state is the archived state and not a mixture of it and what
// was there.
func removeStale(root *os.Root, swap *supportbundle.Swap, kept []string) error {
	live, err := presentState(root)
	if err != nil {
		return err
	}
	for _, name := range live {
		if slices.Contains(kept, name) {
			continue
		}
		if removeErr := swap.Remove(root, name); removeErr != nil {
			return fmt.Errorf("remove %s: %w", name, removeErr)
		}
	}
	return nil
}

// freeName returns path, or path with the first number behind it that nothing
// has: two restores within a second would share one name.
func freeName(path string) string {
	name := path
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); err != nil {
			return name
		}
		name = path + "-" + strconv.Itoa(n)
	}
}
