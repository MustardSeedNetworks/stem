// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"io/fs"
	"net"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
)

// vlanTagBytes is what an 802.1Q tag adds to each frame on the wire.
const vlanTagBytes = 4

// maxStacked is how many interfaces may lie on top of each other: tags on a bond, say.
const maxStacked = 8

// ReadLink is what the system says of name's link, with what makes it carry less than
// its driver reports. rate is what a driver reports, in Mbps, or 0.
func ReadLink(name string, rate func(iface string) float64) linkspeed.Link {
	link := sysfs{os.DirFS(sysfsBasePath), rate}.link(name, maxStacked)
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return linkspeed.Link{Down: true}
	}
	link.Card, link.Down = iface.HardwareAddr.String(), iface.Flags&net.FlagRunning == 0
	return link
}

type sysfs struct {
	fs.FS

	rate func(iface string) float64
}

func (s sysfs) link(name string, depth int) linkspeed.Link {
	if depth == 0 {
		return linkspeed.Link{}
	}
	if parent := s.vlanParent(name); parent != "" {
		link := s.link(parent, depth-1)
		link.TagBytes += vlanTagBytes
		return link
	}
	if members := s.text(name, "bonding/slaves"); members != "" {
		return s.bond(name, strings.Fields(members), depth)
	}
	link := linkspeed.Link{Mbps: s.rate(name), Virtual: s.isVirtual(name)}
	if s.text(name, "duplex") == "half" {
		// The frames come back over the same link.
		link.Mbps, link.Limit = link.Mbps*linkspeed.HalfDuplexShare, linkspeed.HalfDuplex
	}
	return link
}

// bond is the slowest member that carries traffic: one stream uses one member, and the
// bond's driver reports them all together.
func (s sysfs) bond(name string, members []string, depth int) linkspeed.Link {
	var slowest linkspeed.Link
	active := 0
	for _, member := range members {
		if s.text(member, "bonding_slave/state") != "active" || s.text(member, "bonding_slave/mii_status") != "up" {
			continue
		}
		link := s.link(member, depth-1)
		if active++; active == 1 || link.Mbps < slowest.Mbps {
			slowest = link
		}
	}
	if slowest.Limit == "" && slowest.Mbps < s.rate(name) {
		slowest.Limit = linkspeed.BondMember
	}
	return slowest
}

// vlanParent is the interface that name's tagged frames go out on, or "".
func (s sysfs) vlanParent(name string) string {
	if !isVLAN(s.text(name, "uevent")) {
		return ""
	}
	lower, err := s.below(name)
	if err != nil || len(lower) == 0 {
		return ""
	}
	return lower[0]
}

func isVLAN(uevent string) bool { return slices.Contains(strings.Fields(uevent), "DEVTYPE=vlan") }

// keepsTags reports whether name and all below it, at most depth interfaces deep, are known
// to be no VLAN interface. What cannot be read is not known.
func (s sysfs) keepsTags(name string, depth int) bool {
	uevent, err := fs.ReadFile(s.FS, path.Join(name, "uevent"))
	if err != nil || depth == 0 || isVLAN(string(uevent)) {
		return false
	}
	lower, err := s.below(name)
	return err == nil && !slices.ContainsFunc(lower, func(port string) bool { return !s.keepsTags(port, depth-1) })
}

// below are the interfaces that name's frames go out on.
func (s sysfs) below(name string) ([]string, error) {
	entries, err := fs.ReadDir(s.FS, name)
	if err != nil {
		return nil, err
	}
	var lower []string
	for _, entry := range entries {
		if parent, found := strings.CutPrefix(entry.Name(), "lower_"); found {
			lower = append(lower, parent)
		}
	}
	return lower, nil
}

// isVirtual reports whether name is no physical port, whose driver makes its speed up.
func (s sysfs) isVirtual(name string) bool {
	if _, err := fs.Stat(s.FS, path.Join(name, "device")); err != nil {
		return true
	}
	driver, err := fs.ReadLink(s.FS, path.Join(name, "device/driver"))
	return err == nil && slices.Contains(
		[]string{"virtio_net", "vmxnet3", "hv_netvsc", "vif", "xen_netfront"}, path.Base(driver),
	)
}

func (s sysfs) text(name, file string) string {
	data, err := fs.ReadFile(s.FS, path.Join(name, file))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
