// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// install-ca trusts what the service account owns, so the account it names has
// to be the one the packaged service runs as.
func TestCertLocatorNamesTheServiceAccount(t *testing.T) {
	t.Parallel()
	unit, err := os.ReadFile(filepath.Join("..", "..", "deploy", "systemd", "stem.service"))
	if err != nil {
		t.Fatal(err)
	}
	account := CertLocator().ServiceAccount
	if !strings.Contains(string(unit), "\nUser="+account+"\n") {
		t.Errorf("ServiceAccount %q is not the unit's User=", account)
	}
}
