// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
)

// TokenForTest gets a stream token without opening the stream.
func (c *Client) TokenForTest(ctx context.Context) ([]byte, error) {
	issued, err := c.token(ctx)
	return issued[:], err
}

// LetGoWithinForTest is how long the end of a session may keep its connection.
const LetGoWithinForTest = letGoWithin

// CheckEveryForTest is how often a check is answered.
const CheckEveryForTest = checkEvery

// SayGoodbyeForTest says goodbye and keeps every connection open.
func (c *Client) SayGoodbyeForTest() error { return c.send(msgGoodbye) }

// WarnAfterForTest is how long the end of a session can take before [Observer] hears
// of it.
func (s *Server) WarnAfterForTest(d time.Duration) { s.warnAfter = d }

// GreetForTest starts a session and then says nothing more.
func GreetForTest(t *testing.T, code pairing.Code, request Request) net.Conn {
	t.Helper()
	config := httpserver.PinnedClientConfig(code.Fingerprint)
	conn, err := (&tls.Dialer{Config: config}).DialContext(t.Context(), "tcp", code.Address)
	if err != nil {
		t.Fatal(err)
	}
	c := Client{conn: conn}
	if err = c.greet(code.Secret, request); err != nil {
		t.Fatal(err)
	}
	return conn
}

// TryForTest is Open without its retries.
func TryForTest(ctx context.Context, code pairing.Code, request Request) (*Client, error) {
	return open(ctx, &net.Dialer{}, code, request)
}

// ShakeHandsForTest finishes the TLS handshake and says nothing after it.
func ShakeHandsForTest(ctx context.Context, code pairing.Code) (net.Conn, error) {
	config := httpserver.PinnedClientConfig(code.Fingerprint)
	config.MinVersion = tls.VersionTLS13
	return (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", code.Address)
}

// WaitingForTest is how many connections have not proved themselves, from one address
// at most and in all.
func (s *Server) WaitingForTest() (int, int) {
	s.strangers.mu.Lock()
	defer s.strangers.mu.Unlock()
	most := 0
	for _, held := range s.strangers.inNetwork {
		most = max(most, held)
	}
	return most, len(s.strangers.waiting)
}

// The places that WaitingForTest counts against.
const (
	PlacesPerAddressForTest = strangersPerAddress
	PlacesForTest           = maxStrangers
)
