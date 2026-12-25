//go:build linux

// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"encoding/binary"
	"errors"
	"slices"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func encoded(kind uint16, value ...[]byte) []byte {
	data := slices.Concat(value...)
	attr := binary.NativeEndian.AppendUint16(nil, uint16(unix.SizeofNlAttr+len(data)))
	attr = append(binary.NativeEndian.AppendUint16(attr, kind), data...)
	for len(attr)%unix.NLA_ALIGNTO != 0 {
		attr = append(attr, 0)
	}
	return attr
}

func link(name, kind string, parent uint32, id, protocol uint16, more ...[]byte) syscall.NetlinkMessage {
	return syscall.NetlinkMessage{
		Header: syscall.NlMsghdr{Type: unix.RTM_NEWLINK},
		Data: slices.Concat(make([]byte, unix.SizeofIfInfomsg),
			encoded(unix.IFLA_IFNAME, []byte(name+"\x00")),
			encoded(unix.IFLA_LINK, binary.NativeEndian.AppendUint32(nil, parent)),
			slices.Concat(more...),
			encoded(unix.IFLA_LINKINFO|unix.NLA_F_NESTED,
				encoded(unix.IFLA_INFO_KIND, []byte(kind)),
				encoded(unix.IFLA_INFO_DATA,
					encoded(unix.IFLA_VLAN_PROTOCOL, binary.BigEndian.AppendUint16(nil, protocol)),
					encoded(unix.IFLA_VLAN_ID, binary.NativeEndian.AppendUint16(nil, id))))),
	}
}

func TestFindVLAN(t *testing.T) {
	t.Parallel()
	const eth0, eth1 = 2, 3
	links := []syscall.NetlinkMessage{
		{Header: syscall.NlMsghdr{Type: unix.NLMSG_DONE}},
		{Header: syscall.NlMsghdr{Type: unix.RTM_NEWLINK}, Data: []byte{0}},
		link("elsewhere", "vlan", eth0, 100, unix.ETH_P_8021Q,
			encoded(unix.IFLA_LINK_NETNSID, binary.NativeEndian.AppendUint32(nil, 0))),
		link("other", "macvlan", eth0, 100, unix.ETH_P_8021Q),
		link("service", "vlan", eth0, 100, unix.ETH_P_8021AD),
		link("eth0.100", "vlan", eth0, 100, unix.ETH_P_8021Q),
		link("voice", "vlan", eth0, 20, unix.ETH_P_8021Q),
		link("eth1.s", "vlan", eth1, 100, unix.ETH_P_8021AD),
	}
	for name, tc := range map[string]struct {
		parent int
		id     uint16
		want   string
		err    error
	}{
		"beside an 802.1ad one":  {parent: eth0, id: 100, want: "eth0.100"},
		"with a name of its own": {parent: eth0, id: 20, want: "voice"},
		"only an 802.1ad one":    {parent: eth1, id: 100, err: ErrServiceVLAN},
		"on another port":        {parent: eth1, id: 20},
		"none":                   {parent: eth0, id: 10},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, err := findVLAN(links, tc.parent, tc.id); got != tc.want || !errors.Is(err, tc.err) {
				t.Errorf("found %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}
