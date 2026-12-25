// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"io/fs"
	"maps"
	"strconv"
	"testing"
	"testing/fstest"

	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
)

// port is what sysfs has of one interface, by the file's path below its directory.
type port map[string]string

func (p port) with(more port) port {
	all := port{}
	for _, files := range []port{p, more} {
		maps.Copy(all, files)
	}
	return all
}

func treeOf(ports map[string]port) fstest.MapFS {
	tree := fstest.MapFS{}
	for name, files := range ports {
		for file, text := range files {
			entry := &fstest.MapFile{Data: []byte(text)}
			if file == "device/driver" {
				entry.Mode = fs.ModeSymlink
			}
			tree[name+"/"+file] = entry
		}
	}
	return tree
}

func TestKeepsTagsOnlyWithoutAVLANInterface(t *testing.T) {
	tree := sysfs{FS: treeOf(map[string]port{
		"eth0":    {"uevent": "INTERFACE=eth0\n", "upper_eth0.100/x": ""},
		"eth0.10": {"uevent": "DEVTYPE=vlan\nINTERFACE=eth0.10\n", "lower_eth0/x": ""},
		"br0":     {"uevent": "DEVTYPE=bridge\n", "lower_eth1/x": "", "lower_eth0.10/x": ""},
		"br1":     {"uevent": "DEVTYPE=bridge\n", "lower_eth0/x": ""},
		"eth1":    {"uevent": "INTERFACE=eth1\n"},
	})}
	for name, want := range map[string]bool{
		"eth0": true, "eth0.10": false, "br0": false, "br1": true, "not there": false,
	} {
		if got := tree.keepsTags(name, maxStacked); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// unreadable is a tree in which one path cannot be read.
type unreadable struct {
	fs.FS

	path string
}

func (u unreadable) Open(name string) (fs.File, error) {
	if name == u.path {
		return nil, fs.ErrPermission
	}
	return u.FS.Open(name)
}

func TestKeepsTagsNeedsToReadEveryInterface(t *testing.T) {
	tree := treeOf(map[string]port{
		"br0": {"uevent": "DEVTYPE=bridge\n", "lower_eth0/x": ""}, "eth0": {"uevent": "INTERFACE=eth0\n"},
	})
	for path, want := range map[string]bool{
		"none": true, "br0": false, "br0/uevent": false, "eth0": false, "eth0/uevent": false,
	} {
		if got := (sysfs{FS: unreadable{tree, path}}).keepsTags("br0", maxStacked); got != want {
			t.Errorf("without %s: %v, want %v", path, got, want)
		}
	}
}

func TestKeepsTagsKnowsNothingOfADeeperStack(t *testing.T) {
	ports := map[string]port{}
	for i := range maxStacked + 1 {
		ports[strconv.Itoa(i)] = port{"uevent": "\n", "lower_" + strconv.Itoa(i-1) + "/x": ""}
	}
	ports["0"] = port{"uevent": "\n"}
	tree := sysfs{FS: treeOf(ports)}
	for name, want := range map[string]bool{strconv.Itoa(maxStacked - 1): true, strconv.Itoa(maxStacked): false} {
		if got := tree.keepsTags(name, maxStacked); got != want {
			t.Errorf("%s interfaces below it: %v, want %v", name, got, want)
		}
	}
}

func TestReadLinkFindsWhatALinkReallyCarries(t *testing.T) {
	full := port{"device/driver": "../drivers/ixgbe", "duplex": "full\n"}
	half := port{"device/driver": "../drivers/r8169", "duplex": "half\n"}
	member := port{"bonding_slave/state": "active\n", "bonding_slave/mii_status": "up\n"}
	bond := port{"bonding/slaves": "eth0 eth1\n", "duplex": "full\n"}
	vlan := func(parent string) port {
		return port{"uevent": "DEVTYPE=vlan\nINTERFACE=x\n", "lower_" + parent + "/x": "", "duplex": "full\n"}
	}
	for _, tc := range []struct {
		name  string
		ports map[string]port
		rates map[string]float64
		of    string
		want  linkspeed.Link
	}{
		{"a port", map[string]port{"eth0": full}, map[string]float64{"eth0": 1000}, "eth0", linkspeed.Link{Mbps: 1000}},
		{
			"half duplex",
			map[string]port{"eth0": half},
			map[string]float64{"eth0": 100},
			"eth0",
			linkspeed.Link{Mbps: 50, Limit: linkspeed.HalfDuplex},
		},
		{"no speed", map[string]port{"eth0": half}, nil, "eth0", linkspeed.Link{Limit: linkspeed.HalfDuplex}},
		{"no card behind it", map[string]port{"veth0": {"duplex": "full"}}, map[string]float64{"veth0": 10000}, "veth0", linkspeed.Link{Mbps: 10000, Virtual: true}},
		{"a virtual machine's card", map[string]port{"eth0": {"device/driver": "../drivers/vmxnet3"}}, map[string]float64{"eth0": 10000}, "eth0", linkspeed.Link{Mbps: 10000, Virtual: true}},
		{
			"a VLAN named with a dot",
			map[string]port{"eth0": full, "eth0.10": vlan("eth0")},
			map[string]float64{"eth0": 1000, "eth0.10": 1000},
			"eth0.10",
			linkspeed.Link{Mbps: 1000, TagBytes: 4},
		},
		{
			"a VLAN in a VLAN on half duplex",
			map[string]port{"eth0": half, "a": vlan("eth0"), "b": vlan("a")},
			map[string]float64{"eth0": 100, "a": 100, "b": 100},
			"b",
			linkspeed.Link{Mbps: 50, Limit: linkspeed.HalfDuplex, TagBytes: 8},
		},
		{
			"a bond of two speeds",
			map[string]port{"bond0": bond, "eth0": full.with(member), "eth1": full.with(member)},
			map[string]float64{"bond0": 11000, "eth0": 10000, "eth1": 1000},
			"bond0",
			linkspeed.Link{Mbps: 1000, Limit: linkspeed.BondMember},
		},
		{
			"a bond whose slower member only stands by",
			map[string]port{"bond0": bond, "eth0": full.with(member), "eth1": full.with(member).with(port{"bonding_slave/state": "backup"})},
			map[string]float64{"bond0": 10000, "eth0": 10000, "eth1": 1000},
			"bond0",
			linkspeed.Link{Mbps: 10000},
		},
		{
			"a bond whose slower member has no link",
			map[string]port{"bond0": bond, "eth0": full.with(member), "eth1": full.with(member).with(port{"bonding_slave/mii_status": "down"})},
			map[string]float64{"bond0": 10000, "eth0": 10000, "eth1": 1000},
			"bond0",
			linkspeed.Link{Mbps: 10000},
		},
		{
			"a bond with a member of unknown speed",
			map[string]port{"bond0": bond, "eth0": full.with(member), "eth1": full.with(member)},
			map[string]float64{"bond0": 1000, "eth0": 1000},
			"bond0",
			linkspeed.Link{Limit: linkspeed.BondMember},
		},
		{
			"a VLAN on a bond",
			map[string]port{"v": vlan("bond0"), "bond0": bond, "eth0": full.with(member), "eth1": full.with(member)},
			map[string]float64{"v": 2000, "bond0": 2000, "eth0": 1000, "eth1": 1000},
			"v",
			linkspeed.Link{Mbps: 1000, Limit: linkspeed.BondMember, TagBytes: 4},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sysfs{treeOf(tc.ports), func(name string) float64 { return tc.rates[name] }}.link(tc.of, maxStacked)
			if got != tc.want {
				t.Errorf("%+v, want %+v", got, tc.want)
			}
		})
	}
}
