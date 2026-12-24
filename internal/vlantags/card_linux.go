// SPDX-License-Identifier: BUSL-1.1

package vlantags

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/MustardSeedNetworks/stem/internal/ethtool"
)

const sysfsNet = "/sys/class/net"

// rxVLAN is ETH_FLAG_RXVLAN of linux/ethtool.h: the card takes the tags out.
const rxVLAN = 1 << 8

type systemCard struct{}

// ethtoolValue is struct ethtool_value.
type ethtoolValue struct {
	cmd  uint32
	data uint32
}

// maxAddrLen is MAX_ADDR_LEN of linux/netdevice.h.
const maxAddrLen = 32

// ethtoolPermAddr is struct ethtool_perm_addr with room for any address.
type ethtoolPermAddr struct {
	cmd  uint32
	size uint32
	data [maxAddrLen]byte
}

func flags(iface string) (uint32, error) {
	value := ethtoolValue{cmd: unix.ETHTOOL_GFLAGS}
	if err := ethtool.Do(iface, &value); err != nil {
		return 0, fmt.Errorf("read the card's settings: %w", err)
	}
	return value.data, nil
}

func (systemCard) Virtual(iface string) (bool, error) {
	_, err := os.Stat(filepath.Join(sysfsNet, iface, "device"))
	if errors.Is(err, fs.ErrNotExist) {
		// Not even an interface, or one without a card.
		_, err = os.Stat(filepath.Join(sysfsNet, iface))
		return true, err
	}
	return false, err
}

func (systemCard) Strips(iface string) (bool, error) {
	now, err := flags(iface)
	return now&rxVLAN != 0, err
}

func (systemCard) SetStrips(iface string, strips bool) error {
	now, err := flags(iface)
	if err != nil {
		return err
	}
	value := ethtoolValue{cmd: unix.ETHTOOL_SFLAGS, data: now &^ rxVLAN}
	if strips {
		value.data = now | rxVLAN
	}
	if err = ethtool.Do(iface, &value); err != nil {
		return fmt.Errorf("change the card's VLAN setting: %w", err)
	}
	return nil
}

func (systemCard) StripsServiceTags(iface string) (bool, error) {
	strips, err := ethtool.Feature(iface, "rx-vlan-stag-hw-parse")
	if errors.Is(err, ethtool.ErrNoFeature) {
		return false, nil
	}
	return strips, err
}

func (systemCard) Link(iface string) (Link, error) {
	text, err := readSysfs(iface, "carrier_changes")
	if err != nil {
		return Link{}, err
	}
	changes, err := strconv.Atoi(text)
	// An interface that is switched off has no carrier to read.
	carrier, _ := readSysfs(iface, "carrier")
	return Link{Up: carrier == "1", Changes: changes}, err
}

// Address is the one the card was made with, where the driver knows it: the one in use can
// change while the card stays the same.
func (systemCard) Address(iface string) (string, error) {
	inUse, err := readSysfs(iface, "address")
	if err != nil {
		return "", err
	}
	made := ethtoolPermAddr{cmd: unix.ETHTOOL_GPERMADDR, size: maxAddrLen}
	if ethtool.Do(iface, &made) == nil && made.data != [maxAddrLen]byte{} {
		return net.HardwareAddr(made.data[:min(made.size, maxAddrLen)]).String(), nil
	}
	return inUse, nil
}

func readSysfs(iface, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(sysfsNet, iface, name))
	return strings.TrimSpace(string(data)), err
}
