// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/auth"
	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/services/certify"
)

const (
	pairingPath = "/api/v1/reflector/pairing"
)

func pairingServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, bearer := stepUpServer(t)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.sessionAddr = ln.Addr().String()
	_ = ln.Close()
	return s, bearer
}

func answered[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var got T
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s, want 200", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return got
}

func makeCode(t *testing.T, s *Server, bearer string) ReflectorPairingCode {
	t.Helper()
	return answered[ReflectorPairingCode](t, send(t, s, http.MethodPost, pairingPath, bearer, `{"host":"192.0.2.10"}`,
		map[string]string{StepUpHeader: grantedToken(t, s, bearer)}))
}

// openSession uses a code as a test master would, at the test's own port.
func openSession(t *testing.T, s *Server, encoded string) (*refsession.Client, error) {
	t.Helper()
	code, err := pairing.Decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if code.Address != "192.0.2.10:3842" {
		t.Errorf("the code names %q, want the host the administrator gave and the session port", code.Address)
	}
	code.Address = s.sessionAddr
	return refsession.Open(t.Context(), code, refsession.Request{
		Test: refsession.TestTCP, Duration: time.Minute, RateMbps: 100, Streams: 1,
	})
}

func TestMakingAPairingCodeNeedsThePassword(t *testing.T) {
	s, bearer := pairingServer(t)
	w := send(t, s, http.MethodPost, pairingPath, bearer, `{"host":"192.0.2.10"}`, nil)
	if body := requireActionable(t, w, http.StatusForbidden, apierr.PermissionDenied); body.Field != StepUpHeader {
		t.Errorf("field = %q, want %s so the UI asks for the password", body.Field, StepUpHeader)
	}
	if s.refSessions.Status().Paired {
		t.Error("a refused request turned pairing on")
	}
	if w = send(
		t,
		s,
		http.MethodPost,
		pairingPath,
		"",
		`{"host":"192.0.2.10"}`,
		nil,
	); w.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d, want 401", w.Code)
	}
}

// The code is in the answer that makes it and in no other.
func TestThePairingCodeIsShownOnce(t *testing.T) {
	s, bearer := pairingServer(t)
	made := makeCode(t, s, bearer)
	client, err := openSession(t, s, made.Code)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()

	w := send(t, s, http.MethodGet, pairingPath, bearer, "", nil)
	status := answered[ReflectorPairing](t, w)
	if !status.Paired || status.Fingerprint != made.Pairing.Fingerprint || status.Session == nil ||
		status.Session.Test != "tcp" || status.Session.Peer != "127.0.0.1" {
		t.Errorf("status = %+v, want the pairing and its session", status)
	}
	if len(status.Firewall) != 2 {
		t.Errorf("firewall = %v, want firewalld and ufw", status.Firewall)
	}
	if body := w.Body.String(); strings.Contains(body, "stem-pair") ||
		strings.Contains(strings.ToLower(body), "secret") {
		t.Errorf("the status gives the code away: %s", body)
	}
}

func TestTurningPairingOffEndsEverything(t *testing.T) {
	s, bearer := pairingServer(t)
	made := makeCode(t, s, bearer)
	client, err := openSession(t, s, made.Code)
	if err != nil {
		t.Fatal(err)
	}
	if status := answered[ReflectorPairing](
		t,
		send(t, s, http.MethodDelete, pairingPath, bearer, "", nil),
	); status.Paired {
		t.Errorf("status = %+v, want not paired", status)
	}
	<-client.Done()
	if _, err = openSession(t, s, made.Code); err == nil {
		t.Error("the code still works")
	}
}

func TestThePairingHostMustBeReachable(t *testing.T) {
	for _, host := range []string{"", "  ", "0.0.0.0", "127.0.0.1", "::1", "224.0.0.1", "192.0.2.10:3842", "https://reflector"} {
		if _, invalid := pairingHost(host); invalid == nil || invalid.Field != "host" {
			t.Errorf("%q: %v, want a refusal of the host field", host, invalid)
		}
	}
	for given, want := range map[string]string{
		"192.0.2.10": "192.0.2.10", "[2001:db8::10]": "2001:db8::10",
		"reflector.example": "reflector.example",
	} {
		if host, invalid := pairingHost(given); invalid != nil || host != want {
			t.Errorf("%q: %q %v, want %q", given, host, invalid, want)
		}
	}

	s, bearer := pairingServer(t)
	w := send(t, s, http.MethodPost, pairingPath, bearer, `{"host":"127.0.0.1"}`,
		map[string]string{StepUpHeader: grantedToken(t, s, bearer)})
	if refusal := requireActionable(t, w, http.StatusBadRequest, apierr.InvalidInput); refusal.Field != "host" {
		t.Errorf("field = %q, want host", refusal.Field)
	}
	if s.refSessions.Status().Paired {
		t.Error("a refused host turned pairing on")
	}
}

// pairingClient pairs devices on a test master, and keeps all that it is answered.
type pairingClient struct {
	t      *testing.T
	s      *Server
	bearer string
	said   strings.Builder
}

func newPairingClient(t *testing.T) *pairingClient {
	t.Helper()
	s, bearer := stepUpServer(t)
	return &pairingClient{t: t, s: s, bearer: bearer}
}

// add saves a device and returns the path of its pairing.
func (c *pairingClient) add(name, address string) string {
	c.t.Helper()
	added, err := c.s.devices.Add(device.Target{Name: name, Address: address, Port: 3842})
	if err != nil {
		c.t.Fatal(err)
	}
	return "/api/v1/devices/" + added.ID + "/pairing"
}

func (c *pairingClient) pair(path, code string, headers map[string]string) *httptest.ResponseRecorder {
	c.t.Helper()
	body, err := json.Marshal(DevicePairingRequest{Code: code})
	if err != nil {
		c.t.Fatal(err)
	}
	w := send(c.t, c.s, http.MethodPut, path, c.bearer, string(body), headers)
	c.said.Write(w.Body.Bytes())
	return w
}

func (c *pairingClient) confirmed() map[string]string {
	c.t.Helper()
	return map[string]string{StepUpHeader: grantedToken(c.t, c.s, c.bearer)}
}

// listed is the pairing the device list gives for a device.
func (c *pairingClient) listed(name string) *DevicePairing {
	c.t.Helper()
	w := send(c.t, c.s, http.MethodGet, "/api/v1/devices", c.bearer, "", nil)
	c.said.Write(w.Body.Bytes())
	devices := answered[DeviceList](c.t, w).Devices
	at := slices.IndexFunc(devices, func(d SavedDevice) bool { return d.Name == name })
	if at < 0 {
		c.t.Fatalf("%s is not in the list", name)
	}
	return devices[at].Pairing
}

// reflectorCode is a code of a new reflector, encoded and not.
func reflectorCode(t *testing.T) (string, pairing.Code) {
	t.Helper()
	trust, err := auth.Trust(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, code, err := pairing.NewStore(t.TempDir(), trust).Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := code.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return encoded, code
}

func TestADeviceIsPairedWithItsReflector(t *testing.T) {
	log := CaptureLogText(t)
	c := newPairingClient(t)
	oslo, bergen := c.add("Oslo", "192.0.2.10"), c.add("Bergen", "192.0.2.11")
	encoded, code := reflectorCode(t)

	want := DevicePairing{Fingerprint: code.Fingerprint}
	if got := answered[DevicePairing](t, c.pair(oslo, encoded, c.confirmed())); got != want {
		t.Errorf("paired: %+v, want %+v", got, want)
	}
	if got := c.listed("Oslo"); got == nil || *got != want {
		t.Errorf("listed as %+v, want %+v", got, want)
	}
	taken := requireActionable(t, c.pair(bergen, encoded, c.confirmed()), http.StatusConflict, apierr.Conflict)
	if !strings.Contains(taken.Message, "Oslo") || c.listed("Bergen") != nil {
		t.Errorf("one reflector as two devices: %+v, want Oslo named and nothing saved", taken)
	}
	w := send(t, c.s, http.MethodDelete, oslo, c.bearer, "", nil)
	if got := c.listed("Oslo"); w.Code != http.StatusNoContent || got != nil {
		t.Errorf("forgetting: %d, listed as %+v", w.Code, got)
	}

	secret := code.Secret.Reveal()
	for what, everything := range map[string]string{"an answer": c.said.String(), "the log": log()} {
		for _, form := range []string{encoded, base64.StdEncoding.EncodeToString(secret), hex.EncodeToString(secret)} {
			if strings.Contains(everything, form) {
				t.Errorf("SECURITY: %s holds the secret", what)
			}
		}
	}
}

func TestPairingADeviceIsRefused(t *testing.T) {
	c := newPairingClient(t)
	oslo := c.add("Oslo", "192.0.2.10")
	encoded, _ := reflectorCode(t)
	if w := c.pair(oslo, encoded, nil); w.Code != http.StatusForbidden {
		t.Errorf("SECURITY: without the password: %d, want 403", w.Code)
	}
	for _, wrong := range []string{"", "https://192.0.2.10", encoded[:60]} {
		refusal := requireActionable(t, c.pair(oslo, wrong, c.confirmed()), http.StatusBadRequest, apierr.InvalidInput)
		if refusal.Field != "code" {
			t.Errorf("%.12q: %+v, want a refusal of the code field", wrong, refusal)
		}
	}
	requireActionable(t, c.pair("/api/v1/devices/NONE/pairing", encoded, c.confirmed()),
		http.StatusNotFound, apierr.NotFound)
	c.s.licenseManager = nil
	if w := c.pair(oslo, encoded, nil); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("without a licence: %d, want 422 before the password is asked for", w.Code)
	}
	if got := c.listed("Oslo"); got != nil {
		t.Errorf("paired by a refused request: %+v", got)
	}
}

// A pairing without its device holds a secret nobody can see or remove.
func TestADevicePairedWhileItIsRemovedLeavesNoPairing(t *testing.T) {
	s, _ := stepUpServer(t)
	_, code := reflectorCode(t)
	for range 50 {
		saved, addErr := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
		if addErr != nil {
			t.Fatal(addErr)
		}
		start, removed := make(chan struct{}), make(chan error)
		go func() {
			<-start
			_, removeErr := s.removeDevice(saved.ID)
			removed <- removeErr
		}()
		close(start)
		for {
			if _, err := s.savePairing(saved.ID, code); err != nil {
				break
			}
		}
		if err := <-removed; err != nil {
			t.Fatal(err)
		}
		if _, err := s.pairings.Device(saved.ID); !errors.Is(err, pairing.ErrNotPaired) {
			t.Fatalf("SECURITY: the removed device is still paired: %v", err)
		}
	}
}

func TestAPairingWithoutItsDeviceDoesNotHoldTheReflector(t *testing.T) {
	s, _ := stepUpServer(t)
	_, code, err := pairing.NewStore(t.TempDir(), s.stateTrust).Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	saved, addErr := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
	if err = errors.Join(addErr, s.pairings.SaveDevice("GONE", code)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.savePairing(saved.ID, code); err != nil {
		t.Errorf("the reflector of a device that is gone: %v", err)
	}
	if _, err = s.pairings.Device("GONE"); !errors.Is(err, pairing.ErrNotPaired) {
		t.Errorf("SECURITY: the leftover pairing is still there: %v", err)
	}
}

func TestADamagedPairingIsNotTakenForNone(t *testing.T) {
	records := AuditRecords(t)
	s, bearer := stepUpServer(t)
	saved, err := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.dataDir, pairing.DevicesDir)
	if err = errors.Join(
		os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, saved.ID+".json"), []byte("{"), 0o600),
	); err != nil {
		t.Fatal(err)
	}
	unreadable := func() int { return len(records("device.pairing_unreadable")) }
	list := func() *DevicePairing {
		return answered[DeviceList](t,
			send(t, s, http.MethodGet, "/api/v1/devices", bearer, "", nil)).Devices[0].Pairing
	}
	for range 3 {
		if got := list(); got == nil || !got.Damaged {
			t.Errorf("listed as %+v, want it damaged", got)
		}
	}
	if got := unreadable(); got != 1 {
		t.Errorf("logged %d times for three lists, want once", got)
	}
	_, code := reflectorCode(t)
	if _, err = s.savePairing(saved.ID, code); err != nil {
		t.Fatal(err)
	}
	if got := list(); got == nil || got.Damaged {
		t.Errorf("paired again: %+v", got)
	}
	if err = os.WriteFile(filepath.Join(dir, saved.ID+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if list(); unreadable() != 2 {
		t.Errorf("damaged again: logged %d times, want 2", unreadable())
	}
}

// The secret of a device that is gone can still be deleted by its ID.
func TestForgettingThePairingOfADeviceThatIsGone(t *testing.T) {
	c := newPairingClient(t)
	_, code := reflectorCode(t)
	if err := c.s.pairings.SaveDevice("GONE", code); err != nil {
		t.Fatal(err)
	}
	w := send(t, c.s, http.MethodDelete, "/api/v1/devices/GONE/pairing", c.bearer, "", nil)
	if w.Code != http.StatusNoContent {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}
	if _, err := c.s.pairings.Device("GONE"); !errors.Is(err, pairing.ErrNotPaired) {
		t.Errorf("SECURITY: the secret is still there: %v", err)
	}
	requireActionable(t, send(t, c.s, http.MethodDelete, "/api/v1/devices/no-id/pairing", c.bearer, "", nil),
		http.StatusNotFound, apierr.NotFound)
}

// At start only the pairings of saved devices are kept, and all of them when no
// list says which devices there are.
func TestLeftoverPairingsAreRemovedAtStart(t *testing.T) {
	list := func(s *Server) string { return filepath.Join(s.dataDir, device.FileName) }
	for name, tc := range map[string]struct {
		change func(s *Server) error
		gone   bool
	}{
		"a list that could be read": {func(*Server) error { return nil }, true},
		"no list":                   {func(s *Server) error { return os.Remove(list(s)) }, false},
		"a damaged list":            {func(s *Server) error { return os.WriteFile(list(s), []byte("{"), 0o600) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := stepUpServer(t)
			saved, err := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
			if err != nil {
				t.Fatal(err)
			}
			_, own := reflectorCode(t)
			_, other := reflectorCode(t)
			if err = errors.Join(
				s.pairings.SaveDevice(saved.ID, own), s.pairings.SaveDevice("GONE", other), tc.change(s),
			); err != nil {
				t.Fatal(err)
			}
			if err = s.initStateFromDataDir(); err != nil {
				t.Fatal(err)
			}
			if _, err = s.pairings.Device(saved.ID); err != nil {
				t.Errorf("the saved device's pairing: %v", err)
			}
			if _, err = s.pairings.Device("GONE"); errors.Is(err, pairing.ErrNotPaired) != tc.gone {
				t.Errorf("the leftover pairing: %v, want it gone: %t", err, tc.gone)
			}
		})
	}
}

// A broadcast or TCP test is refused before anything runs unless the device saved
// at the peer is paired.
func TestATestThatNeedsPairingLooksForTheDeviceAtThePeer(t *testing.T) {
	s, _ := stepUpServer(t)
	saved, err := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	refused := func(testType, peer string, port uint16) string {
		plan, planErr := planRun(
			TestStartRequest{Peer: peer, PeerPort: port, Tests: []TestStepRequest{{TestType: testType}}},
		)
		if planErr != nil {
			t.Fatal(planErr)
		}
		if refusal, ok := errors.AsType[*apierr.Error](s.resolveDevice(plan)); ok {
			return refusal.Message
		}
		return ""
	}
	for _, testType := range []string{certify.TestRFC2889Broadcast, certify.TestTCPThroughput} {
		if got := refused(testType, "192.0.2.10", 0); !strings.Contains(got, "is not paired") {
			t.Errorf("%s of an unpaired device: %q", testType, got)
		}
	}
	if got := refused("rfc2544_throughput", "192.0.2.99", 0); got != "" {
		t.Errorf("a test that needs no pairing: %q", got)
	}
	_, code, err := pairing.NewStore(t.TempDir(), s.stateTrust).Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.pairings.SaveDevice(saved.ID, code); err != nil {
		t.Fatal(err)
	}
	if got := refused(certify.TestTCPThroughput, " 192.0.2.10 ", 0); got != "" {
		t.Errorf("a paired device: %q", got)
	}
	for peer, port := range map[string]uint16{"192.0.2.11": 3842, "192.0.2.10": 4000, "reflector.example": 3842} {
		if got := refused(
			certify.TestTCPThroughput,
			peer,
			port,
		); !strings.Contains(
			got,
			"no device is saved at "+peer,
		) {
			t.Errorf("%s port %d: %q", peer, port, got)
		}
	}
}

// A pairing file that belongs to no saved device pairs nothing, whatever is in it.
func TestAPairingOfNoDeviceIsNotUsed(t *testing.T) {
	s, _ := stepUpServer(t)
	if _, err := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842}); err != nil {
		t.Fatal(err)
	}
	_, code := reflectorCode(t)
	saved, err := json.Marshal(map[string]any{
		"address": code.Address, "port": "3842", "fingerprint": code.Fingerprint, "secret": code.Secret.Reveal(),
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.dataDir, "session")
	if err = errors.Join(
		os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "reflector.json"), saved, 0o600),
	); err != nil {
		t.Fatal(err)
	}
	plan := &runPlan{Peer: "192.0.2.10", PeerPort: 3842, Steps: []RunPlanStep{{TestType: certify.TestTCPThroughput}}}
	if err = s.resolveDevice(plan); !errors.Is(err, pairing.ErrNotPaired) || plan.Device.paired != nil {
		t.Errorf("the device at that address: %v, want ErrNotPaired", err)
	}
}

func TestTheOperatorsRateLimitRefusesAFasterSession(t *testing.T) {
	s, bearer := pairingServer(t)
	stepUp := func() map[string]string { return map[string]string{StepUpHeader: grantedToken(t, s, bearer)} }
	made := answered[ReflectorPairingCode](t, send(t, s, http.MethodPost, pairingPath, bearer,
		`{"host":"192.0.2.10","maxMbps":50}`, stepUp()))
	if made.Pairing.MaxMbps != 50 {
		t.Errorf("limit = %g Mbps, want 50", made.Pairing.MaxMbps)
	}
	_, err := openSession(t, s, made.Code) // asks for 100
	refused, ok := errors.AsType[*refsession.RefusedError](err)
	if !ok || refused.Reason != refsession.ReasonRate || refused.Limit != 50 {
		t.Errorf("err = %v, want a refusal above 50 Mbps", err)
	}
	for _, limit := range []string{"-1", "0.5", "400001"} {
		w := send(t, s, http.MethodPost, pairingPath, bearer, `{"host":"192.0.2.10","maxMbps":`+limit+`}`, stepUp())
		if refusal := requireActionable(t, w, http.StatusBadRequest, apierr.InvalidInput); refusal.Field != "maxMbps" {
			t.Errorf("%s: field = %q, want maxMbps", limit, refusal.Field)
		}
	}
}

func TestACheckOfAReflectorThatIsStopped(t *testing.T) {
	s, bearer := pairingServer(t)
	made := answered[ReflectorPairingCode](t, send(t, s, http.MethodPost, pairingPath, bearer,
		`{"host":"192.0.2.10","maxMbps":50}`, map[string]string{StepUpHeader: grantedToken(t, s, bearer)}))
	code, err := pairing.Decode(made.Code)
	if err != nil {
		t.Fatal(err)
	}
	code.Address = s.sessionAddr
	got, err := refsession.CheckFrom(t.Context(), &net.Dialer{}, code)
	canSend, _ := defaultDataplaneAvailability()
	if want := (refsession.State{MaxMbps: 50, Address: "127.0.0.1", SendsToo: canSend}); err != nil || got != want {
		t.Errorf("CheckFrom = %+v, %v, want %+v", got, err, want)
	}
}

// The daemon's reflector has no far end for a two-way test yet.
func TestAReflectorThatCannotSendRefusesATwoWayTest(t *testing.T) {
	s, bearer := pairingServer(t)
	s.dataplaneAvailability = func() (bool, string) { return false, "no dataplane" }
	s.initPairing()
	code, err := pairing.Decode(makeCode(t, s, bearer).Code)
	if err != nil {
		t.Fatal(err)
	}
	code.Address = s.sessionAddr
	_, err = refsession.Open(t.Context(), code, refsession.Request{
		Test: refsession.TestTwoWay, Duration: time.Minute, RateMbps: 100,
		TwoWay: &refsession.TwoWay{UpMbps: 100, FrameSize: 1518, Seconds: 5},
	})
	if !errors.Is(err, refsession.ErrSendsNothing) || s.refSessions.Status().Session != nil {
		t.Errorf("err = %v, want ErrSendsNothing and no session", err)
	}
}

// The server's own far end, up to the frames: its limits hold before any trial.
func TestTheReflectorServesATwoWayTestThatItsLinkCarries(t *testing.T) {
	s, bearer := pairingServer(t)
	s.dataplaneAvailability = func() (bool, string) { return true, "" }
	s.readLink = func(string) linkspeed.Link { return linkspeed.Link{Mbps: 1000} }
	s.initPairing()
	code, err := pairing.Decode(makeCode(t, s, bearer).Code)
	if err != nil {
		t.Fatal(err)
	}
	code.Address = s.sessionAddr
	open := func(mbps float64) (*refsession.Client, error) {
		return refsession.Open(t.Context(), code, refsession.Request{
			Test: refsession.TestTwoWay, Duration: time.Minute, RateMbps: mbps,
			TwoWay: &refsession.TwoWay{UpMbps: 100, FrameSize: 1518, Seconds: 5},
		})
	}
	refused, isRefusal := errors.AsType[*refsession.RefusedError](func() error { _, e := open(1000); return e }())
	if !isRefusal || refused.Reason != refsession.ReasonLink {
		t.Errorf("1000 Mbps of frames over a 1000 Mbps link: %v, want %q", refused, refsession.ReasonLink)
	}
	client, err := open(100)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
}

// While frames of a trial that did not end may still come, only a restart helps.
func TestTheReflectorDoesNotStartWhileAStreamGoesOn(t *testing.T) {
	s, bearer := pairingServer(t)
	s.twoWay = &twoWaySessions{stuck: 1}
	status := func() string {
		return answered[ReflectorPairing](t, send(t, s, http.MethodGet, pairingPath, bearer, "", nil)).TwoWay
	}
	if got := status(); got != "ending" {
		t.Errorf("after a trial that was cut off: %q, want ending", got)
	}
	start := func() error { return s.startReflector(ReflectorConfig{Profile: "none"}, func() {}) }
	refused := errFarEndGoesOn().Message
	if err := start(); err != nil && strings.Contains(err.Error(), refused) {
		t.Error("a trial that sends nothing any more keeps the reflector from starting")
	}
	s.twoWay.unstoppable = 1
	if got := status(); got != "restart" {
		t.Errorf("after a trial that may still send: %q, want restart", got)
	}
	if err := start(); err == nil || !strings.Contains(err.Error(), refused) {
		t.Errorf("start: %v, want %q", err, refused)
	}
}

// A device goes with its pairing, whether or not its reflector can be reached. If
// the secret cannot be deleted, the device stays, so that it can be tried again.
func TestRemovingADeviceDeletesItsSecret(t *testing.T) {
	s, bearer := stepUpServer(t)
	saved, err := s.devices.Add(device.Target{Name: "Oslo", Address: "192.0.2.10", Port: 3842})
	if err != nil {
		t.Fatal(err)
	}
	_, code, err := pairing.NewStore(t.TempDir(), s.stateTrust).Create("192.0.2.10:3842", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.pairings.SaveDevice(saved.ID, code); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.dataDir, pairing.DevicesDir, saved.ID+".json")
	kept, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	remove := func() int {
		return send(t, s, http.MethodDelete, "/api/v1/devices/"+saved.ID, bearer, "", nil).Code
	}

	// A directory with something in it is a file that cannot be removed, on every system.
	if err = errors.Join(os.Remove(file), os.MkdirAll(filepath.Join(file, "x"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if got := remove(); got < http.StatusInternalServerError {
		t.Errorf("the pairing cannot be removed: status %d, want a server error", got)
	}
	if _, err = s.devices.Get(saved.ID); err != nil {
		t.Errorf("the device is gone and its secret is not: %v", err)
	}

	if err = errors.Join(os.RemoveAll(file), os.WriteFile(file, kept, 0o600)); err != nil {
		t.Fatal(err)
	}
	if got := remove(); got != http.StatusNoContent {
		t.Errorf("status %d, want 204", got)
	}
	if _, err = os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the secret outlived its device: %v", err)
	}
}
