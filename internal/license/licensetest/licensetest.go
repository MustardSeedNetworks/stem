// SPDX-License-Identifier: BUSL-1.1

// Package licensetest activates paid licenses signed with a throwaway key, for
// tests of what Stem says and grants around a license's end. The production
// key cannot sign in a test.
package licensetest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	fnd "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/license"
)

// PaidManager returns a manager with an activated Professional license that
// ends at exp; zero is one without an end. To see it expire, call this and let
// the time pass in a synctest bubble.
func PaidManager(t testing.TB, exp time.Time) *license.Manager {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	policy, dir := license.Policy(), t.TempDir()
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatalf("trust: %v", err)
	}
	mgr, err := fnd.NewManagerWithDir(fnd.NewVerifier(pub, policy), policy, dir, trust)
	if err != nil {
		t.Fatalf("license manager: %v", err)
	}

	key, err := Key(priv, exp)
	if err != nil {
		t.Fatalf("sign the license: %v", err)
	}
	if res := mgr.Activate(key); !res.Success {
		t.Fatalf("activate: %s", res.Message)
	}
	return mgr
}

// Key is a Professional license signed with priv that ends at exp; zero is one
// without an end.
func Key(priv ed25519.PrivateKey, exp time.Time) (string, error) {
	policy := license.Policy()
	_, code, _ := policy.FeaturesForTier(int(license.TierProfessional))
	payload := fnd.Payload{
		Version:  1,
		Product:  policy.ProductName,
		Code:     code,
		Serial:   "TEST",
		Tier:     int(license.TierProfessional),
		IssuedAt: time.Now().Add(-time.Hour).Unix(),
	}
	if !exp.IsZero() {
		payload.ExpiresAt = exp.Unix()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	return "MSN1." + encode(raw) + "." + encode(ed25519.Sign(priv, raw)), nil
}
