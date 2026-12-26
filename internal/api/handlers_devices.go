// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/httpserver/route"
	"github.com/MustardSeedNetworks/roots/pkg/securedir"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/storedfile"
)

// maxDeviceRequestBody caps the body that adds or changes a device.
const maxDeviceRequestBody = 4 << 10

// DeviceList is the saved reflectors, by name.
type DeviceList struct {
	Devices []SavedDevice `json:"devices"`
	// Limit is how many devices there can be.
	Limit int `json:"limit"`
}

// SavedDevice is a device with how sure Stem can be of its reflector.
type SavedDevice struct {
	device.Device

	// Pairing is absent for a device that is not paired: whatever answers at its
	// address is tested.
	Pairing *DevicePairing `json:"pairing,omitempty"`
}

// deviceRoutes serve the list of reflectors to test. An API token with the run
// scope may change it: that token can already send a test to any address.
// Removing a device needs no licence, so a lapsed one does not lock an operator
// out of the list.
func (s *Server) deviceRoutes() []route.Route {
	return []route.Route{
		{
			Path:    "/api/v1/devices",
			Handler: s.handleDevices,
			Methods: []string{http.MethodGet, http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Feature: license.FeatureCampaigns,
			Scope:   ScopeRun,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/devices/{id}",
			Handler: s.handleDevice,
			Methods: []string{http.MethodPut, http.MethodDelete},
			Auth:    true,
			CSRF:    true,
			Scope:   ScopeRun,
			Limiter: limitAPI,
		},
		{
			Path:    "/api/v1/devices/{id}/probe",
			Handler: s.handleDeviceProbe,
			Methods: []string{http.MethodPost},
			Auth:    true,
			CSRF:    true,
			Feature: license.FeatureCampaigns,
			Scope:   ScopeRun,
			Limiter: limitAPI,
		},
	}
}

// openDevices opens the device list under dataDir. One that cannot be read
// refuses every change and stops nothing else.
func openDevices(dataDir string, trust securedir.Options) *device.Store {
	store, err := device.Open(dataDir, trust)
	if err != nil {
		logging.Error("the device list cannot be used until its file is restored or deleted and Stem is restarted",
			"event", "device.list_unusable", "path", filepath.Join(dataDir, device.FileName), "error", err)
	}
	return store
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.addDevice(w, r)
		return
	}
	devices, err := s.devices.List()
	if err != nil {
		writeError(w, r, s.deviceError(err))
		return
	}
	saved := make([]SavedDevice, len(devices))
	for i, d := range devices {
		saved[i] = SavedDevice{Device: d, Pairing: s.devicePairing(d.ID)}
	}
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, DeviceList{Devices: saved, Limit: device.MaxDevices})
}

func (s *Server) addDevice(w http.ResponseWriter, r *http.Request) {
	var target device.Target
	if !decodeJSONStrict(w, r, &target, maxDeviceRequestBody) {
		return
	}
	added, err := s.devices.Add(target)
	if err != nil {
		writeError(w, r, s.deviceError(err))
		return
	}
	s.logDeviceChange(r, "device.added", added)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusCreated, added)
}

func (s *Server) handleDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method == http.MethodDelete {
		removed, err := s.removeDevice(id)
		if err != nil {
			writeError(w, r, s.deviceError(err))
			return
		}
		s.logDeviceChange(r, "device.removed", removed)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !s.hasFeature(license.FeatureCampaigns) {
		s.sendRouteFeatureGate(w, r, license.FeatureCampaigns)
		return
	}
	var target device.Target
	if !decodeJSONStrict(w, r, &target, maxDeviceRequestBody) {
		return
	}
	changed, err := s.devices.Update(id, target)
	if err != nil {
		writeError(w, r, s.deviceError(err))
		return
	}
	s.logDeviceChange(r, "device.changed", changed)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, changed)
}

// removeDevice takes the device off the list, and its pairing with it. The pairing
// goes first: a secret must not stay behind for a device nobody sees.
func (s *Server) removeDevice(id string) (device.Device, error) {
	s.devicePairingMu.Lock()
	defer s.devicePairingMu.Unlock()
	if _, err := s.devices.Get(id); err != nil {
		return device.Device{}, err
	}
	if err := s.pairings.ForgetDevice(id); err != nil {
		return device.Device{}, err
	}
	return s.devices.Remove(id)
}

func (s *Server) logDeviceChange(r *http.Request, event string, d device.Device) {
	by := s.startedBy(r)
	logging.Info("Device list changed", "event", event, "deviceId", d.ID, "name", d.Name,
		"address", d.Address, "port", d.Port, "user", by.account, "tokenId", by.token.ID)
}

func (s *Server) deviceError(err error) error {
	switch {
	case errors.Is(err, device.ErrNotFound):
		return refuse(apierr.NotFound, i18n.RefusedDeviceMissing, nil).WithCause(err)
	case errors.Is(err, device.ErrName):
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedDeviceName,
			apierr.Values{valueLimit: device.MaxNameLength},
		).WithCause(err).
			WithField("name")
	case errors.Is(err, device.ErrNameTaken):
		return refuse(apierr.Conflict, i18n.RefusedDeviceNameTaken, nil).WithCause(err).WithField("name")
	case errors.Is(err, device.ErrIPv6):
		return refuse(apierr.InvalidInput, i18n.RefusedDeviceIPv6, nil).WithCause(err).WithField("address")
	case errors.Is(err, device.ErrAddress):
		return refuse(apierr.InvalidInput, i18n.RefusedDeviceAddress, nil).WithCause(err).WithField("address")
	case errors.Is(err, device.ErrPort):
		return refuse(
			apierr.InvalidInput,
			i18n.RefusedDevicePort,
			apierr.Values{"port": strconv.Itoa(DefaultPortFilter)},
		).WithCause(err).
			WithField("port")
	case errors.Is(err, device.ErrAddressTaken):
		return refuse(apierr.Conflict, i18n.RefusedDeviceAddressTaken, nil).WithCause(err).WithField("address")
	case errors.Is(err, device.ErrFull):
		return refuse(
			apierr.Conflict,
			i18n.RefusedDevicesFull,
			apierr.Values{valueLimit: device.MaxDevices},
		).WithCause(err)
	case errors.Is(err, device.ErrUnusable) && storedfile.Denied(err):
		return refuse(
			apierr.Unavailable,
			i18n.RefusedDevicesDenied,
			apierr.Values{"path": filepath.Join(s.dataDir, device.FileName)},
		).WithCause(err)
	case errors.Is(err, device.ErrUnusable):
		return refuse(
			apierr.Unavailable,
			i18n.RefusedDevicesUnusable,
			apierr.Values{"path": filepath.Join(s.dataDir, device.FileName)},
		).WithCause(err)
	default:
		return storageError(err, "the device list")
	}
}
