// SPDX-License-Identifier: BUSL-1.1

package vlantags_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

// takenForReal is a virtual interface that the keeper takes for a card.
type takenForReal struct{ vlantags.Card }

func (takenForReal) Virtual(string) (bool, error)           { return false, nil }
func (takenForReal) StripsServiceTags(string) (bool, error) { return false, nil }

// The setting is the kernel's own here, on a virtual link; ethtool reads it back. A second
// keeper stands for the daemon's next start after a crash.
func TestTheKernelsSettingIsChangedAndRestored(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to create a veth pair")
	}
	if _, err := exec.LookPath("ethtool"); err != nil {
		t.Skip("needs ethtool to read the setting")
	}
	const iface = "stmtags0"
	// Without an address of its own, udev gives it another one a moment later.
	add := exec.Command("ip", "link", "add", iface, "address", "02:57:45:4d:00:05", "type", "veth")
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("create the link: %v\n%s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", iface).Run() })
	want := func(when, setting string) {
		t.Helper()
		out, err := exec.Command("ethtool", "-k", iface).Output()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "rx-vlan-offload: "+setting+"\n") {
			t.Errorf("%s: rx-vlan-offload is not %s", when, setting)
		}
	}
	want("before", "on")
	if virtual, err := vlantags.SystemCard().Virtual(iface); !virtual || err != nil {
		t.Errorf("virtual %v: %v", virtual, err)
	}
	if virtual, err := vlantags.SystemCard().Virtual("stmtags9"); err == nil {
		t.Errorf("an interface that is not there: virtual %v and no error", virtual)
	}
	dir := dataDir(t)
	release, err := vlantags.NewWith(dir, securedir.Options{}, takenForReal{vlantags.SystemCard()}).
		Keep(t.Context(), iface)
	if err != nil {
		t.Fatal(err)
	}
	want("while kept", "off")
	release()
	want("released", "on")

	if _, err = vlantags.NewWith(dir, securedir.Options{}, takenForReal{vlantags.SystemCard()}).
		Keep(t.Context(), iface); err != nil {
		t.Fatal(err)
	}
	want("killed", "off")
	vlantags.NewWith(dir, securedir.Options{}, takenForReal{vlantags.SystemCard()}).Restore()
	want("after the next start", "on")
}
