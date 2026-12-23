// SPDX-License-Identifier: BUSL-1.1

package api

// The paired session between a test master and a reflector (ADR-0017). A
// reflector makes a pairing code and serves one test master with it; a test
// master keeps the code of its reflector. The code holds a secret: it is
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
	Port     int  `json:"port"`
	// Firewall is how to open the port on this host. Stem cannot do it.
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

// PairedReflector is the reflector a test master is paired with.
type PairedReflector struct {
	Paired      bool   `json:"paired"`
	Address     string `json:"address,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// PairedReflectorRequest gives a test master its reflector's code.
type PairedReflectorRequest struct {
	Code string `json:"code"`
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
		Port:        sessionPort,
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

// handlePairedReflector reads, sets or forgets the reflector this test master is
// paired with. Setting it decides which device the results are about, so it asks
// for the password again.
func (s *Server) handlePairedReflector(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		s.requireStepUp(s.saveReflector)(w, r)
		return
	case http.MethodDelete:
		if err := s.pairings.ForgetReflector(); err != nil {
			writeError(w, r, apierr.Wrap(err, apierr.Internal, "The pairing code could not be removed.",
				"Check that the service's data directory is writable, then try again."))
			return
		}
		s.auditPairing(r, "master.pairing.removed")
	default:
		writeMethodNotAllowed(w, r)
		return
	}
	s.writePairedReflector(w, r)
}

func (s *Server) saveReflector(w http.ResponseWriter, r *http.Request) {
	var req PairedReflectorRequest
	if !decodeJSONStrict(w, r, &req, maxPairingBodySize) {
		return
	}
	code, err := pairing.Decode(req.Code)
	if err != nil {
		writeError(w, r, invalidPairingCode(err))
		return
	}
	if err = s.pairings.SaveReflector(code); err != nil {
		writeError(w, r, apierr.Wrap(err, apierr.Internal, "The pairing code could not be saved.",
			"Check that the service's data directory is writable, then try again."))
		return
	}
	s.auditPairing(r, "master.pairing.saved")
	s.writePairedReflector(w, r)
}

func (s *Server) writePairedReflector(w http.ResponseWriter, r *http.Request) {
	code, err := s.pairings.Reflector()
	switch {
	case errors.Is(err, pairing.ErrNotPaired):
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK, PairedReflector{})
	case err != nil:
		writeError(w, r, apierr.Wrap(err, apierr.Internal, "The saved pairing cannot be read.",
			"Forget the reflector, then paste its pairing code again."))
	default:
		apierr.WriteJSON(w, r, logging.Get(), http.StatusOK,
			PairedReflector{Paired: true, Address: code.Address, Fingerprint: code.Fingerprint})
	}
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
	sessions := &pairedSessions{reflector: s.runningReflector, halt: s.haltReflector, every: sessionCheckEvery}
	s.refSessions = refsession.NewHost(refsession.HostConfig{
		Limits:   refsession.Limits{RateMbps: maxSessionMbps, Duration: maxSessionTime, Streams: maxSessionStreams},
		Observer: sessions,
		Prepare:  sessions.prepare,
		Stream:   tcptest.Serve,
		Store:    s.pairings,
		Listen:   s.listenForSessions,
		Failed: func(err error) {
			logging.Error("The session port stopped", "event", "reflector.session.failed", "error", err)
		},
	})
}

// resumePairing opens the session port for the pairing made before a restart. A
// failure is logged, not fatal: the operator needs the UI to see it.
func (s *Server) resumePairing(ctx context.Context) {
	if err := s.refSessions.Resume(ctx); err != nil {
		logging.Error("The session port could not be opened", "event", "reflector.session.failed", "error", err)
	}
}
