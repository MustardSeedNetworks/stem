// SPDX-License-Identifier: BUSL-1.1

package netif

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// vlanTablePath is where Linux lists its VLAN interfaces, once it has any.
const vlanTablePath = "/proc/net/vlan/config"

// IsVLAN reports whether name is a VLAN interface, whose frames the system tags.
func IsVLAN(name string) bool {
	return sysfs{FS: os.DirFS(sysfsBasePath)}.vlanParent(name) != ""
}

// ErrServiceVLAN reports a port whose only interface with a VLAN's number is of the 802.1ad
// kind. Its frames have another tag than an 802.1Q VLAN's.
var ErrServiceVLAN = errors.New("the interface with this VLAN ID is an 802.1ad one")

// VLANInterface is the interface that puts port's frames on the 802.1Q VLAN id, or "".
func VLANInterface(port string, id uint16) (string, error) {
	table, err := os.ReadFile(vlanTablePath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the VLAN interfaces: %w", err)
	}
	found := findVLANs(string(table), port, id)
	for _, name := range found {
		service, kindErr := isServiceVLAN(name)
		if kindErr != nil {
			return "", fmt.Errorf("read the kind of VLAN interface %q: %w", name, kindErr)
		}
		if !service {
			return name, nil
		}
	}
	if len(found) > 0 {
		return "", ErrServiceVLAN
	}
	return "", nil
}

// findVLANs looks in lines such as "eth0.100 | 100  | eth0", which follow two of titles.
func findVLANs(table, port string, id uint16) []string {
	var found []string
	const columns = 3
	for line := range strings.Lines(table) {
		fields := strings.Split(line, "|")
		if len(fields) != columns {
			continue
		}
		if strings.TrimSpace(fields[1]) == strconv.Itoa(int(id)) && strings.TrimSpace(fields[2]) == port {
			found = append(found, strings.TrimSpace(fields[0]))
		}
	}
	return found
}
