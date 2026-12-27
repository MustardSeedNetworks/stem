// SPDX-License-Identifier: BUSL-1.1

package pairing_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
	"github.com/MustardSeedNetworks/stem/internal/storedfile/storedfiletest"
)

func codeOfNewReflector(t *testing.T) pairing.Code {
	t.Helper()
	reflector, _ := newStore(t)
	_, code := pair(t, reflector)
	return code
}

func TestEachDeviceKeepsItsOwnPairing(t *testing.T) {
	s, dir := newStore(t)
	oslo, bergen := codeOfNewReflector(t), codeOfNewReflector(t)
	if err := errors.Join(s.SaveDevice("oslo", oslo), s.SaveDevice("bergen", bergen)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]pairing.Code{"oslo": oslo, "bergen": bergen} {
		kept, err := s.Device(id)
		if err != nil {
			t.Fatal(err)
		}
		// The device may have moved since the code was made.
		moved := want
		moved.Address = "198.51.100.7:3842"
		if kept.At("198.51.100.7") != moved {
			t.Errorf("%s is not paired with its own reflector", id)
		}
	}
	if err := errors.Join(s.ForgetDevice("oslo"), s.ForgetDevice("oslo")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Device("oslo"); !errors.Is(err, pairing.ErrNotPaired) {
		t.Errorf("after forgetting: %v, want ErrNotPaired", err)
	}
	if _, err := s.Device("bergen"); err != nil {
		t.Errorf("the other device lost its pairing: %v", err)
	}
	if runtime.GOOS == "windows" {
		return // roots' securedir tests cover the access list.
	}
	for name, want := range map[string]os.FileMode{"": 0o700, "bergen.json": 0o600} {
		info, err := os.Stat(filepath.Join(dir, pairing.DevicesDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%q has mode %o, want %o", name, got, want)
		}
	}
}

func TestOneReflectorCannotBeTwoDevices(t *testing.T) {
	s, _ := newStore(t)
	first := codeOfNewReflector(t)
	if err := errors.Join(s.SaveDevice("oslo", first), s.SaveDevice("oslo", first)); err != nil {
		t.Fatalf("pairing a device again with the same code: %v", err)
	}
	taken, ok := errors.AsType[*pairing.TakenError](s.SaveDevice("bergen", first))
	if !ok || taken.DeviceID != "oslo" {
		t.Errorf("got %v, want oslo named as the device that has it", taken)
	}
	if _, err := s.Device("bergen"); !errors.Is(err, pairing.ErrNotPaired) {
		t.Errorf("the refused code was saved: %v", err)
	}
	// Once Oslo is another reflector, this one is free.
	if err := errors.Join(s.SaveDevice("oslo", codeOfNewReflector(t)), s.SaveDevice("bergen", first)); err != nil {
		t.Error(err)
	}
}

func TestDevicesPairedAtOnceCannotShareAReflector(t *testing.T) {
	code := codeOfNewReflector(t)
	for range 20 {
		s, _ := newStore(t)
		saved := make(chan bool, 8)
		start := make(chan struct{})
		for i := range cap(saved) {
			go func() {
				<-start
				saved <- s.SaveDevice(fmt.Sprintf("site%d", i), code) == nil
			}()
		}
		close(start)
		got := 0
		for range cap(saved) {
			if <-saved {
				got++
			}
		}
		if got != 1 {
			t.Fatalf("%d devices were paired with one reflector, want 1", got)
		}
	}
}

func TestADeviceIDCannotLeaveTheDirectory(t *testing.T) {
	s, _ := newStore(t)
	code := codeOfNewReflector(t)
	for _, id := range []string{"", "..", "../pairing", "a/b", `a\b`, "oslo.json"} {
		_, err := s.Device(id)
		for did, got := range map[string]error{"read": err, "save": s.SaveDevice(id, code), "forget": s.ForgetDevice(id)} {
			if !errors.Is(got, device.ErrNotFound) {
				t.Errorf("%s %q: %v, want ErrNotFound", did, id, got)
			}
		}
		if pairing.IsDeviceFile(id + ".json") {
			t.Errorf("%q names a device's pairing", id+".json")
		}
	}
}

func TestARefusedDevicePairingIsReplacedByANewOne(t *testing.T) {
	source, sourceDir := newStore(t)
	code := codeOfNewReflector(t)
	if err := source.SaveDevice("oslo", code); err != nil {
		t.Fatal(err)
	}
	files := storedfiletest.RefusedAt(t, filepath.Join(sourceDir, pairing.DevicesDir, "oslo.json"))
	files["a short secret"] = []byte(
		`{"format":1,"fingerprint":"` + code.Fingerprint + `","port":"3842","secret":"c2hvcnQ="}`,
	)
	files["a short fingerprint"] = []byte(
		`{"format":1,"fingerprint":"AA:BB","port":"3842","secret":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}`)
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			s, dir := newStore(t)
			if err := s.SaveDevice("oslo", code); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, pairing.DevicesDir, "oslo.json")
			storedfiletest.Put(t, file, content)
			if _, err := s.Device("oslo"); !storedfile.Refused(err) {
				t.Errorf("%v, want it refused", err)
			}
			storedfiletest.Unchanged(t, file, content)
			if err := s.SaveDevice("oslo", code); err != nil {
				t.Fatal(err)
			}
			storedfiletest.SetAside(t, file, content)
			if _, err := s.Device("oslo"); err != nil {
				t.Errorf("paired again: %v", err)
			}
		})
	}
}
