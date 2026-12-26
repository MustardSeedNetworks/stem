//go:build cgo && linux

// Package dataplane provides CGO bindings to the C reflector dataplane.
//
// This package wraps the high-performance C dataplane library, which uses
// AF_PACKET or AF_XDP for line-rate packet reflection.
package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../include
#cgo LDFLAGS: -L${SRCDIR}/../../../build -lreflector
#cgo linux LDFLAGS: -lbpf -lelf -lz

#include "reflector.h"
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// Helper to create config
static reflector_config_t make_config(
    const char *ifname,
    uint16_t ito_port,
    int filter_oui,
    uint8_t oui0, uint8_t oui1, uint8_t oui2,
    int reflect_mode
) {
    reflector_config_t config = {0};
    config.ito_port = ito_port;
    config.filter_oui = filter_oui ? true : false;
    config.oui[0] = oui0;
    config.oui[1] = oui1;
    config.oui[2] = oui2;
    config.reflect_mode = (reflect_mode_t)reflect_mode;
    return config;
}

static void stop_reflector(uintptr_t ctx) {
    reflector_stop((reflector_ctx_t *)ctx);
}

static int init_reflector(uintptr_t ctx, const char *ifname) {
    return reflector_init((reflector_ctx_t *)ctx, ifname);
}

static int start_reflector(uintptr_t ctx) {
    return reflector_start((reflector_ctx_t *)ctx);
}

static void cleanup_reflector(uintptr_t ctx) {
    reflector_cleanup((reflector_ctx_t *)ctx);
}

static void get_reflector_stats(uintptr_t ctx, uintptr_t stats) {
    reflector_get_stats((reflector_ctx_t *)ctx, (reflector_stats_t *)stats);
}

static int update_reflector_filter(uintptr_t ctx, uint16_t port, sig_filter_t filter) {
    return reflector_update_filter((reflector_ctx_t *)ctx, port, filter);
}

static int set_broadcast_session(uintptr_t ctx, const uint8_t *peer, const uint8_t *key, uint64_t for_ns) {
    return reflector_set_broadcast_session((reflector_ctx_t *)ctx, peer, key, for_ns);
}

static void get_packet_path(uintptr_t ctx, stem_packet_path_t *path) {
    reflector_get_packet_path((reflector_ctx_t *)ctx, path);
}

static void reset_reflector_stats(uintptr_t ctx) {
    reflector_reset_stats((reflector_ctx_t *)ctx);
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/MustardSeedNetworks/stem/internal/logging"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/reflector/config"
	"github.com/MustardSeedNetworks/stem/internal/vlantags"
)

const nanosecondsPerMicrosecond = 1000

// linkCheckInterval is how often a running reflector looks for its interface
// having been re-created.
const linkCheckInterval = time.Second

// Available reports whether the CGO + Linux reflector dataplane is
// compiled into this binary. The real (CGO + Linux) build always
// returns true; the stub build (non-Linux, or CGO disabled) returns
// false. Callers use this to gate UX rather than waiting for a Start
// failure to surface "CGO dataplane not available on this platform".
func Available() bool {
	return true
}

// UnsupportedReason returns a short, operator-facing reason describing
// why the reflector dataplane is unavailable. The real build returns an
// empty string; the stub build returns "CGO + Linux required".
func UnsupportedReason() string {
	return ""
}

// ConfigUpdate holds optional configuration updates.
// Only non-nil fields are applied when passed to UpdateConfig.
type ConfigUpdate struct {
	Port            *uint16 // UDP port filter
	FilterOUI       *bool   // Enable OUI filtering
	OUI             *string // OUI value (e.g., "00:c0:17")
	Mode            *string // Reflection mode: "mac", "mac-ip", "all"
	SignatureFilter *string // Signature filter: "all", "ito", "rfc2544", etc.
}

var errStoppedWhileStarting = errors.New("the reflector was stopped while it was starting")

// Dataplane wraps the C reflector context.
type Dataplane struct {
	ctx     *C.reflector_ctx_t
	cfg     *config.Config
	running bool
	closed  bool
	// mu guards the fields. session is taken first, by whoever starts, stops or
	// reconfigures the reflector, from the start of that to its end: a card's link may take
	// seconds to come back, and mu is not held meanwhile, so that the readers do not wait.
	mu      sync.RWMutex
	session sync.Mutex
	// stops is how many wait to stop the reflector, and endWait ends the wait for the link.
	stops   int
	endWait context.CancelCauseFunc

	// carried holds the statistics of the run's earlier sessions, before the
	// interface was re-created under it and the reflector reopened.
	carried Stats
	// initialUserNS is read once: a process never changes user namespace.
	initialUserNS bool
	// watchStop ends the interface watch; watchDone closes once it has.
	watchStop chan struct{}
	watchDone chan struct{}
	// releaseTags lets the card take VLAN tags out of the frames again; nil when it was
	// not asked to stop. cardStripsTags is why it could not be stopped, empty when it
	// was or had not to be.
	releaseTags    func()
	cardStripsTags packetpath.Reason
	// otherAddress is where frames for the reflector's port went that were not for its own
	// address, "" while there was none.
	otherAddress string
}

// New creates a new dataplane instance.
func New(cfg *config.Config) (*Dataplane, error) {
	dp := &Dataplane{
		ctx:           (*C.reflector_ctx_t)(C.calloc(1, C.size_t(C.sizeof_reflector_ctx_t))),
		cfg:           cfg,
		initialUserNS: packetpath.InitialUserNamespace(),
	}
	if dp.ctx == nil {
		return nil, errors.New("failed to allocate reflector context")
	}

	// Parse OUI
	oui, err := cfg.ParseOUI()
	if err != nil {
		C.free(unsafe.Pointer(dp.ctx))
		return nil, fmt.Errorf("failed to parse OUI: %w", err)
	}
	sigFilter, err := signatureFilterValue(cfg.SignatureFilter)
	if err != nil {
		C.free(unsafe.Pointer(dp.ctx))
		return nil, err
	}

	// Create C config
	ifname := C.CString(cfg.Interface)
	defer C.free(unsafe.Pointer(ifname))

	filterOUI := 0
	if cfg.Filtering.FilterOUI {
		filterOUI = 1
	}

	cConfig := C.make_config(
		ifname,
		C.uint16_t(cfg.Filtering.Port),
		C.int(filterOUI),
		C.uint8_t(oui[0]), C.uint8_t(oui[1]), C.uint8_t(oui[2]),
		C.int(cfg.ReflectModeInt()),
	)

	// Initialize reflector
	ctx := C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx)))
	if C.init_reflector(ctx, ifname) < 0 {
		C.free(unsafe.Pointer(dp.ctx))
		return nil, fmt.Errorf("failed to initialize reflector on %s", cfg.Interface)
	}

	// Preserve interface and worker settings detected by reflector_init.
	dp.ctx.config.ito_port = cConfig.ito_port
	dp.ctx.config.filter_oui = cConfig.filter_oui
	dp.ctx.config.oui[0] = cConfig.oui[0]
	dp.ctx.config.oui[1] = cConfig.oui[1]
	dp.ctx.config.oui[2] = cConfig.oui[2]
	dp.ctx.config.reflect_mode = cConfig.reflect_mode
	dp.ctx.config.sig_filter = C.sig_filter_t(sigFilter)

	return dp, nil
}

func signatureFilterValue(filter string) (int, error) {
	if err := config.ValidateSignatureFilter(filter); err != nil {
		return 0, err
	}
	values := map[string]int{
		"all": int(C.SIG_FILTER_ALL), "ito": int(C.SIG_FILTER_ITO),
		"rfc2544": int(C.SIG_FILTER_RFC2544), "y1564": int(C.SIG_FILTER_Y1564),
		"custom": int(C.SIG_FILTER_CUSTOM), "msn": int(C.SIG_FILTER_MSN),
		"probeot": int(C.SIG_FILTER_PROBEOT), "dataot": int(C.SIG_FILTER_DATAOT),
		"latency": int(C.SIG_FILTER_LATENCY),
	}
	return values[filter], nil
}

func reflectionModeValue(mode string) (int, error) {
	values := map[string]int{
		"mac": int(C.REFLECT_MODE_MAC), "mac-ip": int(C.REFLECT_MODE_MAC_IP),
		"all": int(C.REFLECT_MODE_ALL),
	}
	value, ok := values[mode]
	if !ok {
		return 0, fmt.Errorf("invalid reflection mode %q", mode)
	}
	return value, nil
}

// Start begins packet processing.
func (dp *Dataplane) Start() error {
	dp.session.Lock()
	defer dp.session.Unlock()
	dp.mu.Lock()
	defer dp.mu.Unlock()

	if dp.running {
		return errors.New("dataplane already running")
	}
	if dp.closed {
		return errors.New("dataplane is closed")
	}
	if dp.ctx == nil {
		return errors.New("dataplane is not initialized")
	}

	dp.carried, dp.otherAddress = Stats{}, ""
	if err := dp.startSession(); err != nil {
		return err
	}

	dp.running = true
	dp.watchStop, dp.watchDone = make(chan struct{}), make(chan struct{})
	mac := &dp.ctx.config.mac
	address := C.GoBytes(unsafe.Pointer(mac), C.int(len(mac)))
	go dp.watchInterface(
		&linkWatch{name: dp.cfg.Interface, index: int(dp.ctx.config.ifindex), address: address},
		dp.watchStop, dp.watchDone)
	return nil
}

// startSession starts the C reflector and, where XDP answers, stops the card from taking
// VLAN tags out of received frames. With a card that cannot be stopped it uses AF_PACKET,
// which reads the tags beside the frames. The caller holds dp.session, and dp.mu, which
// is released while the card changes.
func (dp *Dataplane) startSession() error {
	if dp.stops > 0 {
		return errStoppedWhileStarting
	}
	dp.cardStripsTags = ""
	if dp.cfg.Tags == nil {
		dp.cardStripsTags = packetpath.ReasonVLANStripping
	}
	if err := dp.startC(dp.cfg.ForceAFPacket || dp.cardStripsTags != ""); err != nil {
		return err
	}
	if dp.facts().Path != packetpath.PathXDP {
		dp.unlocked(dp.waitForLink)
		return nil
	}
	var release func()
	var err error
	dp.unlocked(func(ctx context.Context) {
		dp.waitForLink(ctx)
		release, err = dp.cfg.Tags.Keep(ctx, dp.cfg.Interface)
	})
	if err == nil {
		dp.releaseTags = release
		return nil
	}
	if errors.Is(err, vlantags.ErrVirtual) && dp.answersInPlace() {
		return nil
	}
	answered := dp.readStats()
	dp.stopSession()
	if dp.stops > 0 {
		return errStoppedWhileStarting
	}
	dp.cardStripsTags = vlantags.WhyKept(err)
	if err = dp.startC(true); err != nil {
		return err
	}
	dp.carried = dp.carried.add(answered)
	dp.unlocked(dp.waitForLink)
	return nil
}

// unlocked runs wait without dp.mu, which the caller holds. A stop ends the wait's context.
func (dp *Dataplane) unlocked(wait func(ctx context.Context)) {
	ctx, endWait := context.WithCancelCause(context.Background())
	defer endWait(nil)
	dp.endWait = endWait
	dp.mu.Unlock()
	wait(ctx)
	dp.mu.Lock()
	dp.endWait = nil
}

// waitForLink waits for a restart of the link that Stem caused, so that a reflector that says
// it runs can answer.
func (dp *Dataplane) waitForLink(ctx context.Context) {
	if dp.cfg.Tags == nil {
		return
	}
	if err := dp.cfg.Tags.WaitForLink(ctx, dp.cfg.Interface, nil); err != nil && ctx.Err() == nil {
		logging.Warn("the reflector runs on a port whose link did not come back",
			"event", "reflector.link_dropped", "interface", dp.cfg.Interface, "error", err)
	}
}

// restart runs change, over which the card may restart the port's link.
func (dp *Dataplane) restart(change func()) {
	if dp.cfg.Tags == nil {
		change()
		return
	}
	dp.cfg.Tags.Restart(dp.cfg.Interface, change)
}

func (dp *Dataplane) startC(forceAFPacket bool) error {
	dp.ctx.config.force_packet = C.bool(forceAFPacket)
	var rc C.int
	dp.restart(func() { rc = C.start_reflector(C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx)))) })
	if rc < 0 {
		// reflector_start returns a negative errno, so an operator sees
		// "operation not permitted" rather than a bare failure (stem#1231).
		return fmt.Errorf("failed to start reflector: %w", syscall.Errno(-rc))
	}
	return nil
}

// answersInPlace reports whether the kernel answers by changing its own packet, as a
// program attached in generic mode does. A tag beside the frame stays there.
func (dp *Dataplane) answersInPlace() bool {
	facts := dp.facts()
	return facts.InKernelReflect && facts.Attach == packetpath.AttachGeneric
}

// stopSession stops the C reflector and gives the card its setting back. The caller
// holds dp.session, and dp.mu, which is released while the card changes.
func (dp *Dataplane) stopSession() {
	dp.restart(func() { C.stop_reflector(C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx)))) })
	if release := dp.releaseTags; release != nil {
		dp.releaseTags = nil
		dp.mu.Unlock()
		release()
		dp.mu.Lock()
	}
}

// watchInterface reopens the reflector when its interface is re-created or gets another
// address under the run (see linkWatch).
func (dp *Dataplane) watchInterface(w *linkWatch, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(linkCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		dp.noteOtherAddress()
		iface, err := net.InterfaceByName(w.name)
		if !w.observe(iface, err) {
			continue
		}
		reopened, err := dp.reopen(iface)
		if err != nil {
			logging.Error("reflector could not reopen on the re-created interface",
				"event", "reflector.reopen_failed", "interface", w.name, "error", err)
			return
		}
		if reopened {
			w.reopened(iface)
		}
	}
}

// noteOtherAddress looks for a frame that was sent to the reflector's port at another
// address, and says so once if the reflector has answered none. An answer settles the
// question too.
func (dp *Dataplane) noteOtherAddress() {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if !dp.running {
		return
	}
	if dp.otherAddress != "" || dp.carried.add(dp.readStats()).PacketsReflected > 0 {
		C.reflector_stop_listening(dp.ctx)
		return
	}
	mac := make(net.HardwareAddr, len(dp.ctx.config.mac))
	if !C.reflector_frame_elsewhere(dp.ctx, (*C.uint8_t)(&mac[0])) {
		return
	}
	dp.otherAddress = mac.String()
	C.reflector_stop_listening(dp.ctx)
	logging.Warn("the test frames that arrive are for another address, so the reflector does not answer them",
		"event", "reflector.other_address", "interface", dp.cfg.Interface, "address", dp.otherAddress)
}

// onlyOtherAddress reports whether the reflector has answered nothing and saw frames for
// another address. The caller holds dp.mu.
func (dp *Dataplane) onlyOtherAddress() bool {
	return dp.otherAddress != "" && dp.carried.add(dp.readStats()).PacketsReflected == 0
}

// reopen restarts the C reflector on iface, which replaced the interface the
// run started on or got another address, which the C side reads again. The statistics so
// far are carried over. It reports false when it was not its turn.
func (dp *Dataplane) reopen(iface *net.Interface) (bool, error) {
	// Whoever stops the reflector holds the session and waits for the watch to end.
	if !dp.session.TryLock() {
		return false, nil
	}
	defer dp.session.Unlock()
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if !dp.running || dp.closed || dp.stops > 0 {
		return false, nil
	}
	if len(iface.HardwareAddr) != len(dp.ctx.config.mac) {
		return false, fmt.Errorf("interface %s has no Ethernet address", iface.Name)
	}

	earlier, before := dp.carried, dp.readStats()
	before.InterfaceReopens++
	dp.stopSession()
	dp.ctx.config.ifindex = C.int(iface.Index)
	// Carried over first: the counts are read while the card changes.
	dp.carried = earlier.add(before)
	if err := dp.startSession(); err != nil {
		// Stopped, the C side reports the last session's totals itself.
		dp.carried = earlier
		dp.running = false
		if errors.Is(err, errStoppedWhileStarting) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// stopWatch ends the interface watch. The caller holds dp.mu, which the
// watch may be waiting for, so it is released while the watch exits.
func (dp *Dataplane) stopWatch() {
	if dp.watchStop == nil {
		return
	}
	stop, done := dp.watchStop, dp.watchDone
	dp.watchStop, dp.watchDone = nil, nil
	close(stop)
	dp.mu.Unlock()
	<-done
	dp.mu.Lock()
}

// lockToStop takes both locks and returns what gives them back. It ends a start that waits
// for the card's link.
func (dp *Dataplane) lockToStop() func() {
	dp.mu.Lock()
	dp.stops++
	if dp.endWait != nil {
		dp.endWait(errStoppedWhileStarting)
	}
	dp.mu.Unlock()
	dp.session.Lock()
	dp.mu.Lock()
	dp.stops--
	return func() {
		dp.mu.Unlock()
		dp.session.Unlock()
	}
}

// Stop halts packet processing.
func (dp *Dataplane) Stop() {
	defer dp.lockToStop()()

	dp.stopWatch()
	if !dp.running {
		return
	}

	dp.stopSession()
	dp.running = false
}

// Close cleans up dataplane resources.
func (dp *Dataplane) Close() {
	defer dp.lockToStop()()
	dp.stopWatch()
	if dp.closed {
		return
	}
	if dp.running {
		dp.stopSession()
		dp.running = false
	}
	if dp.ctx != nil {
		C.cleanup_reflector(C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx))))
		C.free(unsafe.Pointer(dp.ctx))
		dp.ctx = nil
	}
	// Free stored C strings
	dp.closed = true
}

// GetStats returns current statistics.
func (dp *Dataplane) GetStats() Stats {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if dp.closed || dp.ctx == nil {
		return Stats{}
	}
	return dp.carried.add(dp.readStats())
}

// readStats reads the current session's statistics. The caller holds dp.mu.
func (dp *Dataplane) readStats() Stats {
	var cStats C.reflector_stats_t
	ctx := C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx)))
	stats := C.uintptr_t(uintptr(unsafe.Pointer(&cStats)))
	C.get_reflector_stats(ctx, stats)

	return Stats{
		PacketsReceived:  uint64(cStats.packets_received),
		PacketsReflected: uint64(cStats.packets_reflected),
		PacketsDropped:   uint64(cStats.packets_dropped),
		BytesReceived:    uint64(cStats.bytes_received),
		BytesReflected:   uint64(cStats.bytes_reflected),
		TxErrors:         uint64(cStats.tx_errors),
		RxInvalid:        uint64(cStats.rx_invalid),
		SigProbeOT:       uint64(cStats.sig_probeot_count),
		SigDataOT:        uint64(cStats.sig_dataot_count),
		SigLatency:       uint64(cStats.sig_latency_count),
		SigRFC2544:       uint64(cStats.sig_rfc2544_count),
		SigY1564:         uint64(cStats.sig_y1564_count),
		SigMSN:           uint64(cStats.sig_msn_count),
		BroadcastAnswers: uint64(cStats.broadcast_answers),
		BroadcastBytes:   uint64(cStats.broadcast_bytes),
		LatencyMin:       float64(cStats.latency.min_ns) / nanosecondsPerMicrosecond,
		LatencyAvg:       float64(cStats.latency.avg_ns) / nanosecondsPerMicrosecond,
		LatencyMax:       float64(cStats.latency.max_ns) / nanosecondsPerMicrosecond,
		LatencyCount:     uint64(cStats.latency.count),
	}
}

// PacketPath reports the packet path the running reflector reached, and false
// when it is not running.
func (dp *Dataplane) PacketPath() (packetpath.PacketPath, bool) {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	if dp.closed || dp.ctx == nil || !dp.running {
		return packetpath.PacketPath{}, false
	}
	path := packetpath.FromFacts(dp.facts(), dp.initialUserNS)
	if dp.cardStripsTags != "" {
		path = packetpath.CardStripsTags(path, dp.cardStripsTags)
	}
	path.NotPromiscuous = bool(dp.ctx.promiscuous_refused)
	if dp.onlyOtherAddress() {
		path.OtherAddress = dp.otherAddress
	}
	return path, true
}

// facts is what the C reflector recorded when it started. The caller holds dp.mu.
func (dp *Dataplane) facts() packetpath.Facts {
	var cPath C.stem_packet_path_t
	C.get_packet_path(C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx))), &cPath)
	return packetpath.FactsFromC(unsafe.Pointer(&cPath))
}

// IsRunning returns whether the dataplane is active.
func (dp *Dataplane) IsRunning() bool {
	dp.mu.RLock()
	defer dp.mu.RUnlock()
	return dp.running
}

// Interface returns the network interface name. Safe on a zero-value
// receiver — matches the stub build's contract so tests that construct
// `&Dataplane{}` directly work under both CGO and non-CGO builds.
func (dp *Dataplane) Interface() string {
	if dp == nil || dp.cfg == nil {
		return ""
	}
	return dp.cfg.Interface
}

// Config returns the configuration.
func (dp *Dataplane) Config() *config.Config {
	return dp.cfg
}

// UpdateConfig updates runtime configuration using typed ConfigUpdate struct.
// Only non-nil fields in the update are applied.
// Some settings take effect immediately, others require restart.
func (dp *Dataplane) UpdateConfig(update *ConfigUpdate) error {
	if update == nil {
		return nil
	}
	sigFilter, mode, parsedOUI, err := validateConfigUpdate(update)
	if err != nil {
		return err
	}

	dp.session.Lock()
	defer dp.session.Unlock()
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if dp.closed {
		return errors.New("dataplane is closed")
	}
	if dp.running {
		return errors.New("reflector configuration cannot change while running")
	}
	if dp.ctx == nil || dp.cfg == nil {
		return errors.New("dataplane is not initialized")
	}

	if filterErr := dp.updatePacketFilter(update, sigFilter); filterErr != nil {
		return filterErr
	}

	dp.applyConfigUpdate(update, mode, parsedOUI)
	return nil
}

func validateConfigUpdate(update *ConfigUpdate) (int, int, [3]byte, error) {
	sigFilter, mode := 0, 0
	if update.SignatureFilter != nil {
		value, err := signatureFilterValue(*update.SignatureFilter)
		if err != nil {
			return 0, 0, [3]byte{}, err
		}
		sigFilter = value
	}
	if update.Mode != nil {
		value, err := reflectionModeValue(*update.Mode)
		if err != nil {
			return 0, 0, [3]byte{}, err
		}
		mode = value
	}
	var parsedOUI [3]byte
	if update.OUI != nil {
		candidate := config.Config{Filtering: config.FilterConfig{OUI: *update.OUI}}
		value, err := candidate.ParseOUI()
		if err != nil {
			return 0, 0, [3]byte{}, fmt.Errorf("invalid OUI format %q: %w", *update.OUI, err)
		}
		parsedOUI = value
	}
	return sigFilter, mode, parsedOUI, nil
}

func (dp *Dataplane) applyConfigUpdate(update *ConfigUpdate, mode int, parsedOUI [3]byte) {
	if update.Port != nil {
		dp.cfg.Filtering.Port = *update.Port
	}

	if update.FilterOUI != nil {
		dp.cfg.Filtering.FilterOUI = *update.FilterOUI
		dp.ctx.config.filter_oui = C.bool(*update.FilterOUI)
	}

	if update.OUI != nil {
		dp.cfg.Filtering.OUI = *update.OUI
		dp.ctx.config.oui[0] = C.uint8_t(parsedOUI[0])
		dp.ctx.config.oui[1] = C.uint8_t(parsedOUI[1])
		dp.ctx.config.oui[2] = C.uint8_t(parsedOUI[2])
	}

	if update.Mode != nil {
		dp.cfg.Reflection.Mode = *update.Mode
		dp.ctx.config.reflect_mode = C.reflect_mode_t(mode)
	}

	if update.SignatureFilter != nil {
		dp.cfg.SignatureFilter = *update.SignatureFilter
	}
}

func (dp *Dataplane) updatePacketFilter(update *ConfigUpdate, sigFilter int) error {
	if update.Port == nil && update.SignatureFilter == nil {
		return nil
	}
	port := dp.cfg.Filtering.Port
	if update.Port != nil {
		port = *update.Port
	}
	if update.SignatureFilter == nil {
		var err error
		sigFilter, err = signatureFilterValue(dp.cfg.SignatureFilter)
		if err != nil {
			return err
		}
	}
	ctx := C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx)))
	if C.update_reflector_filter(ctx, C.uint16_t(port), C.sig_filter_t(sigFilter)) != 0 {
		return errors.New("failed to update reflector packet filter")
	}
	return nil
}

// AnswerBroadcasts answers the broadcast frames from peer that key marks, for as
// long as lasts or until [Dataplane.StopBroadcasts]. It works while the reflector
// runs.
func (dp *Dataplane) AnswerBroadcasts(key [16]byte, peer net.HardwareAddr, lasts time.Duration) error {
	if len(peer) != len(C.reflector_config_t{}.broadcast_peer) {
		return fmt.Errorf("the test master's address %q is not an Ethernet address", peer)
	}
	if lasts <= 0 {
		return errors.New("the session is already over")
	}
	address := C.CBytes(peer)
	defer C.free(address)
	marks := key[:]
	mark := C.CBytes(marks)
	defer C.free(mark)
	return dp.setBroadcastSession((*C.uint8_t)(address), (*C.uint8_t)(mark), C.uint64_t(lasts))
}

// StopBroadcasts answers no broadcast frame. After an error the reflector may still
// answer, until the time given to [Dataplane.AnswerBroadcasts] is over.
func (dp *Dataplane) StopBroadcasts() error { return dp.setBroadcastSession(nil, nil, 0) }

func (dp *Dataplane) setBroadcastSession(peer, key *C.uint8_t, lasts C.uint64_t) error {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if dp.closed || dp.ctx == nil {
		return errors.New("the reflector is not running")
	}
	ctx := C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx)))
	if err := C.set_broadcast_session(ctx, peer, key, lasts); err != 0 {
		return fmt.Errorf("change the broadcast session: %w", syscall.Errno(-err))
	}
	return nil
}

// ResetStats resets the statistics counters.
func (dp *Dataplane) ResetStats() {
	dp.mu.Lock()
	defer dp.mu.Unlock()
	if dp.closed || dp.ctx == nil {
		return
	}
	C.reset_reflector_stats(C.uintptr_t(uintptr(unsafe.Pointer(dp.ctx))))
	dp.carried = Stats{}
}
