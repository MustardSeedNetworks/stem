// SPDX-License-Identifier: BUSL-1.1

package tcptest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/credstore"

	"github.com/MustardSeedNetworks/stem/internal/pairing"
	"github.com/MustardSeedNetworks/stem/internal/refsession"
)

type logless struct{}

func (logless) SessionStarted(*refsession.Session)                  {}
func (logless) SessionEnded(*refsession.Session, refsession.Reason) {}
func (logless) StillEnding(*refsession.Session, string)             {}
func (logless) Forbidden(netip.Addr)                                {}

// session is a paired session over loopback, served by Serve.
func session(t *testing.T, streams int, rateMbps float64) *refsession.Client {
	t.Helper()
	return sessionThrough(t, streams, rateMbps, directly)
}

// sessionThrough is session with the test master sent to where via says.
func sessionThrough(t *testing.T, streams int, rateMbps float64, via func(address string) string) *refsession.Client {
	t.Helper()
	return sessionSeen(t, logless{}, streams, rateMbps, via)
}

// counted hears how many bytes the reflector counted as sent in a session.
type counted struct {
	logless

	sent chan uint64
}

func (c counted) SessionEnded(s *refsession.Session, _ refsession.Reason) { c.sent <- s.Sent.Load() }

// sessionSeen is sessionThrough with an observer.
func sessionSeen(
	t *testing.T, seen refsession.Observer, streams int, rateMbps float64, via func(address string) string,
) *refsession.Client {
	t.Helper()
	trust, err := credstore.ProcessTrust()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host := refsession.NewHost(refsession.HostConfig{
		Limits:   refsession.Limits{RateMbps: 1e6, Duration: time.Hour, Streams: 129},
		Observer: seen, Stream: Serve,
		Store:  pairing.NewStore(dir, trust),
		Listen: func(context.Context) (net.Listener, error) { return ln, nil },
		Failed: func(err error) { t.Errorf("the session port stopped: %v", err) },
	})
	t.Cleanup(host.Close)
	code, err := host.Pair(t.Context(), via(ln.Addr().String()), 0)
	if err != nil {
		t.Fatal(err)
	}
	client, err := refsession.Open(t.Context(), code, refsession.Request{
		Test: refsession.TestTCP, Duration: time.Minute, RateMbps: rateMbps, Streams: StreamsNeeded(streams),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestARunMeasuresBothDirections(t *testing.T) {
	const streams, rate = 3, 80
	result, err := Run(t.Context(), session(t, streams, rate), Config{
		BottleneckMbps: rate, Streams: streams, Seconds: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.BaselineRTTMs <= 0 {
		t.Errorf("baseline = %g ms", result.BaselineRTTMs)
	}
	// The reflector holds to the session's rate, so it is not a flood.
	near(t, "goodput from the reflector", result.Downstream.GoodputMbps, rate, rate*0.4)
	for name, d := range map[string]Direction{"up": result.Upstream, "down": result.Downstream} {
		if d.GoodputMbps <= 0 || len(d.PerStream) != streams {
			t.Errorf("%s: %+v", name, d)
		}
		if d.SenderMeasured != (runtime.GOOS == "linux") {
			t.Errorf("%s: sender measured = %t on %s", name, d.SenderMeasured, runtime.GOOS)
		}
		if d.SenderMeasured && (d.EfficiencyPct <= 0 || d.MSS == 0 || d.PathMTU == 0 || d.BusyPct <= 0) {
			t.Errorf("%s: %+v, want TCP's own figures", name, d)
		}
	}
}

// after is what the reflector had counted when the session of client ended.
func (c counted) after(t *testing.T, client *refsession.Client) uint64 {
	t.Helper()
	_ = client.Close()
	select {
	case sent := <-c.sent:
		return sent
	case <-time.After(settleFor):
		t.Fatal("the session did not end")
		return 0
	}
}

func directly(address string) string { return address }

// The session is held to its rate by what the reflector counts, so that has to be all of it.
func TestTheReflectorCountsWhatItSends(t *testing.T) {
	const streams, rate = 2, 80
	seen := counted{sent: make(chan uint64, 1)}
	client := sessionSeen(t, seen, streams, rate, directly)
	moved, err := together(t.Context(), client, Config{Streams: streams, Seconds: 1}, modeDown, download)
	if err != nil {
		t.Fatal(err)
	}
	arrived := uint64(0)
	for _, transfer := range moved {
		arrived += transfer.received.Bytes
	}
	if got := seen.after(t, client); got != arrived || arrived == 0 {
		t.Errorf("the reflector counted %d bytes, and %d arrived", got, arrived)
	}
}

// A piece that waits for its time has not been sent.
func TestAPieceThatIsNotDueIsNotCounted(t *testing.T) {
	const rate = 0.01 // The first piece is due after most of a minute.
	seen := counted{sent: make(chan uint64, 1)}
	client := sessionSeen(t, seen, 1, rate, directly)
	conn, err := open(t.Context(), client, modeDown, Config{Seconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err = conn.begin(settleFor); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := seen.after(t, client); got != 0 {
		t.Errorf("%d bytes were counted before they were sent", got)
	}
}

func TestAWindowTheSystemDoesNotAllowIsNotUsedQuietly(t *testing.T) {
	_, err := Run(t.Context(), session(t, 1, 100), Config{
		BottleneckMbps: 100, Streams: 1, Seconds: 1, Window: 1 << 30,
	})
	if runtime.GOOS != "linux" {
		if err == nil || !strings.Contains(err.Error(), "TCP window") {
			t.Errorf("err = %v, want it to say the window cannot be set", err)
		}
		return
	}
	limited, ok := errors.AsType[*WindowError](err)
	if !ok || limited.Wanted != 1<<30 || limited.Allowed == 0 {
		t.Errorf("err = %v, want the window that is allowed", err)
	}
}

func TestARunStopsWhenItIsCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := Run(ctx, session(t, 2, 100), Config{BottleneckMbps: 100, Streams: 2, Seconds: 60})
	if err == nil || time.Since(started) > 5*time.Second {
		t.Errorf("err = %v after %s", err, time.Since(started))
	}
}

// changes is what somebody on the path does to the data of the test streams, which is in
// the clear, on its way to the reflector and back.
type changes struct{ up, down func([]byte) []byte }

// middle passes connections on to address, with changes.
func middle(t *testing.T, change changes) func(address string) string {
	t.Helper()
	return func(address string) string {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				master, acceptErr := ln.Accept()
				if acceptErr != nil {
					return
				}
				go pass(t, master, address, change)
			}
		}()
		return ln.Addr().String()
	}
}

func pass(t *testing.T, master net.Conn, address string, change changes) {
	reflector, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		_ = master.Close()
		return
	}
	first := make([]byte, 1)
	if _, err = io.ReadFull(master, first); err != nil {
		return
	}
	_, _ = reflector.Write(first)
	go func() {
		carry(reflector, master, first[0] == 'S', change.up)
	}()
	carry(master, reflector, first[0] == 'S', change.down)
}

func carry(to, from net.Conn, stream bool, change func([]byte) []byte) {
	buffer := make([]byte, readSize)
	for {
		n, readErr := from.Read(buffer)
		sent := buffer[:n]
		if stream && change != nil {
			sent = change(sent)
		}
		if _, err := to.Write(sent); err != nil || readErr != nil {
			_ = to.(*net.TCPConn).CloseWrite()
			return
		}
	}
}

// Whoever carries the test can read it and change it, but not without being noticed:
// the result would be about them.
func TestFiguresChangedOnTheWayAreNoticed(t *testing.T) {
	config := Config{BottleneckMbps: 40, Streams: 1, Seconds: 1}
	if _, err := Run(t.Context(), sessionThrough(t, 1, 40, middle(t, changes{})), config); err != nil {
		t.Fatalf("a path that changes nothing: %v", err)
	}
	pattern := []byte{'\x10', '\x11', '\x12', '\x13'}
	more := func(b []byte) []byte {
		return bytes.Replace(b, pattern, append(bytes.Clone(pattern), pattern...), 1)
	}
	for name, change := range map[string]changes{
		"better figures": {down: func(b []byte) []byte {
			return bytes.ReplaceAll(b, []byte(`"took":`), []byte(`"took":1`))
		}},
		"more data to the test master": {down: more},
		"more data to the reflector":   {up: more},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Run(t.Context(), sessionThrough(t, 1, 40, middle(t, change)), config)
			if !errors.Is(err, errAltered) {
				t.Errorf("err = %v, want the change noticed", err)
			}
		})
	}
}

// The figures of one connection do not stand for another's, or for another session's.
func TestAReportAnswersOneHeader(t *testing.T) {
	key := refsession.FrameKey{1}
	asked, err := newHeader(modeUp, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := newHeader(modeUp, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err = writeReport(&report, key, asked, received{Bytes: 7}); err != nil {
		t.Fatal(err)
	}
	var got received
	if _, err = parseReport(report.Bytes(), key, asked, &got); err != nil || got.Bytes != 7 {
		t.Errorf("%+v, %v; want the 7 bytes", got, err)
	}
	if _, err = parseReport(report.Bytes(), key, other, &got); !errors.Is(err, errAltered) {
		t.Errorf("for another connection: %v", err)
	}
	if _, err = parseReport(report.Bytes(), refsession.FrameKey{2}, asked, &got); !errors.Is(err, errAltered) {
		t.Errorf("with another key: %v", err)
	}
}

func FuzzReadHeader(f *testing.F) {
	f.Add([]byte("u\x00\x00\x00\x0a\x00\x01\x00\x00sixteen bytes..."))
	f.Fuzz(func(t *testing.T, sent []byte) {
		h, err := readHeader(bytes.NewReader(sent))
		if err != nil {
			return
		}
		var again bytes.Buffer
		if err = h.write(&again); err != nil || !bytes.Equal(again.Bytes(), sent[:headerSize]) {
			t.Errorf("%x read as %+v", sent[:headerSize], h)
		}
	})
}

func FuzzParseReport(f *testing.F) {
	var whole bytes.Buffer
	h := header{mode: modeUp}
	_ = writeReport(&whole, refsession.FrameKey{1}, h, received{Bytes: 7})
	f.Add(whole.Bytes())
	f.Fuzz(func(t *testing.T, tail []byte) {
		var r received
		used, err := parseReport(tail, refsession.FrameKey{1}, h, &r)
		if err == nil && !bytes.HasSuffix(tail, whole.Bytes()) {
			t.Errorf("took %d of %d bytes that the reflector did not sign", used, len(tail))
		}
	})
}
