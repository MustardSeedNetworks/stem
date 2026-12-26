// SPDX-License-Identifier: BUSL-1.1

// Package refsession is the control connection between a test master and the
// reflector it is paired with (ADR-0017). The reflector serves one session at a
// time, enforces every limit itself, and ends the session when the test master
// goes quiet, the agreed time is over, or the pairing is revoked.
package refsession

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// A message is one type byte, a two-byte length and a JSON body. The type set is
// closed and the length bounded, so a peer that has not authenticated can make
// the other side read little and allocate less.
type messageType byte

const (
	msgHello     messageType = iota + 1 // test master: the secret and what it asks for
	msgWelcome                          // reflector: the session it granted
	msgRefused                          // reflector: why there is none
	msgAlive                            // both ways, to keep the session open
	msgToken                            // test master asks for, and reflector gives, a stream token
	msgGoodbye                          // either side ends the session
	msgCheck                            // test master: the secret, and whether the reflector is ready
	msgChecked                          // reflector: how it is
	msgTrial                            // test master: the next trial of a two-way test
	msgListening                        // reflector: that trial's frames can come
	msgCounted                          // reflector: what it sent and received in it

	headerSize  = 3
	maxBodySize = 1024
)

var errProtocol = errors.New("the other side does not speak this version of the Stem session protocol")

func (t messageType) valid() bool { return t >= msgHello && t <= msgCounted }

func writeMessage(w io.Writer, t messageType, body any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode a session message: %w", err)
	}
	size := len(encoded)
	if size > maxBodySize {
		return errors.New("a session message is too long")
	}
	frame := append([]byte{byte(t), 0, 0}, encoded...)
	binary.BigEndian.PutUint16(frame[1:headerSize], uint16(size))
	if _, err = w.Write(frame); err != nil {
		return fmt.Errorf("send a session message: %w", err)
	}
	return nil
}

// readMessage reads one message. Its errors never quote the body, which can hold
// the secret.
func readMessage(r io.Reader) (messageType, []byte, error) {
	var header [headerSize]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, fmt.Errorf("read a session message: %w", err)
	}
	t, size := messageType(header[0]), binary.BigEndian.Uint16(header[1:])
	if !t.valid() || size > maxBodySize {
		return 0, nil, errProtocol
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, fmt.Errorf("read a session message: %w", err)
	}
	return t, body, nil
}

func decodeBody(body []byte, into any) error {
	if json.Unmarshal(body, into) != nil {
		return errProtocol
	}
	return nil
}

// Request is what a test master asks of a session.
type Request struct {
	// Test is the kind of test the session is for.
	Test Test `json:"test"`
	// Duration is how long the session may last.
	Duration time.Duration `json:"duration"`
	// RateMbps is the most the reflector may be asked to send.
	RateMbps float64 `json:"rateMbps"`
	// Streams is how many TCP connections a TCP test uses; 0 for any other.
	Streams int `json:"streams,omitempty"`
	// MAC is where a broadcast test sends from, and the only address its frames
	// are answered to: one interface's. Empty for any other test.
	MAC net.HardwareAddr `json:"mac,omitempty"`
	// TwoWay is the rest of what a two-way test asks for; nil for any other.
	TwoWay *TwoWay `json:"twoWay,omitempty"`
}

const macSize = 6

// Test is a kind of test that needs a session.
type Test string

// The tests a session can be for.
const (
	TestTCP       Test = "tcp"
	TestBroadcast Test = "broadcast"
	TestTwoWay    Test = "twoWay"
)

type hello struct {
	Secret  []byte  `json:"secret"`
	Request Request `json:"request"`
}

// check asks how the reflector is. It starts no session.
type check struct {
	Secret []byte `json:"secret"`
}

// State is how a reflector is, for its test master. A reflector of another version may
// leave a field out or say more, so a new field's zero value has to mean "not known".
type State struct {
	// Running is whether it would answer a test now.
	Running bool `json:"running"`
	// LinkMbps is how fast its link is, or 0 when it does not know.
	LinkMbps float64 `json:"linkMbps"`
	// MaxMbps is the operator's limit for this pairing.
	MaxMbps float64 `json:"maxMbps"`

	// How it is reached and set. Each is empty from a reflector that does not say.

	// Address is the one of its own that the question came to. It is not the address that
	// the test master asked when a router between them translates addresses.
	Address string `json:"address,omitempty"`
	// Profile and Filter are its profile and its signature filter.
	Profile string `json:"profile,omitempty"`
	Filter  string `json:"filter,omitempty"`
	// Port is the only UDP port it answers on, or 0 when it answers on every one.
	Port uint16 `json:"port,omitempty"`
	// OUI is the vendor prefix it answers, or "" when it answers every one.
	OUI string `json:"oui,omitempty"`

	// KeepsTags and KeepsDSCP say that it returns a frame with the VLAN tag and the DSCP
	// value that it came with. False is also a reflector that does not say.
	KeepsTags bool `json:"keepsTags,omitempty"`
	KeepsDSCP bool `json:"keepsDscp,omitempty"`

	// SendsToo is whether it can send a stream of its own, for a two-way test.
	SendsToo bool `json:"sendsToo,omitempty"`
}

type welcome struct {
	SessionID uint32    `json:"sessionId"`
	Key       []byte    `json:"key"`
	Ends      time.Time `json:"ends"`
}

// FrameKey marks the frames of one session's broadcast or two-way test (stem_broadcast.h):
// only its test master can make one that the reflector answers or counts, and only its
// reflector one that the test master counts. It is never logged.
type FrameKey [16]byte

// String hides the key.
func (FrameKey) String() string { return "[frame key]" }

// GoString hides the key.
func (FrameKey) GoString() string { return "[frame key]" }

// MarshalText hides the key.
func (FrameKey) MarshalText() ([]byte, error) { return []byte("[frame key]"), nil }

type refusal struct {
	Reason Reason `json:"reason"`
	// Limit is the reflector's limit, for a request above it.
	Limit float64 `json:"limit,omitempty"`
}

// Reason is why a reflector granted no session, or ended one.
type Reason string

// The reasons, a closed set.
const (
	ReasonCredentials Reason = "credentials"  // the secret is not this pairing's
	ReasonBusy        Reason = "busy"         // another test master has the session
	ReasonEnding      Reason = "ending"       // the last session is over, but not yet cleared away
	ReasonRate        Reason = "rate"         // above the operator's rate limit
	ReasonRateLow     Reason = "rate_low"     // below what a session can be paced at
	ReasonLink        Reason = "link"         // above what the reflector's own link carries
	ReasonLinkShared  Reason = "link_shared"  // above what its half duplex link carries both ways together
	ReasonLinkUnknown Reason = "link_unknown" // the reflector does not know how fast its link is
	ReasonDuration    Reason = "duration"     // above the operator's time limit
	ReasonStreams     Reason = "streams"      // above the stream limit
	ReasonIdle        Reason = "idle"         // the reflector is not running, so nothing would answer
	ReasonExceeded    Reason = "exceeded"     // more was sent than the session agreed
	ReasonRequest     Reason = "request"      // not a request this reflector knows
	ReasonFinished    Reason = "finished"     // the test master ended it
	ReasonExpired     Reason = "expired"      // its time was over
	ReasonQuiet       Reason = "quiet"        // nothing was heard from the test master
	ReasonRevoked     Reason = "revoked"      // the pairing was replaced or turned off
	ReasonDisconnect  Reason = "disconnected" // the connection was lost
)
