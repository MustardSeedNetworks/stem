// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

const (
	pairingPath = "/api/v1/reflector/pairing"
	pairedPath  = "/api/v1/reflector/paired"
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

func TestATestMasterKeepsItsReflector(t *testing.T) {
	reflector, reflectorBearer := pairingServer(t)
	made := makeCode(t, reflector, reflectorBearer)
	t.Setenv("STEM_DATA_DIR", t.TempDir())
	s, bearer := pairingServer(t)

	body, err := json.Marshal(PairedReflectorRequest{Code: made.Code})
	if err != nil {
		t.Fatal(err)
	}
	if w := send(t, s, http.MethodPost, pairedPath, bearer, string(body), nil); w.Code != http.StatusForbidden {
		t.Errorf("without the password: %d, want 403", w.Code)
	}
	confirmed := func() map[string]string { return map[string]string{StepUpHeader: grantedToken(t, s, bearer)} }
	w := send(t, s, http.MethodPost, pairedPath, bearer, string(body), confirmed())
	if strings.Contains(w.Body.String(), "stem-pair") {
		t.Error("the answer repeats the code")
	}
	want := PairedReflector{Paired: true, Address: "192.0.2.10:3842", Fingerprint: made.Pairing.Fingerprint}
	if got := answered[PairedReflector](t, w); got != want {
		t.Errorf("paired with %+v, want %+v", got, want)
	}
	if got := answered[PairedReflector](t, send(t, s, http.MethodGet, pairedPath, bearer, "", nil)); got != want {
		t.Errorf("kept %+v, want %+v", got, want)
	}
	if got := answered[PairedReflector](t, send(t, s, http.MethodDelete, pairedPath, bearer, "", nil)); got.Paired {
		t.Errorf("after forgetting: %+v", got)
	}
	for _, code := range []string{"", "https://192.0.2.10", made.Code[:60]} {
		body, err = json.Marshal(PairedReflectorRequest{Code: code})
		if err != nil {
			t.Fatal(err)
		}
		refusal := requireActionable(t, send(t, s, http.MethodPost, pairedPath, bearer, string(body), confirmed()),
			http.StatusBadRequest, apierr.InvalidInput)
		if refusal.Field != "code" || strings.Contains(refusal.Message, "AAAA") {
			t.Errorf("%.12q: %+v, want a refusal of the code field", code, refusal)
		}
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
