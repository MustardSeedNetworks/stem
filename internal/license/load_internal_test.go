// SPDX-License-Identifier: BUSL-1.1

package license

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	fnd "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/daemonconn"
)

// stateKeyFor derives the key roots encrypts activation state with:
// sha256(device fingerprint hash + product salt). Both halves are Stem's, so a
// test can rewrite a state file roots wrote without a seam roots
// does not offer.
func stateKeyFor(t *testing.T, mgr *Manager) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(mgr.GetFingerprint().Hash() + encryptionSalt))
	return sum[:]
}

// rewriteState decrypts the state file in dir, hands it to mutate, and writes
// it back in the same format. Used to age a trial past its end date, which no
// exported call can do.
func rewriteState(t *testing.T, dir string, mgr *Manager, mutate func(*ActivationState)) {
	t.Helper()
	path := filepath.Join(dir, licenseFileName)

	raw, readErr := os.ReadFile(filepath.Clean(path))
	if readErr != nil {
		t.Fatalf("read state: %v", readErr)
	}
	sealed, decodeErr := base64.StdEncoding.DecodeString(string(raw))
	if decodeErr != nil {
		t.Fatalf("decode state: %v", decodeErr)
	}

	gcm := stateGCM(t, mgr)
	if len(sealed) < gcm.NonceSize() {
		t.Fatal("state file shorter than a nonce")
	}
	plain, openErr := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if openErr != nil {
		t.Fatalf("decrypt state: %v", openErr)
	}

	state := &ActivationState{}
	if unmarshalErr := json.Unmarshal(plain, state); unmarshalErr != nil {
		t.Fatalf("parse state: %v", unmarshalErr)
	}
	mutate(state)

	updated, marshalErr := json.Marshal(state)
	if marshalErr != nil {
		t.Fatalf("marshal state: %v", marshalErr)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, nonceErr := io.ReadFull(rand.Reader, nonce); nonceErr != nil {
		t.Fatalf("nonce: %v", nonceErr)
	}
	sealedOut := base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, updated, nil))
	if writeErr := os.WriteFile(path, []byte(sealedOut), 0o600); writeErr != nil {
		t.Fatalf("write state: %v", writeErr)
	}
}

func stateGCM(t *testing.T, mgr *Manager) cipher.AEAD {
	t.Helper()
	block, blockErr := aes.NewCipher(stateKeyFor(t, mgr))
	if blockErr != nil {
		t.Fatalf("cipher: %v", blockErr)
	}
	gcm, gcmErr := cipher.NewGCM(block)
	if gcmErr != nil {
		t.Fatalf("gcm: %v", gcmErr)
	}
	return gcm
}

// startedTrial returns a directory holding a freshly started Professional
// trial, so a case can damage or age a state file that really was ours.
func startedTrial(t *testing.T) (string, *Manager) {
	t.Helper()
	dir := t.TempDir()
	mgr, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	if result := mgr.StartTrial(); !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}
	return dir, mgr
}

// dirWithNoLicence is a fresh install: nothing has ever been activated.
func dirWithNoLicence(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

// dirWithUnreadableLicence holds a real state file the process cannot open.
func dirWithUnreadableLicence(t *testing.T) string {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file; the case cannot be built")
	}
	dir, _ := startedTrial(t)
	if err := os.Chmod(filepath.Join(dir, licenseFileName), 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	return dir
}

// dirWithMalformedLicence holds a file in the right place that is not one.
func dirWithMalformedLicence(t *testing.T) string {
	t.Helper()
	dir, _ := startedTrial(t)
	path := filepath.Join(dir, licenseFileName)
	if err := os.WriteFile(path, []byte("not a licence"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return dir
}

// dirWithExpiredLicence holds a state file that loads and parses cleanly and
// is past its end date, which no exported call can produce.
func dirWithExpiredLicence(t *testing.T) string {
	t.Helper()
	dir, mgr := startedTrial(t)
	rewriteState(t, dir, mgr, func(state *ActivationState) {
		state.TrialStartedAt = time.Now().AddDate(0, 0, -(TrialDays + 1))
		state.ExpiresAt = time.Now().AddDate(0, 0, -1)
	})
	return dir
}

// dirWithForgedLicence holds a state file that decrypts and parses but whose
// claimed grant no signature stands behind: a hand-made activation, or a real
// one after the signing key rotated. The core keeps such a state — deleting it
// would let a trial overwrite a licence — with its tier and features stripped.
func dirWithForgedLicence(t *testing.T) string {
	t.Helper()
	dir, mgr := startedTrial(t)
	rewriteState(t, dir, mgr, func(state *ActivationState) {
		state.IsTrialMode = false
		state.LicenseKey = "STEM-FORGED-NOT-SIGNED"
		state.ExpiresAt = time.Now().AddDate(1, 0, 0)
	})
	return dir
}

// TestLoadFromDirReportsAnUnvouchedState is #1312: a state nothing vouches for
// must be reported unusable, because the two surfaces that tell an operator
// their licence is not working — the startup log in internal/api/server.go and
// stem license --status — are driven by this status alone. Entitlements are
// already safe; silence is the defect.
func TestLoadFromDirReportsAnUnvouchedState(t *testing.T) {
	mgr, err := LoadFromDir(dirWithForgedLicence(t))
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	if status := mgr.LoadStatus(); status.Usable() {
		t.Errorf("status = %v, Usable() = true; a state no signature backs is not usable", status)
	}
	if mgr.IsActivated() {
		t.Error("IsActivated() = true on a state no signature backs")
	}
	for _, feature := range ProFeatures() {
		if mgr.HasFeature(feature) {
			t.Errorf("HasFeature(%q) = true; want the Free grant only", feature)
		}
	}
}

// TestLoadFromDirFailsClosedToFree is the entitlement half of #1068: whatever
// is on disk, a state Stem cannot stand behind grants no paid standard. The
// cases are the four ways an install arrives without a usable licence.
func TestLoadFromDirFailsClosedToFree(t *testing.T) {
	tests := []struct {
		name       string
		setup      func(t *testing.T) string
		wantStatus fnd.LoadStatus
	}{
		{name: "missing", setup: dirWithNoLicence, wantStatus: fnd.StatusMissing},
		{name: "unreadable", setup: dirWithUnreadableLicence, wantStatus: fnd.StatusUnreadable},
		{name: "malformed", setup: dirWithMalformedLicence, wantStatus: fnd.StatusMalformed},
		{name: "expired", setup: dirWithExpiredLicence, wantStatus: fnd.StatusLoaded},
		{name: "unvouched", setup: dirWithForgedLicence, wantStatus: fnd.StatusUnverified},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr, err := LoadFromDir(tt.setup(t))
			if err != nil {
				t.Fatalf("LoadFromDir: %v", err)
			}
			if status := mgr.LoadStatus(); status != tt.wantStatus {
				t.Errorf("status = %v, want %v", status, tt.wantStatus)
			}
			if mgr.IsActivated() {
				t.Error("IsActivated() = true; an unusable state must not activate")
			}
			for _, feature := range ProFeatures() {
				if mgr.HasFeature(feature) {
					t.Errorf("HasFeature(%q) = true; want the Free grant only", feature)
				}
			}
		})
	}
}

func TestEffectiveTierReflectsActiveEntitlement(t *testing.T) {
	tests := []struct {
		name string
		dir  func(*testing.T) string
		want Tier
	}{
		{name: "fresh install", dir: dirWithNoLicence, want: TierReflector},
		{name: "expired trial", dir: dirWithExpiredLicence, want: TierReflector},
		{name: "active trial", dir: func(t *testing.T) string {
			dir, _ := startedTrial(t)
			return dir
		}, want: TierProfessional},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr, err := LoadFromDir(tt.dir(t))
			if err != nil {
				t.Fatalf("LoadFromDir: %v", err)
			}
			if got := EffectiveTier(mgr); got != tt.want {
				t.Errorf("EffectiveTier() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestLoadFromDirReportsAUsableLicence is the control: the same call on a
// state Stem can use reports StatusLoaded and grants the Pro catalog, so the
// cases above fail closed because the state is unusable and not because
// LoadFromDir denies everything.
func TestLoadFromDirReportsAUsableLicence(t *testing.T) {
	dir, _ := startedTrial(t)

	mgr, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	if status := mgr.LoadStatus(); status != fnd.StatusLoaded {
		t.Fatalf("status = %v, want %v", status, fnd.StatusLoaded)
	}
	for _, feature := range ProFeatures() {
		if !mgr.HasFeature(feature) {
			t.Errorf("HasFeature(%q) = false on an active trial", feature)
		}
	}
}

// TestLoadUsesTheDataDirectory asserts the default path Load reads and
// DefaultLicensePath names are the same file, so the message an operator is
// told to fix points at the file the daemon actually opened, and that file is
// in the data directory the daemon and the CLI share rather than under the
// home of whoever happens to run the process.
func TestLoadUsesTheDataDirectory(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("STEM_DATA_DIR", dataDir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	want := filepath.Join(dataDir, licenseFileName)
	if got := DefaultLicensePath(); got != want {
		t.Fatalf("DefaultLicensePath() = %q, want %q", got, want)
	}

	trust, err := auth.Trust(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := Load(trust)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if status := mgr.LoadStatus(); status != fnd.StatusMissing {
		t.Errorf("status = %v on an empty data directory, want %v", status, fnd.StatusMissing)
	}
	if result := mgr.StartTrial(); !result.Success {
		t.Fatalf("StartTrial: %s", result.Message)
	}
	if _, statErr := os.Stat(want); statErr != nil {
		t.Errorf("Load did not use %s: %v", want, statErr)
	}
}

// TestLoadFollowsThePackagedDataDirectory pins the unset-override case to
// daemonconn's answer, the one place the packaged location is decided, so the
// license cannot drift from the descriptor the CLI looks for.
func TestLoadFollowsThePackagedDataDirectory(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", "")
	if got, want := DefaultLicensePath(), filepath.Join(daemonconn.ServiceDataDir(), licenseFileName); got != want {
		t.Fatalf("DefaultLicensePath() = %q, want %q", got, want)
	}
}
