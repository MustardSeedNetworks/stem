// SPDX-License-Identifier: BUSL-1.1

package support_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/campaign"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/support"
)

func openCampaigns(t *testing.T, dir string) *campaign.Store {
	t.Helper()
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := campaign.Open(filepath.Join(dir, campaign.DirName), trust)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func putCampaign(t *testing.T, dir, id string) {
	t.Helper()
	c := campaign.Campaign{
		ID: id, StartAt: time.Now(), Tests: campaign.Plan{RawMessage: json.RawMessage(`[]`)},
	}
	c.End(campaign.Completed, i18n.Cause{}, time.Now())
	if err := openCampaigns(t, dir).Put(c); err != nil {
		t.Fatal(err)
	}
}

// A restore brings back the campaigns of the backup and keeps those since.
func TestCampaignsSurviveABackupAndRestore(t *testing.T) {
	t.Parallel()
	source, target := t.TempDir(), t.TempDir()
	putCampaign(t, source, "BACKED-UP")
	writeTree(t, source, map[string]string{"update.json": `{"mode":"off"}`})
	putCampaign(t, target, "SINCE")
	planned := campaign.Campaign{
		ID:      "PLANNED",
		Status:  campaign.Scheduled,
		StartAt: time.Now().Add(time.Hour),
		Tests:   campaign.Plan{RawMessage: json.RawMessage(`[]`)},
	}
	if err := openCampaigns(t, source).Put(planned); err != nil {
		t.Fatal(err)
	}

	var archive bytes.Buffer
	if _, err := support.Backup(source, backupChecks(), &archive); err != nil {
		t.Fatal(err)
	}
	if _, err := support.Restore(&archive, target, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	restored := openCampaigns(t, target)
	if _, err := restored.Get("PLANNED"); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("a campaign that had yet to start: %v, want it left out of the backup", err)
	}
	for _, id := range []string{"BACKED-UP", "SINCE"} {
		if c, err := restored.Get(id); err != nil || c.Status != campaign.Completed {
			t.Errorf("campaign %s after the restore: %+v, %v", id, c.Summary, err)
		}
	}
}

// Stem never backs up a campaign that has yet to start. One in an archive that was
// made by hand is left out, and the rest is restored.
func TestARestoreLeavesPlannedCampaignsOut(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	archive := archiveOf(t,
		tarEntry{name: "campaigns/PLANTED.json", body: `{"id":"PLANTED","status":"scheduled"}`},
		tarEntry{name: "campaigns/ENDED.json", body: `{"id":"ENDED","status":"cancelled"}`},
	)
	if _, err := support.Restore(bytes.NewReader(archive), target, restoreTime(), license.LoadFromDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, campaign.DirName, "PLANTED.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("SECURITY: a planned campaign was restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, campaign.DirName, "ENDED.json")); err != nil {
		t.Errorf("a campaign that is over: %v", err)
	}
}
