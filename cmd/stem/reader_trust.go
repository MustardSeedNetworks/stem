// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"
)

const (
	// serviceAccount is the account the Linux package creates and runs the
	// daemon as (deploy/nfpm/preinstall.sh, deploy/systemd/stem.service).
	serviceAccount = "stem"

	// serviceStateDir is that daemon's state directory, the unit's
	// StateDirectory. It owns everything under it.
	serviceStateDir = "/var/lib/stem"
)

// readerTrust adds the packaged service account to trust when dir is inside
// that account's state directory, for a root verb that only reads there: the
// setup-complete check behind `stem update --scheduled` and `stem setup link`.
// securedir trusts only root and the effective user, so without it root
// refuses the very store the daemon wrote. It must not reach anything that
// writes there: a file root created would be one the daemon cannot read.
//
// It changes nothing elsewhere: the macOS daemon runs as root and the Windows
// service as LocalSystem, which securedir already trusts, and neither keeps
// its data under serviceStateDir.
func readerTrust(dir string, trust securedir.Options) securedir.Options {
	return trustServiceAccount(dir, trust, user.Lookup)
}

func trustServiceAccount(
	dir string, trust securedir.Options, lookup func(string) (*user.User, error),
) securedir.Options {
	if !withinDir(dir, serviceStateDir) {
		return trust
	}
	account, err := lookup(serviceAccount)
	if err != nil {
		return trust
	}
	uid, err := strconv.Atoi(account.Uid)
	if err != nil {
		return trust
	}
	trust.ExtraTrustedUIDs = append(slices.Clone(trust.ExtraTrustedUIDs), uid)
	return trust
}

// withinDir reports whether path is root or inside it. Both are cleaned; a
// relative path is never inside an absolute root.
func withinDir(path, root string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
