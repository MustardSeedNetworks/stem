// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
)

// The reader is what a stranger reaches first. It must read no more than the
// frame, allocate no more than the limit, and accept nothing outside the type set.
func FuzzReadMessage(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{byte(msgHello), 0, 2, '{', '}'})
	f.Add([]byte{byte(msgGoodbye), 0xff, 0xff})
	f.Add([]byte{0, 0, 0})
	f.Fuzz(func(t *testing.T, sent []byte) {
		r := bytes.NewReader(sent)
		kind, body, err := readMessage(r)
		if err != nil {
			return
		}
		if !kind.valid() || len(body) > maxBodySize || len(sent)-r.Len() != headerSize+len(body) {
			t.Fatalf("read type %d with %d bytes, leaving %d of %d", kind, len(body), r.Len(), len(sent))
		}
		var h hello
		if decodeBody(body, &h) != nil {
			return
		}
		limits := Limits{RateMbps: 1000, Duration: 1, Streams: 1}
		if _, _, ok := limits.check(h.Request); ok &&
			(h.Request.RateMbps > limits.RateMbps || h.Request.Duration > limits.Duration ||
				h.Request.Streams > limits.Streams || h.Request.RateMbps <= 0 ||
				(h.Request.Test == TestBroadcast && h.Request.MAC[0]&1 != 0)) {
			t.Fatalf("a request above the limits passed: %+v", h.Request)
		}
	})
}

// A hello with the longest request fits in a message.
func TestALongHelloFits(t *testing.T) {
	body, err := json.Marshal(hello{Secret: make([]byte, 32), Request: Request{
		Test: TestBroadcast, Duration: 1 << 62, RateMbps: 123456.789, Streams: 64, MAC: make([]byte, macSize),
	}})
	if err != nil || len(body) > maxBodySize {
		t.Errorf("%d bytes (%v), the limit is %d", len(body), err, maxBodySize)
	}
}

type nobody struct{}

func (nobody) SessionStarted(*Session)       {}
func (nobody) SessionEnded(*Session, Reason) {}
func (nobody) StillEnding(*Session, string)  {}
func (nobody) Forbidden(netip.Addr)          {}

// Whatever a connection says, before or after it gives the secret, the reflector
// ends it, and is ready for the next test master.
func FuzzControl(f *testing.F) {
	trust, err := credstore.ProcessTrust()
	if err != nil {
		f.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	paired, code, err := pairing.NewStore(dir, trust).Create("192.0.2.10:3842", 0)
	if err != nil {
		f.Fatal(err)
	}
	var greeting bytes.Buffer
	request := Request{Test: TestTCP, Duration: time.Minute, RateMbps: 100, Streams: 2}
	if err = writeMessage(&greeting, msgHello, hello{Secret: code.Secret.Reveal(), Request: request}); err != nil {
		f.Fatal(err)
	}
	message := func(kind messageType, body string) []byte {
		return append([]byte{byte(kind), 0, byte(len(body))}, body...)
	}
	f.Add(false, greeting.Bytes()[:40])
	f.Add(false, message(msgHello, `{"secret":"AAAA","request":{"test":"tcp"}}`))
	f.Add(false, message(msgCheck, `{"secret":"AAAA"}`))
	f.Add(true, message(msgCheck, "{}"))
	f.Add(true, message(msgAlive, "{}"))
	f.Add(true, append(message(msgToken, "{}"), message(msgGoodbye, "{}")...))
	f.Add(true, bytes.Repeat(message(msgToken, "{}"), 3))
	f.Add(true, message(msgWelcome, `{"sessionId":1}`))
	f.Fuzz(func(t *testing.T, greets bool, said []byte) {
		if bytes.Contains(said, greeting.Bytes()) {
			return
		}
		s := NewServer(paired, ServerConfig{
			Limits: Limits{RateMbps: 1000, Duration: time.Hour, Streams: 4}, Observer: nobody{},
			State: func() State { return State{} },
		})
		theirs, ours := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, theirs) }()
		go func() {
			if greets {
				_, _ = theirs.Write(greeting.Bytes())
			}
			_, _ = theirs.Write(said)
			_ = theirs.Close()
		}()
		st := s.strangers.admit(ours, netip.MustParseAddr("192.0.2.1"), 1)
		if proven := s.control(t.Context(), ours, st, func() {}); proven != greets {
			t.Fatalf("proven = %t with the secret given: %t", proven, greets)
		}
		if s.Current() != nil {
			t.Fatal("a session is left behind")
		}
	})
}
