// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
)

const aliveEvery = 3 * time.Second

// ErrOtherReflector means that what answered is not the paired reflector. The
// secret was not sent.
var ErrOtherReflector = errors.New("the reflector's certificate is not the one this computer paired with")

// RefusedError is a reflector's refusal of a session.
type RefusedError struct {
	Reason Reason
	// Limit is the reflector's limit, for a request above it: Mbps, seconds or
	// streams.
	Limit float64
}

func (e *RefusedError) Error() string {
	switch e.Reason {
	case ReasonCredentials:
		return "the reflector does not accept this pairing code"
	case ReasonLocked:
		return "the reflector refuses every pairing code for now, after too many wrong ones"
	case ReasonBusy:
		return "the reflector is in use by another test master"
	case ReasonRate:
		return fmt.Sprintf("the reflector allows at most %g Mbps", e.Limit)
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

	id uint32

	conn    net.Conn
	address string
	writing sync.Mutex
	asking  sync.Mutex
	tokens  chan token
	done    chan struct{}

	mu  sync.Mutex
	why Reason
}

// Open starts a session with the reflector that code names. It checks the
// reflector's certificate before it sends the secret.
func Open(ctx context.Context, code pairing.Code, request Request) (*Client, error) {
	config := httpserver.PinnedClientConfig(code.Fingerprint)
	config.MinVersion = tls.VersionTLS13
	ctx, cancel := context.WithTimeout(ctx, authenticateWithin)
	defer cancel()
	conn, err := (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", code.Address)
	if errors.Is(err, httpserver.ErrPinMismatch) {
		return nil, ErrOtherReflector
	}
	if err != nil {
		return nil, fmt.Errorf("reach the reflector: %w", err)
	}
	c := &Client{conn: conn, address: code.Address, tokens: make(chan token), done: make(chan struct{})}
	if err = c.greet(ctx, code.Secret, request); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go c.listen()
	go c.stayAlive()
	return c, nil
}

func (c *Client) greet(ctx context.Context, secret pairing.Secret, request Request) error {
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	}
	if err := writeMessage(c.conn, msgHello, hello{Secret: secret.Reveal(), Request: request}); err != nil {
		return err
	}
	kind, body, err := readMessage(c.conn)
	if err != nil {
		return err
	}
	switch kind {
	case msgWelcome:
		var w welcome
		if err = decodeBody(body, &w); err != nil {
			return err
		}
		c.id, c.Ends = w.SessionID, w.Ends
		return c.conn.SetDeadline(time.Time{})
	case msgRefused:
		var r refusal
		if err = decodeBody(body, &r); err != nil {
			return err
		}
		return &RefusedError{Reason: r.Reason, Limit: r.Limit}
	case msgHello, msgAlive, msgToken, msgGoodbye:
		return errProtocol
	default:
		return errProtocol
	}
}

// ID is what the session's broadcast frames carry.
func (c *Client) ID() uint32 { return c.id }

// Done is closed when the session is over.
func (c *Client) Done() <-chan struct{} { return c.done }

// Why is the reason the session ended, once it has.
func (c *Client) Why() Reason {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.why
}

// Close ends the session.
func (c *Client) Close() error {
	_ = c.send(msgGoodbye)
	c.end(ReasonFinished)
	return nil
}

// OpenStream opens one of the TCP connections the session asked for.
func (c *Client) OpenStream(ctx context.Context) (net.Conn, error) {
	issued, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.address)
	if err != nil {
		return nil, fmt.Errorf("open a test stream: %w", err)
	}
	if _, err = conn.Write(append([]byte{streamPreface}, issued[:]...)); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open a test stream: %w", err)
	}
	return conn, nil
}

func (c *Client) token(ctx context.Context) (token, error) {
	c.asking.Lock()
	defer c.asking.Unlock()
	if err := c.send(msgToken); err != nil {
		return token{}, err
	}
	select {
	case issued := <-c.tokens:
		return issued, nil
	case <-c.done:
		return token{}, errEnded
	case <-ctx.Done():
		// The answer may still come and would be taken for the next one's.
		c.end(ReasonDisconnect)
		return token{}, ctx.Err()
	}
}

func (c *Client) send(t messageType) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	return writeMessage(c.conn, t, struct{}{})
}

func (c *Client) end(why Reason) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.why == "" {
		c.why = why
		close(c.done)
		_ = c.conn.Close()
	}
}

func (c *Client) listen() {
	for {
		_ = c.conn.SetReadDeadline(time.Now().Add(quietLimit))
		kind, body, err := readMessage(c.conn)
		if err != nil {
			c.end(endReason(err))
			return
		}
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
		case msgGoodbye:
			var r refusal
			_ = decodeBody(body, &r)
			c.end(r.Reason)
			return
		case msgHello, msgWelcome, msgRefused:
			c.end(ReasonRequest)
			return
		default:
			c.end(ReasonRequest)
			return
		}
	}
}

func (c *Client) stayAlive() {
	ticker := time.NewTicker(aliveEvery)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			if c.send(msgAlive) != nil {
				c.end(ReasonDisconnect)
				return
			}
		}
	}
}
