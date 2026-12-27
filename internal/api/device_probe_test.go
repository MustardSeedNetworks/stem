// SPDX-License-Identifier: BUSL-1.1

package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/api"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/services/orchestrator/dataplane"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

func probeCall(t *testing.T, s *api.Server, token, id, iface string) *httptest.ResponseRecorder {
	t.Helper()
	return deviceCall(t, s, token, http.MethodPost, devicesPath+"/"+id+"/probe", fmt.Sprintf(`{"interface":%q}`, iface))
}

func TestWhatAProbeSaysAboutADevice(t *testing.T) {
	var scripted *scriptedDataplane
	s, token, iface := startModuleServer(t, func(module string) (api.TestExecutor, error) {
		return scripted.executor(module)
	})
	oslo := addOslo(t, s, token)
	noCapture := map[string]i18n.Code{
		"darwin": "os_no_capture_macos", "linux": "os_no_capture_linux", "windows": "os_no_capture_windows",
	}[runtime.GOOS]
	for name, tt := range map[string]struct {
		measured *dataplane.ProbeResult
		err      error
		want     api.DeviceProbe
		says     string
		hint     string
	}{
		"answers": {
			measured: &dataplane.ProbeResult{FramesSent: 5, FramesReceived: 4, RTTSamples: 4, RTTAvgUs: 312.5},
			want:     api.DeviceProbe{Answer: api.ProbeAnswered, FramesSent: 5, FramesReceived: 4, RTTAvgUs: 312.5},
		},
		"answers, untimed": {
			measured: &dataplane.ProbeResult{FramesSent: 5, FramesReceived: 5, Untimed: 5},
			want:     api.DeviceProbe{Answer: api.ProbeAnswered, FramesSent: 5, FramesReceived: 5},
		},
		"no reflector there": {
			measured: &dataplane.ProbeResult{FramesSent: 5},
			want: api.DeviceProbe{
				Answer: api.ProbeNoAnswer, FramesSent: 5, Failure: &i18n.Failure{Code: "no_return"},
			},
			says: "returned no frames",
		},
		"switched off": {
			err:  fmt.Errorf("resolve next-hop MAC for 192.0.2.10: %w", dataplane.ErrNoNeighbor),
			want: api.DeviceProbe{Answer: api.ProbeNoAnswer, Failure: &i18n.Failure{Code: "no_neighbor"}},
			says: "Nothing answered",
		},
		"no answer, and no route": {
			err:  fmt.Errorf("look for 192.0.2.10 on \"eth0\": %w", dataplane.ErrNoRoute),
			want: api.DeviceProbe{Answer: api.ProbeNoAnswer, Failure: &i18n.Failure{Code: "no_route"}},
			says: "this computer has no route to it",
			hint: "gateway",
		},
		"no route": {
			err:  errors.New("dial udp4 192.0.2.10:3842: connect: network is unreachable"),
			want: api.DeviceProbe{Answer: api.ProbeNoAnswer, Failure: &i18n.Failure{Code: "os_no_route_unnamed"}},
			says: "There is no route to the peer.",
			hint: "route",
		},
		"no way to a host": {
			err: &net.OpError{
				Op: "dial", Net: "udp4", Addr: &net.UDPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 3842}, Err: syscall.EHOSTUNREACH,
			},
			want: api.DeviceProbe{Answer: api.ProbeNoAnswer, Failure: &i18n.Failure{Code: "os_no_route"}},
			says: "There is no route to 192.0.2.10.",
			hint: "192.0.2.10",
		},
		"no privilege here": {
			err:  errors.New("socket(AF_PACKET): operation not permitted"),
			want: api.DeviceProbe{Answer: api.ProbeFailed, Failure: &i18n.Failure{Code: noCapture}},
			says: "privilege",
		},
		"this computer's own link is down": {
			err:  fmt.Errorf("configure measure dataplane: %w", vlantags.ErrLinkDropped),
			want: api.DeviceProbe{Answer: api.ProbeFailed, Failure: &i18n.Failure{Code: "link_dropped"}},
			says: "This computer's link did not come back",
		},
		"nothing sent": {
			measured: &dataplane.ProbeResult{},
			want:     api.DeviceProbe{Answer: api.ProbeFailed, Failure: &i18n.Failure{Code: "nothing_sent"}},
			says:     "transmitted no frames",
		},
	} {
		t.Run(name, func(t *testing.T) {
			scripted = &scriptedDataplane{measurement: tt.measured, err: tt.err}
			got := decoded[api.DeviceProbe](t, probeCall(t, s, token, oslo.ID, iface), http.StatusOK)
			if !strings.Contains(got.Message, tt.says) || (tt.says == "") != (got.Message == "") {
				t.Errorf("message = %q, want %q", got.Message, tt.says)
			}
			if !strings.Contains(got.Hint, tt.hint) || (tt.says == "") != (got.Hint == "") {
				t.Errorf("hint = %q, want %q", got.Hint, tt.hint)
			}
			if time.Since(got.ProbedAt) > time.Minute {
				t.Errorf("probed at %v, want now", got.ProbedAt)
			}
			got.Message, got.Hint, got.ProbedAt = "", "", time.Time{}
			if got.Failure != nil {
				got.Failure.Values = nil // The message and the hint hold them.
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("probe = %+v, want %+v", got, tt.want)
			}
		})
	}
	if runs := storedRuns(t, s, token, "").Runs; len(runs) != 0 {
		t.Errorf("the probes are in the run history: %+v", runs)
	}
}

// A probe goes to the device's own address and port, and is refused as any
// other run is.
func TestAProbeIsARunToTheDevice(t *testing.T) {
	scripted := &scriptedDataplane{
		measurement: &dataplane.ProbeResult{FramesSent: 5, FramesReceived: 5},
		started:     make(chan struct{}), cancelled: make(chan struct{}),
	}
	s, token, iface := startModuleServer(t, func(module string) (api.TestExecutor, error) {
		return scripted.executor(module)
	})
	oslo := addOslo(t, s, token)
	if w := probeCall(t, s, token, "none", iface); w.Code != http.StatusNotFound {
		t.Errorf("an unknown device: status %d, want 404: %s", w.Code, w.Body)
	}
	if w := probeCall(t, s, token, oslo.ID, "stem-nonexistent-if0"); w.Code != http.StatusNotFound {
		t.Errorf("an unknown interface: status %d, want 404: %s", w.Code, w.Body)
	}

	answered := make(chan *httptest.ResponseRecorder, 1)
	go func() { answered <- probeCall(t, s, token, oslo.ID, iface) }()
	<-scripted.started
	if w := probeCall(t, s, token, oslo.ID, iface); w.Code != http.StatusConflict {
		t.Errorf("a second probe: status %d, want 409: %s", w.Code, w.Body)
	}
	if w := signedIn(t, s, token, http.MethodPost, "/api/v1/test/stop"); w.Code != http.StatusOK {
		t.Fatalf("stop: status %d: %s", w.Code, w.Body)
	}
	got := decoded[api.DeviceProbe](t, <-answered, http.StatusOK)
	if got.Answer != api.ProbeFailed || !strings.Contains(got.Message, "stopped") {
		t.Errorf("a stopped probe = %+v, want failed and said so", got)
	}
	given, err := json.Marshal(scripted.given)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(given), oslo.Address) {
		t.Errorf("the dataplane was given %s, want the address %s", given, oslo.Address)
	}
}

func TestAProbeNeedsPro(t *testing.T) {
	s, token, iface := startPlanServer(t, func(string) (api.TestExecutor, error) { return &planExecutor{}, nil })
	oslo := decoded[device.Device](
		t, deviceCall(t, s, token, http.MethodPost, devicesPath, osloDevice), http.StatusCreated)
	s.UseLicenseForTest(unlicensed(t))
	if w := probeCall(t, s, token, oslo.ID, iface); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("status %d, want the Pro refusal: %s", w.Code, w.Body)
	}
}

// A device can be on a VLAN only. The answer names the VLAN it was asked on.
func TestAProbeAsksOnTheVLAN(t *testing.T) {
	b := newCampaignBench(t)
	b.lab.onlyOn = map[string]string{"192.0.2.1": " on VLAN 100"}
	silentOn200 := &i18n.Failure{Code: i18n.NoReturnVLAN, Values: map[string]any{"vlan": 200.0}}
	for name, tc := range map[string]struct {
		vlan    string
		want    api.ProbeAnswer
		wantID  uint16
		failure *i18n.Failure
	}{
		"without a tag":   {``, api.ProbeNoAnswer, 0, &i18n.Failure{Code: "no_return"}},
		"on its VLAN":     {`,"vlanId":100,"vlanPriority":5,"vlanSource":"192.0.2.77"`, api.ProbeAnswered, 100, nil},
		"on another VLAN": {`,"vlanId":200,"vlanSource":"192.0.2.77"`, api.ProbeNoAnswer, 200, silentOn200},
	} {
		body := fmt.Sprintf(`{"interface":%q%s}`, b.iface, tc.vlan)
		got := decoded[api.DeviceProbe](t, deviceCall(
			t, b.s, b.token, http.MethodPost, devicesPath+"/"+b.ids[0]+"/probe", body), http.StatusOK)
		if got.Answer != tc.want || got.VLANID != tc.wantID || !reflect.DeepEqual(got.Failure, tc.failure) {
			t.Errorf("%s: %+v, failure %+v", name, got, got.Failure)
		}
	}
	wrong := fmt.Sprintf(`{"interface":%q,"vlanId":4095}`, b.iface)
	w := deviceCall(t, b.s, b.token, http.MethodPost, devicesPath+"/"+b.ids[0]+"/probe", wrong)
	if refused := refusal(t, w, http.StatusBadRequest); refused.Field != "vlanId" {
		t.Errorf("VLAN 4095 is refused with %+v, want the field named", refused)
	}
}
