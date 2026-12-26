// SPDX-License-Identifier: BUSL-1.1

// Package updatepolicy is stem's half of the in-place update (ADR-0012): the
// names its packages, services and install paths use. The mechanism lives in
// roots pkg/update; the daemon's checker and the update verb both read
// this one Product so they cannot disagree about what they update.
package updatepolicy

import (
	"context"

	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
	"github.com/MustardSeedNetworks/stem/internal/ifapproval"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
)

// WindowsUpdateTask is the scheduled task the MSI registers to run
// `stem update --scheduled` as SYSTEM (update-task-name in release.yml).
const WindowsUpdateTask = "Stem Update"

// StartTrigger starts the update a request asks for. Only Windows needs it:
// stem-update.path (systemd) and com.stem.update's WatchPaths (launchd) start
// it when the request file changes.
func StartTrigger(ctx context.Context) error {
	return update.NewStarter(Product(), logging.Get()).Start(ctx)
}

// Product is stem's update policy.
func Product() update.Product {
	return update.Product{
		Name:           "stem",
		Repository:     "MustardSeedNetworks/stem",
		LaunchdLabel:   "com.stem",
		DarwinBinary:   "/usr/local/stem/stem",
		WindowsService: daemonconn.WindowsServiceName,
		WindowsTask:    WindowsUpdateTask,
		// upgrade-code and install-dir-name in release.yml.
		WindowsPackage: update.WindowsPackage{
			UpgradeCode: "99B66717-EB8F-47E6-A974-F3F57F1FE4F5",
			InstallDir:  "Stem",
		},
		KeepOnRollback: keptOnRollback(),
	}
}

// keptOnRollback names what stays as it is when an update is undone.
//
// Who may sign in, and what Stem may use, never goes back in time: an older copy
// could undo a changed password, or bring back a passkey, an API token or an
// interface approval that was taken away. The older release has to read the newer
// files. roots' credstore has kept its format since v0.72.0; a release that
// changes it must carry the changes over instead (update.Updater.AfterRestore).
//
// The campaigns stay too: an older copy would plan one again that was cancelled
// since, and it would run.
//
// The license stays as it is now: an older copy would lose a key entered since, or
// not know that the trial was used.
//
// The macOS package logs inside the data directory, and what the failed version
// wrote there says why it was undone.
func keptOnRollback() []string {
	return []string{
		"auth", "setup", "recovery", apitoken.DirName, campaign.DirName, ifapproval.FileName, license.FileName, "logs",
	}
}
