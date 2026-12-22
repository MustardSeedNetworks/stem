// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"bytes"
	"encoding/json"
	"testing"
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
				h.Request.Streams > limits.Streams || h.Request.RateMbps <= 0) {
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
