// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
)

const (
	// tlsRecordHandshake opens every TLS connection; streamPreface opens a test
	// stream. The two share a port, so an operator opens one in a firewall.
	tlsRecordHandshake = 0x16
	streamPreface      = 'S'

	// speakWithin is how long a connection may take to say anything, and
	// authenticateWithin to say who it is.
	speakWithin        = 2 * time.Second
	authenticateWithin = 5 * time.Second

	quietLimit = 10 * time.Second

	// checkEvery is how often a check is answered.
	checkEvery = 100 * time.Millisecond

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

// MinRateMbps is the lowest rate that a session can be paced at.
const MinRateMbps = 0.001

// canPace is whether rate is a number that a session can be paced at. NaN is none.
func canPace(rate float64) bool { return rate >= MinRateMbps && !math.IsInf(rate, 1) }

func (l Limits) check(r Request) (Reason, float64, bool) {
	switch {
	case !r.makesSense():
		return ReasonRequest, 0, false
	case !canPace(r.RateMbps), r.TwoWay != nil && !canPace(r.TwoWay.UpMbps):
		return ReasonRateLow, MinRateMbps, false
	case r.RateMbps > l.RateMbps, r.TwoWay != nil && r.TwoWay.UpMbps > l.RateMbps:
		return ReasonRate, l.RateMbps, false
	case r.Duration > l.Duration:
		return ReasonDuration, l.Duration.Seconds(), false
	case r.Streams > l.Streams:
		return ReasonStreams, float64(l.Streams), false
	default:
		return "", 0, true
	}
}

// makesSense is whether r is for a test there is, with what that test needs and nothing
// that only another one has.
func (r Request) makesSense() bool {
	if r.Duration <= 0 {
		return false
	}
	streams, mac, twoWay := r.Streams != 0, len(r.MAC) != 0, r.TwoWay != nil
	switch r.Test {
	case TestTCP:
		return r.Streams > 0 && !mac && !twoWay
	case TestBroadcast:
		return oneHost(r.MAC) && !streams && !twoWay
	case TestTwoWay:
		return twoWay && r.TwoWay.possible(r.Duration) && !streams && !mac
	default:
		return false
	}
}

// oneHost is whether mac is the address of one interface. An answer to any other
// would go to every host on the segment, or to none.
func oneHost(mac net.HardwareAddr) bool {
	const group = 1
	return len(mac) == macSize && mac[0]&group == 0 && !bytes.Equal(mac, make([]byte, macSize))
}

// stillEndingAfter is how long the end of a session can take before the operator is
// told.
const stillEndingAfter = 10 * time.Second

// Observer hears what an operator must be able to find out afterwards.
type Observer interface {
	SessionStarted(s *Session)
	SessionEnded(s *Session, why Reason)
	// StillEnding is a session that is over but not cleared away after
	// stillEndingAfter. step is what it is waiting for. No other can start.
	StillEnding(s *Session, step string)
	// Forbidden is a connection that did not prove itself. An address that goes on
	// failing is reported once a minute.
	Forbidden(peer netip.Addr)
}

// Prepare readies the reflector for a session that is about to be granted, or says
// why it cannot serve one. SessionEnded undoes it.
type Prepare func(*Session) *RefusedError

// Handler serves a test stream the session has admitted. It returns when the
// stream is over; ctx ends with the session.
type Handler func(ctx context.Context, s *Session, stream net.Conn)

// Server is a reflector's session listener.
type Server struct {
	pairing  *pairing.Pairing
	limits   Limits
	observer Observer
	prepare  Prepare
	stream   Handler
	farEnd   FarEnd
	logger   *slog.Logger
	state    func() State

	strangers *strangers

	warnAfter time.Duration

	mu      sync.Mutex
	current *Session
	// refusing is why no more sessions are granted, or empty.
	refusing Reason
	// checked is when the last check was answered.
	checked time.Time
}

// ServerConfig is what a [Server] works with.
type ServerConfig struct {
	Limits   Limits
	Observer Observer
	// Prepare may be nil: every session within the limits is served.
	Prepare Prepare
	Stream  Handler
	// FarEnd may be nil: a two-way test is then no request this reflector knows.
	FarEnd FarEnd
	// Logger, when non-nil, hears that no connection can be accepted for now.
	Logger *slog.Logger
	// State is how the reflector is now. The server fills in the pairing's limit and
	// the address the question came to.
	State func() State
}

// NewServer serves p's test master, one session at a time.
func NewServer(p *pairing.Pairing, config ServerConfig) *Server {
	return &Server{
		pairing:   p,
		limits:    config.Limits,
		observer:  config.Observer,
		prepare:   config.Prepare,
		stream:    config.Stream,
		farEnd:    config.FarEnd,
		logger:    config.Logger,
		state:     config.State,
		strangers: &strangers{},
		warnAfter: stillEndingAfter,
	}
}

// Serve accepts connections until ctx ends, which also ends the session. It
// has closed ln when it returns.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	ln = httpserver.RetryAccept(ln, s.logger)
	closed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(closed)
		_ = ln.Close()
	})
	defer func() {
		// Accept returns before Close has given the port back, and Pair opens it again.
		if stop() {
			_ = ln.Close()
		} else {
			<-closed
		}
	}()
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
		peer, ok := peerOf(conn)
		if !ok {
			_ = conn.Close()
			continue
		}
		st := s.strangers.admit(conn, peer, s.places(peer))
		connections.Go(func() { s.handle(ctx, st) })
	}
}

// Revoke ends the session in progress and grants no more: the pairing was
// replaced or turned off.
func (s *Server) Revoke() { s.refuse(ReasonRevoked) }

// refuse ends the session in progress and grants no more, both for the first why given.
func (s *Server) refuse(why Reason) {
	s.mu.Lock()
	s.refusing = cmp.Or(s.refusing, why)
	current := s.current
	s.mu.Unlock()
	if current != nil {
		current.end(why)
	}
}

// Current is the session in progress, or nil.
func (s *Server) Current() *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// places is how many unproven connections peer may have. The test master of the
// session in progress opens all its streams at once.
func (s *Server) places(peer netip.Addr) int {
	if session := s.Current(); session != nil && session.Peer == peer {
		return strangersPerAddress + session.Request.Streams
	}
	return strangersPerAddress
}

func (s *Server) handle(ctx context.Context, st *stranger) {
	conn := st.conn
	defer func() {
		_ = conn.Close()
		s.strangers.leave(st)
	}()
	if conn.SetDeadline(time.Now().Add(speakWithin)) != nil {
		return
	}
	buffered := &bufferedConn{Conn: conn, r: bufio.NewReader(conn), left: maxUnproven}
	first, err := buffered.r.Peek(1)
	if err != nil || conn.SetDeadline(time.Now().Add(authenticateWithin)) != nil {
		return
	}
	s.strangers.reached(st, spoke)
	proven := false
	switch first[0] {
	case tlsRecordHandshake:
		secure := tls.Server(buffered, &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{s.pairing.Certificate},
			// A resumed session would skip nothing here and only keeps state.
			SessionTicketsDisabled: true,
		})
		if secure.HandshakeContext(ctx) == nil {
			s.strangers.reached(st, secured)
			proven = s.control(ctx, secure, st, buffered.trust)
		}
	case streamPreface:
		proven = s.admitStream(buffered, st, buffered.trust)
	}
	if !proven && s.strangers.report(st, time.Now()) {
		s.observer.Forbidden(st.from)
	}
}

// control authenticates a test master and runs its session. It returns whether the
// connection proved itself.
func (s *Server) control(ctx context.Context, conn net.Conn, st *stranger, trust func()) bool {
	kind, body, err := readMessage(conn)
	var h hello // a check has the secret in the same place
	if err != nil || kind != msgHello && kind != msgCheck || decodeBody(body, &h) != nil {
		return false
	}
	if !s.pairing.Matches(pairing.SecretFrom(h.Secret)) {
		_ = writeMessage(conn, msgRefused, refusal{Reason: ReasonCredentials})
		return false
	}
	if !s.strangers.leave(st) { // Dropped just now, so the test master tries again.
		return true
	}
	trust()
	if kind == msgCheck {
		s.answerCheck(conn)
		return true
	}
	if h.Request.Test == TestTwoWay && s.farEnd == nil {
		_ = writeMessage(conn, msgRefused, refusal{Reason: ReasonRequest})
		return true
	}
	if why, limit, ok := s.limits.check(h.Request); !ok {
		_ = writeMessage(conn, msgRefused, refusal{Reason: why, Limit: limit})
		return true
	}
	session, why := s.begin(ctx, conn, st.from, h.Request)
	if session == nil {
		_ = writeMessage(conn, msgRefused, refusal{Reason: why})
		return true
	}
	if s.prepare != nil {
		if refused := s.prepare(session); refused != nil {
			s.release(session)
			_ = writeMessage(conn, msgRefused, refusal{Reason: refused.Reason, Limit: refused.Limit})
			return true
		}
	}
	s.observer.SessionStarted(session)
	why = session.run()
	s.clear(session, why)
	return true
}

// answerCheck says how the reflector is, whether or not a session is in progress. One
// that comes too soon after the last is dropped, and the test master asks again.
func (s *Server) answerCheck(conn net.Conn) {
	s.mu.Lock()
	refusing, soon := s.refusing, time.Since(s.checked) < checkEvery
	if refusing == "" && !soon {
		s.checked = time.Now()
	}
	s.mu.Unlock()
	switch {
	case refusing != "":
		_ = writeMessage(conn, msgRefused, refusal{Reason: refusing})
	case !soon:
		state := s.state()
		state.MaxMbps, state.SendsToo = s.limits.RateMbps, s.farEnd != nil
		if to, ok := conn.LocalAddr().(*net.TCPAddr); ok {
			state.Address = to.IP.String()
		}
		_ = writeMessage(conn, msgChecked, state)
	}
}

// clear ends what is left of a session, then lets the next one start. It has no
// limit: the reflector may still be answering this session's frames, and the next
// test would count them as its own.
func (s *Server) clear(session *Session, why Reason) {
	session.Ending("closing the test connections")
	hangs := time.AfterFunc(s.warnAfter, func() {
		step, _ := session.step.Load().(string)
		s.observer.StillEnding(session, step)
	})
	defer hangs.Stop()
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

func (s *Server) begin(ctx context.Context, conn net.Conn, peer netip.Addr, r Request) (*Session, Reason) {
	var id [4]byte
	var key FrameKey
	if _, err := rand.Read(id[:]); err != nil {
		return nil, ReasonRequest
	}
	if _, err := rand.Read(key[:]); err != nil {
		return nil, ReasonRequest
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.refusing != "":
		return nil, s.refusing
	case s.current != nil && (s.current.over() || s.current.leftBy(peer)):
		return nil, ReasonEnding
	case s.current != nil:
		return nil, ReasonBusy
	}
	now := time.Now()
	session := &Session{
		ID: binary.BigEndian.Uint32(id[:]), Key: key, Peer: peer, Request: r, Started: now, Ends: now.Add(r.Duration),
		conn: conn, tokens: map[token]time.Time{}, ended: make(chan struct{}), farEnd: s.farEnd,
	}
	session.ctx, session.cancel = context.WithCancel(ctx)
	session.Heard()
	s.current = session
	return session, ""
}

// admitStream takes a test stream that carries an unused token of the session in
// progress and comes from its test master. Any other is closed without a word.
func (s *Server) admitStream(conn net.Conn, st *stranger, trust func()) bool {
	var preface [1 + tokenSize]byte
	if _, err := io.ReadFull(conn, preface[:]); err != nil {
		return false
	}
	if !s.strangers.leave(st) { // Dropped just now, with its token unused.
		return true
	}
	session := s.Current()
	if session == nil || session.Peer != st.from || !session.redeem(token(preface[1:])) {
		return false
	}
	defer session.streams.Done()
	trust()
	if _, err := conn.Write([]byte{streamPreface}); err != nil || conn.SetDeadline(session.Ends) != nil {
		return true
	}
	stop := context.AfterFunc(session.ctx, func() { _ = conn.Close() })
	defer stop()
	s.stream(session.ctx, session, conn)
	return true
}

func peerOf(conn net.Conn) (netip.Addr, bool) {
	address, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	return address.Addr().Unmap(), err == nil
}

// maxUnproven is how much a connection may send before it has proved itself. A
// handshake and the secret take some 3 KB. The TLS library would hold 64 KB of a
// hello that never ends, and more while it grows.
const maxUnproven = 16 << 10

var errUnproven = errors.New("too much was sent before the secret")

// bufferedConn is a connection whose first byte was looked at.
type bufferedConn struct {
	net.Conn

	r *bufio.Reader
	// left is how much more may be read; it does not count once trusted.
	left    int
	trusted bool
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	if c.trusted {
		return c.r.Read(p)
	}
	if c.left == 0 {
		return 0, errUnproven
	}
	n, err := c.r.Read(p[:min(len(p), c.left)])
	c.left -= n
	return n, err
}

// trust ends the limit. Only the goroutine that reads may call it.
func (c *bufferedConn) trust() { c.trusted = true }

// NetConn is the connection underneath, for its socket options.
func (c *bufferedConn) NetConn() net.Conn { return c.Conn }

var errEnded = errors.New("the session has ended")
