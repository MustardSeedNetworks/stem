// SPDX-License-Identifier: BUSL-1.1

package api

// The paired session between a test master and a reflector (ADR-0017). A
// reflector makes a pairing code and serves one test master with it; a test
// master keeps the code of each device's reflector. The code holds a secret: it is
// answered once, by the request that makes it, and is never logged.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	"github.com/MustardSeedNetworks/roots/pkg/authlog"

	"github.com/MustardSeedNetworks/stem/internal/device"
	"github.com/MustardSeedNetworks/stem/internal/license"
	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
	"github.com/MustardSeedNetworks/stem/internal/tcptest"
)

const (
	// sessionPort is TCP; the reflector's UDP port has the same number.
	sessionPort        = 3842
	maxPairingBodySize = 4 << 10

	// What a session may ask for. The rate is the fastest line Stem supports:
	// the reflector's own line is the real limit, and a lower one here would
	// quietly make a test measure Stem.
	maxSessionMbps = 400_000
	maxSessionTime = time.Hour
	// A TCP test opens its streams once each way, and one more for the baseline.
	maxSessionStreams = 1 + 2*maxStreams

	// sessionCheckEvery is how often a session is held to its rate.
	sessionCheckEvery = 500 * time.Millisecond
)

// ReflectorPairing is a reflector's pairing, without anything secret.
type ReflectorPairing struct {
	Paired bool       `json:"paired"`
	Since  *time.Time `json:"since,omitempty"`
	// Fingerprint is the session certificate's, to compare with what a test
	// master shows.
	Fingerprint string `json:"fingerprint,omitempty"`
	// MaxMbps is the most a session may ask for; absent when only the line
	// limits it.
	MaxMbps float64 `json:"maxMbps,omitempty"`
	// Restored means the pairing came out of a backup: another reflector may
	// answer to the same code, until it is replaced on one of them.
	Restored bool `json:"restored,omitempty"`
	// Unreadable means there is a saved pairing that this version of Stem cannot read, so
	// the reflector takes no paired tests until a new code is made.
	Unreadable bool `json:"unreadable,omitempty"`
	Port       int  `json:"port"`
	// TwoWay is what an earlier two-way test that did not end holds up: "ending" is other
	// two-way tests, and "restart" every paired test and the reflector until Stem restarts.
	TwoWay string `json:"twoWay,omitempty" jsonschema:"enum=ending,enum=restart"`
	// Firewall is how to open the port on this host. Stem cannot do it. The frames of a two-way
	// test need no open port: Stem reads them before a firewall does.
	Firewall []FirewallCommand `json:"firewall"`
	Session  *PairedSession    `json:"session,omitempty"`
}

// FirewallCommand opens the session port in one kind of firewall.
type FirewallCommand struct {
	Tool    string `json:"tool"`
	Command string `json:"command"`
}

// PairedSession is a test master's use of the reflector now.
type PairedSession struct {
	Peer      string    `json:"peer"`
	Test      string    `json:"test"`
	StartedAt time.Time `json:"startedAt"`
	EndsAt    time.Time `json:"endsAt"`
}

// ReflectorPairingRequest asks for a new pairing code.
type ReflectorPairingRequest struct {
	// Host is this reflector's address or name as the test master reaches it.
	Host string `json:"host"`
	// MaxMbps is the most a session may ask for; 0 for no limit but the line.
	MaxMbps float64 `json:"maxMbps,omitempty"`
}

// ReflectorPairingCode answers with the code, the only time it is shown.
type ReflectorPairingCode struct {
	Code    string           `json:"code"`
	Pairing ReflectorPairing `json:"pairing"`
}

// DevicePairing is a device's pairing, without its secret.
type DevicePairing struct {
	// Fingerprint is the certificate of the reflector's sessions, to compare with
	// its Reflector page.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Damaged is a saved pairing that cannot be read. The device has to be paired
	// again.
	Damaged bool `json:"damaged,omitempty"`
}

// DevicePairingRequest gives a test master the code of a device's reflector.
type DevicePairingRequest struct {
	Code string `json:"code" jsonschema:"required"`
}

// handleReflectorPairing reads, makes, replaces or ends this reflector's
// pairing. Making one opens a port, so it asks for the password again; ending
// one only takes access away.
func (s *Server) handleReflectorPairing(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, s.reflectorPairing())
	case http.MethodPost:
		s.requireStepUp(s.makePairing)(w, r)
	case http.MethodDelete:
		s.endPairing(w, r)
	default:
		writeMethodNotAllowed(w, r)
	}
}

func (s *Server) makePairing(w http.ResponseWriter, r *http.Request) {
	var req ReflectorPairingRequest
	if !decodeJSONStrict(w, r, &req, maxPairingBodySize) {
		return
	}
	host, invalid := pairingHost(req.Host)
	if invalid != nil {
		writeError(w, r, invalid)
		return
	}
	if (req.MaxMbps != 0 && req.MaxMbps < 1) || req.MaxMbps > maxSessionMbps {
		writeError(w, r, apierr.Invalid("maxMbps", fmt.Sprintf("The rate limit is from 1 to %d Mbps.", maxSessionMbps),
			"Leave it empty to let a test use the whole line."))
		return
	}
	event := "reflector.pairing.created"
	if s.refSessions.Status().Paired {
		event = "reflector.pairing.replaced"
	}
	code, err := s.refSessions.Pair(r.Context(), net.JoinHostPort(host, strconv.Itoa(sessionPort)), req.MaxMbps)
	if err != nil {
		if event == "reflector.pairing.replaced" && !s.refSessions.Status().Paired { // It ended all the same.
			s.auditPairing(r, "reflector.pairing.removed")
		}
		writeError(w, r, apierr.Wrap(err, apierr.Internal, "Pairing could not be turned on.",
			"Check that nothing else on this host uses TCP port "+strconv.Itoa(sessionPort)+
				", then try again. `stem logs` has the cause."))
		return
	}
	encoded, err := code.Encode()
	if err != nil {
		writeError(w, r, apierr.Wrap(err, apierr.Internal, "The pairing code could not be made.", "Try again."))
		return
	}
	s.auditPairing(r, event)
	w.Header().Set("Cache-Control", "no-store")
	apierr.WriteJSON(
		w,
		r,
		logging.Get(),
		http.StatusOK,
		ReflectorPairingCode{Code: encoded, Pairing: s.reflectorPairing()},
	)
}

func (s *Server) endPairing(w http.ResponseWriter, r *http.Request) {
	if err := s.refSessions.Unpair(); err != nil {
		writeError(w, r, apierr.Wrap(err, apierr.Internal,
			"The port is closed, but the pairing could not be removed, so a restart will open it again.",
			"Check that the service's data directory is writable, then turn pairing off again."))
		return
	}
	s.auditPairing(r, "reflector.pairing.removed")
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, s.reflectorPairing())
}

func (s *Server) auditPairing(r *http.Request, event string) {
	claims, _ := s.extractClaims(r)
	logging.Info("Reflector pairing changed", "event", event, "user", claims.Username,
		"client_ip", logging.SecurityClientIP(r, s.trustedProxies))
}

func (s *Server) reflectorPairing() ReflectorPairing {
	port := strconv.Itoa(sessionPort)
	status := s.refSessions.Status()
	answer := ReflectorPairing{
		Paired:      status.Paired,
		Fingerprint: status.Fingerprint,
		MaxMbps:     status.MaxMbps,
		Restored:    status.Restored,
		Unreadable:  status.Unreadable,
		Port:        sessionPort,
		TwoWay:      s.twoWay.held(),
		Firewall: []FirewallCommand{
			{
				Tool:    "firewalld",
				Command: "sudo firewall-cmd --permanent --add-port=" + port + "/tcp && sudo firewall-cmd --reload",
			},
			{Tool: "ufw", Command: "sudo ufw allow " + port + "/tcp"},
		},
	}
	if status.Paired {
		answer.Since = &status.Since
	}
	if session := status.Session; session != nil {
		answer.Session = &PairedSession{
			Peer: session.Peer.String(), Test: string(session.Request.Test),
			StartedAt: session.Started, EndsAt: session.Ends,
		}
	}
	return answer
}

// pairingHost is the host part of the address in a pairing code: an IP address
// or a name, without a port.
func pairingHost(host string) (string, *apierr.Error) {
	const hint = "Enter an address of this reflector as the test master reaches it, such as 192.0.2.10, with no port."
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if address, err := netip.ParseAddr(host); err == nil {
		if address.IsUnspecified() || address.IsLoopback() || address.IsMulticast() {
			return "", apierr.Invalid("host", "Another computer cannot reach "+host+".", hint)
		}
		return host, nil
	}
	if host == "" || strings.ContainsAny(host, ":/ \t") {
		return "", apierr.Invalid("host", "That is not a host name or an IP address.", hint)
	}
	return host, nil
}

// handleDevicePairing pairs a device with the reflector that made a code, or
// forgets the code. Pairing decides which device the results are about, so it asks
// for the password again.
func (s *Server) handleDevicePairing(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		// First, so that nobody gives a password for what is refused anyway.
		if !s.hasFeature(license.FeatureCampaigns) {
			s.sendRouteFeatureGate(w, r, license.FeatureCampaigns)
			return
		}
		s.requireStepUp(s.pairDevice)(w, r)
	case http.MethodDelete:
		s.unpairDevice(w, r)
	default:
		writeMethodNotAllowed(w, r)
	}
}

func (s *Server) pairDevice(w http.ResponseWriter, r *http.Request) {
	var req DevicePairingRequest
	if !decodeJSONStrict(w, r, &req, maxPairingBodySize) {
		return
	}
	code, err := pairing.Decode(req.Code)
	if err != nil {
		writeError(w, r, invalidPairingCode(err))
		return
	}
	target, err := s.savePairing(r.PathValue("id"), code)
	if err != nil {
		writeError(w, r, s.pairingNotSaved(err))
		return
	}
	s.logDeviceChange(r, "device.paired", target)
	apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, DevicePairing{Fingerprint: code.Fingerprint})
}

// savePairing pairs a device that is in the list. The pairing of a device that is
// gone does not hold its reflector: it is deleted.
func (s *Server) savePairing(id string, code pairing.Code) (device.Device, error) {
	s.devicePairingMu.Lock()
	defer s.devicePairingMu.Unlock()
	target, err := s.devices.Get(id)
	if err != nil {
		return device.Device{}, err
	}
	for {
		err = s.pairings.SaveDevice(target.ID, code)
		taken, ok := errors.AsType[*pairing.TakenError](err)
		if !ok {
			return target, err
		}
		if _, getErr := s.devices.Get(taken.DeviceID); !errors.Is(getErr, device.ErrNotFound) {
			return device.Device{}, err
		}
		if err = s.pairings.ForgetDevice(taken.DeviceID); err != nil {
			return device.Device{}, err
		}
	}
}

// unpairDevice deletes the pairing kept under an ID, also when its device is gone
// or the device list cannot be read: a secret must always be removable.
func (s *Server) unpairDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !device.IsID(id) {
		writeError(w, r, s.deviceError(device.ErrNotFound))
		return
	}
	s.devicePairingMu.Lock()
	defer s.devicePairingMu.Unlock()
	if err := s.pairings.ForgetDevice(id); err != nil {
		writeError(w, r, storageError(err, "The removal of the pairing"))
		return
	}
	target, err := s.devices.Get(id)
	if err != nil {
		target.ID = id
	}
	s.logDeviceChange(r, "device.unpaired", target)
	w.WriteHeader(http.StatusNoContent)
}

// removeLeftoverPairings deletes the pairings of devices that are not in the list.
// Without a list that could be read, nothing says which those are.
func (s *Server) removeLeftoverPairings() {
	if !s.devices.Loaded() {
		return
	}
	ids, err := s.pairings.Devices()
	if err != nil {
		logging.Error("the pairings cannot be listed", "event", "device.pairings_unreadable", "error", err)
		return
	}
	for _, id := range ids {
		if _, err = s.devices.Get(id); !errors.Is(err, device.ErrNotFound) {
			continue
		}
		if err = s.pairings.ForgetDevice(id); err != nil {
			logging.Error("the pairing of a device that is gone could not be removed",
				"event", "device.pairing_leftover", "deviceId", id, "error", err)
			continue
		}
		logging.Warn("The pairing of a device that is gone was removed",
			"event", "device.pairing_leftover_removed", "deviceId", id)
	}
}

func (s *Server) pairingNotSaved(err error) error {
	if errors.Is(err, device.ErrNotFound) || errors.Is(err, device.ErrUnusable) {
		return s.deviceError(err)
	}
	taken, ok := errors.AsType[*pairing.TakenError](err)
	if !ok {
		return storageError(err, "The pairing")
	}
	name := "another device"
	if other, getErr := s.devices.Get(taken.DeviceID); getErr == nil {
		name = other.Name
	}
	return apierr.Wrap(
		err,
		apierr.Conflict,
		"This reflector is already paired as "+name+".",
		"Use the code of this device's own reflector, or forget the pairing of the other device first.",
	).WithField("code")
}

// devicePairing is what the device list says about a device's pairing, or nil. One
// that cannot be read is logged once, until it can be or is gone.
func (s *Server) devicePairing(id string) *DevicePairing {
	kept, err := s.pairings.Device(id)
	if err != nil && !errors.Is(err, pairing.ErrNotPaired) {
		if _, logged := s.unreadablePairing.LoadOrStore(id, true); !logged {
			logging.Error("a device's pairing cannot be read", "event", "device.pairing_unreadable", "deviceId", id,
				"error", err)
		}
		return &DevicePairing{Damaged: true}
	}
	s.unreadablePairing.Delete(id)
	if err != nil {
		return nil
	}
	return &DevicePairing{Fingerprint: kept.Fingerprint}
}

func invalidPairingCode(err error) *apierr.Error {
	if errors.Is(err, pairing.ErrNotACode) {
		return apierr.Invalid("code", "That is not a Stem pairing code.",
			"Copy the whole code from the reflector's Pairing section. It starts with stem-pair-1.")
	}
	return apierr.Invalid("code", "The pairing code is incomplete or has a mistake in it.",
		"Copy the whole code again. If it is no longer shown, make a new one on the reflector.")
}

// sessionLog records what the reflector's paired sessions did.
type sessionLog struct{}

func (sessionLog) SessionStarted(s *refsession.Session) {
	logging.Info("Paired session started", "event", "reflector.session.started", "client_ip", s.Peer.String(),
		"session", s.ID, "test", string(s.Request.Test), "rate_mbps", s.Request.RateMbps, "ends", s.Ends)
}

func (sessionLog) SessionEnded(s *refsession.Session, why refsession.Reason) {
	logging.Info("Paired session ended", "event", "reflector.session.ended", "client_ip", s.Peer.String(),
		"session", s.ID, "reason", string(why), "duration", time.Since(s.Started).Round(time.Millisecond),
		"bytes_sent", s.Sent.Load(), "bytes_received", s.Received.Load())
}

// StillEnding logs once that no other test can start here.
func (sessionLog) StillEnding(s *refsession.Session, step string) {
	logging.Warn("The last paired test is still ending, so no other can start. If this lasts, restart Stem on this "+
		"computer", "event", "reflector.session.still_ending", "client_ip", s.Peer.String(), "session", s.ID,
		"step", step)
}

// Forbidden logs the fleet's event=auth.forbidden, whose shared helper needs an
// HTTP request that this connection does not have.
func (sessionLog) Forbidden(peer netip.Addr) {
	logging.Warn("Forbidden: paired session refused", "event", "auth.forbidden",
		"reason", string(authlog.ReasonCredentials), "client_ip", peer.String())
}

// listenForSessions opens the session port on every address: the test master may
// be on any of them.
func (s *Server) listenForSessions(ctx context.Context) (net.Listener, error) {
	return (&net.ListenConfig{}).Listen(ctx, "tcp", cmp.Or(s.sessionAddr, ":"+strconv.Itoa(sessionPort)))
}

// initPairing prepares both halves of pairing over the data directory.
func (s *Server) initPairing() {
	s.pairings = pairing.NewStore(s.dataDir, s.stateTrust)
	s.reflectorSession = s.openPairedSession
	s.dialFrom = tcptest.Dialer
	s.vlanInterface = readVLANInterface
	s.checkReflector = func(ctx context.Context, iface string, code pairing.Code) (refsession.State, error) {
		dialer, err := s.dialFrom(iface, code.Address)
		if err != nil {
			return refsession.State{}, err
		}
		return refsession.CheckFrom(ctx, dialer, code)
	}
	sessions := &pairedSessions{
		reflector: s.runningReflector,
		linkMbps:  s.sessionLinkMbps,
		halt:      s.haltReflector,
		every:     sessionCheckEvery,
	}
	host := refsession.HostConfig{
		Limits:   refsession.Limits{RateMbps: maxSessionMbps, Duration: maxSessionTime, Streams: maxSessionStreams},
		Observer: sessions,
		Prepare:  sessions.prepare,
		Stream:   tcptest.Serve,
		Logger:   logging.Get(),
		State:    s.reflectorState,
		Store:    s.pairings,
		Listen:   s.listenForSessions,
		Failed: func(err error) {
			logging.Error("The session port stopped", "event", "reflector.session.failed", "error", err)
		},
	}
	// The far end and what holds it to its limits come together, or not at all.
	if s.twoWay = s.newTwoWaySessions(); s.twoWay != nil {
		sessions.twoWay, host.FarEnd = s.twoWay, s.twoWay.run
	}
	s.refSessions = refsession.NewHost(host)
}

// resumePairing opens the session port for the pairing made before a restart. A
// failure is logged, not fatal: the operator needs the UI to see it.
func (s *Server) resumePairing(ctx context.Context) {
	if err := s.refSessions.Resume(ctx); err != nil {
		logging.Error("The session port could not be opened", "event", "reflector.session.failed", "error", err)
	}
}
