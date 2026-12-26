// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/netif"
)

func anyHostInterface(t *testing.T) string {
	t.Helper()
	ifaces, err := netif.DetectInterfaces()
	if err != nil || len(ifaces) == 0 {
		t.Skipf("no host interface to name (%v)", err)
	}
	return ifaces[0].Name
}

func postAutostart(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	s.handleReflectorAutostart(w,
		httptest.NewRequest(http.MethodPost, "/api/v1/reflector/autostart", strings.NewReader(body)))
	return w
}

// Turning start at boot on records everything the next boot needs, the role
// included; turning it off keeps the rest for next time.
func TestReflectorAutostartIsRecordedForTheNextBoot(t *testing.T) {
	s, dir := newReflectorStateServer(t)
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	iface := anyHostInterface(t)

	if w := postAutostart(t, s,
		`{"enabled":true,"interface":"`+iface+`","profile":"netally"}`); w.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", w.Code, w.Body)
	}
	if s.mode != modeTestMaster {
		t.Errorf("mode = %q: the choice is for the next boot, not this run", s.mode)
	}

	restarted, _ := newReflectorStateServer(t)
	restarted.dataDir = dir
	restarted.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	if err := restarted.loadReflectorState(); err != nil {
		t.Fatalf("loadReflectorState: %v", err)
	}
	got := restarted.reflectorConfig
	if !got.shouldAutostart() || got.Interface != iface || got.Profile != "netally" {
		t.Errorf("restored %+v, want an autostart of netally on %s", got, iface)
	}
	if restarted.mode != modeReflector {
		t.Errorf("restored mode = %q, want %q", restarted.mode, modeReflector)
	}

	if w := postAutostart(t, s, `{"enabled":false}`); w.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", w.Code, w.Body)
	}
	if s.reflectorConfig.Autostart || s.reflectorConfig.Interface != iface {
		t.Errorf("after disabling: %+v, want autostart off and the interface kept", s.reflectorConfig)
	}
}

// The same profile again keeps the filters an operator tuned.
func TestReflectorAutostartKeepsTunedFilters(t *testing.T) {
	s, _ := newReflectorStateServer(t)
	s.UseDataplaneAvailabilityForTest(func() (bool, string) { return true, "" })
	s.reflectorConfig = ReflectorConfig{Profile: "custom", OUIFilter: "00:c0:17", PortFilter: 4000}

	w := postAutostart(t, s, `{"enabled":true,"interface":"`+anyHostInterface(t)+`","profile":"custom"}`)

	if w.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", w.Code, w.Body)
	}
	if s.reflectorConfig.OUIFilter != "00:c0:17" || s.reflectorConfig.PortFilter != 4000 {
		t.Errorf("filters = %+v, want them kept", s.reflectorConfig)
	}
}

// What a manual start would refuse is refused now, not at the next boot.
func TestReflectorAutostartRefusals(t *testing.T) {
	iface := anyHostInterface(t)
	for name, tc := range map[string]struct {
		body       string
		dataplane  bool
		unapproved bool
		want       apierr.Code
	}{
		"unknown profile": {
			body: `{"enabled":true,"interface":"` + iface + `","profile":"nope"}`, dataplane: true,
			want: apierr.InvalidInput,
		},
		"no profile": {
			body: `{"enabled":true,"interface":"` + iface + `"}`, dataplane: true,
			want: apierr.InvalidInput,
		},
		"interface not approved": {
			body: `{"enabled":true,"interface":"` + iface + `","profile":"all"}`, dataplane: true, unapproved: true,
			want: apierr.InterfaceNotApproved,
		},
		"interface missing": {
			body: `{"enabled":true,"interface":"stem-nonexistent-if0","profile":"all"}`, dataplane: true,
			want: interfaceMissing("stem-nonexistent-if0").Code,
		},
		"no dataplane": {
			body: `{"enabled":true,"interface":"` + iface + `","profile":"all"}`,
			want: errNoDataplane().Code,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := newReflectorStateServer(t)
			s.UseDataplaneAvailabilityForTest(func() (bool, string) { return tc.dataplane, "none here" })
			if tc.unapproved {
				s.interfaces = noInterfacesApproved(t)
			}

			w := postAutostart(t, s, tc.body)

			var reply apierr.Error
			if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
				t.Fatalf("decode %q: %v", w.Body, err)
			}
			if w.Code < http.StatusBadRequest || reply.Code != tc.want {
				t.Errorf("reply = %d %q, want code %q", w.Code, reply.Code, tc.want)
			}
			if s.reflectorConfig.Autostart || s.loadReflectorState() != nil {
				t.Errorf("a refused choice was recorded in %s: %+v", dir, s.reflectorConfig)
			}
		})
	}
}

// A run's own filters replace the saved ones for that run, and the saved
// configuration, which is what starts at boot, stays as it was.
func TestReflectorRunConfig(t *testing.T) {
	saved := ReflectorConfig{
		Profile: "custom", SignatureFilter: []string{"rfc2544"}, OUIFilter: "00:11:22", PortFilter: 9999,
		Interface: "eth1", Autostart: true,
	}
	for name, tc := range map[string]struct {
		req  TestStartRequest
		want ReflectorConfig
	}{
		"saved filters": {
			req: TestStartRequest{},
			want: ReflectorConfig{
				Profile: "custom", SignatureFilter: []string{"rfc2544"}, OUIFilter: "00:11:22", PortFilter: 9999,
				Interface: "eth0", Autostart: true,
			},
		},
		"its own filters": {
			req:  TestStartRequest{Profile: "custom", Reflector: &ReflectorFilters{PortFilter: 4000}},
			want: ReflectorConfig{Profile: "custom", PortFilter: 4000, Interface: "eth0", Autostart: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newReflectorUpdateServer(t)
			s.reflectorConfig = saved
			if got := s.reflectorRunConfig(tc.req, "eth0"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("run = %+v, want %+v", got, tc.want)
			}
			if !reflect.DeepEqual(s.reflectorConfig, saved) {
				t.Errorf("saved configuration became %+v", s.reflectorConfig)
			}
		})
	}
}
