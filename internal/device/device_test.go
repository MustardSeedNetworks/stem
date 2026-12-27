// SPDX-License-Identifier: BUSL-1.1

package device_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

func open(t *testing.T, dir string) *device.Store {
	t.Helper()
	s, err := device.Open(dir, trust(t))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func list(t *testing.T, s *device.Store) []device.Device {
	t.Helper()
	devices, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	return devices
}

func add(t *testing.T, s *device.Store, name, address string) device.Device {
	t.Helper()
	d, err := s.Add(device.Target{Name: name, Address: address, Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDevicesSurviveAReopen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := open(t, dir)
	kept := add(t, s, " Büro Süd ", " 192.0.2.10 ")
	gone := add(t, s, "gone", "192.0.2.11")
	if _, err := s.Remove(gone.ID); err != nil {
		t.Fatal(err)
	}
	changed, err := s.Update(kept.ID, device.Target{Name: "Oslo", Address: "192.0.2.12", Port: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if changed.ID != kept.ID || !changed.CreatedAt.Equal(kept.CreatedAt) || changed.UpdatedAt.Before(kept.UpdatedAt) {
		t.Errorf("changed = %+v, want the same device as %+v", changed, kept)
	}
	add(t, s, "bergen", "192.0.2.13")

	after := list(t, open(t, dir))
	if len(after) != 2 || after[0].Name != "bergen" || after[1] != changed {
		t.Errorf("after a reopen: %+v, want bergen, then %+v", after, changed)
	}
	info, err := os.Stat(filepath.Join(dir, device.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the file has mode %v, want 0600", info.Mode().Perm())
	}
}

func TestWhatADeviceMayBe(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		target device.Target
		want   error
	}{
		"valid":                  {device.Target{Name: "new", Address: "198.51.100.7", Port: 1}, nil},
		"same address, new port": {device.Target{Name: "new", Address: "192.0.2.10", Port: 3843}, nil},
		"no name":                {device.Target{Name: " ", Address: "198.51.100.7", Port: 1}, device.ErrName},
		"control character":      {device.Target{Name: "a\nb", Address: "198.51.100.7", Port: 1}, device.ErrName},
		"text direction override": {
			device.Target{Name: "a\u202eb", Address: "198.51.100.7", Port: 1}, device.ErrName,
		},
		"name too long": {
			device.Target{Name: strings.Repeat("é", device.MaxNameLength+1), Address: "198.51.100.7", Port: 1},
			device.ErrName,
		},
		"name in use": {device.Target{Name: "tAKEN", Address: "198.51.100.7", Port: 1}, device.ErrNameTaken},
		"address in use": {
			device.Target{Name: "new", Address: "192.0.2.10", Port: 3842},
			device.ErrAddressTaken,
		},
		"no port":               {device.Target{Name: "new", Address: "198.51.100.7"}, device.ErrPort},
		"no address":            {device.Target{Name: "new", Port: 1}, device.ErrAddress},
		"host name":             {device.Target{Name: "new", Address: "reflector.example", Port: 1}, device.ErrAddress},
		"shell in the address":  {device.Target{Name: "new", Address: "192.0.2.1;id", Port: 1}, device.ErrAddress},
		"port in the address":   {device.Target{Name: "new", Address: "192.0.2.1:80", Port: 1}, device.ErrAddress},
		"network":               {device.Target{Name: "new", Address: "192.0.2.0/24", Port: 1}, device.ErrAddress},
		"ambiguous octal":       {device.Target{Name: "new", Address: "192.0.2.010", Port: 1}, device.ErrAddress},
		"unspecified":           {device.Target{Name: "new", Address: "0.0.0.0", Port: 1}, device.ErrAddress},
		"loopback":              {device.Target{Name: "new", Address: "127.0.0.1", Port: 1}, device.ErrAddress},
		"multicast":             {device.Target{Name: "new", Address: "224.0.0.1", Port: 1}, device.ErrAddress},
		"this network":          {device.Target{Name: "new", Address: "0.1.2.3", Port: 1}, device.ErrAddress},
		"reserved":              {device.Target{Name: "new", Address: "240.0.0.1", Port: 1}, device.ErrAddress},
		"broadcast":             {device.Target{Name: "new", Address: "255.255.255.255", Port: 1}, device.ErrAddress},
		"IPv6":                  {device.Target{Name: "new", Address: "2001:db8::1", Port: 1}, device.ErrIPv6},
		"IPv4 written as IPv6":  {device.Target{Name: "new", Address: "::ffff:192.0.2.1", Port: 1}, device.ErrIPv6},
		"IPv6 with a zone name": {device.Target{Name: "new", Address: "fe80::1%eth0", Port: 1}, device.ErrIPv6},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := open(t, t.TempDir())
			taken := add(t, s, "Taken", "192.0.2.10")
			other := add(t, s, "other", "192.0.2.20")
			added, err := s.Add(tt.target)
			if !errors.Is(err, tt.want) {
				t.Errorf("Add = %v, want %v", err, tt.want)
			}
			if err == nil {
				remove(t, s, added.ID)
			}
			if _, err = s.Update(other.ID, tt.target); !errors.Is(err, tt.want) {
				t.Errorf("Update = %v, want %v", err, tt.want)
			}
			// Its own name and address are not another device's.
			back, err := s.Update(other.ID, other.Target)
			if got := list(t, s); err != nil || len(got) != 2 || got[0] != back || got[1] != taken {
				t.Errorf("saved unchanged: %v, the list is %+v", err, got)
			}
		})
	}
}

func remove(t *testing.T, s *device.Store, id string) {
	t.Helper()
	if _, err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
}

func TestTheListIsBounded(t *testing.T) {
	t.Parallel()
	s := open(t, t.TempDir())
	for i := range device.MaxDevices {
		add(t, s, fmt.Sprint("site ", i), fmt.Sprint("192.0.2.", i+1))
	}
	_, err := s.Add(device.Target{Name: "one more", Address: "198.51.100.1", Port: 3842})
	if !errors.Is(err, device.ErrFull) {
		t.Errorf("device %d: %v, want ErrFull", device.MaxDevices+1, err)
	}
}

func TestAnUnknownDevice(t *testing.T) {
	t.Parallel()
	s := open(t, t.TempDir())
	if _, err := s.Remove("x"); !errors.Is(err, device.ErrNotFound) {
		t.Errorf("Remove = %v, want ErrNotFound", err)
	}
	target := device.Target{Name: "a", Address: "192.0.2.1", Port: 1}
	if _, err := s.Update("x", target); !errors.Is(err, device.ErrNotFound) {
		t.Errorf("Update = %v, want ErrNotFound", err)
	}
}

// A file that is damaged, or holds an address no operator could have entered,
// is left as it is: the list is neither used nor replaced.
func TestAnUnusableFileIsKept(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"damaged":       `{"format":1,"devices":[{"id"`,
		"newer format":  `{"format":2,"devices":[]}`,
		"no ID":         `{"format":1,"devices":[{"name":"a","address":"192.0.2.1","port":1}]}`,
		"bad address":   `{"format":1,"devices":[{"id":"x","name":"a","address":"255.255.255.255","port":1}]}`,
		"the same name": `{"format":1,"devices":[{"id":"x","name":"a","address":"192.0.2.1","port":1},{"id":"y","name":"A","address":"192.0.2.2","port":1}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, device.FileName)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := device.Open(dir, trust(t))
			if !errors.Is(err, device.ErrUnusable) {
				t.Fatalf("Open = %v, want ErrUnusable", err)
			}
			if _, err = s.List(); !errors.Is(err, device.ErrUnusable) {
				t.Errorf("List = %v, want ErrUnusable", err)
			}
			if _, err = s.Add(
				device.Target{Name: "b", Address: "192.0.2.9", Port: 1},
			); !errors.Is(
				err,
				device.ErrUnusable,
			) {
				t.Errorf("Add = %v, want ErrUnusable", err)
			}
			if _, err = s.Remove("x"); !errors.Is(err, device.ErrUnusable) {
				t.Errorf("Remove = %v, want ErrUnusable", err)
			}
			if after, readErr := os.ReadFile(path); readErr != nil || string(after) != content {
				t.Errorf("the file changed to %q, %v", after, readErr)
			}
		})
	}
}

// A change that cannot be written did not happen.
func TestAFailedWriteChangesNothing(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s := open(t, dir)
	kept := add(t, s, "kept", "192.0.2.1")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(device.Target{Name: "new", Address: "192.0.2.2", Port: 1}); err == nil {
		t.Error("Add reported success with nowhere to write")
	}
	if _, err := s.Remove(kept.ID); err == nil {
		t.Error("Remove reported success with nowhere to write")
	}
	if got := list(t, s); len(got) != 1 || got[0] != kept {
		t.Errorf("the list is %+v, want it unchanged", got)
	}
}

func deviceFileOf(entries ...string) string {
	return `{"format":1,"devices":[` + strings.Join(entries, ",") + `]}`
}

func entry(id, name, address string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"address":%q,"port":1}`, id, name, address)
}

// Choosing a device tests that device: two cannot share an ID, and an address is
// compared as it will be used.
func TestAFileThatWouldConfuseDevicesIsUnusable(t *testing.T) {
	t.Parallel()
	many := make([]string, 0, device.MaxDevices+1)
	for i := range device.MaxDevices + 1 {
		many = append(many, entry(fmt.Sprint("d", i), fmt.Sprint("site ", i), fmt.Sprint("192.0.2.", i+1)))
	}
	for name, content := range map[string]string{
		"one ID twice":      deviceFileOf(entry("x", "a", "192.0.2.1"), entry("x", "b", "192.0.2.2")),
		"an ID with a path": deviceFileOf(entry("../x", "a", "192.0.2.1")),
		"one address twice, once with a space": deviceFileOf(
			entry("x", "a", "192.0.2.1"), entry("y", "b", " 192.0.2.1")),
		"too many devices": deviceFileOf(many...),
		"too large":        deviceFileOf(entry("x", "a", "192.0.2.1")) + strings.Repeat(" ", 1<<20),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, device.FileName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := device.Open(dir, trust(t)); !errors.Is(err, device.ErrUnusable) {
				t.Errorf("Open = %v, want ErrUnusable", err)
			}
		})
	}
}

func TestAFileIsReadAsItWouldBeStored(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	content := deviceFileOf(entry("x", " Oslo ", " 192.0.2.1 "))
	if err := os.WriteFile(filepath.Join(dir, device.FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := list(t, open(t, dir)); len(got) != 1 || got[0].Name != "Oslo" || got[0].Address != "192.0.2.1" {
		t.Errorf("the list is %+v, want the name and address without spaces", got)
	}
}

func trust(t *testing.T) securedir.Options {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	return trust
}

func TestARefusedDeviceListStaysAsItIs(t *testing.T) {
	t.Parallel()
	for name, content := range storedfiletest.Refused(t, []byte(deviceFileOf(entry("x", "a", "192.0.2.1")))) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, device.FileName)
			storedfiletest.Put(t, path, content)
			s, err := device.Open(dir, trust(t))
			if !errors.Is(err, device.ErrUnusable) {
				t.Errorf("Open = %v, want ErrUnusable", err)
			}
			if _, err = s.List(); !errors.Is(err, device.ErrUnusable) {
				t.Errorf("List = %v, want ErrUnusable", err)
			}
			if _, err = s.Add(device.Target{Name: "b", Address: "192.0.2.9", Port: 1}); !errors.Is(
				err,
				device.ErrUnusable,
			) {
				t.Errorf("Add = %v, want ErrUnusable", err)
			}
			storedfiletest.Unchanged(t, path, content)
		})
	}
}
