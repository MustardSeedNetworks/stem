// SPDX-License-Identifier: BUSL-1.1

// Package tcptest measures TCP throughput between a test master and its paired
// reflector the way RFC 6349 describes: over the operating system's own TCP at
// both ends, one direction at a time.
//
// Every connection is a test stream of a paired session (ADR-0017). After its
// token the test master sends one header, which says what the connection is for:
//
//   - echo: the reflector returns each byte, for the baseline round trip;
//   - up: the test master sends and closes its side, and the reflector answers
//     with what it received;
//   - down: the reflector sends for the time asked, then what it knows of the
//     sending, and closes.
//
// The data goes in the clear, because encryption would make the computers' speed
// the result, so whoever carries it could change it. The reflector's figures are
// therefore signed with the session's key, together with the header they answer,
// and say how many bytes there were.
package tcptest

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

type mode byte

const (
	modeEcho mode = 'e'
	modeUp   mode = 'u'
	modeDown mode = 'd'

	nonceSize  = 16
	headerSize = 9 + nonceSize
	// maxReport bounds what either side reads as the other's figures.
	maxReport   = 4 << 10
	macSize     = 2 * sha256.Size // hexadecimal digits
	lengthSize  = 4               // digits
	trailerSize = maxReport + macSize + lengthSize

	writeSize = 64 << 10
	readSize  = 256 << 10
	// settleFor is how long after its time a connection may take to deliver what
	// it still holds.
	settleFor = 15 * time.Second
	// sampleEvery is RFC 6349 section 4.3's: the round trip under load is the mean
	// of one sample a second.
	sampleEvery = time.Second
)

var (
	errProtocol = errors.New("the other end did not follow the TCP test's protocol")
	errAltered  = errors.New("something on the path changed what the test sent")
)

// header is what a test stream is for.
type header struct {
	mode    mode
	seconds uint32
	window  uint32 // bytes; 0 leaves it to the operating system
	// nonce is the test master's, so that the figures of one connection cannot
	// stand for another's.
	nonce [nonceSize]byte
}

func newHeader(m mode, seconds, window uint32) (header, error) {
	h := header{mode: m, seconds: seconds, window: window}
	_, err := rand.Read(h.nonce[:])
	return h, err
}

func (h header) bytes() []byte {
	b := make([]byte, headerSize)
	b[0] = byte(h.mode)
	binary.BigEndian.PutUint32(b[1:], h.seconds)
	binary.BigEndian.PutUint32(b[5:], h.window)
	copy(b[headerSize-nonceSize:], h.nonce[:])
	return b
}

func (h header) write(w io.Writer) error {
	_, err := w.Write(h.bytes())
	return err
}

// sign is what proves that the session's reflector gave these figures in answer to
// this header.
func (h header) sign(key refsession.FrameKey, figures []byte) []byte {
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write([]byte("stem TCP test report"))
	_, _ = mac.Write(h.bytes())
	_, _ = mac.Write(figures)
	return hex.AppendEncode(nil, mac.Sum(nil))
}

func readHeader(r io.Reader) (header, error) {
	var b [headerSize]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return header{}, err
	}
	h := header{
		mode: mode(b[0]), seconds: binary.BigEndian.Uint32(b[1:]), window: binary.BigEndian.Uint32(b[5:]),
		nonce: [nonceSize]byte(b[headerSize-nonceSize:]),
	}
	if h.mode != modeEcho && h.mode != modeUp && h.mode != modeDown {
		return header{}, errProtocol
	}
	return h, nil
}

// received is what the receiving end of a connection measured.
type received struct {
	Bytes uint64 `json:"bytes"`
	// First is how many of them came with the first read. How long those took is not
	// known, so the time starts after them.
	First uint64 `json:"first"`
	// Began is when that read was, after a moment that all the connections of a
	// direction share. Took is from then to the last byte.
	Began  time.Duration `json:"began"`
	Took   time.Duration `json:"took"`
	Window uint32        `json:"window"`
	// Broken means the connection failed before the sender had finished.
	Broken bool `json:"broken,omitempty"`

	// last is the reads that a report at the end may have come with, and the one
	// before them.
	last []read
}

// read is when a connection had brought so many bytes in all.
type read struct {
	bytes uint64
	after time.Duration // since the first read
}

// without takes the last n bytes out, a report that was not data.
func (r *received) without(n uint64) {
	r.Bytes -= min(n, r.Bytes)
	r.First = min(r.First, r.Bytes)
	for _, at := range r.last {
		if at.bytes >= r.Bytes {
			r.Took = at.after
			return
		}
	}
}

// sent is what the sending end's TCP knows of a connection.
type sent struct {
	Written uint64 `json:"written"` // to the connection, each byte once
	// Measured is false where the operating system does not say.
	Measured      bool   `json:"measured"`
	Bytes         uint64 `json:"bytes"` // with retransmissions
	Retransmitted uint64 `json:"retransmitted"`
	// RTTTotal is the sum of Samples round trips, one a second.
	RTTTotal time.Duration `json:"rttTotal"`
	Samples  int           `json:"samples"`
	MSS      uint32        `json:"mss"`
	PathMTU  uint32        `json:"pathMtu"`
	Window   uint32        `json:"window"` // the send buffer
	// Buffer is how much the system lets TCP hold of what it sends, and Capped is that
	// it will not make that more, however much the connection could use.
	Buffer uint32 `json:"buffer"`
	Capped bool   `json:"capped"`
	// PeerWindow is the receive window that the other end gave, on average over the time
	// that it held TCP back.
	PeerWindow uint32 `json:"peerWindow"`
	// Busy is how long data was on its way. WindowLimited and BufferLimited are
	// the parts of it in which the receive window or the send buffer held TCP back.
	Busy          time.Duration `json:"busy"`
	WindowLimited time.Duration `json:"windowLimited"`
	BufferLimited time.Duration `json:"bufferLimited"`
	Took          time.Duration `json:"took"`
}

// writeReport sends the figures that answer h, so that a reader of the whole stream
// finds them at its end: the JSON, its signature and its length.
func writeReport(w io.Writer, key refsession.FrameKey, h header, figures any) error {
	body, err := json.Marshal(figures)
	if err != nil {
		return err
	}
	if len(body) > maxReport {
		return errProtocol
	}
	signature := h.sign(key, body)
	_, err = w.Write(fmt.Appendf(append(body, signature...), "%0*d", lengthSize, len(body)))
	return err
}

// parseReport reads the figures at the end of tail that answer h, and returns how
// many bytes they took.
func parseReport(tail []byte, key refsession.FrameKey, h header, figures any) (int, error) {
	const fixed = macSize + lengthSize
	if len(tail) < fixed {
		return 0, errProtocol
	}
	size, err := strconv.ParseUint(string(tail[len(tail)-lengthSize:]), 10, 16) // which takes no sign
	if err != nil || size > maxReport || int(size) > len(tail)-fixed {
		return 0, errProtocol
	}
	body, signature := tail[len(tail)-fixed-int(size):len(tail)-fixed], tail[len(tail)-fixed:len(tail)-lengthSize]
	if !hmac.Equal(signature, h.sign(key, body)) {
		return 0, errAltered
	}
	if err = json.Unmarshal(body, figures); err != nil {
		return 0, fmt.Errorf("%w: %w", errProtocol, err)
	}
	return int(size) + fixed, nil
}

// send writes to conn for d and says what TCP made of it. pace, when set, waits
// until that many more bytes may go out.
func send(conn net.Conn, socket *net.TCPConn, d time.Duration, pace func(uint64) error) (sent, error) {
	pattern := make([]byte, writeSize)
	for i := range pattern {
		pattern[i] = byte(i)
	}
	started := time.Now()
	written := uint64(0)
	watching := newWatch(socket)
	for time.Since(started) < d {
		if pace != nil {
			if err := pace(writeSize); err != nil {
				watching.stop(started)
				return sent{}, err
			}
		}
		if _, err := conn.Write(pattern); err != nil {
			watching.stop(started)
			return sent{}, err
		}
		written += writeSize
	}
	waitDelivered(socket)
	figures := watching.stop(started)
	figures.Written = written
	return figures, nil
}

// receive reads conn to its end, and times it from origin. It keeps the last bytes,
// where a report may be. hold, when set, runs after each read.
func receive(conn io.Reader, origin time.Time, hold func() error) (received, []byte, error) {
	var (
		buffer = make([]byte, readSize)
		tail   []byte
		got    received
		first  time.Time
	)
	for {
		n, err := conn.Read(buffer)
		if n > 0 {
			now := time.Now()
			if first.IsZero() {
				first = now
				got.First, got.Began = uint64(n), now.Sub(origin)
			}
			got.Bytes += uint64(n)
			got.Took = now.Sub(first)
			got.last = append(got.last, read{got.Bytes, got.Took})
			for len(got.last) > 1 && got.last[1].bytes+trailerSize < got.Bytes {
				got.last = got.last[1:]
			}
			tail = append(tail, buffer[max(0, n-trailerSize):n]...)
			tail = tail[max(0, len(tail)-trailerSize):]
		}
		if errors.Is(err, io.EOF) {
			return got, tail, nil
		}
		if err == nil && hold != nil {
			err = hold()
		}
		if err != nil {
			return got, tail, err
		}
	}
}
