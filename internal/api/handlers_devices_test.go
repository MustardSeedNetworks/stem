// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/apitoken"
	"github.com/MustardSeedNetworks/stem/internal/device"
)

const (
	devicesPath = "/api/v1/devices"
	osloDevice  = `{"name":"Oslo","address":"192.0.2.10","port":3842}`
)

func deviceCall(
	t *testing.T, s *api.Server, token, method, path, body string,
) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	authorizeWithCSRF(t, s, req, token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func decoded[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var value T
	if w.Code != status {
		t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func addOslo(t *testing.T, s *api.Server, token string) device.Device {
	t.Helper()
	return decoded[device.Device](
		t, deviceCall(t, s, token, http.MethodPost, devicesPath, osloDevice), http.StatusCreated)
}

func savedDevices(t *testing.T, s *api.Server, token string) []device.Device {
	t.Helper()
	list := decoded[api.DeviceList](t, deviceCall(t, s, token, http.MethodGet, devicesPath, ""), http.StatusOK)
	if list.Limit != device.MaxDevices {
		t.Errorf("limit = %d, want %d", list.Limit, device.MaxDevices)
	}
	devices := make([]device.Device, len(list.Devices))
	for i, saved := range list.Devices {
		devices[i] = saved.Device
	}
	return devices
}

func TestDevicesAreAddedChangedAndRemovedAndSurviveARestart(t *testing.T) {
	s := setupTestingTestServer(t)
	token := getTestingAuthToken(t, s)
	if got := savedDevices(t, s, token); got == nil || len(got) != 0 {
		t.Errorf("a new install lists %v, want an empty list", got)
	}
	oslo := addOslo(t, s, token)
	bergen := decoded[device.Device](t, deviceCall(t, s, token, http.MethodPost, devicesPath,
		`{"name":"Bergen","address":"192.0.2.11","port":3842}`), http.StatusCreated)
	oslo = decoded[device.Device](t, deviceCall(t, s, token, http.MethodPut, devicesPath+"/"+oslo.ID,
		`{"name":"Oslo 2","address":"192.0.2.12","port":4000}`), http.StatusOK)
	if w := deviceCall(t, s, token, http.MethodDelete, devicesPath+"/"+bergen.ID, ""); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE: status %d: %s", w.Code, w.Body)
	}
	if err := s.Shutdown(); err != nil {
		t.Fatal(err)
	}

	restarted, err := api.NewServer(api.ListenAddr{Port: 8444}, api.InterfacesForTest(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Shutdown() })
	got := savedDevices(t, restarted, getTestingAuthToken(t, restarted))
	want := device.Target{Name: "Oslo 2", Address: "192.0.2.12", Port: 4000}
	if len(got) != 1 || got[0] != oslo || got[0].Target != want {
		t.Errorf("after a restart: %+v, want only %+v", got, oslo)
	}
}

func TestADeviceThatCannotBeSavedNamesItsField(t *testing.T) {
	s := setupTestingTestServer(t)
	token := getTestingAuthToken(t, s)
	addOslo(t, s, token)
	tests := map[string]struct {
		body   string
		status int
		field  string
		says   string
	}{
		"no name":     {`{"address":"192.0.2.1","port":1}`, http.StatusBadRequest, "name", "printable"},
		"name in use": {`{"name":"oslo","address":"192.0.2.1","port":1}`, http.StatusConflict, "name", "already"},
		"host name":   {`{"name":"a","address":"host.example","port":1}`, http.StatusBadRequest, "address", "IPv4"},
		"IPv6":        {`{"name":"a","address":"2001:db8::1","port":1}`, http.StatusBadRequest, "address", "IPv6"},
		"broadcast": {
			`{"name":"a","address":"255.255.255.255","port":1}`,
			http.StatusBadRequest,
			"address",
			"IPv4",
		},
		"address in use": {
			`{"name":"a","address":"192.0.2.10","port":3842}`,
			http.StatusConflict,
			"address",
			"already",
		},
		"no port":       {`{"name":"a","address":"192.0.2.1"}`, http.StatusBadRequest, "port", "65535"},
		"port too high": {`{"name":"a","address":"192.0.2.1","port":65536}`, http.StatusBadRequest, "", ""},
		"unknown field": {`{"name":"a","address":"192.0.2.1","port":1,"mac":"x"}`, http.StatusBadRequest, "", ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			w := deviceCall(t, s, token, http.MethodPost, devicesPath, tt.body)
			var refusal struct{ Message, Field string }
			if err := json.Unmarshal(w.Body.Bytes(), &refusal); err != nil {
				t.Fatal(err)
			}
			if w.Code != tt.status || !strings.Contains(refusal.Message, tt.says) ||
				(tt.field != "" && refusal.Field != tt.field) {
				t.Errorf("status %d, %+v; want %d on field %q saying %q", w.Code, refusal, tt.status, tt.field, tt.says)
			}
		})
	}
	if got := savedDevices(t, s, token); len(got) != 1 {
		t.Errorf("a refused device was saved: %+v", got)
	}
	missing := deviceCall(
		t,
		s,
		token,
		http.MethodPut,
		devicesPath+"/none",
		`{"name":"a","address":"192.0.2.1","port":1}`,
	)
	if missing.Code != http.StatusNotFound {
		t.Errorf("PUT of an unknown device: status %d, want 404", missing.Code)
	}
}

// Without Pro nothing can be added or changed, and what is there can be read
// and removed.
func TestDevicesWithoutPro(t *testing.T) {
	s := setupTestingTestServer(t)
	token := getTestingAuthToken(t, s)
	saved := addOslo(t, s, token)
	s.UseLicenseForTest(unlicensed(t))

	for method, path := range map[string]string{
		http.MethodPost: devicesPath, http.MethodPut: devicesPath + "/" + saved.ID,
	} {
		w := deviceCall(t, s, token, method, path, `{"name":"Two","address":"192.0.2.11","port":3842}`)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "needs a Pro license") {
			t.Errorf("%s: status %d, want the Pro refusal: %s", method, w.Code, w.Body)
		}
	}
	if got := savedDevices(t, s, token); len(got) != 1 || got[0] != saved {
		t.Errorf("the list is %+v, want %+v", got, saved)
	}
	if w := deviceCall(t, s, token, http.MethodDelete, devicesPath+"/"+saved.ID, ""); w.Code != http.StatusNoContent {
		t.Errorf("DELETE: status %d, want 204: %s", w.Code, w.Body)
	}
}

func TestDeviceChangesNeedACSRFToken(t *testing.T) {
	s := setupTestingTestServer(t)
	token := getTestingAuthToken(t, s)
	saved := addOslo(t, s, token)
	for method, path := range map[string]string{
		http.MethodPost:   devicesPath,
		http.MethodPut:    devicesPath + "/" + saved.ID,
		http.MethodDelete: devicesPath + "/" + saved.ID,
	} {
		req := httptest.NewRequestWithContext(t.Context(), method, path,
			strings.NewReader(`{"name":"Two","address":"192.0.2.11","port":3842}`))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("SECURITY: %s without a CSRF token: status %d, want 403", method, w.Code)
		}
	}
	if got := savedDevices(t, s, token); len(got) != 1 || got[0] != saved {
		t.Errorf("SECURITY: the list changed to %+v", got)
	}
}

// A run token can already send a test to any address, so it may keep the list
// too; a read token only reads it.
func TestDevicesWithAPITokens(t *testing.T) {
	s := setupAuthTestServer(t)
	run, _ := newToken(t, s, apitoken.Run)
	read, _ := newToken(t, s, apitoken.Read)
	if w := withToken(t, s, read, http.MethodPost, devicesPath, osloDevice); w.Code != http.StatusForbidden {
		t.Errorf("SECURITY: a read token adds a device: status %d", w.Code)
	}
	saved := decoded[device.Device](
		t, withToken(t, s, run, http.MethodPost, devicesPath, osloDevice), http.StatusCreated)
	list := decoded[api.DeviceList](t, withToken(t, s, read, http.MethodGet, devicesPath, ""), http.StatusOK)
	if len(list.Devices) != 1 || list.Devices[0].Device != saved {
		t.Errorf("the read token lists %+v, want %+v", list.Devices, saved)
	}
	if w := withToken(t, s, read, http.MethodDelete, devicesPath+"/"+saved.ID, ""); w.Code != http.StatusForbidden {
		t.Errorf("SECURITY: a read token removes a device: status %d", w.Code)
	}
}

// A damaged list says so and where, and the daemon still serves.
func TestADamagedDeviceListIsReported(t *testing.T) {
	first := setupTestingTestServer(t)
	path := filepath.Join(os.Getenv("STEM_DATA_DIR"), device.FileName)
	if err := first.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := api.NewServer(api.ListenAddr{Port: 8444}, api.InterfacesForTest(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	token := getTestingAuthToken(t, s)
	w := deviceCall(t, s, token, http.MethodGet, devicesPath, "")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), device.FileName) {
		t.Errorf("status %d, want 503 naming the file: %s", w.Code, w.Body)
	}
	if content, readErr := os.ReadFile(path); readErr != nil || string(content) != "{" {
		t.Errorf("the damaged file became %q, %v", content, readErr)
	}
}
