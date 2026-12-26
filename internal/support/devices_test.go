// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

// A restore brings back the devices as they were at the backup.
func TestTheDeviceListSurvivesABackupAndRestore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	devices, err := device.Open(dir, processTrust(t))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if _, err = support.Backup(dir, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	if _, err = devices.Remove(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = support.Restore(&archive, dir, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	restored, err := device.Open(dir, processTrust(t))
	if err != nil {
		t.Fatal(err)
	}
	if got, listErr := restored.List(); listErr != nil || len(got) != 1 || got[0] != saved {
		t.Errorf("after the restore: %+v, %v; want %+v", got, listErr, saved)
	}
}

func processTrust(t *testing.T) securedir.Options {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	return trust
}
