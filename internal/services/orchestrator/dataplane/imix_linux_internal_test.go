//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

import (
	"bufio"
	"bytes"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// lengthField is tcpdump -e's link-layer length: the frame without its FCS,
// which a veth never carries.
var lengthField = regexp.MustCompile(`, length (\d+): `)

// captureFrameLengths counts the frames the reflector end receives on the
// reflector's port, by link-layer length, while fn runs. The test master
// sends with PACKET_QDISC_BYPASS, which no tap on its own end sees, so the
// capture sits where the frames arrive.
func captureFrameLengths(t *testing.T, fn func()) map[int]int {
	t.Helper()
	if _, err := exec.LookPath("tcpdump"); err != nil {
		t.Skip("needs tcpdump to count the frame sizes on the wire")
	}
	var out, errOut bytes.Buffer
	cmd := exec.Command("tcpdump", "-i", vethReflector, "-Q", "in", "-nn", "-e", "-l",
		"-B", "65536", "udp", "dst", "port", strconv.Itoa(reflectorPort))
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatalf("tcpdump: %v", err)
	}
	time.Sleep(time.Second) // tcpdump opens its socket after Start returns
	fn()
	time.Sleep(500 * time.Millisecond)
	_ = cmd.Process.Signal(syscall.SIGINT)
	_ = cmd.Wait()
	if dropped := regexp.MustCompile(`(\d+) packets dropped by kernel`).FindSubmatch(errOut.Bytes()); dropped == nil ||
		string(dropped[1]) != "0" {
		t.Fatalf("tcpdump did not see every frame:\n%s", errOut.String())
	}

	lengths := make(map[int]int)
	scanner := bufio.NewScanner(&out)
	for scanner.Scan() {
		if m := lengthField.FindStringSubmatch(scanner.Text()); m != nil {
			n, _ := strconv.Atoi(m[1])
			lengths[n]++
		}
	}
	return lengths
}

// IMIX is one stream of interleaved sizes on the wire, 7:4:1, not a test per
// size averaged afterwards (D-STEM-109).
func TestIMIXTrialPutsTheMixOnTheWire(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)

	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	cfg.InitialRatePct = 1 // one trial at 0.5 % of the line
	cfg.MaxIterations = 1
	cfg.TrialDuration = 2 * time.Second
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}
	master.SetFrameMix(modtypes.SimpleIMIX())

	var results []ThroughputResult
	lengths := captureFrameLengths(t, func() {
		var err error
		results, err = master.runThroughputTestInternal(0)
		if err != nil {
			t.Fatalf("IMIX trial: %v", err)
		}
	})
	r := results[0]
	t.Logf("frames on the wire by length: %v", lengths)
	t.Logf("IMIX trial: sent %d, received %d, mean %.2f bytes, %.2f Mb/s",
		r.FramesTested, r.FramesReceived, r.AvgFrameSize, r.MaxRateMbps)

	small, medium, large := lengths[60], lengths[566], lengths[1514]
	total := small + medium + large
	if total == 0 || total != sumCounts(lengths) {
		t.Fatalf("the capture holds other lengths than 60/566/1514: %v", lengths)
	}
	// Warmup frames precede the measured cycle, so allow two frames each.
	for _, c := range []struct {
		name   string
		count  int
		weight float64
	}{{"64", small, 7}, {"570", medium, 4}, {"1518", large, 1}} {
		if want := float64(total) * c.weight / 12; math.Abs(float64(c.count)-want) > 2 {
			t.Errorf("%s-byte frames: %d of %d, want %.1f (7:4:1)", c.name, c.count, total, want)
		}
	}
	if r.FrameSize != 0 || math.Abs(r.AvgFrameSize-4246.0/12) > 1e-9 {
		t.Errorf("IMIX row reports frame size %d, mean %.4f; want 0 and 353.8333", r.FrameSize, r.AvgFrameSize)
	}
	if r.FramesReceived == 0 || r.FramesReceived > r.FramesTested {
		t.Errorf("received %d of %d frames", r.FramesReceived, r.FramesTested)
	}
}

// Loss over an IMIX stream is what the reflector did not return, so a path
// shaped below the offered rate loses frames and the search settles under it;
// latency and jitter come from the same mixed stream.
func TestIMIXLossAndLatencyAreMeasured(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)
	shapeIngress(t, vethReflector, "50mbit", "20ms")

	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	cfg.InitialRatePct = 2 // 200 Mb/s of a 10 Gb/s line, four times the path
	cfg.ResolutionPct = 0.05
	cfg.MaxIterations = 8
	cfg.TrialDuration = time.Second
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}
	master.SetFrameMix(modtypes.SimpleIMIX())

	results, err := master.runThroughputTestInternal(0)
	if err != nil {
		t.Fatalf("IMIX throughput: %v", err)
	}
	r := results[0]
	t.Logf("IMIX throughput: %.2f Mb/s (%.0f fps) at %.3f%% offered, %d of %d frames back over %d trials",
		r.MaxRateMbps, r.MaxRatePps, r.OfferedRatePct, r.FramesReceived, r.FramesTested, r.Iterations)
	if r.FramesReceived >= r.FramesTested {
		t.Errorf("no frame was lost though the first trials offered four times the path")
	}
	if r.MaxRateMbps <= 0 || r.MaxRateMbps > 50 {
		t.Errorf("IMIX throughput %.2f Mb/s through a 50 Mb/s path", r.MaxRateMbps)
	}

	latency, err := master.RunLatencyTest([]float64{100})
	if err != nil {
		t.Fatalf("IMIX latency: %v", err)
	}
	got := latency[0].Latency
	t.Logf("IMIX latency at throughput: avg %.1f us, p99 %.1f us, jitter %.1f us over %d frames",
		got.AvgNs/1000, got.P99Ns/1000, got.MeanDeviationNs/1000, got.Count)
	if got.Count == 0 || got.AvgNs <= 0 {
		t.Error("no latency sample came back from the IMIX stream")
	}
	if latency[0].FrameSize != 0 || math.Abs(latency[0].AvgFrameSize-4246.0/12) > 1e-9 {
		t.Errorf("IMIX latency row reports frame size %d, mean %.4f; want 0 and 353.8333",
			latency[0].FrameSize, latency[0].AvgFrameSize)
	}
}

// A Y.1564 service can be an EMIX stream; its frames all carry the 70-byte
// extended payload.
func TestY1564EMIXServiceIsMeasured(t *testing.T) {
	requireRoot(t)
	master, _ := newReflectedLink(t, 1, false)
	cfg := PeerConfig(vethMaster, reflectorIP, reflectorPort)
	if err := master.Configure(&cfg); err != nil {
		t.Fatalf("configure test master: %v", err)
	}

	emix := []modtypes.FrameMixEntry{{Size: 128, Weight: 4}, {Size: 512, Weight: 2}, {Size: 1518, Weight: 1}}
	var res *Y1564PerfResult
	lengths := captureFrameLengths(t, func() {
		results, err := master.RunY1564PerfTest([]*Y1564Service{{
			ServiceID: 1, ServiceName: "emix", Emix: emix, Enabled: true,
			SLA: Y1564SLA{CIRMbps: 25, FDThresholdMs: 10, FDVThresholdMs: 5, FLRThresholdPct: 1},
		}}, 3)
		if err != nil {
			t.Fatalf("Y.1564 EMIX: %v", err)
		}
		res = results[0]
	})
	t.Logf("EMIX frames on the wire by length: %v", lengths)
	t.Logf("EMIX: tx %d, rx %d, FLR %.4f%%, FD %.3f ms, FDV %.3f ms",
		res.FramesTx, res.FramesRx, res.FLRPct, res.FDAvgMs, res.FDVMs)
	total := lengths[124] + lengths[508] + lengths[1514]
	if total == 0 || math.Abs(float64(lengths[1514])-float64(total)/7) > 2 {
		t.Errorf("the EMIX sizes on the wire are not 4:2:1: %v", lengths)
	}
	if res.FramesRx == 0 || !res.DelayMeasured {
		t.Error("no EMIX frame came back to be measured")
	}

	if _, err := master.RunY1564PerfTest([]*Y1564Service{{
		ServiceID: 1, Emix: modtypes.SimpleIMIX(), Enabled: true,
		SLA: Y1564SLA{CIRMbps: 25},
	}}, 1); err == nil {
		t.Error("an EMIX with 64-byte frames was not refused")
	}
}

// The API's mix reaches the dataplane entry for entry, and a mix the fixed C
// array cannot hold is refused in Go rather than as a bare -EINVAL.
func TestFrameMixCrossesIntoC(t *testing.T) {
	mix := modtypes.SimpleIMIX()
	cMix, err := cFrameMix(mix, modtypes.MinFrameMixSize)
	if err != nil {
		t.Fatalf("cFrameMix: %v", err)
	}
	if uint32(cMix.entry_count) != uint32(len(mix)) {
		t.Fatalf("entry_count = %d, want %d", cMix.entry_count, len(mix))
	}
	for i, entry := range mix {
		got := cMix.entries[i]
		if uint32(got.frame_size) != entry.Size || uint32(got.weight) != entry.Weight {
			t.Errorf("entry %d = %d:%d, want %d:%d", i, got.frame_size, got.weight, entry.Size, entry.Weight)
		}
	}

	tooMany := make([]modtypes.FrameMixEntry, modtypes.MaxFrameMixEntries+1)
	for i := range tooMany {
		tooMany[i] = modtypes.FrameMixEntry{Size: uint32(100 + i), Weight: 1}
	}
	if _, err = cFrameMix(tooMany, modtypes.MinFrameMixSize); err == nil {
		t.Error("a mix larger than the C array was accepted")
	}

	service, err := cY1564Service(&Y1564Service{Emix: []modtypes.FrameMixEntry{{Size: 128, Weight: 3}}})
	if err != nil {
		t.Fatalf("cY1564Service: %v", err)
	}
	if service.emix.entry_count != 1 || service.emix.entries[0].frame_size != 128 ||
		service.emix.entries[0].weight != 3 {
		t.Errorf("service EMIX = %+v, want one entry 128:3", service.emix)
	}
	if _, err = cY1564Service(&Y1564Service{Emix: modtypes.SimpleIMIX()}); err == nil {
		t.Error("an EMIX with 64-byte frames reached the dataplane")
	}
}

func sumCounts(m map[int]int) int {
	n := 0
	for _, c := range m {
		n += c
	}
	return n
}
