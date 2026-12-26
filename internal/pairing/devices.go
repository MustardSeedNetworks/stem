// SPDX-License-Identifier: BUSL-1.1

package pairing

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/device"
)

// DevicesDir holds a test master's copy of each reflector's code, one file for
// each device, relative to the data directory.
const DevicesDir = dirName + "/devices"

const deviceSuffix = ".json"

// TakenError refuses a code whose reflector is already paired as another device.
// Two names for one reflector would report it twice.
type TakenError struct{ DeviceID string }

func (e *TakenError) Error() string { return "the reflector is paired as device " + e.DeviceID }

// DevicePairing is what a test master needs to recognize a device's reflector and
// to be recognized by it. Where the reflector is, the device says.
type DevicePairing struct {
	Fingerprint string
	// Port is the TCP port of the reflector's session listener.
	Port   string
	Secret Secret
}

// At is the code that reaches the reflector at host.
func (p DevicePairing) At(host string) Code {
	return Code{Address: net.JoinHostPort(host, p.Port), Fingerprint: p.Fingerprint, Secret: p.Secret}
}

type savedDevice struct {
	Fingerprint string `json:"fingerprint"`
	Port        string `json:"port"`
	Secret      []byte `json:"secret"`
}

// IsDeviceFile reports whether name, in [DevicesDir], is a device's pairing.
func IsDeviceFile(name string) bool {
	id, ok := strings.CutSuffix(name, deviceSuffix)
	return ok && device.IsID(id)
}

func deviceFile(id string) (string, error) {
	if !device.IsID(id) {
		return "", device.ErrNotFound
	}
	return path.Join(path.Base(DevicesDir), id+deviceSuffix), nil
}

// SaveDevice pairs the device with the reflector that made code, in place of any
// it was paired with. It fails with a [TakenError] if another device has it.
func (s *Store) SaveDevice(id string, code Code) error {
	name, err := deviceFile(id)
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(code.Address)
	if err != nil {
		return fmt.Errorf("read the reflector's port: %w", err)
	}
	s.devicesMu.Lock()
	defer s.devicesMu.Unlock()
	if err = s.free(id, code.Fingerprint); err != nil {
		return err
	}
	return replace(s, name, savedDevice{Fingerprint: code.Fingerprint, Port: port, Secret: code.Secret.value[:]})
}

// free fails if a device other than id is paired with the reflector that has the
// fingerprint.
func (s *Store) free(id, fingerprint string) error {
	paired, err := s.Devices()
	if err != nil {
		return err
	}
	for _, other := range paired {
		if other == id {
			continue
		}
		// One that cannot be read cannot be used either, so it holds nothing.
		if held, readErr := s.Device(other); readErr == nil && held.Fingerprint == fingerprint {
			return &TakenError{DeviceID: other}
		}
	}
	return nil
}

// Devices are the IDs that a pairing is kept for, readable or not.
func (s *Store) Devices() ([]string, error) {
	dataDir, err := securedir.Canonical(s.dataDir, s.trust)
	if err != nil {
		return nil, fmt.Errorf("open the data directory: %w", err)
	}
	files, err := os.ReadDir(filepath.Join(dataDir, filepath.FromSlash(DevicesDir)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list the pairings: %w", err)
	}
	var ids []string
	for _, file := range files {
		if IsDeviceFile(file.Name()) {
			ids = append(ids, strings.TrimSuffix(file.Name(), deviceSuffix))
		}
	}
	return ids, nil
}

// Device is the device's pairing, or [ErrNotPaired].
func (s *Store) Device(id string) (DevicePairing, error) {
	name, err := deviceFile(id)
	if err != nil {
		return DevicePairing{}, err
	}
	saved, err := read[savedDevice](s, name)
	if err != nil {
		return DevicePairing{}, err
	}
	return saved.open()
}

// Check refuses a pairing that no reflector can have made.
func (d savedDevice) Check() error {
	_, err := d.open()
	return err
}

func (d savedDevice) open() (DevicePairing, error) {
	p := DevicePairing{Fingerprint: d.Fingerprint, Port: d.Port}
	if _, err := parseFingerprint(p.Fingerprint); err != nil || p.Port == "" ||
		copy(p.Secret.value[:], d.Secret) != secretSize {
		return DevicePairing{}, errDamaged
	}
	return p, nil
}

// ForgetDevice removes the test master's copy of the device's code. The reflector
// goes on accepting it until its pairing is replaced or removed there.
func (s *Store) ForgetDevice(id string) error {
	name, err := deviceFile(id)
	if err != nil {
		return err
	}
	return s.remove(name)
}
