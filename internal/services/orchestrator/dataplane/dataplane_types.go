//go:build cgo && linux

package dataplane

/*
#cgo CFLAGS: -I${SRCDIR}/../../../../include
#include "rfc2544.h"
*/
import "C"

import (
	"time"

	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// TestType mirrors C test_type_t.
type TestType int

// The RFC 2544 and Y.1564 test types the C dataplane accepts, taken
// from test_type_t itself because they cross the cgo boundary as its values.
const (
	TestThroughput     TestType = C.TEST_THROUGHPUT
	TestLatency        TestType = C.TEST_LATENCY
	TestFrameLoss      TestType = C.TEST_FRAME_LOSS
	TestBackToBack     TestType = C.TEST_BACK_TO_BACK
	TestSystemRecovery TestType = C.TEST_SYSTEM_RECOVERY
	TestReset          TestType = C.TEST_RESET
)

// TestState mirrors C test_state_t.
type TestState int

// Lifecycle states a dataplane test moves through, taken from test_state_t
// for the same reason.
const (
	StateIdle      TestState = C.STATE_IDLE
	StateRunning   TestState = C.STATE_RUNNING
	StateCompleted TestState = C.STATE_COMPLETED
	StateFailed    TestState = C.STATE_FAILED
	StateCancelled TestState = C.STATE_CANCELLED
)

// LatencyStats contains latency measurements.
type LatencyStats struct {
	Count           uint64  `json:"count"`   // frames timed: every frame that came back, less Untimed
	Untimed         uint64  `json:"untimed"` // frames that came back stamped before they were sent
	MinNs           float64 `json:"minNs"`
	MaxNs           float64 `json:"maxNs"`
	AvgNs           float64 `json:"avgNs"`
	MeanDeviationNs float64 `json:"meanDeviationNs"` // mean deviation from AvgNs, high by at most 0.4 % of it
	P50Ns           float64 `json:"p50Ns"`
	P95Ns           float64 `json:"p95Ns"`
	P99Ns           float64 `json:"p99Ns"`
	P999Ns          float64 `json:"p999Ns"`
	// PercentileErrorPct is how far above the true percentile the P fields can
	// be. They are never below it.
	PercentileErrorPct float64 `json:"percentileErrorPct"`
}

// ThroughputResult from binary search test. MaxRate* are measurements of what
// the generator put on the wire; OfferedRatePct is the rate the search settled
// on (#1233).
type ThroughputResult struct {
	FrameSize        uint32  // 0 for a mixed-size stream
	AvgFrameSize     float64 // FrameSize, or the mix's mean frame size
	MaxRatePct       float64
	MaxRateMbps      float64
	MaxRatePps       float64
	OfferedRatePct   float64
	GeneratorLimited bool
	FramesTested     uint64
	FramesReceived   uint64
	Iterations       uint32
}

// FrameLossPoint for a single load level.
type FrameLossPoint struct {
	OfferedRatePct float64
	ActualRateMbps float64
	FramesSent     uint64
	FramesRecv     uint64
	LossPct        float64
	SentRatePct    float64 // what was sent, as a percentage of line rate
	HostLossPct    float64 // the part of LossPct this computer could have caused
	SentShort      bool    // this computer did not send all of the offered load
}

// LatencyResult from latency test.
type LatencyResult struct {
	FrameSize      uint32
	OfferedRatePct float64
	SentRatePct    float64
	SentShort      bool // this computer did not send all of the offered load
	Latency        LatencyStats
	HostMeanNs     float64 // what this computer can have added to the average
	HostMaxNs      float64 // and to the maximum
}

// Y1564SLA contains SLA parameters for Y.1564 testing.
type Y1564SLA struct {
	CIRMbps         float64
	EIRMbps         float64 // 0 for none
	FDThresholdMs   float64
	FDVThresholdMs  float64
	FLRThresholdPct float64
}

// Y1564Service represents a service configuration for Y.1564 testing.
type Y1564Service struct {
	ServiceID   uint32
	ServiceName string
	SLA         Y1564SLA
	FrameSize   uint32
	Emix        []modtypes.FrameMixEntry // a mixed-size stream instead of FrameSize
	Enabled     bool
	Policing    bool // also check that a policer caps the service
}

// Y1564StepResult from a Y.1564 configuration test step.
type Y1564StepResult struct {
	Step           uint32  `json:"step"`
	OfferedRatePct float64 `json:"offeredRatePct"`
	// Rates are information rates: frame bits, without preamble or gap.
	TargetRateMbps     float64      `json:"targetRateMbps"`
	OfferedRateMbps    float64      `json:"offeredRateMbps"`
	ReceivedRateMbps   float64      `json:"receivedRateMbps"`
	GeneratorLimited   bool         `json:"generatorLimited"` // the test master sent under 99 % of the target
	HostExplains       bool         `json:"hostExplains"`     // what was missed could be this computer's own doing
	FramesTx           uint64       `json:"framesTx"`
	FramesRx           uint64       `json:"framesRx"`
	FLRPct             float64      `json:"flrPct"`
	FDAvgMs            float64      `json:"fdAvgMs"`
	FDMinMs            float64      `json:"fdMinMs"`
	FDMaxMs            float64      `json:"fdMaxMs"`
	FDVMs              float64      `json:"fdvMs"`
	FramesTimed        uint64       `json:"framesTimed"`        // frames whose delay was taken
	FramesUntimed      uint64       `json:"framesUntimed"`      // frames back whose delay could not be taken
	PercentileErrorPct float64      `json:"percentileErrorPct"` // how high the percentile behind FDVMs can read
	HostStallMaxMs     float64      `json:"hostStallMaxMs"`
	HostLimited        bool         `json:"hostLimited"`
	DelayMeasured      bool         `json:"delayMeasured"`
	Limits             ServiceMarks `json:"limits"`
	// Method says how the delay figures were taken and what they are.
	Method string `json:"method"`
	// FirstAttempt is what was measured before the step was repeated; nil when it was not.
	FirstAttempt *FirstAttempt `json:"firstAttempt,omitempty"`
}

// Y1564RateCheck is one stream above the CIR, judged on the information rate that
// came back (Y.1564 (02/2016) clause 8, B.2 and C.2, not color-aware).
type Y1564RateCheck struct {
	TargetRateMbps     float64       `json:"targetRateMbps"`
	OfferedRateMbps    float64       `json:"offeredRateMbps"`
	ReceivedRateMbps   float64       `json:"receivedRateMbps"`
	LowestPassingMbps  float64       `json:"lowestPassingMbps"`
	HighestPassingMbps float64       `json:"highestPassingMbps"`
	FramesTx           uint64        `json:"framesTx"`
	FramesRx           uint64        `json:"framesRx"`
	FLRPct             float64       `json:"flrPct"`
	GeneratorLimited   bool          `json:"generatorLimited"`
	HostExplains       bool          `json:"hostExplains"` // what was missed could be this computer's own doing
	Rate               modtypes.Mark `json:"rate"`         // of what came back, against the range that passes
	HostStallMaxMs     float64       `json:"hostStallMaxMs"`
	// FirstAttempt is what was measured before the check was repeated; nil when it was not.
	FirstAttempt *FirstAttempt `json:"firstAttempt,omitempty"`
}

// Y1564ConfigResult from Y.1564 service configuration test.
type Y1564ConfigResult struct {
	ServiceID uint32             `json:"serviceId"`
	Steps     [4]Y1564StepResult `json:"steps"`
	Excess    *Y1564RateCheck    `json:"excess,omitempty"`   // CIR + EIR; nil when it did not run
	Policing  *Y1564RateCheck    `json:"policing,omitempty"` // above CIR + EIR; nil when it did not run
}

// Y1564PerfResult from Y.1564 service performance test.
type Y1564PerfResult struct {
	ServiceID   uint32 `json:"serviceId"`
	DurationSec uint32 `json:"durationSec"`
	// Rates are information rates: frame bits, without preamble or gap.
	TargetRateMbps     float64      `json:"targetRateMbps"`
	OfferedRateMbps    float64      `json:"offeredRateMbps"`
	ReceivedRateMbps   float64      `json:"receivedRateMbps"`
	GeneratorLimited   bool         `json:"generatorLimited"` // the test master sent under 99 % of the target
	HostExplains       bool         `json:"hostExplains"`     // what was missed could be this computer's own doing
	FramesTx           uint64       `json:"framesTx"`
	FramesRx           uint64       `json:"framesRx"`
	FLRPct             float64      `json:"flrPct"`
	FDAvgMs            float64      `json:"fdAvgMs"`
	FDMinMs            float64      `json:"fdMinMs"`
	FDMaxMs            float64      `json:"fdMaxMs"`
	FDVMs              float64      `json:"fdvMs"`
	FramesTimed        uint64       `json:"framesTimed"`        // frames whose delay was taken
	FramesUntimed      uint64       `json:"framesUntimed"`      // frames back whose delay could not be taken
	PercentileErrorPct float64      `json:"percentileErrorPct"` // how high the percentile behind FDVMs can read
	HostStallMaxMs     float64      `json:"hostStallMaxMs"`
	HostLimited        bool         `json:"hostLimited"`
	DelayMeasured      bool         `json:"delayMeasured"`
	Limits             ServiceMarks `json:"limits"`
	// Method says how the delay figures were taken and what they are.
	Method string `json:"method"`
}

// RFC 2889 configuration and results

// RFC2889Config holds the parameters of the two-port forwarding test. A zero is
// the dataplane's default.
type RFC2889Config struct {
	FrameSize         uint32
	DurationSec       uint32
	WarmupSec         uint32
	AcceptableLossPct float64
}

// RFC2889ForwardingResult is the throughput and forwarding rates between two
// switch ports (RFC 2889 section 5.1.4). Rates are measured on trials;
// OfferedRatePct is the load the search settled on.
type RFC2889ForwardingResult struct {
	FrameSize        uint32  `json:"frameSize"`
	ThroughputFps    float64 `json:"throughputFps"` // highest rate within the acceptable loss
	ThroughputPct    float64 `json:"throughputPct"`
	ThroughputMbps   float64 `json:"throughputMbps"` // on the wire, with preamble and gap
	OfferedRatePct   float64 `json:"offeredRatePct"`
	GeneratorLimited bool    `json:"generatorLimited"` // the test master could not offer that load

	MaxForwardingFps        float64 `json:"maxForwardingFps"` // highest rate frames came back at, in any trial
	MaxForwardingOfferedFps float64 `json:"maxForwardingOfferedFps"`
	FullLoadForwardingFps   float64 `json:"fullLoadForwardingFps"` // rate frames came back at under maximum load
	FullLoadOfferedFps      float64 `json:"fullLoadOfferedFps"`

	FramesTx uint64 `json:"framesTx"`
	FramesRx uint64 `json:"framesRx"`
	// Method says what was measured, and between how many ports.
	Method string `json:"method"`
}

// RFC2889BroadcastResult is what a switch does with broadcast frames (RFC 2889
// section 5.10): the frames go out as broadcasts and the paired reflector answers
// each with a frame of its own. The latency is of single frames with no other
// load.
type RFC2889BroadcastResult struct {
	RFC2889ForwardingResult

	LatencyFrames uint32  `json:"latencyFrames"`
	LatencyMinUs  float64 `json:"latencyMinUs"`
	LatencyAvgUs  float64 `json:"latencyAvgUs"`
	LatencyMaxUs  float64 `json:"latencyMaxUs"`
}

// PathCheckConfig holds the parameters of the UDP path checks.
type PathCheckConfig struct {
	TargetRateMbps  float64 // segment payload rate; 0 is what the line carries
	MinRTTMs        float64
	MaxRTTMs        float64
	RWNDSize        uint32
	DurationSec     uint32
	ParallelStreams uint32
	MSS             uint32
}

// PathRTTResult is what the path did with a light load of segment-sized frames.
type PathRTTResult struct {
	PacketBytes uint32       `json:"packetBytes"` // IP packet that crossed the path with "don't fragment" set
	RTTMinMs    float64      `json:"rttMinMs"`
	RTTAvgMs    float64      `json:"rttAvgMs"`
	RTTMaxMs    float64      `json:"rttMaxMs"`
	BDPBytes    uint64       `json:"bdpBytes"` // the window that fills the path at the target rate
	FramesTx    uint64       `json:"framesTx"`
	RTTSamples  uint64       `json:"rttSamples"` // frames timed; the RTTs are 0 without any
	Untimed     uint64       `json:"untimed"`    // frames back whose RTT could not be taken
	Limits      PathRTTMarks `json:"limits"`
	// Method says what was sent and what the figures are.
	Method string `json:"method"`
}

// PathThroughputResult is what the path did at the target rate. Rates are of
// segment payload.
type PathThroughputResult struct {
	Path              PathRTTResult `json:"path"`
	TargetRateMbps    float64       `json:"targetRateMbps"`
	OfferedRateMbps   float64       `json:"offeredRateMbps"`
	DeliveredRateMbps float64       `json:"deliveredRateMbps"`
	WindowLimitMbps   float64       `json:"windowLimitMbps"` // streams * window / baseline RTT; 0 for no limit
	FramesTx          uint64        `json:"framesTx"`
	FramesRx          uint64        `json:"framesRx"`
	DeliveryPct       float64       `json:"deliveryPct"`
	LoadedRTTAvgMs    float64       `json:"loadedRTTAvgMs"`
	RTTRisePct        float64       `json:"rttRisePct"` // of the loaded RTT over the baseline
	TestDurationMs    uint32        `json:"testDurationMs"`
	GeneratorLimited  bool          `json:"generatorLimited"` // the test master could not offer the target
	HostExplains      bool          `json:"hostExplains"`     // what was missed could be this computer's own doing
	Limits            PathMarks     `json:"limits"`
	// Method says what was sent and what the figures are.
	Method string `json:"method"`
}

// ProbeConfig holds the parameters of the UDP probe.
type ProbeConfig struct {
	FrameSize  uint32
	Count      uint32 // frames to send
	IntervalMs uint32 // one frame every this long
}

// ProbeResult is what came back of the probes, and how long it took.
type ProbeResult struct {
	FramesSent     uint64  `json:"framesSent"`
	FramesReceived uint64  `json:"framesReceived"`
	FramesLost     uint64  `json:"framesLost"`
	LossPct        float64 `json:"lossPct"`
	RTTSamples     uint64  `json:"rttSamples"` // frames timed; the RTTs are 0 without any
	Untimed        uint64  `json:"untimed"`    // frames back whose RTT could not be taken
	RTTMinUs       float64 `json:"rttMinUs"`
	RTTAvgUs       float64 `json:"rttAvgUs"`
	RTTMaxUs       float64 `json:"rttMaxUs"`
	RTTRangeUs     float64 `json:"rttRangeUs"` // maximum less minimum
	// Method says what was sent and what the figures are.
	Method string `json:"method"`
}

// MEF configuration and results

// MEFConfig holds the MEF/Y.1564 service-attribute configuration for a
// step-load service activation test: the CIR and the frame-delay,
// delay-range and loss thresholds that gate pass/fail.
type MEFConfig struct {
	ServiceID         string
	CIRMbps           float64
	MFDThresholdUs    float64
	FDRThresholdUs    float64
	FLRThresholdPct   float64
	ConfigDurationSec uint32
	PerfDurationSec   uint32
	FrameSize         uint32 // 0 is the dataplane default, 1518
}

// MEFStepResult is the outcome of a single load step in the MEF/Y.1564
// step-load test.
type MEFStepResult struct {
	StepPct uint32 `json:"stepPct"`
	// Rates are information rates: frame bits, without preamble or gap.
	TargetRateMbps   float64 `json:"targetRateMbps"`
	OfferedRateMbps  float64 `json:"offeredRateMbps"`
	ReceivedRateMbps float64 `json:"receivedRateMbps"`
	GeneratorLimited bool    `json:"generatorLimited"` // the test master sent under 99 % of the target
	HostExplains     bool    `json:"hostExplains"`     // what was missed could be this computer's own doing
	// Method says what the rates count.
	Method         string       `json:"method"`
	FramesTx       uint64       `json:"framesTx"`
	FramesRx       uint64       `json:"framesRx"`
	MFDUs          float64      `json:"mfdUs"`
	FDMinUs        float64      `json:"fdMinUs"`
	FDMaxUs        float64      `json:"fdMaxUs"`
	FDRUs          float64      `json:"fdrUs"`
	FramesTimed    uint64       `json:"framesTimed"`   // frames whose delay was taken
	FramesUntimed  uint64       `json:"framesUntimed"` // frames back whose delay could not be taken
	FLRPct         float64      `json:"flrPct"`
	Limits         ServiceMarks `json:"limits"`
	HostStallMaxMs float64      `json:"hostStallMaxMs"`
	// FirstAttempt is what was measured before the step was repeated; nil when it was not.
	FirstAttempt *FirstAttempt `json:"firstAttempt,omitempty"`
}

// MEFConfigResult is the overall outcome of the MEF/Y.1564 configuration
// test: the step results.
type MEFConfigResult struct {
	ServiceID string           `json:"serviceId"`
	Steps     [4]MEFStepResult `json:"steps"`
	NumSteps  uint32           `json:"numSteps"`
}

// MEFPerfResult is the outcome of the MEF/Y.1564 sustained performance test
// run at the target rate for DurationSec.
type MEFPerfResult struct {
	ServiceID   string `json:"serviceId"`
	DurationSec uint32 `json:"durationSec"`
	FramesTx    uint64 `json:"framesTx"`
	FramesRx    uint64 `json:"framesRx"`
	// Rates are information rates: frame bits, without preamble or gap.
	TargetRateMbps   float64      `json:"targetRateMbps"`
	OfferedRateMbps  float64      `json:"offeredRateMbps"`
	ReceivedRateMbps float64      `json:"receivedRateMbps"`
	GeneratorLimited bool         `json:"generatorLimited"` // the test master sent under 99 % of the target
	HostExplains     bool         `json:"hostExplains"`     // what was missed could be this computer's own doing
	FDMinUs          float64      `json:"fdMinUs"`
	MFDUs            float64      `json:"mfdUs"`
	FDMaxUs          float64      `json:"fdMaxUs"`
	FDRUs            float64      `json:"fdrUs"`
	FramesTimed      uint64       `json:"framesTimed"`   // frames whose delay was taken
	FramesUntimed    uint64       `json:"framesUntimed"` // frames back whose delay could not be taken
	FLRPct           float64      `json:"flrPct"`
	Limits           ServiceMarks `json:"limits"`
	// Method says how the delay figures were taken and what they are.
	Method         string  `json:"method"`
	HostStallMaxMs float64 `json:"hostStallMaxMs"`
}

// TSN configuration and results

// TSNConfig holds the parameters of a TSN round-trip latency test.
type TSNConfig struct {
	DurationSec        uint32
	WarmupSec          uint32
	FrameSize          uint32
	MaxLatencyNs       uint32
	MaxMeanDeviationNs uint32
	MaxLossPct         float64
}

// TSNLatencyResult is the round-trip latency measured by a TSN test.
type TSNLatencyResult struct {
	Samples            uint64  `json:"samples"`            // frames timed
	Untimed            uint64  `json:"untimed"`            // frames back whose latency could not be taken
	PercentileErrorPct float64 `json:"percentileErrorPct"` // how high Latency99Ns and Latency999Ns can read
	LatencyMinNs       float64 `json:"latencyMinNs"`
	LatencyAvgNs       float64 `json:"latencyAvgNs"`
	LatencyMaxNs       float64 `json:"latencyMaxNs"`
	Latency99Ns        float64 `json:"latency99Ns"`
	Latency999Ns       float64 `json:"latency999Ns"`
	MeanDeviationNs    float64 `json:"meanDeviationNs"`
	// The load the limits were to be tested at and the load that was sent, in
	// percent of line rate.
	TargetLoadPct    float64  `json:"targetLoadPct"`
	OfferedLoadPct   float64  `json:"offeredLoadPct"`
	GeneratorLimited bool     `json:"generatorLimited"` // this computer fell short of the target
	HostExplains     bool     `json:"hostExplains"`     // what was missed could be this computer's own doing
	FramesTx         uint64   `json:"framesTx"`
	FramesRx         uint64   `json:"framesRx"`
	LossPct          float64  `json:"lossPct"`
	Limits           TSNMarks `json:"limits"`
}

// Traffic generation configuration

// TrafficGenConfig holds raw traffic-generation parameters (frame size, rate,
// timing, stream id) used independent of any specific RFC/ITU-T test. The
// generator has no burst pacing or VLAN tagging, so neither is offered.
type TrafficGenConfig struct {
	FrameSize   uint32
	RatePct     float64
	DurationSec uint32
	WarmupSec   uint32
	StreamID    uint32
}

// Traffic generation result

// TrafficGenResult is the outcome of a raw traffic-generation run: packets
// and bytes sent/received, achieved rate, and loss.
type TrafficGenResult struct {
	PacketsSent  uint64  `json:"packetsSent"`
	PacketsRecv  uint64  `json:"packetsRecv"`
	BytesSent    uint64  `json:"bytesSent"`
	LossPct      float64 `json:"lossPct"`
	ElapsedSec   float64 `json:"elapsedSec"`
	AchievedPPS  float64 `json:"achievedPPS"`
	AchievedMbps float64 `json:"achievedMbps"`
}

// Stats for real-time monitoring.
type Stats struct {
	TxPackets   uint64
	TxBytes     uint64
	RxPackets   uint64
	RxBytes     uint64
	CurrentRate float64
	Progress    float64
	Timestamp   time.Time
}

// =============================================================================
// Wrapper types and functions for CLI integration
// =============================================================================

// ThroughputResultCLI wraps the throughput test result for CLI.
type ThroughputResultCLI struct {
	FrameSize        uint32  `json:"frameSize"`    // 0 for a mixed-size stream
	AvgFrameSize     float64 `json:"avgFrameSize"` // FrameSize, or the mix's mean frame size
	MaxRatePct       float64 `json:"maxRatePct"`
	MaxRateMbps      float64 `json:"maxRateMbps"`
	MaxRatePPS       float64 `json:"maxRatePPS"`
	OfferedRatePct   float64 `json:"offeredRatePct"`
	GeneratorLimited bool    `json:"generatorLimited"`
	Iterations       uint32  `json:"iterations"`
}

// LatencyResultCLI wraps the latency test result for CLI.
type LatencyResultCLI struct {
	FrameSize    uint32  `json:"frameSize"`    // 0 for a mixed-size stream
	AvgFrameSize float64 `json:"avgFrameSize"` // FrameSize, or the mix's mean frame size
	// LoadPct is the load level as a percentage of the measured throughput.
	LoadPct float64 `json:"loadPct"`
	// OfferedRatePct is the rate actually offered, as a percentage of line rate.
	OfferedRatePct float64      `json:"offeredRatePct"`
	SentPct        float64      `json:"sentPct"`   // what was sent, as a percentage of line rate
	SentShort      bool         `json:"sentShort"` // this computer did not send all of the offered load
	Latency        LatencyStats `json:"latency"`
	// HostMeanNs and HostMaxNs are what this computer can have added to the mean and to
	// the maximum itself, by frames that stood at its card and replies it read late.
	HostMeanNs float64 `json:"hostMeanNs"`
	HostMaxNs  float64 `json:"hostMaxNs"`
}

// FrameLossResultCLI wraps the frame loss test result for CLI.
type FrameLossResultCLI struct {
	FrameSize   uint32  `json:"frameSize"`
	OfferedPct  float64 `json:"offeredPct"`
	FramesTx    uint64  `json:"framesTx"`
	FramesRx    uint64  `json:"framesRx"`
	LossPct     float64 `json:"lossPct"`
	SentPct     float64 `json:"sentPct"`     // what was sent, as a percentage of line rate
	HostLossPct float64 `json:"hostLossPct"` // the part of LossPct this computer could have caused
	SentShort   bool    `json:"sentShort"`   // this computer did not send all of the offered load
}

// BackToBackResultCLI is the longest burst that came back whole (RFC 2544
// section 26.4), over the trials.
type BackToBackResultCLI struct {
	FrameSize          uint32  `json:"frameSize"`
	MeanBurstFrames    float64 `json:"meanBurstFrames"`
	MinBurstFrames     uint64  `json:"minBurstFrames"`
	MaxBurstFrames     uint64  `json:"maxBurstFrames"`
	LongestTriedFrames uint64  `json:"longestTriedFrames"` // two seconds at line rate; a mean of this is a lower bound
	Trials             uint32  `json:"trials"`
	// TrialsWithout is how many of the trials asked for gave no figure: the test ends with the first.
	TrialsWithout    uint32 `json:"trialsWithout"`
	FramesSent       uint64 `json:"framesSent"`
	FramesReceived   uint64 `json:"framesReceived"`
	HostDrops        uint64 `json:"hostDrops"`        // lost in this computer's own socket
	GeneratorLimited bool   `json:"generatorLimited"` // pauses left next to nothing of what came back whole
	// LowerBound says that the figures are at least so many frames: more came back, but
	// this computer's pauses had helped the device.
	LowerBound bool `json:"lowerBound"`
	// NearLineRate says that no pause but the difference between two clocks caused that, or
	// left no figure at all: the device forwards so close to line rate that its limit cannot be told.
	NearLineRate bool    `json:"nearLineRate"`
	LineSharePct float64 `json:"lineSharePct"`
	// BurstsResent counts bursts sent again because this computer paused in them.
	BurstsResent uint32 `json:"burstsResent"`
	// EarlyLossFrame is the number, from 1, of a frame that another burst lost long before
	// MaxBurstFrames. Something other than a full buffer lost it. It is 0 if there is none.
	EarlyLossFrame uint64 `json:"earlyLossFrame"`
	// Method says what was sent and what the figures are.
	Method string `json:"method"`
}

// RecoveryResultCLI is the time from the instant the rate dropped to the last
// frame lost after it (RFC 2544 section 26.5).
type RecoveryResultCLI struct {
	FrameSize       uint32  `json:"frameSize"`
	ThroughputPct   float64 `json:"throughputPct"` // measured first; 0 when none was found
	OverloadRatePct float64 `json:"overloadRatePct"`
	ReducedRatePct  float64 `json:"reducedRatePct"`
	OverloadSec     uint32  `json:"overloadSec"`
	WatchSec        uint32  `json:"watchSec"` // how long the reduced rate ran
	RecoveryTimeMs  float64 `json:"recoveryTimeMs"`
	RecoveryMinMs   float64 `json:"recoveryMinMs"`
	RecoveryMaxMs   float64 `json:"recoveryMaxMs"`
	// ResolutionMs is the longest time between two sends at the reduced rate, with the
	// longest that frames stood at this computer's card: a recovery may have taken up to this much longer than it reads.
	ResolutionMs     float64 `json:"resolutionMs"`
	Trials           uint32  `json:"trials"`
	Unrecovered      uint32  `json:"unrecovered"` // trials still losing frames when they ended
	FramesSent       uint64  `json:"framesSent"`
	FramesReceived   uint64  `json:"framesReceived"`
	HostDrops        uint64  `json:"hostDrops"`
	GeneratorLimited bool    `json:"generatorLimited"`
	// Paused says that this computer stood still while the device recovered, so there is
	// no time to give.
	Paused bool   `json:"paused"`
	Method string `json:"method"`
}

// ResetResultCLI is the time between the last frame forwarded before a reset
// and the first after it (RFC 2544 section 26.6).
type ResetResultCLI struct {
	FrameSize     uint32  `json:"frameSize"`
	ThroughputPct float64 `json:"throughputPct"`
	ResetSeen     bool    `json:"resetSeen"`
	Resumed       bool    `json:"resumed"`
	LongestGapMs  float64 `json:"longestGapMs"` // the reset time, when a reset was seen
	// ResolutionMs is the longest time between two sends: the outage may have
	// been up to twice this shorter than it reads.
	ResolutionMs     float64 `json:"resolutionMs"`
	FramesSent       uint64  `json:"framesSent"`
	FramesReceived   uint64  `json:"framesReceived"`
	FramesLost       uint64  `json:"framesLost"`
	HostDrops        uint64  `json:"hostDrops"`
	GeneratorLimited bool    `json:"generatorLimited"`
	Method           string  `json:"method"`
}
