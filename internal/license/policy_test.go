// SPDX-License-Identifier: BUSL-1.1

package license_test

import (
	"errors"
	"slices"
	"strings"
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

// TestTheKeysOnSale pins what a key says for each edition: the product, code and
// tier are the values the key maker signs, not Stem's own constants, so a changed
// mapping refuses them here and not a customer's key.
func TestTheKeysOnSale(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		product, code string
		tier          int
		want          license.Tier
		reason        fnd.Reason
	}{
		"Reflector":                   {"stem", "1001", 1, license.TierReflector, ""},
		"Professional":                {"stem", "2001", 2, license.TierProfessional, ""},
		"Professional code, tier 1":   {"stem", "2001", 1, license.TierReflector, fnd.ReasonCodeMismatch},
		"Reflector code, tier 2":      {"stem", "1001", 2, license.TierReflector, fnd.ReasonCodeMismatch},
		"a tier that is sold no more": {"stem", "3001", 3, license.TierReflector, fnd.ReasonUnknownTier},
		"Seed Pro":                    {"seed", "4002", 2, license.TierReflector, fnd.ReasonWrongProduct},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			issuer := licensetest.NewIssuer(t)
			mgr := issuer.Manager(t, t.TempDir())
			res := mgr.Activate(issuer.Sign(t, fnd.Payload{
				Version: 1, Product: tc.product, Code: tc.code, Serial: "TEST", Tier: tc.tier,
				IssuedAt: time.Now().Unix(),
			}))
			if res.Success != (tc.reason == "") || res.Reason != tc.reason || license.EffectiveTier(mgr) != tc.want {
				t.Errorf("Activate = %+v, in force %s", res, license.EffectiveTier(mgr))
			}
		})
	}
}

// TestAKeyOfAnEarlierSigningKey: neither entering such a key nor a license file
// that holds one gives anything, and a new key puts it right.
func TestAKeyOfAnEarlierSigningKey(t *testing.T) {
	t.Parallel()
	earlier, current, dir := licensetest.NewIssuer(t), licensetest.NewIssuer(t), t.TempDir()
	old := earlier.Key(t, license.TierProfessional, time.Time{})
	if res := earlier.Manager(t, dir).Activate(old); !res.Success {
		t.Fatalf("while it was valid: %+v", res)
	}
	mgr := current.Manager(t, dir)
	reject, ok := errors.AsType[*fnd.RejectError](mgr.LoadError())
	if mgr.LoadStatus().Usable() || license.EffectiveTier(mgr) != license.TierReflector ||
		!ok || !strings.HasPrefix(reject.Hint(), "Enter a new license key.") {
		t.Errorf("the license file: %s, in force %s, %v", mgr.LoadStatus(), license.EffectiveTier(mgr), mgr.LoadError())
	}
	if res := mgr.Activate(old); res.Success || res.Reason != fnd.ReasonBadSignature {
		t.Errorf("entered again: %+v", res)
	}
	if res := mgr.Activate(current.Key(t, license.TierProfessional, time.Time{})); !res.Success ||
		license.EffectiveTier(mgr) != license.TierProfessional {
		t.Errorf("a new key: %+v, in force %s", res, license.EffectiveTier(mgr))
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
