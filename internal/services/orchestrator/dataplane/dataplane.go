//go:build cgo && linux

// Package dataplane provides CGO bindings to the C test master dataplane.
//
// This package wraps the high-performance C library for test execution,
// handling packet generation, timing, and result collection.
package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../../build -lreflector -lpthread -lm
#cgo linux LDFLAGS: -lbpf

#include <net/if.h>
#include <stdlib.h>
#include <stdint.h>
#include <stdbool.h>
#include <string.h>
#include "rfc2544_internal.h"

typedef struct {
    rfc2544_ctx_t *ctx;
    int status;
} stem_rfc2544_init_result_t;
static stem_rfc2544_init_result_t stem_rfc2544_initialize(const char *interface) {
    stem_rfc2544_init_result_t result = {0};
    result.status = rfc2544_init(&result.ctx, interface);
    return result;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

const (
	interfaceNameMax = 63

	// tagTypeShift is where a tag on the wire says that it is one, in the C code's form.
	tagTypeShift = 16
)

// ErrNotSupported is defined for interface parity across build targets.
// in the CGO build since the dataplane is available.
var ErrNotSupported = errors.New("CGO dataplane not available on this platform")

// Context wraps the C rfc2544_ctx_t.
type Context struct {
	ctx       *C.rfc2544_ctx_t
	mu        sync.Mutex
	ctxMu     sync.RWMutex
	stats     Stats
	config    Config
	frameSize uint32
	frameMix  []modtypes.FrameMixEntry
	// initialUserNS is read once: a process never changes user namespace.
	initialUserNS bool
	// releaseTags lets the card take VLAN tags out again, nil when it was not stopped;
	// cardStripsTags is why it could not be, empty when it could.
	releaseTags    func()
	cardStripsTags packetpath.Reason
	// card is the port's, nil when nobody asks for restarts of its link.
	card modtypes.PortCard
	port string
	// endWait ends the wait for the card's link, nil while there is none.
	endWait atomic.Pointer[context.CancelCauseFunc]
	// source is the UDP port the test sends from, nil before it has a peer.
	source *sourcePort
}

// NewContext creates a new RFC2544 test context.
func NewContext(iface string) (*Context, error) {
	cIface := C.CString(iface)
	defer C.free(unsafe.Pointer(cIface))

	result := C.stem_rfc2544_initialize(cIface)
	if result.status < 0 {
		return nil, fmt.Errorf("init failed: %d", result.status)
	}

	return &Context{ctx: result.ctx, initialUserNS: packetpath.InitialUserNamespace()}, nil
}

// Configure applies test configuration.
func (c *Context) Configure(cfg *Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ccfg := C.rfc2544_config_alloc_default()
	if ccfg == nil {
		return errors.New("allocate RFC 2544 configuration")
	}
	defer C.rfc2544_config_free(ccfg)

	// Copy interface name
	cIface := C.CString(cfg.Interface)
	defer C.free(unsafe.Pointer(cIface))
	C.strncpy(&ccfg._interface[0], cIface, interfaceNameMax)

	ccfg.line_rate = C.uint64_t(cfg.LineRate)
	ccfg.auto_detect_nic = C.bool(cfg.AutoDetect)
	ccfg.test_type = C.test_type_t(cfg.TestType)
	ccfg.frame_size = C.uint32_t(cfg.FrameSize)
	ccfg.include_jumbo = C.bool(cfg.IncludeJumbo)
	ccfg.trial_duration_sec = C.uint32_t(cfg.TrialDuration.Seconds())
	ccfg.warmup_sec = C.uint32_t(cfg.WarmupPeriod.Seconds())
	ccfg.initial_rate_pct = C.double(cfg.InitialRatePct)
	ccfg.resolution_pct = C.double(cfg.ResolutionPct)
	ccfg.max_iterations = C.uint32_t(cfg.MaxIterations)
	ccfg.acceptable_loss = C.double(cfg.AcceptableLoss)
	ccfg.measure_latency = C.bool(cfg.MeasureLatency)
	ccfg.use_pacing = C.bool(cfg.UsePacing)
	if cfg.Y1564StepDuration > 0 {
		ccfg.y1564.step_duration_sec = C.uint32_t(cfg.Y1564StepDuration.Seconds())
	}

	if cfg.LossStepPct > 0 {
		ccfg.loss_step_pct = C.double(cfg.LossStepPct)
	}

	ccfg.force_packet = C.bool(cfg.PacketSocket || c.cardStripsTags != "")
	c.card, c.port = cfg.VLAN.Card, cfg.Interface
	c.useKeptProgram()
	if err := c.configureC(ccfg); err != nil {
		return err
	}
	if ret := C.rfc2544_set_vlan(c.ctx, C.uint16_t(cfg.VLAN.ID), C.uint8_t(cfg.VLAN.Priority)); ret < 0 {
		return fmt.Errorf("configure VLAN %d with priority %d failed: %d", cfg.VLAN.ID, cfg.VLAN.Priority, ret)
	}
	if ret := C.rfc2544_set_dscp(c.ctx, cDSCP(cfg.DSCP)); ret < 0 {
		return fmt.Errorf("configure DSCP %d failed: %d", cfg.DSCP.Value, ret)
	}
	C.rfc2544_clear_service_ways(c.ctx)
	if err := c.setPeers(cfg); err != nil {
		return err
	}
	if err := c.openPath(cfg, ccfg); err != nil {
		return err
	}
	C.rfc2544_watch_link(c.ctx) // The link is back from any restart that Stem caused.
	return nil
}

// taggedAnywhere says whether any of the test's frames carry a tag.
func (c *Config) taggedAnywhere() bool {
	return c.VLAN.Tagged() || slices.ContainsFunc(c.Services, func(way ServiceWay) bool { return way.VLANID != 0 })
}

// forService is the configuration of a test that sends this service alone.
func (c *Config) forService(way ServiceWay) *Config {
	service := *c
	service.VLAN.ID, service.VLAN.Priority, service.VLAN.Source = way.VLANID, way.Priority, way.Source
	service.DSCP = way.DSCP
	return &service
}

// cDSCP is negative where nobody chose a value.
func cDSCP(dscp modtypes.DSCP) C.int {
	if !dscp.Chosen {
		return -1
	}
	return C.int(dscp.Value)
}

// configureC lets go of the packet path when the new settings need another one.
func (c *Context) configureC(ccfg *C.rfc2544_config_t) error {
	var ret C.int
	c.restart(func() { ret = C.rfc2544_configure(c.ctx, ccfg) })
	if ret < 0 {
		return fmt.Errorf("configure failed: %d", ret)
	}
	return nil
}

// restart runs change, over which the card may restart the port's link.
func (c *Context) restart(change func()) {
	if c.card == nil {
		change()
		return
	}
	c.card.Restart(c.port, change)
}

// setPeers finds the peer, and finds it again on the VLAN of each service: it may answer
// there from another hardware address.
func (c *Context) setPeers(cfg *Config) error {
	if err := c.setPeer(cfg); err != nil {
		return err
	}
	for _, way := range cfg.Services {
		if err := c.setServiceWay(cfg.forService(way), way.ServiceID); err != nil {
			return fmt.Errorf("service %d: %w", way.ServiceID, err)
		}
	}
	return nil
}

func (c *Context) setServiceWay(cfg *Config, serviceID uint32) error {
	peer, err := c.waitForPeer(cfg)
	if err != nil {
		return err
	}
	if ret := C.rfc2544_set_service_way(c.ctx, C.uint32_t(serviceID), (*C.uint8_t)(&peer.remoteMAC[0]),
		(*C.uint8_t)(&peer.localIP[0]), (*C.uint8_t)(&peer.remoteIP[0]),
		C.uint16_t(cfg.VLAN.ID), C.uint8_t(cfg.VLAN.Priority), cDSCP(cfg.DSCP)); ret < 0 {
		return fmt.Errorf("configure VLAN %d, priority %d and DSCP %d failed: %d",
			cfg.VLAN.ID, cfg.VLAN.Priority, cfg.DSCP.Value, ret)
	}
	return nil
}

func (c *Context) setPeer(cfg *Config) error {
	peer, err := c.waitForPeer(cfg)
	if err != nil {
		return err
	}
	if c.source == nil {
		if c.source, err = holdSourcePort(context.Background()); err != nil {
			return err
		}
	}
	if ret := C.rfc2544_set_peer(c.ctx, (*C.uint8_t)(&peer.remoteMAC[0]),
		(*C.uint8_t)(&peer.localIP[0]), (*C.uint8_t)(&peer.remoteIP[0]),
		C.uint16_t(c.source.number), C.uint16_t(peer.remotePort)); ret < 0 {
		return fmt.Errorf("configure peer failed: %d", ret)
	}
	return nil
}

// linkAskEvery is how long a test waits between two searches for its peer.
const linkAskEvery = 250 * time.Millisecond

// waitForPeer finds the peer once the port's link is back, if Stem restarted it.
func (c *Context) waitForPeer(cfg *Config) (resolvedPeer, error) {
	ctx, endWait := c.cancelable()
	defer endWait()
	waits, waited := tellsOfWait(cfg)
	defer waited()
	if cfg.VLAN.Card != nil {
		if err := cfg.VLAN.Card.WaitForLink(ctx, cfg.Interface, waits); err != nil {
			return resolvedPeer{}, err
		}
	}
	return searchPeer(ctx, cfg, waits)
}

// tellsOfWait returns what to call when a wait begins, however often, and when it is over.
func tellsOfWait(cfg *Config) (func(), func()) {
	if cfg.VLAN.OnWait == nil {
		return func() {}, func() {}
	}
	waiting := false
	begins := func() {
		if !waiting {
			waiting = true
			cfg.VLAN.OnWait(true)
		}
	}
	return begins, func() {
		if waiting {
			cfg.VLAN.OnWait(false)
		}
	}
}

// searchPeer finds the peer. While the port's link comes back from a restart that Stem
// caused, a search that fails is repeated: a switch may hold a port that comes up from
// the network for 30 seconds (IEEE 802.1D), and what is sent then is lost.
func searchPeer(ctx context.Context, cfg *Config, waits func()) (resolvedPeer, error) {
	// Nobody hears the question whether the address is free while a switch holds the port.
	addressAsked := cfg.VLAN.Source == "" || cfg.VLAN.SourceIsFree() || !linkReturns(cfg)
	for {
		peer, err := findPeer(cfg)
		if ctx.Err() != nil {
			return resolvedPeer{}, context.Cause(ctx)
		}
		if err == nil && !addressAsked {
			addressAsked = true
			continue
		}
		if err == nil {
			cfg.VLAN.SetSourceFree()
			return peer, nil
		}
		if isFinal(err) || !linkReturns(cfg) {
			return peer, err
		}
		waits()
		select {
		case <-ctx.Done():
			return resolvedPeer{}, context.Cause(ctx)
		case <-time.After(linkAskEvery):
		}
	}
}

func linkReturns(cfg *Config) bool {
	return cfg.VLAN.Card != nil && cfg.VLAN.Card.LinkReturns(cfg.Interface) > 0
}

// isFinal says whether asking for the peer again would change nothing.
func isFinal(err error) bool {
	_, taken := errors.AsType[*AddressTakenError](err)
	return taken || errors.Is(err, ErrNotPromiscuous)
}

// cancelable is a context that Cancel ends, and that has ended if it did before.
func (c *Context) cancelable() (context.Context, func()) {
	ctx, endWait := context.WithCancelCause(context.Background())
	c.endWait.Store(&endWait)
	if bool(C.rfc2544_is_cancelled(c.ctx)) {
		endWait(ErrCancelled)
	}
	return ctx, func() {
		c.endWait.Store(nil)
		endWait(nil)
	}
}

// openPath opens the packet path that the test's frames take. The peer is known by then: XDP
// needs it. It is asked for again if the card restarted the link over that, so that no frame
// is sent before the network is back.
func (c *Context) openPath(cfg *Config, ccfg *C.rfc2544_config_t) error {
	var ret C.int
	c.restart(func() { ret = C.rfc2544_prepare_platform(c.ctx) })
	if ret < 0 {
		return fmt.Errorf("prepare the packet path: %w", syscall.Errno(-ret))
	}
	if cfg.taggedAnywhere() && c.releaseTags == nil && c.cardStripsTags == "" {
		if err := c.keepTags(cfg, ccfg); err != nil {
			return err
		}
	}
	if linkReturns(cfg) {
		return c.setPeers(cfg)
	}
	return nil
}

// keepTags stops the card from taking the tags out of the answers, if the test runs over
// XDP, and gives XDP up when that does not work.
func (c *Context) keepTags(cfg *Config, ccfg *C.rfc2544_config_t) error {
	var path C.stem_packet_path_t
	C.rfc2544_get_packet_path(c.ctx, &path)
	if path.path != C.STEM_PATH_XDP {
		return nil
	}
	why := packetpath.ReasonVLANStripping
	if cfg.VLAN.Card != nil {
		release, err := c.keepOnCard(cfg)
		if err == nil {
			c.releaseTags = release
			return nil
		}
		if errors.Is(err, ErrCancelled) {
			return err
		}
		why = vlantags.WhyKept(err)
	}
	c.cardStripsTags, ccfg.force_packet = why, true
	if err := c.configureC(ccfg); err != nil {
		return err
	}
	C.rfc2544_keep_program(c.ctx, nil)
	if c.card != nil {
		c.card.DropProgram(c.port)
	}
	return nil
}

// keepOnCard may wait seconds for the card's link, which a cancel ends.
func (c *Context) keepOnCard(cfg *Config) (func(), error) {
	ctx, endWait := c.cancelable()
	defer endWait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return cfg.VLAN.Card.Keep(ctx, cfg.Interface)
}

// Run starts the configured test.
func (c *Context) Run() error {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return errors.New("dataplane context is closed")
	}
	ret := C.rfc2544_run(c.ctx)
	if ret < 0 {
		return fmt.Errorf("run failed: %d", ret)
	}
	return nil
}

// Cancel stops a running test.
func (c *Context) Cancel() {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx != nil {
		C.rfc2544_cancel(c.ctx)
	}
	if endWait := c.endWait.Load(); endWait != nil {
		(*endWait)(ErrCancelled)
	}
}

// LineRateBps is the line rate iface's driver reports, in bits per second, or 0
// when it does not say.
func LineRateBps(iface string) uint64 {
	cIface := C.CString(iface)
	defer C.free(unsafe.Pointer(cIface))
	return uint64(C.rfc2544_get_line_rate(cIface))
}

// testError is why a dataplane test has no result, or nil when it has one. A
// cancelled test has none even when the dataplane returned success: its loops
// end early and leave the phases they never reached looking like passes.
func (c *Context) testError(test string, ret C.int) error {
	switch {
	case c.ctx != nil && bool(C.rfc2544_is_cancelled(c.ctx)):
		// A paired test is also cancelled when its session breaks, as it does without a link.
		return fmt.Errorf("%s: %w", test, errors.Join(ErrCancelled, c.portError()))
	case c.portError() != nil: // Its program goes with a port that disappears.
		return fmt.Errorf("%s: %w", test, c.portError())
	case c.ctx != nil && bool(C.rfc2544_program_removed(c.ctx)):
		return fmt.Errorf("%s: %w", test, ErrProgramRemoved)
	case ret < 0:
		return fmt.Errorf("%s failed: %d", test, ret)
	default:
		return nil
	}
}

// portError is what happened to the port while the test ran, or nil.
func (c *Context) portError() error {
	if c.ctx == nil {
		return nil
	}
	var changed [C.IF_NAMESIZE]C.char
	return errorOfPort(C.rfc2544_test_port(c.ctx, &changed[0]), &changed[0])
}

// errorOfPort names the port or card whose link changed: below a bridge, it need not be the
// one that the test uses.
func errorOfPort(state C.port_state_t, changed *C.char) error {
	switch state {
	case C.PORT_GONE:
		return ErrPortGone
	case C.PORT_OFF:
		return ErrPortOff
	case C.PORT_LINK_LOST:
		return fmt.Errorf("%w: %s", ErrLinkLost, C.GoString(changed))
	default:
		return nil
	}
}

// WatchPort returns what happened to iface since it was called, for a test that sends no
// frames of its own.
func WatchPort(iface string) func() error {
	name := C.CString(iface)
	index := C.if_nametoindex(name)
	var links C.link_counts_t
	C.rfc2544_count_links(name, &links)
	C.free(unsafe.Pointer(name))
	return func() error {
		port := C.CString(iface)
		defer C.free(unsafe.Pointer(port))
		var changed [C.IF_NAMESIZE]C.char
		return errorOfPort(C.rfc2544_port_state(index, port, &links, &changed[0]), &changed[0])
	}
}

// State returns the current test state.
func (c *Context) State() TestState {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return StateIdle
	}
	return TestState(C.rfc2544_get_state(c.ctx))
}

// PacketPath reports the packet path the test master's last run reached, and
// false before any run has prepared one.
func (c *Context) PacketPath() (packetpath.PacketPath, bool) {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return packetpath.PacketPath{}, false
	}
	var cPath C.stem_packet_path_t
	C.rfc2544_get_packet_path(c.ctx, &cPath)
	facts := packetpath.FactsFromC(unsafe.Pointer(&cPath))
	if facts.Path == packetpath.PathNone {
		return packetpath.PacketPath{}, false
	}
	path := packetpath.FromFacts(facts, c.initialUserNS)
	if c.cardStripsTags != "" {
		path = packetpath.CardStripsTags(path, c.cardStripsTags)
	}
	return path, true
}

// MarksSeen is what became of the tag and the DSCP value on the frames that came back
// since the last Configure.
func (c *Context) MarksSeen() modtypes.MarksSeen {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	if c.ctx == nil {
		return modtypes.MarksSeen{}
	}
	var tags C.marks_seen_t
	var dscp C.dscp_seen_t
	C.rfc2544_get_marks_seen(c.ctx, &tags)
	C.rfc2544_get_dscp_seen(c.ctx, &dscp)
	return marksFromC(&tags, &dscp)
}

// ServiceMarksSeen is MarksSeen for the frames of a service with marks of its own.
func (c *Context) ServiceMarksSeen(serviceID uint32) modtypes.MarksSeen {
	c.ctxMu.RLock()
	defer c.ctxMu.RUnlock()
	var tags C.marks_seen_t
	var dscp C.dscp_seen_t
	if c.ctx == nil || C.rfc2544_get_service_marks(c.ctx, C.uint32_t(serviceID), &tags, &dscp) < 0 {
		return modtypes.MarksSeen{}
	}
	return marksFromC(&tags, &dscp)
}

func marksFromC(tags *C.marks_seen_t, dscp *C.dscp_seen_t) modtypes.MarksSeen {
	seen := modtypes.MarksSeen{Tags: modtypes.TagsSeen{
		Compared: uint64(tags.compared), Changed: uint64(tags.changed),
		ChangedTo: tagFromC(tags.changed_to.outer), Inner: tagFromC(tags.changed_to.inner),
	}}
	for value := range uint8(modtypes.MaxDSCP + 1) {
		if frames := uint64(dscp.came_back[value]); frames > 0 {
			seen.DSCP = append(seen.DSCP, modtypes.DSCPCount{Value: value, Frames: frames})
		}
	}
	return seen
}

func tagFromC(tag C.vlan_tag_t) *modtypes.Tag {
	if tag == 0 {
		return nil
	}
	return &modtypes.Tag{
		ID:       uint16(tag & C.VLAN_ID_MASK),
		Priority: uint8(tag >> C.VLAN_PRIORITY_SHIFT & modtypes.MaxVLANPriority),
		Service:  tag>>tagTypeShift == C.ETH_P_8021AD,
	}
}

// Close cleans up resources.
func (c *Context) Close() {
	// Nobody waits for a lock while the card's link restarts.
	if release := c.closeC(); release != nil {
		release()
	}
}

func (c *Context) closeC() func() {
	c.ctxMu.Lock()
	defer c.ctxMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx != nil {
		c.restart(func() { C.rfc2544_cleanup(c.ctx) })
		c.ctx = nil
	}
	if c.source != nil {
		c.source.release()
		c.source = nil
	}
	release := c.releaseTags
	c.releaseTags = nil
	return release
}

// RunCustomStreamTest executes a custom traffic stream.
func (c *Context) RunCustomStreamTest(cfg *TrafficGenConfig) (*TrafficGenResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	frameSize, ratePct, durationSec, warmupSec, streamID := customStreamParameters(cfg)

	signature := C.CString(C.TRAFFICGEN_SIGNATURE)
	defer C.free(unsafe.Pointer(signature))

	var cResult C.trial_result_t
	ret := C.run_trial_custom(c.ctx, C.uint32_t(frameSize), C.double(ratePct), C.uint32_t(durationSec),
		C.uint32_t(warmupSec), signature, C.uint32_t(streamID), &cResult)
	if err := c.testError("custom stream test", ret); err != nil {
		return nil, err
	}

	result := &TrafficGenResult{
		PacketsSent:  uint64(cResult.packets_sent),
		PacketsRecv:  uint64(cResult.packets_recv),
		BytesSent:    uint64(cResult.bytes_sent),
		LossPct:      float64(cResult.loss_pct),
		ElapsedSec:   float64(cResult.elapsed_sec),
		AchievedPPS:  float64(cResult.achieved_pps),
		AchievedMbps: float64(cResult.achieved_mbps),
	}
	if err := customStreamVerdict(*result); err != nil {
		return nil, err
	}
	return result, nil
}

// newLatencyStats copies one C latency block across the boundary. Three call
// sites spelled this out identically before.
func newLatencyStats(l C.latency_stats_t) LatencyStats {
	return LatencyStats{
		Count:              uint64(l.count),
		Untimed:            uint64(l.untimed),
		MinNs:              float64(l.min_ns),
		MaxNs:              float64(l.max_ns),
		AvgNs:              float64(l.avg_ns),
		MeanDeviationNs:    float64(l.mean_dev_ns),
		P50Ns:              float64(l.p50_ns),
		P95Ns:              float64(l.p95_ns),
		P99Ns:              float64(l.p99_ns),
		P999Ns:             float64(l.p999_ns),
		PercentileErrorPct: float64(l.percentile_error_pct),
	}
}

// cFrameMix copies a mix into the fixed array the dataplane reads, after
// checking it fits: the C side would refuse it, but only as a bare -EINVAL.
func cFrameMix(mix []modtypes.FrameMixEntry, minSize uint32) (C.imix_config_t, error) {
	var cMix C.imix_config_t
	if err := modtypes.ValidateFrameMix(mix, minSize); err != nil {
		return cMix, err
	}
	cMix.entry_count = C.uint32_t(len(mix))
	for i, entry := range mix {
		cMix.entries[i].frame_size = C.uint32_t(entry.Size)
		cMix.entries[i].weight = C.uint32_t(entry.Weight)
	}
	return cMix, nil
}

// Internal wrappers for the existing methods.
func (c *Context) runThroughputTestInternal(frameSize uint32) ([]ThroughputResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	maxResults := 8
	results := make([]C.throughput_result_t, maxResults)
	var count C.uint32_t

	var ret C.int
	if c.frameMix != nil {
		cMix, err := cFrameMix(c.frameMix, modtypes.MinFrameMixSize)
		if err != nil {
			return nil, err
		}
		ret = C.rfc2544_imix_throughput_test(c.ctx, &cMix, &results[0])
		count = 1
	} else {
		ret = C.rfc2544_throughput_test(c.ctx, C.uint32_t(frameSize), &results[0], &count)
	}
	if err := c.testError("throughput test", ret); err != nil {
		return nil, err
	}

	// MaxRate* are what the generator measurably put on the wire and
	// OfferedRatePct is the rate the binary search settled on; they are
	// separate fields because reporting the second as the first made a run
	// that carried ~110 pps claim 99.90 % of 10 Gbps (#1233).
	goResults := make([]ThroughputResult, count)
	for i := range int(count) {
		goResults[i] = ThroughputResult{
			FrameSize:        uint32(results[i].frame_size),
			AvgFrameSize:     float64(results[i].avg_frame_size),
			MaxRatePct:       float64(results[i].max_rate_pct),
			MaxRateMbps:      float64(results[i].max_rate_mbps),
			MaxRatePps:       float64(results[i].max_rate_pps),
			OfferedRatePct:   float64(results[i].offered_rate_pct),
			GeneratorLimited: bool(results[i].generator_limited),
			FramesTested:     uint64(results[i].frames_tested),
			FramesReceived:   uint64(results[i].frames_received),
			Iterations:       uint32(results[i].iterations),
		}
	}

	return goResults, nil
}

func (c *Context) runLatencyTestInternal(frameSize uint32, loadPct float64) (*LatencyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var result C.latency_result_t
	var ret C.int
	if c.frameMix != nil {
		cMix, err := cFrameMix(c.frameMix, modtypes.MinFrameMixSize)
		if err != nil {
			return nil, err
		}
		ret = C.rfc2544_imix_latency_test(c.ctx, &cMix, C.double(loadPct), &result)
	} else {
		ret = C.rfc2544_latency_test(c.ctx, C.uint32_t(frameSize), C.double(loadPct), &result)
	}
	if err := c.testError("latency test", ret); err != nil {
		return nil, err
	}

	return &LatencyResult{
		FrameSize:      uint32(result.frame_size),
		OfferedRatePct: float64(result.offered_rate_pct),
		SentRatePct:    float64(result.sent_rate_pct),
		SentShort:      bool(result.sent_short),
		Latency:        newLatencyStats(result.latency),
		HostMeanNs:     float64(result.host_mean_ns),
		HostMaxNs:      float64(result.host_max_ns),
	}, nil
}

// maxFrameLossPoints holds the longest frame loss sweep: 100 % down to 10 % in
// the finest step the API accepts, 0.1 %, is 901 load levels.
const maxFrameLossPoints = 1000

func (c *Context) runFrameLossTestInternal(frameSize uint32) ([]FrameLossPoint, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	results := make([]C.frame_loss_point_t, maxFrameLossPoints)
	var count C.uint32_t

	ret := C.rfc2544_frame_loss_test(c.ctx, C.uint32_t(frameSize), &results[0], maxFrameLossPoints, &count)
	if err := c.testError("frame loss test", ret); err != nil {
		return nil, err
	}

	goResults := make([]FrameLossPoint, count)
	for i := range int(count) {
		goResults[i] = FrameLossPoint{
			OfferedRatePct: float64(results[i].offered_rate_pct),
			ActualRateMbps: float64(results[i].actual_rate_mbps),
			FramesSent:     uint64(results[i].frames_sent),
			FramesRecv:     uint64(results[i].frames_recv),
			LossPct:        float64(results[i].loss_pct),
			SentRatePct:    float64(results[i].sent_rate_pct),
			HostLossPct:    float64(results[i].host_loss_pct),
			SentShort:      bool(results[i].sent_short),
		}
	}

	return goResults, nil
}
