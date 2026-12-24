// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"encoding/binary"
	"io/fs"
	"syscall"

	"golang.org/x/sys/unix"
)

// isServiceVLAN reports whether a VLAN interface's tags are 802.1ad ones. /proc does not say.
func isServiceVLAN(name string) (bool, error) {
	answer, err := syscall.NetlinkRIB(unix.RTM_GETLINK, unix.AF_UNSPEC)
	if err != nil {
		return false, err
	}
	messages, err := syscall.ParseNetlinkMessage(answer)
	if err != nil {
		return false, err
	}
	for _, message := range messages {
		if message.Header.Type != unix.RTM_NEWLINK || len(message.Data) < unix.SizeofIfInfomsg {
			continue
		}
		link := message.Data[unix.SizeofIfInfomsg:]
		if unix.ByteSliceToString(attribute(link, unix.IFLA_IFNAME)) != name {
			continue
		}
		info := attribute(link, unix.IFLA_LINKINFO)
		protocol := attribute(attribute(info, unix.IFLA_INFO_DATA), unix.IFLA_VLAN_PROTOCOL)
		return len(protocol) == 2 && binary.BigEndian.Uint16(protocol) == unix.ETH_P_8021AD, nil
	}
	return false, fs.ErrNotExist
}

// attribute is the value of the first netlink attribute of a kind in data, nil without one.
func attribute(data []byte, kind uint16) []byte {
	for len(data) >= unix.SizeofNlAttr {
		length := int(binary.NativeEndian.Uint16(data))
		if length < unix.SizeofNlAttr || length > len(data) {
			return nil
		}
		if binary.NativeEndian.Uint16(data[2:])&^(unix.NLA_F_NESTED|unix.NLA_F_NET_BYTEORDER) == kind {
			return data[unix.SizeofNlAttr:length]
		}
		data = data[min((length+unix.NLA_ALIGNTO-1)&^(unix.NLA_ALIGNTO-1), len(data)):]
	}
	return nil
}
