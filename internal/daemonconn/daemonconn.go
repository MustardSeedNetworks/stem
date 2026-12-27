// SPDX-License-Identifier: BUSL-1.1

// Package daemonconn carries the descriptor a running Stem daemon publishes
// so the local command line can reach it (#1166).
//
// `stem test` and `stem reflect` are clients of the daemon rather than a
// second orchestration path, and a systemd unit or script has no operator to
// prompt for a password — or to tell where the daemon ended up. Both facts
// live in one file: the bearer token the daemon minted for its own identity,
// and the URL it actually bound, which port fallback (#69) makes unguessable.
// Filesystem permissions are the grant: the daemon writes the file through
// roots securedir into a private directory of its own, and a reader refuses
// it if anything has loosened it.
package daemonconn

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

const (
	// RelPath is the descriptor's place under the data directory: a file in
	// a private directory of its own, which securedir can own outright
	// without touching the rest of the data directory.
	RelPath = dirName + "/" + fileName

	dirName  = "cli"
	fileName = "daemon.json"

	// forbiddenMode is the group and world half of the mode: any bit set
	// there means another account can reach the token.
	forbiddenMode os.FileMode = 0o077

	// maxFileBytes is far more than an address and a token take.
	maxFileBytes = 64 << 10
)

var (
	// ErrNotFound reports that no descriptor is present, normally because
	// no daemon is running on this host.
	ErrNotFound = errors.New("no running Stem daemon found")

	// ErrPermissions reports a descriptor other accounts can read or write,
	// which makes the token in it unfit to present.
	ErrPermissions = errors.New("daemon descriptor is not owner-only")

	// ErrUnreadable reports a descriptor that exists but this account may
	// not read — normally an operator invoking the CLI as themselves while
	// the daemon runs as its own user.
	ErrUnreadable = errors.New("daemon descriptor is not readable by this account")

	errNoToken       = errors.New("daemon descriptor carries no token")
	errPendingWithID = errors.New("daemon descriptor is setup-pending but carries a token")
	errBadURL        = errors.New("daemon descriptor needs an absolute https URL")
	errNoFingerprint = errors.New("daemon descriptor names no certificate fingerprint")
)

// Descriptor is how a client reaches the daemon that published it.
type Descriptor struct {
	// URL is the base the daemon actually bound, scheme included.
	URL string `json:"url"`

	// Token authenticates as the daemon's own operator identity.
	Token string `json:"token"`

	// SetupPending marks a daemon with no administrator yet. It has no
	// identity to mint a token for, so it publishes its URL with no token,
	// and only with this flag set: a descriptor that merely lacks a token is
	// half-written, not unclaimed.
	SetupPending bool `json:"setupPending,omitempty"`

	// TLSFingerprint is the SHA-256 fingerprint of the leaf certificate the
	// daemon serves, in roots httpserver.Fingerprint form. A local client
	// pins it instead of checking a chain or a hostname: the self-signed
	// default chains to nothing, and an operator's certificate names the
	// host's public name, not the loopback address the client dials.
	TLSFingerprint string `json:"tlsFingerprint"`
}

// validate rejects a descriptor no client could safely use.
func (d Descriptor) validate() error {
	switch {
	case d.SetupPending && d.Token != "":
		return errPendingWithID
	case !d.SetupPending && strings.TrimSpace(d.Token) == "":
		return errNoToken
	}
	if d.TLSFingerprint == "" {
		return errNoFingerprint
	}
	parsed, err := url.Parse(d.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("%w: %q", errBadURL, d.URL)
	}
	return nil
}

func fileKind() storedfile.Kind { return storedfile.First(maxFileBytes) }

// Path returns the descriptor file inside dataDir.
func Path(dataDir string) string {
	return filepath.Join(dataDir, dirName, fileName)
}

// Publish writes the descriptor, replacing any previous one, readable or not: it describes
// the daemon that runs now. trust is the securedir trust of the daemon's identity: the
// directory is made private to it, and the file is written owner-only and replaced
// atomically, so a client reading concurrently sees the old descriptor or the new one,
// never a half-written file.
func Publish(dataDir string, d Descriptor, trust securedir.Options) error {
	if err := d.validate(); err != nil {
		return err
	}
	encoded, err := storedfile.Encode(fileKind(), d)
	if err != nil {
		return fmt.Errorf("encode daemon descriptor: %w", err)
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return fmt.Errorf("resolve the data directory %q: %w", dataDir, err)
	}
	// securedir follows no link it is handed, and the data directory may sit
	// under one (macOS /var); Canonical resolves only links root owns.
	if abs, err = securedir.Canonical(abs, trust); err != nil {
		return fmt.Errorf("resolve the data directory %q: %w", dataDir, err)
	}
	if ensureErr := securedir.Ensure(filepath.Join(abs, dirName), trust); ensureErr != nil {
		return fmt.Errorf("prepare the daemon descriptor directory: %w", ensureErr)
	}
	if writeErr := securedir.WriteFile(Path(abs), encoded, trust); writeErr != nil {
		return fmt.Errorf("publish daemon descriptor: %w", writeErr)
	}
	return nil
}

// Read returns the descriptor a local daemon published, refusing a file any
// other account could have read or tampered with.
func Read(dataDir string) (Descriptor, error) {
	path := Path(dataDir)

	info, statErr := os.Stat(path)
	if statErr != nil {
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			return Descriptor{}, ErrNotFound
		case errors.Is(statErr, os.ErrPermission):
			// The private directory hides the file from other accounts.
			return Descriptor{}, fmt.Errorf("%w: %s", ErrUnreadable, path)
		}
		return Descriptor{}, fmt.Errorf("stat daemon descriptor: %w", statErr)
	}
	// Windows carries no POSIX mode bits, so the check there would reject
	// every file; access control is the ACL securedir put on the directory.
	if runtime.GOOS != "windows" && info.Mode().Perm()&forbiddenMode != 0 {
		return Descriptor{}, fmt.Errorf("%w: mode %#o", ErrPermissions, info.Mode().Perm())
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if errors.Is(readErr, os.ErrPermission) {
			return Descriptor{}, fmt.Errorf("%w: %s", ErrUnreadable, path)
		}
		return Descriptor{}, fmt.Errorf("read daemon descriptor: %w", readErr)
	}
	var d Descriptor
	if err := fileKind().Format.Decode(data, &d); err != nil {
		return Descriptor{}, fmt.Errorf("decode daemon descriptor: %w", err)
	}
	if err := d.validate(); err != nil {
		return Descriptor{}, err
	}
	return d, nil
}

// Withdraw removes the descriptor. A daemon that has stopped leaves no
// credential behind pointing at whatever binds its port next.
func Withdraw(dataDir string) error {
	err := os.Remove(Path(dataDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("withdraw daemon descriptor: %w", err)
	}
	return nil
}
