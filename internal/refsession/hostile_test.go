// SPDX-License-Identifier: BUSL-1.1

package refsession_test

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/httpserver"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

func dial(t *testing.T, address string) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// closedWithoutAWord fails unless the reflector closes conn, sending nothing,
// well before a session would time out.
func closedWithoutAWord(t *testing.T, conn net.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	got, err := io.ReadAll(conn)
	var timeout net.Error
	if len(got) != 0 || (errors.As(err, &timeout) && timeout.Timeout()) {
		t.Errorf("the reflector sent %d bytes and then: %v; want a closed connection", len(got), err)
	}
}

func TestStrangersGetNothing(t *testing.T) {
	r := startReflector(t, generous())
	open(t, r.code, tcpRequest())
	for name, sent := range map[string][]byte{
		"not a protocol":    []byte("GET / HTTP/1.1\r\n\r\n"),
		"a made-up token":   append([]byte{'S'}, make([]byte, 16)...),
		"half a token":      []byte("S123"),
		"nothing, for long": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			conn := dial(t, r.code.Address)
			if _, err := conn.Write(sent); err != nil {
				t.Fatal(err)
			}
			closedWithoutAWord(t, conn)
		})
	}
}

// A token is for one stream. The one that opened a stream opens no other.
func TestATokenWorksOnce(t *testing.T) {
	r := startReflector(t, generous())
	client := open(t, r.code, tcpRequest())
	issued, err := client.TokenForTest(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	preface := append([]byte{'S'}, issued...)
	first := dial(t, r.code.Address)
	if _, err = first.Write(append(preface, 'x')); err != nil {
		t.Fatal(err)
	}
	_ = first.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err = io.ReadFull(first, make([]byte, 1)); err != nil {
		t.Fatalf("the token did not open a stream: %v", err)
	}
	second := dial(t, r.code.Address)
	if _, err = second.Write(preface); err != nil {
		t.Fatal(err)
	}
	closedWithoutAWord(t, second)
}

// The control connection takes TLS 1.3 only.
func TestOlderTLSIsRefused(t *testing.T) {
	r := startReflector(t, generous())
	config := httpserver.PinnedClientConfig(r.code.Fingerprint)
	config.MaxVersion = tls.VersionTLS12
	conn, err := (&tls.Dialer{Config: config}).DialContext(t.Context(), "tcp", r.code.Address)
	if err == nil {
		_ = conn.Close()
		t.Error("the reflector spoke TLS 1.2")
	}
}

// A test master that stops talking loses the session, so the next one can start.
func TestAQuietTestMasterLosesTheSession(t *testing.T) {
	r := startReflector(t, generous())
	conn := refsession.GreetForTest(t, r.code, tcpRequest())
	defer func() { _ = conn.Close() }()
	select {
	case why := <-r.journal.ended:
		if why != refsession.ReasonQuiet {
			t.Errorf("ended for %q, want quiet", why)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("a silent test master kept the session")
	}
}
