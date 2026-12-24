// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"slices"
	"testing"
)

func TestFindVLANs(t *testing.T) {
	const table = "VLAN Dev name\t | VLAN ID\n" +
		"Name-Type: VLAN_NAME_TYPE_RAW_PLUS_VID_NO_PAD\n" +
		"eth0.100       | 100  | eth0\n" +
		"voice          | 20  | eth0\n" +
		"eth1.100       | 100  | eth1\n"
	for _, tc := range []struct {
		port string
		id   uint16
		want []string
	}{
		{"eth0", 100, []string{"eth0.100"}},
		{"eth0", 20, []string{"voice"}},
		{"eth1", 100, []string{"eth1.100"}},
		{"eth1", 20, nil},
		{"eth0", 10, nil},
	} {
		if got := findVLANs(table, tc.port, tc.id); !slices.Equal(got, tc.want) {
			t.Errorf("VLAN %d on %s = %q, want %q", tc.id, tc.port, got, tc.want)
		}
	}
}
