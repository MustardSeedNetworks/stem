// SPDX-License-Identifier: BUSL-1.1

// Package ifapproval is the administrator's approval of which host interfaces
// Stem may send test traffic on (D-STEM-95, ADR-0013). The approvals are one
// interface name per line in a file only the operator can write; the daemon
// reads it whenever it decides, so an approval applies without a restart. The
// mechanism (trust, locking, the root helper's protocol) is roots'
// pkg/ifpolicy; the path, socket, service account and copy are Stem's.
package ifapproval

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/MustardSeedNetworks/roots/pkg/ifpolicy"
)

// FileName is the approvals file's name in the operator's configuration
// directory.
const FileName = "interfaces"

// ServiceAccount is the Linux package's service account, the only peer the
// root helper serves.
const ServiceAccount = "stem"

// SocketPath is where stem-interface-approve.socket listens on Linux.
const SocketPath = "/run/stem-interface-approve.sock"

// SocketUnit is the systemd socket that starts the root helper.
const SocketUnit = "stem-interface-approve.socket"

// Store is where a daemon reads approvals and records new ones: Approve
// records directly when this process may write the file, otherwise through
// the root helper; ifpolicy.ErrNeedsOperator means neither is possible and
// the caller shows Command(name).
type Store struct {
	ifpolicy.Store[string]
}

// Product is Stem's approvals file and root helper.
func Product() ifpolicy.Product[string] {
	return ifpolicy.Product[string]{
		Codec:          ifpolicy.Names{},
		Path:           DefaultPath(),
		SocketPath:     SocketPath,
		ServiceAccount: ServiceAccount,
	}
}

// DefaultPath is the installed approvals file: beside the service's
// configuration on Linux, its data directory on macOS (launchd runs the
// daemon as root there) and ProgramData on Windows.
func DefaultPath() string {
	switch runtime.GOOS {
	case "windows":
		programData := os.Getenv("ProgramData")
		if programData == "" {
			programData = `C:\ProgramData`
		}
		return filepath.Join(programData, "stem", FileName)
	case "darwin":
		return filepath.Join("/usr/local/stem", FileName)
	default:
		return filepath.Join("/etc/stem", FileName)
	}
}

// Installed is the installed daemon's store: the root-owned file at
// DefaultPath and, on Linux, the root helper's socket.
func Installed() Store { return Store{Product().Installed()} }

// Own is a file this process owns, for a daemon run by hand (`stem web
// --interface-policy-file`), the browser suites and tests. Whoever writes the
// daemon's command line already decides what it may do.
func Own(path string) Store { return Store{Product().Own(path)} }

// IsApproved reports whether name is approved now. A file that does not exist
// approves nothing.
func (s Store) IsApproved(name string) (bool, error) {
	names, err := s.Load()
	if err != nil {
		return false, err
	}
	return slices.Contains(names, name), nil
}

// Command is the terminal command that approves name on this host.
func Command(name string) string {
	return AdminCommand("interface approve " + name)
}

// AdminCommand is the stem command line run as the administrator account:
// with sudo, or as-is from an elevated prompt on Windows.
func AdminCommand(args string) string {
	if runtime.GOOS == "windows" {
		return "stem " + args
	}
	return "sudo stem " + args
}

// HelperHint is the extra step on a Linux package whose helper socket is
// off; empty where there is no helper.
func HelperHint() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	return "sudo systemctl enable --now " + SocketUnit
}
