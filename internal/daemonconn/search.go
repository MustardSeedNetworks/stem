// SPDX-License-Identifier: BUSL-1.1

package daemonconn

// Finding the running daemon. The CLI is normally invoked from an
// operator's shell while the daemon keeps its state under the packaged data
// directory, so "look in the working directory" — which is all the daemon
// itself defaults to — finds nothing. Discovery walks the same places the
// daemon may have been started from, override first.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
	"github.com/MustardSeedNetworks/roots/pkg/winservice"
)

// WindowsServiceName is the name of the installed Windows service.
const WindowsServiceName = "Stem"

// dataDirEnv overrides where both the daemon writes and the CLI looks.
const dataDirEnv = "STEM_DATA_DIR"

// SearchDirs lists the data directories a client checks. An explicit
// override is the only place looked: the operator has named where the daemon
// is, and falling through to the packaged location would connect to a
// different daemon without saying so (#1166). Without one, the platform's
// packaged location comes first, then the working directory the daemon falls
// back to when nothing is configured.
func SearchDirs() []string {
	if override := os.Getenv(dataDirEnv); override != "" {
		return []string{override}
	}
	return []string{packagedDataDir(runtime.GOOS), "."}
}

// DataDir is the data directory of a daemon started here: STEM_DATA_DIR, or the
// current directory, which is where the packaged service runs. It is absolute,
// because the stores that hold secrets refuse a relative path.
func DataDir() (string, error) {
	return filepath.Abs(os.Getenv(dataDirEnv))
}

// ServiceDataDir is the data directory of the installed service: the
// override when set, else the platform's packaged location.
func ServiceDataDir() string {
	if override := os.Getenv(dataDirEnv); override != "" {
		return override
	}
	return packagedDataDir(runtime.GOOS)
}

// PackagedDataDir is the installed service's data directory on this platform,
// whatever STEM_DATA_DIR says.
func PackagedDataDir() string { return packagedDataDir(runtime.GOOS) }

// InstalledDataDirs are the directories that belong to the installed service,
// whatever STEM_DATA_DIR says in this process: the packaged one, and the one that
// an administrator named in the Windows service's own environment, which no other
// process gets.
func InstalledDataDirs() ([]string, error) {
	env, err := winservice.InstalledEnvironment(WindowsServiceName)
	if err != nil && !securedir.OutOfSight(err) {
		return nil, err
	}
	dirs := []string{PackagedDataDir()}
	if moved := winservice.Setting(env, dataDirEnv); moved != "" {
		dirs = append(dirs, moved)
	}
	return dirs, nil
}

// packagedDataDir is where the shipped service definition for goos keeps
// daemon state: the systemd unit on Linux, the launchd plist on macOS, the
// Windows service under ProgramData.
func packagedDataDir(goos string) string {
	switch goos {
	case "windows":
		if programData := os.Getenv("ProgramData"); programData != "" {
			return filepath.Join(programData, "stem")
		}
		return `C:\ProgramData\stem`
	case "darwin":
		return "/usr/local/stem"
	default:
		return "/var/lib/stem"
	}
}

// Discover returns the descriptor of the first daemon found on the search
// path. A descriptor that exists but cannot be used — wrong permissions,
// corrupt, half-written — is reported rather than skipped: silently moving
// on would hide the very thing the operator needs to fix.
func Discover() (Descriptor, error) {
	for _, dir := range SearchDirs() {
		descriptor, err := Read(dir)
		switch {
		case err == nil:
			return descriptor, nil
		case IsNotFound(err):
			continue
		default:
			return Descriptor{}, err
		}
	}
	return Descriptor{}, ErrNotFound
}

// IsNotFound reports whether err means "no descriptor here", as opposed to
// one that is present but unusable.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}
