// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
)

const (
	aliveEvery = 3 * time.Second
	// letGoWithin is how long a reflector that was told goodbye may take to end
	// the session. One that has gone away must not hold up the run.
	letGoWithin  = 2 * time.Second
	retryDropped = 50 * time.Millisecond
)

var errDropped = errors.New("the reflector closed the connection")

// dropped marks an error that says the other side closed the connection.
func dropped(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) {
		return errors.Join(err, errDropped)
	}
	return err
}

// ErrOtherReflector means that what answered is not the paired reflector. The
// secret was not sent.
var ErrOtherReflector = errors.New("the reflector's certificate is not the one this computer paired with")

// RefusedError is a reflector's refusal of a session.
type RefusedError struct {
	Reason Reason
	// Limit is the reflector's limit, for a request above it, or below it for
	// ReasonRateLow: Mbps, seconds or streams.
	Limit float64
}

func (e *RefusedError) Error() string {
	switch e.Reason {
	case ReasonCredentials:
		return "the reflector does not accept this pairing code"
	case ReasonBusy:
		return "the reflector is in use by another test master"
	case ReasonEnding:
		return "the reflector is still ending the last test"
	case ReasonRate:
		return fmt.Sprintf("the reflector allows at most %g Mbps", e.Limit)
	case ReasonRateLow:
		return fmt.Sprintf("the reflector needs a rate of at least %g Mbps", e.Limit)
	case ReasonLink:
		return fmt.Sprintf("the reflector's link carries at most %g Mbps", e.Limit)
	case ReasonLinkShared:
		return fmt.Sprintf("the reflector's half duplex link carries at most %g Mbps both ways together", e.Limit)
	case ReasonLinkUnknown:
		return "the reflector does not know how fast its link is"
	case ReasonDuration:
		return fmt.Sprintf("the reflector allows a session of at most %g seconds", e.Limit)
	case ReasonStreams:
		return fmt.Sprintf("the reflector allows at most %g streams", e.Limit)
	case ReasonIdle:
		return "the paired reflector is not running: start it, then run the test again"
	case ReasonRequest, ReasonExceeded, ReasonFinished, ReasonExpired, ReasonQuiet, ReasonRevoked, ReasonDisconnect:
		fallthrough
	default:
		return "the reflector refused the session: " + string(e.Reason)
	}
}

// Client is a test master's session with its reflector.
type Client struct {
	Ends time.Time

	key FrameKey

	conn    net.Conn
	dialer  *net.Dialer
	address string
	writing sync.Mutex
	tokens  chan token
	trials  chan trialAnswer
	// twoWay is what a two-way session asked for; nil in any other.
	twoWay *TwoWay
	// begun is the latest trial that the reflector listens to.
	begun Trial
	// reflector is when the reflector last gave a sign of life.
	reflector lastSign
	// answered is when it last said that it hears this end.
	answered lastSign
	done     chan struct{}

	mu  sync.Mutex
	why Reason
	// closing is set once this side has asked for the end.
	closing bool
}

// Open starts a session with the reflector that code names. It checks the
// reflector's certificate before it sends the secret.
func Open(ctx context.Context, code pairing.Code, request Request) (*Client, error) {
	return OpenFrom(ctx, &net.Dialer{}, code, request)
}

// OpenFrom is [Open] with every connection of the session made by dialer.
func OpenFrom(ctx context.Context, dialer *net.Dialer, code pairing.Code, request Request) (*Client, error) {
	if request.Test == TestTwoWay {
		state, err := CheckFrom(ctx, dialer, code)
		if err != nil {
			return nil, err
		}
		if !state.SendsToo {
			return nil, ErrSendsNothing
		}
	}
	return untilAnswered(ctx, func(ctx context.Context) (*Client, error) { return open(ctx, dialer, code, request) })
}

// CheckFrom asks the reflector that code names how it is, over a connection made by
// dialer. An answer means that it is the paired reflector and still accepts the
// code. No session starts, and one in progress goes on.
func CheckFrom(ctx context.Context, dialer *net.Dialer, code pairing.Code) (State, error) {
	return untilAnswered(ctx, func(ctx context.Context) (State, error) { return ask(ctx, dialer, code) })
}

// untilAnswered tries again while the reflector closes the connection without an
// answer, which it does to an address with too many of them.
func untilAnswered[T any](ctx context.Context, try func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, authenticateWithin)
	defer cancel()
	for {
		answer, err := try(ctx)
		if !errors.Is(err, errDropped) || ctx.Err() != nil {
			return answer, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryDropped):
		}
	}
}

// connect opens a connection to the reflector that code names, and to no other.
func connect(ctx context.Context, dialer *net.Dialer, code pairing.Code) (net.Conn, error) {
	config := httpserver.PinnedClientConfig(code.Fingerprint)
	config.MinVersion = tls.VersionTLS13
	conn, err := (&tls.Dialer{NetDialer: dialer, Config: config}).DialContext(ctx, "tcp", code.Address)
	if errors.Is(err, httpserver.ErrPinMismatch) {
		return nil, ErrOtherReflector
	}
	if err != nil {
		return nil, dropped(fmt.Errorf("reach the reflector: %w", err))
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	return conn, nil
}

// open is one attempt. It fails with errDropped when the reflector closed the
// connection without an answer.
func open(ctx context.Context, dialer *net.Dialer, code pairing.Code, request Request) (*Client, error) {
	conn, err := connect(ctx, dialer, code)
	if err != nil {
		return nil, err
	}
	c := &Client{
		conn: conn, dialer: dialer, address: code.Address,
		tokens: make(chan token), trials: make(chan trialAnswer, trialAnswers), done: make(chan struct{}),
	}
	if request.TwoWay != nil {
		c.twoWay = new(*request.TwoWay)
	}
	if err = c.greet(code.Secret, request); err != nil {
		_ = conn.Close()
		return nil, dropped(err)
	}
	c.reflector.heard()
	c.answered.heard()
	if c.twoWay != nil {
		go c.reflector.whenQuiet(c.done, func() { c.end(ReasonQuiet) })
	}
	go c.listen()
	go c.stayAlive()
	return c, nil
}

// ask is one attempt of [CheckFrom].
func ask(ctx context.Context, dialer *net.Dialer, code pairing.Code) (State, error) {
	conn, err := connect(ctx, dialer, code)
	if err != nil {
		return State{}, err
	}
	defer func() { _ = conn.Close() }()
	if err = writeMessage(conn, msgCheck, check{Secret: code.Secret.Reveal()}); err != nil {
		return State{}, dropped(err)
	}
	kind, body, err := readMessage(conn)
	if err != nil {
		return State{}, dropped(err)
	}
	if kind != msgChecked {
		return State{}, refusedBy(kind, body)
	}
	var state State
	return state, decodeBody(body, &state)
}

// refusedBy is the refusal in a message that is not the answer asked for.
func refusedBy(kind messageType, body []byte) error {
	var r refusal
	if kind != msgRefused || decodeBody(body, &r) != nil {
		return errProtocol
	}
	return &RefusedError{Reason: r.Reason, Limit: r.Limit}
}

func (c *Client) greet(secret pairing.Secret, request Request) error {
	if err := writeMessage(c.conn, msgHello, hello{Secret: secret.Reveal(), Request: request}); err != nil {
		return err
	}
	kind, body, err := readMessage(c.conn)
	if err != nil {
		return err
	}
	if kind != msgWelcome {
		return refusedBy(kind, body)
	}
	var w welcome
	if err = decodeBody(body, &w); err != nil {
		return err
	}
	if copy(c.key[:], w.Key) != len(c.key) {
		return errProtocol
	}
	c.Ends = w.Ends
	return c.conn.SetDeadline(time.Time{})
}

// Key marks the frames of the session's test.
func (c *Client) Key() FrameKey { return c.key }

// Done is closed when the session is over.
func (c *Client) Done() <-chan struct{} { return c.done }

// Why is the reason the session ended, once it has.
func (c *Client) Why() Reason {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.why
}

// Close ends the session. It waits until the reflector has let go of it, so that the
// next session can start at once.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	if c.send(msgGoodbye) == nil {
		select {
		case <-c.done:
		case <-time.After(letGoWithin):
		}
	}
	c.end(ReasonFinished)
	return nil
}

// OpenStream opens one of the TCP connections the session asked for. prepare, when
// set, runs on its socket before it connects. The reflector may drop one that is only
// just arriving when strangers take up its places, so it tries twice: a token stays
// good until a connection is let in with it.
func (c *Client) OpenStream(ctx context.Context, prepare func(syscall.RawConn) error) (net.Conn, error) {
	issued, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	dialer := *c.dialer
	if prepare != nil {
		first := dialer.Control
		dialer.Control = func(network, address string, raw syscall.RawConn) error {
			if first != nil {
				if controlErr := first(network, address, raw); controlErr != nil {
					return controlErr
				}
			}
			return prepare(raw)
		}
	}
	conn, err := c.connectStream(ctx, &dialer, issued)
	if err != nil && ctx.Err() == nil {
		conn, err = c.connectStream(ctx, &dialer, issued)
	}
	if err != nil {
		return nil, fmt.Errorf("open a test stream: %w", err)
	}
	return conn, nil
}

// connectStream connects with a token and waits until the reflector has let it in.
func (c *Client) connectStream(ctx context.Context, dialer *net.Dialer, issued token) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	var admitted [1]byte
	err = conn.SetDeadline(time.Now().Add(authenticateWithin))
	if err == nil {
		_, err = conn.Write(append([]byte{streamPreface}, issued[:]...))
	}
	if err == nil {
		_, err = io.ReadFull(conn, admitted[:])
	}
	if err == nil && admitted[0] != streamPreface {
		err = errProtocol
	}
	if err = errors.Join(err, conn.SetDeadline(time.Time{})); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// token gets one from the reflector. Several may ask at once: they come in some order,
// and one is as good as another.
func (c *Client) token(ctx context.Context) (token, error) {
	if err := c.send(msgToken); err != nil {
		return token{}, err
	}
	select {
	case issued := <-c.tokens:
		return issued, nil
	case <-c.done:
		return token{}, errEnded
	case <-ctx.Done():
		// The answer may still come, and nobody would take it.
		c.end(ReasonDisconnect)
		return token{}, ctx.Err()
	}
}

func (c *Client) send(t messageType) error { return c.sendBody(t, struct{}{}) }

func (c *Client) sendBody(t messageType, body any) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	return writeMessage(c.conn, t, body)
}

func (c *Client) end(why Reason) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.why == "" {
		if c.closing {
			why = ReasonFinished
		}
		c.why = why
		close(c.done)
		_ = c.conn.Close()
	}
}

func (c *Client) listen() {
	for {
		if c.twoWay == nil { // whenQuiet knows better.
			_ = c.conn.SetReadDeadline(time.Now().Add(quietLimit))
		}
		kind, body, err := readMessage(c.conn)
		if err != nil {
			c.end(endReason(err))
			return
		}
		c.reflector.heard()
		switch kind {
		case msgAlive:
		case msgToken:
			var issued []byte
			if decodeBody(body, &issued) != nil || len(issued) != tokenSize {
				c.end(ReasonRequest)
				return
			}
			select {
			case c.tokens <- token(issued):
			case <-c.done:
				return
			}
		case msgListening, msgCounted:
			if !c.takeTrialAnswer(kind, body) {
				c.end(ReasonRequest)
				return
			}
		case msgGoodbye:
			var r refusal
			_ = decodeBody(body, &r)
			c.end(r.Reason)
			return
		case msgHello, msgWelcome, msgRefused, msgCheck, msgChecked, msgTrial:
			c.end(ReasonRequest)
			return
		default:
			c.end(ReasonRequest)
			return
		}
	}
}

func (c *Client) stayAlive() {
	said := time.Now()
	for {
		due := said.Add(aliveEvery)
		if c.twoWay != nil {
			// A path that a trial fills may lose a message again and again, and TCP waits twice
			// as long each time: it would still wait long after the frames have ended. While
			// the reflector's frames say that it hears this end's, nothing is said.
			last := said
			if answered := c.answered.last(); answered.After(said) {
				last = answered
			}
			due = last.Add(twoWayAliveEvery)
		}
		if left := time.Until(due); left > 0 {
			select {
			case <-c.done:
				return
			case <-time.After(left):
			}
			continue
		}
		if c.send(msgAlive) != nil {
			c.end(ReasonDisconnect)
			return
		}
		said = time.Now()
	}
}
