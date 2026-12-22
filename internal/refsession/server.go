// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/lockout"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
)

const (
	// tlsRecordHandshake opens every TLS connection; streamPreface opens a test
	// stream. The two share a port, so an operator opens one in a firewall.
	tlsRecordHandshake = 0x16
	streamPreface      = 'S'

	// authenticateWithin is how long a connection may take to say who it is,
	// and maxStrangers how many may be doing so at once.
	authenticateWithin = 5 * time.Second
	maxStrangers       = 16

	quietLimit = 10 * time.Second

	tokenSize     = 16
	tokenLifetime = 10 * time.Second
)

// Limits are the operator's. A request above one is refused, not trimmed: a run
// at less than it asked for would measure something else.
type Limits struct {
	RateMbps float64
	Duration time.Duration
	Streams  int
}

func (l Limits) check(r Request) (Reason, float64, bool) {
	switch {
	case r.Test != TestTCP && r.Test != TestBroadcast,
		r.Duration <= 0, r.RateMbps <= 0, r.Streams < 0,
		(r.Test == TestTCP) != (r.Streams > 0), (r.Test == TestBroadcast) != (len(r.MAC) == macSize):
		return ReasonRequest, 0, false
	case r.RateMbps > l.RateMbps:
		return ReasonRate, l.RateMbps, false
	case r.Duration > l.Duration:
		return ReasonDuration, l.Duration.Seconds(), false
	case r.Streams > l.Streams:
		return ReasonStreams, float64(l.Streams), false
	default:
		return "", 0, true
	}
}

// Observer hears what an operator must be able to find out afterwards.
type Observer interface {
	SessionStarted(s *Session)
	SessionEnded(s *Session, why Reason)
	// Forbidden is a connection that did not prove itself: credentials or locked.
	Forbidden(peer netip.Addr, why Reason)
}

// Prepare readies the reflector for a session that is about to be granted, or says
// why it cannot serve one. SessionEnded undoes it.
type Prepare func(*Session) (Reason, bool)

// Handler serves a test stream the session has admitted. It returns when the
// stream is over; ctx ends with the session.
type Handler func(ctx context.Context, s *Session, stream net.Conn)

// Server is a reflector's session listener.
type Server struct {
	pairing  *pairing.Pairing
	guard    *lockout.Guard
	limits   Limits
	observer Observer
	prepare  Prepare
	stream   Handler

	strangers chan struct{}

	mu      sync.Mutex
	current *Session
	revoked bool
}

// ServerConfig is what a [Server] works with.
type ServerConfig struct {
	Guard    *lockout.Guard
	Limits   Limits
	Observer Observer
	// Prepare may be nil: every session within the limits is served.
	Prepare Prepare
	Stream  Handler
}

// NewServer serves p's test master, one session at a time.
func NewServer(p *pairing.Pairing, config ServerConfig) *Server {
	return &Server{
		pairing: p, guard: config.Guard, limits: config.Limits, observer: config.Observer,
		prepare: config.Prepare, stream: config.Stream, strangers: make(chan struct{}, maxStrangers),
	}
}

// Serve accepts connections until ctx ends, which also ends the session. It
// closes ln.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	var connections sync.WaitGroup
	defer connections.Wait()
	defer s.Revoke()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept a session connection: %w", err)
		}
		select {
		case s.strangers <- struct{}{}:
			connections.Go(func() { s.handle(ctx, conn) })
		default:
			_ = conn.Close() // Enough are already being asked who they are.
		}
	}
}

// Revoke ends the session in progress and grants no more: the pairing was
// replaced or turned off.
func (s *Server) Revoke() {
	s.mu.Lock()
	s.revoked = true
	current := s.current
	s.mu.Unlock()
	if current != nil {
		current.end(ReasonRevoked)
	}
}

// Current is the session in progress, or nil.
func (s *Server) Current() *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

func (s *Server) handle(ctx context.Context, conn net.Conn) {
	known := sync.OnceFunc(func() { <-s.strangers })
	defer known()
	defer func() { _ = conn.Close() }()
	if conn.SetDeadline(time.Now().Add(authenticateWithin)) != nil {
		return
	}
	peer := peerOf(conn)
	buffered := &bufferedConn{Conn: conn, r: bufio.NewReader(conn)}
	first, err := buffered.r.Peek(1)
	if err != nil {
		return
	}
	switch first[0] {
	case tlsRecordHandshake:
		secure := tls.Server(buffered, &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{s.pairing.Certificate},
			// A resumed session would skip nothing here and only keeps state.
			SessionTicketsDisabled: true,
		})
		if secure.HandshakeContext(ctx) == nil {
			s.control(ctx, secure, peer, known)
		}
	case streamPreface:
		s.admitStream(buffered, peer, known)
	}
}

// control authenticates a test master and runs its session.
func (s *Server) control(ctx context.Context, conn net.Conn, peer netip.Addr, known func()) {
	kind, body, err := readMessage(conn)
	var h hello
	if err != nil || kind != msgHello || decodeBody(body, &h) != nil {
		return
	}
	if why := s.authenticate(h.Secret); why != "" {
		s.observer.Forbidden(peer, why)
		_ = writeMessage(conn, msgRefused, refusal{Reason: why})
		return
	}
	known()
	if why, limit, ok := s.limits.check(h.Request); !ok {
		_ = writeMessage(conn, msgRefused, refusal{Reason: why, Limit: limit})
		return
	}
	session, why := s.begin(ctx, conn, peer, h.Request)
	if session == nil {
		_ = writeMessage(conn, msgRefused, refusal{Reason: why})
		return
	}
	if s.prepare != nil {
		if whyNot, ready := s.prepare(session); !ready {
			s.release(session)
			_ = writeMessage(conn, msgRefused, refusal{Reason: whyNot})
			return
		}
	}
	s.observer.SessionStarted(session)
	why = session.run()
	session.streams.Wait()
	s.observer.SessionEnded(session, why)
	s.release(session)
}

// release lets the next test master in, once nothing of this session is left.
func (s *Server) release(session *Session) {
	session.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = nil
}

// authenticate returns why the secret was refused, or nothing.
func (s *Server) authenticate(sent []byte) Reason {
	release, ok := s.guard.BeginAttempt()
	if !ok {
		return ReasonLocked
	}
	matches := s.pairing.Matches(pairing.SecretFrom(sent))
	release(matches)
	if !matches {
		return ReasonCredentials
	}
	return ""
}

func (s *Server) begin(ctx context.Context, conn net.Conn, peer netip.Addr, r Request) (*Session, Reason) {
	var id [4]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, ReasonRequest
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.revoked:
		return nil, ReasonRevoked
	case s.current != nil:
		return nil, ReasonBusy
	}
	now := time.Now()
	session := &Session{
		ID: binary.BigEndian.Uint32(id[:]), Peer: peer, Request: r, Started: now, Ends: now.Add(r.Duration),
		conn: conn, tokens: map[token]time.Time{}, ended: make(chan struct{}),
	}
	session.ctx, session.cancel = context.WithCancel(ctx)
	s.current = session
	return session, ""
}

// admitStream takes a test stream that carries an unused token of the session in
// progress and comes from its test master. Any other is closed without a word.
func (s *Server) admitStream(conn net.Conn, peer netip.Addr, known func()) {
	var preface [1 + tokenSize]byte
	if _, err := io.ReadFull(conn, preface[:]); err != nil {
		return
	}
	session := s.Current()
	if session == nil || session.Peer != peer || !session.redeem(token(preface[1:])) {
		return
	}
	known()
	defer session.streams.Done()
	if conn.SetDeadline(session.Ends) != nil {
		return
	}
	stop := context.AfterFunc(session.ctx, func() { _ = conn.Close() })
	defer stop()
	s.stream(session.ctx, session, conn)
}

func peerOf(conn net.Conn) netip.Addr {
	address, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}
	}
	return address.Addr().Unmap()
}

// bufferedConn is a connection whose first byte was looked at.
type bufferedConn struct {
	net.Conn

	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

var errEnded = errors.New("the session has ended")
