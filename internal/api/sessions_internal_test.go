// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"testing"
)

// Sessions end on restart, so the old signing secret has nothing left to do;
// a daemon that still sees it refuses to start and says to remove it.
func TestNewServerRefusesTheRemovedJWTSecret(t *testing.T) {
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	for _, value := range []string{"a-secret-from-an-old-unit-file", ""} {
		t.Setenv(retiredSessionEnv, value)
		if _, err := NewServer(ListenAddr{Port: 8444}, testInterfaces(t)); !errors.Is(err, errJWTSecretSet) {
			t.Errorf("%s=%q: NewServer() = %v, want errJWTSecretSet", retiredSessionEnv, value, err)
		}
	}
}
