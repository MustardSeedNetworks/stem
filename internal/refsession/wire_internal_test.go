// SPDX-License-Identifier: BUSL-1.1

package refsession

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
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
	twoWay, encodeErr := json.Marshal(hello{Request: twoWayRequest()})
	if encodeErr != nil {
		f.Fatal(encodeErr)
	}
	f.Add(append([]byte{byte(msgHello), 0, byte(len(twoWay))}, twoWay...))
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
		limits := Limits{RateMbps: 1000, Duration: time.Minute, Streams: 1}
		if _, _, ok := limits.check(h.Request); ok &&
			(h.Request.RateMbps > limits.RateMbps || h.Request.Duration > limits.Duration ||
				h.Request.Streams > limits.Streams || h.Request.RateMbps <= 0 ||
				(h.Request.Test == TestTwoWay) != (h.Request.TwoWay != nil) ||
				(h.Request.TwoWay != nil && (h.Request.TwoWay.UpMbps > limits.RateMbps || h.Request.TwoWay.UpMbps <= 0)) ||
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

func twoWayRequest() Request {
	return Request{
		Test: TestTwoWay, Duration: time.Minute, RateMbps: 100,
		TwoWay: &TwoWay{UpMbps: 20, FrameSize: 1518, Seconds: 5},
	}
}

// The reflector's counts of the longest trial fit in a message.
func TestLongCountsFit(t *testing.T) {
	const most = 1<<64 - 1
	body, err := json.Marshal(TrialCounts{
		Number: 1<<32 - 1, Failure: TrialNothingArrived, Sent: most, NotSent: most, Uneven: most,
		Seconds: 1.0 / 3, Received: most, Duplicates: most, Foreign: most, Dropped: new(uint64(most)), Overlapped: true,
		Delay: &DelayGrowth{GrowthMs: -1.0 / 3e9, UncertainMs: 1.0 / 3e9},
	})
	if err != nil || len(body) > maxBodySize {
		t.Errorf("%d bytes (%v), the limit is %d", len(body), err, maxBodySize)
	}
}

// The test master takes no answer that it cannot read, and keeps no more than a trial has.
func TestAnswersNobodyWaitsForAreNotKept(t *testing.T) {
	c := Client{trials: make(chan trialAnswer, trialAnswers)}
	if c.takeTrialAnswer(msgCounted, []byte(`{"sent":-1,"dropped":0,"delay":null}`)) {
		t.Error("counts below zero were taken")
	}
	for range trialAnswers {
		if !c.takeTrialAnswer(msgListening, []byte(`{"number":1}`)) {
			t.Fatal("an answer was not taken")
		}
	}
	if c.takeTrialAnswer(msgCounted, []byte(`{"number":1,"dropped":0,"delay":null}`)) {
		t.Error("one answer more than a trial has was taken")
	}
}

// A reflector that cannot say what it dropped itself says so. One that says nothing about it
// is not believed: its loss would pass for the network's.
func TestOwnDropsAreKnownOrSaidNotToBe(t *testing.T) {
	for body, want := range map[string]*uint64{
		`{"number":1,"dropped":3}`:    new(uint64(3)),
		`{"number":1,"dropped":0}`:    new(uint64(0)),
		`{"number":1,"dropped":null}`: nil,
	} {
		got, err := readTrialAnswer(msgCounted, []byte(strings.TrimSuffix(body, "}")+`,"delay":null}`))
		if err != nil || got.counts.Number != 1 || !reflect.DeepEqual(got.counts.Dropped, want) {
			t.Errorf("%s: %+v, %v", body, got.counts, err)
		}
	}
	for _, body := range []string{`{"number":1}`, `{"number":1,"dropped":-1}`, `{"number":1,"dropped":"3"}`, `{"dropped":0}`, `{"dropped":0,"delay":"1"}`} {
		if got, err := readTrialAnswer(msgCounted, []byte(body)); err == nil {
			t.Errorf("%s was taken as %+v", body, got.counts)
		}
	}
	for body, want := range map[string]*DelayGrowth{
		`{"dropped":0,"delay":{"growthMs":-0.5,"uncertainMs":2}}`: {GrowthMs: -0.5, UncertainMs: 2},
		`{"dropped":0,"delay":null}`:                              nil,
		`{"dropped":0,"delay":{}}`:                                nil,
		`{"dropped":0,"delay":{"growthMs":0}}`:                    nil,
		`{"dropped":0,"delay":{"uncertainMs":0}}`:                 nil,
		`{"dropped":0,"delay":{"growthMs":null,"uncertainMs":0}}`: nil,
		`{"dropped":0,"delay":{"growthMs":0,"uncertainMs":-1}}`:   nil,
	} {
		got, err := readTrialAnswer(msgCounted, []byte(body))
		if err != nil || !reflect.DeepEqual(got.counts.Delay, want) {
			t.Errorf("%s: %+v, %v", body, got.counts, err)
		}
	}
	unknown, err := json.Marshal(TrialCounts{Number: 1})
	if err != nil || !strings.Contains(string(unknown), `"dropped":null,"delay":null`) {
		t.Errorf("not known is sent as %s, %v", unknown, err)
	}
}

// Counts that lie ready when the session ends are of a trial that may have been cut short.
func TestTheEndOfTheSessionOutweighsAnAnswer(t *testing.T) {
	for range 50 { // A select takes either of two that are ready.
		c := Client{trials: make(chan trialAnswer, trialAnswers), done: make(chan struct{}), why: ReasonRevoked}
		close(c.done)
		c.trials <- trialAnswer{counts: TrialCounts{Number: 1}}
		if got, err := c.TrialCounts(t.Context(), 1); err == nil {
			t.Fatalf("a session that was revoked has the counts %+v", got)
		}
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
	f.Add(true, message(msgTrial, `{"number":1,"upMbps":1,"downMbps":1}`))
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

// Only the computer whose sign of life is overdue has left its session. Others share a reflector.
func TestASessionIsLeftOnlyByItsOwnSilentTestMaster(t *testing.T) {
	master, other := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	for name, tc := range map[string]struct {
		twoWay bool
		silent time.Duration
		asks   netip.Addr
		left   bool
	}{
		"it asks again":                {true, 3 * time.Second, master, true},
		"another asks":                 {true, 3 * time.Second, other, false},
		"it is still there":            {true, 0, master, false},
		"another test, not so often":   {false, 3 * time.Second, master, false},
		"another test, longer silence": {false, 5 * time.Second, master, true},
	} {
		s := &Session{Peer: master}
		if tc.twoWay {
			s.Request.TwoWay = &TwoWay{}
		}
		s.master.at.Store(new(time.Now().Add(-tc.silent)))
		if got := s.leftBy(tc.asks); got != tc.left {
			t.Errorf("%s: left %v, want %v", name, got, tc.left)
		}
	}
}
