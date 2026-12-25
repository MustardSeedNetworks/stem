// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"encoding/binary"
	"fmt"
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

// VLANInterface is the interface that puts port's frames on the 802.1Q VLAN id, or "". It
// asks the kernel over netlink, which any account may do: only root can read the list in
// /proc/net/vlan, and Stem's service is not root.
func VLANInterface(port string, id uint16) (string, error) {
	parent, err := net.InterfaceByName(port)
	if err != nil {
		return "", fmt.Errorf("find port %q: %w", port, err)
	}
	answer, err := syscall.NetlinkRIB(unix.RTM_GETLINK, unix.AF_UNSPEC)
	if err != nil {
		return "", fmt.Errorf("ask for the VLAN interfaces: %w", err)
	}
	messages, err := syscall.ParseNetlinkMessage(answer)
	if err != nil {
		return "", fmt.Errorf("read the VLAN interfaces: %w", err)
	}
	return findVLAN(messages, parent.Index, id)
}

func findVLAN(messages []syscall.NetlinkMessage, parent int, id uint16) (string, error) {
	var service bool
	for _, message := range messages {
		if message.Header.Type != unix.RTM_NEWLINK || len(message.Data) < unix.SizeofIfInfomsg {
			continue
		}
		link := message.Data[unix.SizeofIfInfomsg:]
		info := attribute(link, unix.IFLA_LINKINFO)
		data := attribute(info, unix.IFLA_INFO_DATA)
		on, number := attribute(link, unix.IFLA_LINK), attribute(data, unix.IFLA_VLAN_ID)
		// The parent's index can be one of another network namespace.
		if unix.ByteSliceToString(attribute(info, unix.IFLA_INFO_KIND)) != "vlan" ||
			attribute(link, unix.IFLA_LINK_NETNSID) != nil ||
			len(on) != 4 || int(binary.NativeEndian.Uint32(on)) != parent ||
			len(number) != 2 || binary.NativeEndian.Uint16(number) != id {
			continue
		}
		protocol := attribute(data, unix.IFLA_VLAN_PROTOCOL)
		if len(protocol) == 2 && binary.BigEndian.Uint16(protocol) == unix.ETH_P_8021AD {
			service = true
			continue
		}
		return unix.ByteSliceToString(attribute(link, unix.IFLA_IFNAME)), nil
	}
	if service {
		return "", ErrServiceVLAN
	}
	return "", nil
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
