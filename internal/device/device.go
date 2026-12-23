// SPDX-License-Identifier: BUSL-1.1

// Package device keeps the list of reflectors an operator tests: a name and
// an address each, entered by hand. The address is where test traffic goes. It
// says nothing about which machine answers there.
package device

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MustardSeedNetworks/roots/pkg/atomicfile"
)

const (
	// FileName is the device list, in the data directory.
	FileName = "devices.json"

	// MaxDevices bounds the list.
	MaxDevices = 100

	// MaxNameLength bounds a device's name, in characters.
	MaxNameLength = 64

	fileFormat = 1
	fileMode   = 0o600

	// maxFileBytes is far more than MaxDevices of the longest entries take.
	maxFileBytes = 1 << 20
)

// idPattern is what an ID looks like: it is part of a URL.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// IsID reports whether id can be a device's.
func IsID(id string) bool { return idPattern.MatchString(id) }

var (
	// ErrNotFound reports an ID no device has.
	ErrNotFound = errors.New("no such device")
	// ErrFull refuses a device past MaxDevices.
	ErrFull = errors.New("too many devices")
	// ErrName refuses a device's name.
	ErrName = errors.New("device name is empty, too long or not plain text")
	// ErrNameTaken refuses a name another device has.
	ErrNameTaken = errors.New("device name is in use")
	// ErrAddress refuses an address that is not one host's IPv4 address.
	ErrAddress = errors.New("device address is not the IPv4 address of one host")
	// ErrIPv6 refuses an IPv6 address: the test master sends IPv4 only.
	ErrIPv6 = errors.New("device address is IPv6")
	// ErrPort refuses UDP port 0.
	ErrPort = errors.New("device port is 0")
	// ErrAddressTaken refuses the address and port of another device.
	ErrAddressTaken = errors.New("device address is in use")
	// ErrUnusable reports a device file this version cannot use. The list
	// cannot be read or changed until it is dealt with.
	ErrUnusable = errors.New("the device file cannot be used")
)

// Target is what an operator enters for a device.
type Target struct {
	Name    string `json:"name"    jsonschema:"required"`
	Address string `json:"address" jsonschema:"required"`
	// Port is the UDP port the reflector answers on.
	Port uint16 `json:"port"`
}

// Device is a reflector in the list.
type Device struct {
	Target

	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type deviceFile struct {
	Format  int      `json:"format"`
	Devices []Device `json:"devices"`
}

// Store is the device list of one data directory. It is safe for concurrent
// use.
type Store struct {
	path string

	mu       sync.Mutex
	devices  []Device
	unusable error
	loaded   bool
}

// Open reads the list kept in dataDir. The Store it returns always answers:
// with an error it refuses every call, so a damaged list is never replaced by
// a new one without the operator knowing.
func Open(dataDir string) (*Store, error) {
	s := &Store{path: filepath.Join(dataDir, FileName)}
	s.devices, s.unusable = s.load()
	if s.unusable == nil {
		_, err := os.Stat(s.path)
		s.loaded = err == nil
	}
	return s, s.unusable
}

// Loaded reports whether there was a list on disk and it could be read. A device
// that is not in a missing or unusable list may still be one.
func (s *Store) Loaded() bool { return s.loaded }

func (s *Store) load() ([]Device, error) {
	file, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", ErrUnusable, s.path, maxFileBytes)
	}
	var content deviceFile
	if err = json.Unmarshal(data, &content); err != nil {
		return nil, fmt.Errorf("%w: %s is damaged: %w", ErrUnusable, s.path, err)
	}
	if content.Format != fileFormat {
		return nil, fmt.Errorf("%w: %s has format %d and this version reads format %d",
			ErrUnusable, s.path, content.Format, fileFormat)
	}
	// A restored or edited file gets the checks an entry gets, because its
	// addresses are where traffic will be sent.
	if len(content.Devices) > MaxDevices {
		return nil, fmt.Errorf("%w: %s holds %d devices, more than %d",
			ErrUnusable, s.path, len(content.Devices), MaxDevices)
	}
	devices := make([]Device, 0, len(content.Devices))
	for _, d := range content.Devices {
		if !IsID(d.ID) || slices.ContainsFunc(devices, func(o Device) bool { return o.ID == d.ID }) {
			return nil, fmt.Errorf("%w: the device ID %q in %s is missing, not one or used twice",
				ErrUnusable, d.ID, s.path)
		}
		if d.Target, err = check(d.Target, devices, d.ID); err != nil {
			return nil, fmt.Errorf("%w: device %q in %s: %w", ErrUnusable, d.Name, s.path, err)
		}
		devices = append(devices, d)
	}
	return devices, nil
}

// saveLocked replaces the file with devices and adopts them only once they are
// on disk.
func (s *Store) saveLocked(devices []Device) error {
	data, err := json.Marshal(deviceFile{Format: fileFormat, Devices: devices})
	if err != nil {
		return fmt.Errorf("encode the devices: %w", err)
	}
	if err = atomicfile.WriteFile(s.path, data, fileMode); err != nil {
		return fmt.Errorf("write the devices: %w", err)
	}
	s.devices = devices
	return nil
}

// List returns every device, by name.
func (s *Store) List() ([]Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable != nil {
		return nil, s.unusable
	}
	// Never nil: an empty list is a list on the wire too.
	devices := append([]Device{}, s.devices...)
	slices.SortFunc(devices, func(a, b Device) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return devices, nil
}

// Get returns the device with the given ID.
func (s *Store) Get(id string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, err := s.indexLocked(id)
	if err != nil {
		return Device{}, err
	}
	return s.devices[at], nil
}

// At returns the device with the given address and UDP port.
func (s *Store) At(address string, port uint16) (Device, error) {
	host, err := netip.ParseAddr(strings.TrimSpace(address))
	if err != nil {
		return Device{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable != nil {
		return Device{}, s.unusable
	}
	at := slices.IndexFunc(s.devices, func(d Device) bool {
		return d.Address == host.Unmap().String() && d.Port == port
	})
	if at < 0 {
		return Device{}, ErrNotFound
	}
	return s.devices[at], nil
}

// Add puts a new device in the list.
func (s *Store) Add(target Target) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unusable != nil {
		return Device{}, s.unusable
	}
	target, err := check(target, s.devices, "")
	if err != nil {
		return Device{}, err
	}
	if len(s.devices) >= MaxDevices {
		return Device{}, ErrFull
	}
	now := time.Now().UTC()
	added := Device{Target: target, ID: rand.Text(), CreatedAt: now, UpdatedAt: now}
	return added, s.saveLocked(append(slices.Clone(s.devices), added))
}

// Update replaces what was entered for the device with the given ID.
func (s *Store) Update(id string, target Target) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, err := s.indexLocked(id)
	if err != nil {
		return Device{}, err
	}
	if target, err = check(target, s.devices, id); err != nil {
		return Device{}, err
	}
	changed := slices.Clone(s.devices)
	changed[at].Target = target
	changed[at].UpdatedAt = time.Now().UTC()
	return changed[at], s.saveLocked(changed)
}

// Remove takes the device with the given ID off the list and returns what it
// was.
func (s *Store) Remove(id string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, err := s.indexLocked(id)
	if err != nil {
		return Device{}, err
	}
	removed := s.devices[at]
	return removed, s.saveLocked(slices.Delete(slices.Clone(s.devices), at, at+1))
}

func (s *Store) indexLocked(id string) (int, error) {
	if s.unusable != nil {
		return 0, s.unusable
	}
	at := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if at < 0 {
		return 0, ErrNotFound
	}
	return at, nil
}

// Check refuses a target that the list would not take, or would store in another
// form. Whether another device has the same name or address is not its concern.
func Check(target Target) error {
	stored, err := check(target, nil, "")
	if err == nil && stored != target {
		err = ErrAddress
	}
	return err
}

// checkName refuses a name that is empty, too long, or holds anything but
// printable characters: a line break or a change of text direction could make a
// list or a report say something else.
func checkName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength ||
		strings.ContainsFunc(name, func(r rune) bool { return r == utf8.RuneError || !unicode.IsPrint(r) }) {
		return ErrName
	}
	return nil
}

// oneHost reports whether an IPv4 address can be that of another host. The
// blocks 0.0.0.0/8 and 240.0.0.0/4, broadcast included, are no host's.
func oneHost(address netip.Addr) bool {
	first := address.As4()[0]
	return first != 0 && first < 240 && !address.IsLoopback() && !address.IsMulticast()
}

// check returns target as it is stored, or why it cannot be. The device with
// the ID self does not count as another one.
func check(target Target, devices []Device, self string) (Target, error) {
	target.Name = strings.TrimSpace(target.Name)
	if err := checkName(target.Name); err != nil {
		return Target{}, err
	}
	address, err := netip.ParseAddr(strings.TrimSpace(target.Address))
	switch {
	case err != nil:
		return Target{}, ErrAddress
	case !address.Is4():
		return Target{}, ErrIPv6
	case !oneHost(address):
		return Target{}, ErrAddress
	}
	target.Address = address.String()
	if target.Port == 0 {
		return Target{}, ErrPort
	}
	for _, other := range devices {
		switch {
		case other.ID == self:
		case strings.EqualFold(other.Name, target.Name):
			return Target{}, ErrNameTaken
		case other.Address == target.Address && other.Port == target.Port:
			return Target{}, ErrAddressTaken
		}
	}
	return target, nil
}
