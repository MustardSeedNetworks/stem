// SPDX-License-Identifier: BUSL-1.1

package apitoken_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/auth"
)

// The token file is only for SYSTEM, administrators and the service's account,
// even in a data directory that lets every user read what is made in it.
func TestTheTokenFileIsClosedToOtherUsers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	letUsersRead(t, dir)
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(grantees(t, plain), "BU") {
		t.Fatal("an ordinary file is closed to users too, so this proves nothing")
	}
	trust, err := auth.Trust(dir)
	if err != nil {
		t.Fatal(err)
	}
	create(t, mustOpen(t, dir), apitoken.Read)

	allowed := []string{"SY", "BA"}
	for _, sid := range trust.ExtraTrustedSIDs {
		allowed = append(allowed, inSDDL(t, sid))
	}
	for _, path := range []string{filepath.Dir(tokenPath(dir)), tokenPath(dir)} {
		got := grantees(t, path)
		if !slices.Contains(got, "SY") || !slices.Contains(got, "BA") {
			t.Errorf("%s is open to %v; SYSTEM and administrators are missing", path, got)
		}
		for _, who := range got {
			if !slices.Contains(allowed, who) {
				t.Errorf("SECURITY: %s is open to %s; only %v may read it", path, who, allowed)
			}
		}
	}
}

func letUsersRead(t *testing.T, dir string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FR;;;BU)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil,
	); err != nil {
		t.Fatal(err)
	}
}

// inSDDL is what an access list calls sid: some accounts have two letters there,
// such as LA for the built-in administrator.
func inSDDL(t *testing.T, sid string) string {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("O:" + sid)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(sd.String(), "O:")
}

var granteePattern = regexp.MustCompile(`;;;([^;)]+)\)`)

// grantees is who the access list of path names, as SDDL writes them. A file
// without a list would be open to everybody.
func grantees(t *testing.T, path string) []string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	found := granteePattern.FindAllStringSubmatch(sd.String(), -1)
	if len(found) == 0 {
		t.Fatalf("%s has no access list: %s", path, sd)
	}
	who := make([]string, 0, len(found))
	for _, m := range found {
		who = append(who, m[1])
	}
	return who
}
