// SPDX-License-Identifier: BUSL-1.1

// Package licensetest issues license keys for tests, signed with a throwaway
// key that no installation trusts. The production key cannot sign in a test.
package licensetest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fnd "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/license"
)

// Issuer signs license keys with a key of its own.
type Issuer struct {
	verifier *fnd.Verifier
	key      ed25519.PrivateKey
}

// NewIssuer returns an issuer that only its own managers trust.
func NewIssuer(t testing.TB) Issuer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return Issuer{verifier: fnd.NewVerifier(pub, license.Policy()), key: priv}
}

// Key is a license for tier that ends at exp; zero is one without an end.
func (i Issuer) Key(t testing.TB, tier license.Tier, exp time.Time) string {
	t.Helper()
	key, err := Key(i.key, tier, exp)
	if err != nil {
		t.Fatalf("sign the license: %v", err)
	}
	return key
}

// Manager loads the license in dir and accepts this issuer's keys.
func (i Issuer) Manager(t testing.TB, dir string) *license.Manager {
	t.Helper()
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatalf("trust: %v", err)
	}
	mgr, err := fnd.NewManagerWithDir(i.verifier, license.Policy(), dir, trust)
	if err != nil {
		t.Fatalf("license manager: %v", err)
	}
	return mgr
}

// PaidManager returns a manager with an activated Professional license that
// ends at exp; zero is one without an end. To see it expire, call this and let
// the time pass in a synctest bubble.
func PaidManager(t testing.TB, exp time.Time) *license.Manager {
	t.Helper()
	issuer := NewIssuer(t)
	mgr := issuer.Manager(t, t.TempDir())
	if res := mgr.Activate(issuer.Key(t, license.TierProfessional, exp)); !res.Success {
		t.Fatalf("activate: %s", res.Message)
	}
	return mgr
}

// SaveEarlierTrial puts the license file of a running trial in dir as Stem 0.57.0 saved it.
// That version made the key from the computer's address, serials and name.
func SaveEarlierTrial(t testing.TB, dir string) {
	t.Helper()
	hash := sha256.Sum256([]byte("02:00:5e:10:00:01|0123456789abcdef|UNKNOWN|stem-host|linux"))
	device := strings.ToUpper(hex.EncodeToString(hash[:]))[:16]
	started := time.Now().Add(-time.Hour)
	state, err := json.Marshal(fnd.ActivationState{
		DeviceHash: device, Tier: int(license.TierProfessional), ActivatedAt: started, LastValidatedAt: started,
		TrialStartedAt: started, IsTrialMode: true, Features: []string{"rfc2544"},
	})
	if err != nil {
		t.Fatal(err)
	}
	save(t, dir, device, state)
}

// SaveLater puts a license file in dir that a later version of Stem saved on this computer.
// roots saves none, so it is sealed here in the same way.
func SaveLater(t testing.TB, dir string) {
	t.Helper()
	computer, err := fnd.GenerateFingerprint()
	if err != nil {
		t.Fatalf("identify the computer: %v", err)
	}
	save(t, dir, computer.Hash(), []byte(`{"format":2}`))
}

// save seals state for the device and writes it as the license file in dir.
func save(t testing.TB, dir, device string, state []byte) {
	t.Helper()
	key := sha256.Sum256([]byte(device + license.Policy().EncryptionSalt))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce) // never fails
	sealed := base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, state, nil))
	if err = os.WriteFile(filepath.Join(dir, license.FileName), []byte(sealed), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Key is a license for tier signed with priv that ends at exp; zero is one
// without an end.
func Key(priv ed25519.PrivateKey, tier license.Tier, exp time.Time) (string, error) {
	policy := license.Policy()
	_, code, ok := policy.FeaturesForTier(int(tier))
	if !ok {
		return "", fmt.Errorf("tier %s has no product code", tier)
	}
	payload := fnd.Payload{
		Version:  1,
		Product:  policy.ProductName,
		Code:     code,
		Serial:   "TEST",
		Tier:     int(tier),
		IssuedAt: time.Now().Add(-time.Hour).Unix(),
	}
	if !exp.IsZero() {
		payload.ExpiresAt = exp.Unix()
	}
	return sign(priv, payload)
}

// Sign is a key with exactly this payload, whatever Stem's policy says of it.
func (i Issuer) Sign(t testing.TB, payload fnd.Payload) string {
	t.Helper()
	key, err := sign(i.key, payload)
	if err != nil {
		t.Fatalf("sign the license: %v", err)
	}
	return key
}

func sign(priv ed25519.PrivateKey, payload fnd.Payload) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	return "MSN1." + encode(raw) + "." + encode(ed25519.Sign(priv, raw)), nil
}
