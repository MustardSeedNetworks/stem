// SPDX-License-Identifier: BUSL-1.1

// Package ifapproval is the administrator's approval of which host interfaces
// Stem may send test traffic on (D-STEM-95, ADR-0013). The approvals are one
// interface name per line in a file only the operator can write; the daemon
// reads it whenever it decides, so an approval applies without a restart. The
// mechanism (trust, locking, the root helper's protocol) is foundation's
// pkg/ifpolicy; the path, socket, service account and copy are Stem's.
package ifapproval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/MustardSeedNetworks/foundation/pkg/ifpolicy"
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

// ErrNeedsOperator means this daemon cannot record an approval: it does not
// own the approvals file and no root helper answered. Command is what the
// operator runs instead.
var ErrNeedsOperator = errors.New("this daemon cannot record interface approvals")

// RefusedError is the root helper's refusal of one approval.
type RefusedError struct {
	Reply ifpolicy.Reply
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("interface approval helper refused (%s): %s", e.Reply.Verdict, e.Reply.Message)
}

// sender records one request through the root helper.
type sender func(context.Context, ifpolicy.Request[string]) (ifpolicy.Reply, error)

// Store is where a daemon reads approvals and records new ones.
type Store struct {
	file ifpolicy.File[string]
	// helper records for a daemon that cannot write file: the root helper
	// on the Linux package; nil elsewhere.
	helper sender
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
func Installed() Store {
	return Store{
		file:   newFile(DefaultPath(), ifpolicy.OperatorTrust()),
		helper: platformHelper(),
	}
}

// Own is a file this process owns, for a daemon run by hand (`stem web
// --interface-policy-file`), the browser suites and tests. Whoever writes the
// daemon's command line already decides what it may do.
func Own(path string) Store {
	return Store{file: newFile(path, ifpolicy.ProcessTrust())}
}

func newFile(path string, trust ifpolicy.Trust) ifpolicy.File[string] {
	return ifpolicy.File[string]{Path: path, Trust: trust, Codec: ifpolicy.Names{}}
}

// Path is the approvals file.
func (s Store) Path() string { return s.file.Path }

// Approved reads the approved interface names. A file that does not exist
// approves nothing.
func (s Store) Approved() ([]string, error) {
	return s.file.Load()
}

// IsApproved reports whether name is approved now.
func (s Store) IsApproved(name string) (bool, error) {
	names, err := s.Approved()
	if err != nil {
		return false, err
	}
	return slices.Contains(names, name), nil
}

// Approve records name: directly when this process may write the file,
// otherwise through the root helper. ErrNeedsOperator means neither is
// possible; the caller shows Command(name).
func (s Store) Approve(ctx context.Context, name string) (ifpolicy.Outcome, error) {
	if s.Writable() {
		return s.file.Add(name)
	}
	if s.helper == nil {
		return "", ErrNeedsOperator
	}
	reply, err := s.helper(ctx, ifpolicy.Request[string]{Verb: ifpolicy.VerbAdd, Entry: name})
	if errors.Is(err, ifpolicy.ErrUnavailable) {
		return "", fmt.Errorf("%w: %w", ErrNeedsOperator, err)
	}
	if err != nil {
		return "", err
	}
	if !reply.Done() {
		return "", &RefusedError{Reply: reply}
	}
	return ifpolicy.Outcome(reply.Verdict), nil
}

// Writable reports whether this process may edit the file itself: root (or
// the Windows administrator) for the installed file.
func (s Store) Writable() bool { return ifpolicy.CanWrite(s.file.Trust) }

// Remove withdraws an approval; it wraps ifpolicy.ErrAbsent when name was
// not approved. Only a process that may write the file removes.
func (s Store) Remove(name string) (ifpolicy.Outcome, error) {
	return s.file.Remove(name)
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
