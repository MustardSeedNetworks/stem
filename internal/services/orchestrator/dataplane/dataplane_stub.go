//go:build !cgo || !linux

// Package dataplane provides CGO bindings to the C test master dataplane.
//
// This file contains stub implementations for non-CGO or non-Linux builds.
// The actual test execution requires CGO and Linux for packet generation.
package dataplane

import (
	"context"
	"fmt"
	"time"

	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/platform"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// TestType represents the type of test to execute.
type TestType int

// Test type constants for RFC 2544 and Y.1564 tests.
const (
	TestThroughput     TestType = iota // RFC 2544 throughput test.
	TestLatency                        // RFC 2544 latency test.
	TestFrameLoss                      // RFC 2544 frame loss test.
	TestBackToBack                     // RFC 2544 back-to-back test.
	TestSystemRecovery                 // RFC 2544 system recovery test.
	TestReset                          // RFC 2544 reset test.
)

// TestState represents the current state of a test execution.
type TestState int

// Test state constants.
const (
	StateIdle      TestState = iota // Test not started.
	StateRunning                    // Test in progress.
	StateCompleted                  // Test completed successfully.
	StateFailed                     // Test failed.
	StateCancelled                  // Test was cancelled.
)

// LatencyStats holds latency measurement statistics in nanoseconds.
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

// ThroughputResult holds RFC 2544 throughput test results. MaxRate* are
// measurements of what the generator put on the wire; OfferedRatePct is the
// rate the search settled on (#1233).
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

// FrameLossPoint holds a single data point from frame loss rate testing.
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

// LatencyResult holds RFC 2544 latency test results.
type LatencyResult struct {
	FrameSize      uint32
	OfferedRatePct float64
	SentRatePct    float64
	SentShort      bool // this computer did not send all of the offered load
	Latency        LatencyStats
	HostMeanNs     float64 // what this computer can have added to the average
	HostMaxNs      float64 // and to the maximum
}

// Y1564SLA holds Y.1564 Service Level Agreement parameters.
type Y1564SLA struct {
	CIRMbps         float64
	EIRMbps         float64 // 0 for none
	FDThresholdMs   float64
	FDVThresholdMs  float64
	FLRThresholdPct float64
}

// Y1564Service holds Y.1564 service configuration.
type Y1564Service struct {
	ServiceID   uint32
	ServiceName string
	SLA         Y1564SLA
	FrameSize   uint32
	Emix        []modtypes.FrameMixEntry // a mixed-size stream instead of FrameSize
	Enabled     bool
	Policing    bool // also check that a policer caps the service
}

// Y1564StepResult holds results for a single Y.1564 configuration test step.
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

// Y1564ConfigResult holds Y.1564 configuration test results.
type Y1564ConfigResult struct {
	ServiceID uint32             `json:"serviceId"`
	Steps     [4]Y1564StepResult `json:"steps"`
	Excess    *Y1564RateCheck    `json:"excess,omitempty"`   // CIR + EIR; nil when it did not run
	Policing  *Y1564RateCheck    `json:"policing,omitempty"` // above CIR + EIR; nil when it did not run
}

// Y1564PerfResult holds Y.1564 performance test results.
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

// Traffic generation configuration and results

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

// Context holds the test execution context and state.
type Context struct {
	frameSize uint32
	frameMix  []modtypes.FrameMixEntry
}

// Stats holds real-time test execution statistics.
type Stats struct {
	TxPackets   uint64
	TxBytes     uint64
	RxPackets   uint64
	RxBytes     uint64
	CurrentRate float64
	Progress    float64
	Timestamp   time.Time
}

// ThroughputResultCLI holds throughput test results for CLI output.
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

// LatencyResultCLI holds latency test results for CLI output.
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

// FrameLossResultCLI holds frame loss test results for CLI output.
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

// newPlatformError creates a detailed error about platform requirements.
func newPlatformError() error {
	// In the stub build, platform is always unsupported.
	// Check provides detailed requirements info.
	err := platform.CheckDataplaneSupport()
	if err != nil {
		return fmt.Errorf("dataplane unavailable: %w", err)
	}
	// Fallback should never happen in stub build.
	return &platform.Error{
		Info:    platform.Detect(),
		Message: "dataplane stub: CGO or Linux required for test execution",
	}
}

// ErrNotSupported is returned when CGO dataplane is not available.
// It provides detailed platform requirements and suggestions.
var ErrNotSupported = newPlatformError()

// NewContext creates a new test context for the given interface (stub).
func NewContext(_ string) (*Context, error) {
	return nil, ErrNotSupported
}

// NewTestContext creates a test context for unit testing purposes.
// Unlike NewContext, this returns a valid (but non-functional) Context
// that can be used to test code paths that require a non-nil context.
// All test execution methods will still return ErrNotSupported.
func NewTestContext() *Context {
	return &Context{}
}

// New creates a new test context with the given configuration (stub).
func New(_ Config) (*Context, error) {
	return nil, ErrNotSupported
}

// PacketPath reports that this edition has no packet path (stub).
func (c *Context) PacketPath() (packetpath.PacketPath, bool) {
	return packetpath.NotBuilt(), true
}

// MarksSeen has nothing to compare (stub).
func (c *Context) MarksSeen() modtypes.MarksSeen { return modtypes.MarksSeen{} }

// ServiceMarksSeen is empty: no frame was sent (stub).
func (c *Context) ServiceMarksSeen(uint32) modtypes.MarksSeen { return modtypes.MarksSeen{} }

// Configure applies configuration to the context (stub).
func (c *Context) Configure(_ *Config) error {
	return ErrNotSupported
}

// Run starts test execution (stub).
func (c *Context) Run() error {
	return ErrNotSupported
}

// Cancel stops the running test (stub).
func (c *Context) Cancel() {}

// State returns the current test state (stub).
func (c *Context) State() TestState {
	return StateIdle
}

// Close releases context resources (stub).
func (c *Context) Close() {}

// SetFrameSize sets the frame size for test execution.
func (c *Context) SetFrameSize(frameSize uint32) {
	if c != nil {
		c.frameSize = frameSize
	}
}

// SetFrameMix replaces the frame size with a mixed-size stream; nil restores
// the fixed size.
func (c *Context) SetFrameMix(mix []modtypes.FrameMixEntry) {
	if c != nil {
		c.frameMix = mix
	}
}

// RunThroughputTest executes RFC 2544 throughput test (stub).
func (c *Context) RunThroughputTest() (*ThroughputResultCLI, error) {
	return nil, ErrNotSupported
}

// RunLatencyTest executes RFC 2544 latency test at specified load levels (stub).
func (c *Context) RunLatencyTest(_ []float64) (LatencyResults, error) {
	return nil, ErrNotSupported
}

// RunFrameLossTest executes RFC 2544 frame loss rate test (stub).
func (c *Context) RunFrameLossTest() (FrameLossResults, error) {
	return nil, ErrNotSupported
}

// RunBackToBackTest executes RFC 2544 back-to-back frames test (stub).
func (c *Context) RunBackToBackTest(uint32) (*BackToBackResultCLI, error) {
	return nil, ErrNotSupported
}

// RunSystemRecoveryTest executes RFC 2544 system recovery test (stub).
func (c *Context) RunSystemRecoveryTest(uint32) (*RecoveryResultCLI, error) {
	return nil, ErrNotSupported
}

// RunResetTest executes RFC 2544 reset test (stub).
func (c *Context) RunResetTest() (*ResetResultCLI, error) {
	return nil, ErrNotSupported
}

// RunY1564ConfigTest executes Y.1564 configuration test (stub).
func (c *Context) RunY1564ConfigTest(_ *Y1564Service) (*Y1564ConfigResult, error) {
	return nil, ErrNotSupported
}

// RunY1564PerfTest executes Y.1564 performance test (stub).
func (c *Context) RunY1564PerfTest(_ []*Y1564Service, _ uint32) ([]*Y1564PerfResult, error) {
	return nil, ErrNotSupported
}

// RunRFC2889ForwardingTest executes RFC 2889 forwarding test (stub).
func (c *Context) RunRFC2889ForwardingTest(_ *RFC2889Config) (*RFC2889ForwardingResult, error) {
	return nil, ErrNotSupported
}

// RunRFC2889BroadcastTest executes the RFC 2889 broadcast test (stub).
func (c *Context) RunRFC2889BroadcastTest(_ *RFC2889Config, _ [16]byte) (*RFC2889BroadcastResult, error) {
	return nil, ErrNotSupported
}

// RunPathCheckRTTTest checks the path's baseline RTT (stub).
func (c *Context) RunPathCheckRTTTest(_ *PathCheckConfig) (*PathRTTResult, error) {
	return nil, ErrNotSupported
}

// RunPathCheckThroughputTest checks the path at the target rate (stub).
func (c *Context) RunPathCheckThroughputTest(_ *PathCheckConfig) (*PathThroughputResult, error) {
	return nil, ErrNotSupported
}

// RunMEFConfigTest executes MEF config test (stub).
func (c *Context) RunMEFConfigTest(_ *MEFConfig) (*MEFConfigResult, error) {
	return nil, ErrNotSupported
}

// RunMEFPerfTest executes MEF performance test (stub).
func (c *Context) RunMEFPerfTest(_ *MEFConfig) (*MEFPerfResult, error) {
	return nil, ErrNotSupported
}

// RunMEFFullTest executes MEF full test (stub).
func (c *Context) RunMEFFullTest(_ *MEFConfig) (*MEFConfigResult, *MEFPerfResult, error) {
	return nil, nil, ErrNotSupported
}

// RunTSNLatencyTest executes TSN latency test (stub).
func (c *Context) RunTSNLatencyTest(_ *TSNConfig) (*TSNLatencyResult, error) {
	return nil, ErrNotSupported
}

// RunCustomStreamTest executes custom traffic generation (stub).
func (c *Context) RunCustomStreamTest(_ *TrafficGenConfig) (*TrafficGenResult, error) {
	return nil, ErrNotSupported
}

// RunIntegrityTrial compares what comes back with what was sent (stub).
func (c *Context) RunIntegrityTrial(_ *IntegrityConfig) (*IntegrityResult, error) {
	return nil, ErrNotSupported
}

// GetLineRate returns the line rate for an interface (stub).
func GetLineRate(_ string) uint64 {
	return 0
}

// CalcPPS calculates packets per second for given line rate and frame size (stub).
func CalcPPS(_ uint64, _ uint32) uint64 {
	return 0
}

// LineRateBps is 0: a build with no dataplane asks no driver (stub).
func LineRateBps(string) uint64 { return 0 }

// WatchPort finds nothing: no test runs in this build.
func WatchPort(string) func() error { return func() error { return nil } }

// RunProbeTest sends UDP probes (stub).
func (c *Context) RunProbeTest(_ *ProbeConfig) (*ProbeResult, error) {
	return nil, ErrNotSupported
}

// FarEnd is the reflector's half of a two-way trial (stub).
type FarEnd struct{}

// RunTwoWayTrial runs no trial (stub).
func (c *Context) RunTwoWayTrial([16]byte, *TwoWayTrial) (*TwoWayOutcome, error) {
	return nil, ErrNotSupported
}

// TwoWayFramesHeard is of no trial (stub).
func (c *Context) TwoWayFramesHeard() (uint64, uint64) { return 0, 0 }

// OpenFarEnd opens nothing in this build (stub).
func OpenFarEnd(*FarEndConfig) (*FarEnd, error) { return nil, ErrNotSupported }

// Run runs no trial (stub).
func (f *FarEnd) Run(context.Context, *TwoWayTrial) (*TwoWayOutcome, error) {
	return nil, ErrNotSupported
}

// Progress is of no trial (stub).
func (f *FarEnd) Progress() (uint64, uint64) { return 0, 0 }

// Close has nothing to let go of (stub).
func (f *FarEnd) Close() error { return nil }

// Released is closed at once: nothing is held (stub).
func (f *FarEnd) Released() <-chan struct{} {
	released := make(chan struct{})
	close(released)
	return released
}
