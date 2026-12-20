// SPDX-License-Identifier: BUSL-1.1

package servicetest_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/services/servicetest"
)

// An EMIX run hands the service its mix; the dataplane sends it in place of
// the fixed frame size.
func TestY1564ServiceCarriesTheEMIX(t *testing.T) {
	exec := servicetest.NewExecutorWithDataplane(nil)
	emix := []modtypes.FrameMixEntry{{Size: 128, Weight: 4}, {Size: 1518, Weight: 1}}

	service := servicetest.BuildY1564ServiceForTest(exec, &modtypes.TestConfig{FrameMix: emix})
	if !reflect.DeepEqual(service.Emix, emix) {
		t.Errorf("service EMIX = %v, want %v", service.Emix, emix)
	}
	if fixed := servicetest.BuildY1564ServiceForTest(exec, &modtypes.TestConfig{FrameSize: 512}); fixed.Emix != nil {
		t.Errorf("a fixed-size run carried EMIX %v", fixed.Emix)
	}
}

// MEF builds its own per-size steps and would ignore a mix, so it refuses one
// rather than measure something else.
func TestMEFRefusesEMIX(t *testing.T) {
	exec := servicetest.NewExecutorWithDataplane(nil)
	_, err := exec.Execute("mef", &modtypes.TestConfig{
		FrameMix: []modtypes.FrameMixEntry{{Size: 128, Weight: 1}},
	})
	if !errors.Is(err, modtypes.ErrInvalidFrameMix) {
		t.Fatalf("Execute(mef) with EMIX = %v, want ErrInvalidFrameMix", err)
	}
}
