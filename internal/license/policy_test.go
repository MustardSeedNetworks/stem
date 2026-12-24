// SPDX-License-Identifier: BUSL-1.1

package license_test

import (
	"slices"
	"testing"
	"time"

	fnd "github.com/MustardSeedNetworks/roots/pkg/license"

	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/license/licensetest"
)

func TestTierString(t *testing.T) {
	t.Parallel()
	cases := []struct {
		tier license.Tier
		want string
	}{
		{license.TierReflector, "Reflector"},
		{license.TierProfessional, "Professional"},
		{license.TierInvalid, "Invalid"},
	}
	for _, c := range cases {
		if got := c.tier.String(); got != c.want {
			t.Errorf("Tier(%d).String() = %q, want %q", c.tier, got, c.want)
		}
	}
}

// TestKeysOfEachTier has a key activate at its tier, through Stem's policy. That the
// key maker's codes and tiers are these is tested where it lives.
func TestKeysOfEachTier(t *testing.T) {
	t.Parallel()
	for _, tier := range []license.Tier{license.TierReflector, license.TierProfessional} {
		t.Run(tier.String(), func(t *testing.T) {
			t.Parallel()
			issuer := licensetest.NewIssuer(t)
			mgr := issuer.Manager(t, t.TempDir())
			res := mgr.Activate(issuer.Key(t, tier, time.Time{}))
			if !res.Success || res.Tier != int(tier) || license.EffectiveTier(mgr) != tier {
				t.Errorf("Activate = %+v, in force %s", res, license.EffectiveTier(mgr))
			}
		})
	}
}

// TestAKeySignedBySomebodyElse goes to the verifier that Stem ships with.
func TestAKeySignedBySomebodyElse(t *testing.T) {
	t.Parallel()
	mgr, err := license.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("LoadFromDir: %v", err)
	}
	key := licensetest.NewIssuer(t).Key(t, license.TierProfessional, time.Time{})
	if res := mgr.Activate(key); res.Success || res.Reason != fnd.ReasonBadSignature {
		t.Errorf("Activate = %+v, want %s", res, fnd.ReasonBadSignature)
	}
}

// TestFeaturesForTier verifies Stem's product policy directly: Reflector and
// Professional map to their catalogs and codes; the unlicensed tier 0, the
// retired Enterprise tier 3, and any unknown tier are rejected so a signed
// token can't grant more than this build knows about.
func TestFeaturesForTier(t *testing.T) {
	t.Parallel()
	p := license.Policy()

	refl, reflCode, ok := p.FeaturesForTier(int(license.TierReflector))
	if !ok {
		t.Fatal("Reflector tier not recognized")
	}
	if reflCode != "1001" || !slices.Equal(refl, []string{"reflector"}) {
		t.Errorf("Reflector = %v / %q, want [reflector] / 1001", refl, reflCode)
	}

	pro, proCode, ok := p.FeaturesForTier(int(license.TierProfessional))
	if !ok {
		t.Fatal("Professional tier not recognized")
	}
	if proCode != "2001" {
		t.Errorf("Professional code = %q, want 2001", proCode)
	}
	if !slices.Contains(pro, "rfc2544") || !slices.Contains(pro, "reflector") {
		t.Errorf("Professional missing expected features: %v", pro)
	}

	for _, tier := range []int{int(license.TierInvalid), 3 /* retired Enterprise */, 99} {
		if _, _, recognized := p.FeaturesForTier(tier); recognized {
			t.Errorf("tier %d unexpectedly recognized", tier)
		}
	}
}
