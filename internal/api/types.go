// SPDX-License-Identifier: BUSL-1.1

package api

import (
	"time"

	"github.com/MustardSeedNetworks/roots/pkg/apierr"
	fndlicense "github.com/MustardSeedNetworks/roots/pkg/license"
	"github.com/MustardSeedNetworks/roots/pkg/release"
	"github.com/MustardSeedNetworks/roots/pkg/update"

	"github.com/MustardSeedNetworks/stem/internal/i18n"
	"github.com/MustardSeedNetworks/stem/internal/linkspeed"
	"github.com/MustardSeedNetworks/stem/internal/packetpath"
	"github.com/MustardSeedNetworks/stem/internal/services/modtypes"
)

// Configuration constants.
const (
	DefaultPortFilter = 3842
	DefaultOUIFilter  = ""
	DefaultProfile    = "all"
)

// Status constants for test execution state. schema.go narrows the generated
// JSON Schema — and through it the TypeScript the UI reads — to exactly these
// values.
const (
	statusIdle      = "idle"
	statusStarting  = "starting"
	statusRunning   = "running"
	statusCompleted = "completed"
	statusError     = "error"
	statusStopped   = "stopped"
	statusCancelled = "cancelled"
)

// moduleReflector is the one module name the API layer special-cases (it has a
// distinct lifecycle and is dispatched directly, not via the registry's executor
// factory). The other module names live with their modules in internal/services.
const moduleReflector = "reflector"

// Operating mode constants.
const (
	modeReflector  = "reflector"
	modeTestMaster = "test_master"
)

// Test type constants. These are the names the module registry indexes, which
// are standard-qualified — the CLI's shorter vocabulary ("throughput") is its
// own dispatch table and is not what the API speaks (#1069).
const (
	testTypeReflect = "reflect"
)

// StatusResponse for simple status messages.
type StatusResponse struct {
	Status string `json:"status"`
	// Warning is a part of the action that did not take, such as a saved
	// setting that will not survive a restart. Empty when all of it took.
	Warning string `json:"warning,omitempty"`
}

// ModeResponse for mode queries.
type ModeResponse struct {
	Mode string `json:"mode"`
}

// ModeUpdateResponse for mode updates.
//
// Status is "updated" when the mode actually changed and "unchanged"
// when a POST asked for the mode the server was already in. Previous
// is always the mode the server was in before this request; when
// Status == "unchanged" it equals Mode.
type ModeUpdateResponse struct {
	Status   string `json:"status"`
	Mode     string `json:"mode"`
	Previous string `json:"previous"`
	// NotSaved means that the role holds only until Stem restarts, because Stem cannot use
	// the file with the reflector's settings.
	NotSaved bool `json:"notSaved,omitempty"`
}

// SettingsResponse for settings queries.
type SettingsResponse struct {
	Mode      string `json:"mode"`
	Interface string `json:"interface"`
	Theme     string `json:"theme"`
}

// SettingsUpdate for settings POST requests.
type SettingsUpdate struct {
	Interface string `json:"interface,omitempty"`
	Theme     string `json:"theme,omitempty"`
}

// UpdateSettings is the persisted update choice (ADR-0012): off, check and
// notify, or install automatically. Checking is the default; the first-run
// setup records the operator's on or off. Source is where releases come
// from; only `stem update --source ...` changes it.
//
// Mode is null when the saved settings file was refused: nothing calls
// out until an administrator chooses a mode, which replaces the file.
type UpdateSettings struct {
	Mode   *update.Mode `json:"mode"   jsonschema:"nullable,enum=off,enum=check,enum=automatic"`
	Source string       `json:"source"`
}

// UpdateSettingsRequest changes the update mode.
type UpdateSettingsRequest struct {
	Mode update.Mode `json:"mode" validate:"required,oneof=off check automatic"`
}

// UpdateRollbackRequest names the version the administrator was shown.
type UpdateRollbackRequest struct {
	Version string `json:"version" validate:"required"`
}

// UpdateState is everything the Settings notice shows. Availability is null
// while updates are off or before the first check; LastAttempt is null until
// the update verb has run once; Rollback is null unless the last update can
// be rolled back. Undone is a newer release whose update failed and was undone.
// PendingAction is the request waiting for
// the verb, if any. RunActive is a test or reflector run, which an install
// waits for rather than stopping, and which refuses a rollback.
type UpdateState struct {
	Settings     UpdateSettings       `json:"settings"`
	Availability *update.Availability `json:"availability" jsonschema:"nullable"`
	LastAttempt  *update.Status       `json:"lastAttempt"  jsonschema:"nullable"`
	// CutShort is an attempt that began and never ended, by a power failure say.
	CutShort bool `json:"cutShort"`
	// Waiting is an attempt that is not finished yet but goes on by itself. The
	// attempt's error says why.
	Waiting       bool                  `json:"waiting"`
	Rollback      *update.RollbackPoint `json:"rollback"      jsonschema:"nullable"`
	Undone        *UndoneUpdate         `json:"undone"        jsonschema:"nullable"`
	PendingAction *update.Action        `json:"pendingAction" jsonschema:"nullable,enum=install,enum=rollback"`
	RunActive     bool                  `json:"runActive"`
	// WaitingFor says why a pending install has not run: the reflector holds
	// the run lock. reflector_in_use: it installs once the reflector has been
	// idle for a minute.
	WaitingFor *UpdateWait `json:"waitingFor" jsonschema:"nullable,enum=reflector_in_use"`
	// Updater is why Install or Roll back would not start now, or did not start the
	// last time; null while the updater is ready.
	Updater *UpdaterDown `json:"updater" jsonschema:"nullable"`
}

// UpdaterDown is why what runs the updater on this host takes no request, and
// what helps. Name is the systemd unit, launchd job or scheduled task. Fix is the
// command that switches it on or starts it again, empty where only the package
// helps; Log shows why it failed. Both run in Shell.
type UpdaterDown struct {
	State string `json:"state"           jsonschema:"enum=missing,enum=off,enum=failed"`
	Name  string `json:"name"`
	Fix   string `json:"fix,omitempty"`
	Log   string `json:"log,omitempty"`
	Shell string `json:"shell,omitempty" jsonschema:"enum=posix,enum=powershell-admin"`
}

// UndoneUpdate is a newer release whose update was undone. Held is whether
// automatic runs leave it alone now; without Until they do so until a newer
// release is out, or for no_room until Room bytes are free. While updates are off
// nothing is held.
type UndoneUpdate struct {
	Version string     `json:"version"`
	At      time.Time  `json:"at"`
	Cause   string     `json:"cause"           jsonschema:"enum=start_limit,enum=start_silent,enum=cut_short,enum=no_room,enum=failed"`
	Held    bool       `json:"held"`
	Until   *time.Time `json:"until,omitempty"`
	Room    uint64     `json:"room,omitempty"`
}

// UpdateUndoneLog is the last lines the undone release wrote to its log, oldest
// first, as plain text: never render them as HTML. It is empty when none were
// kept, which is always so on Windows.
type UpdateUndoneLog struct {
	Lines []string `json:"lines"`
}

// UpdateWait is what a pending install waits for.
type UpdateWait string

const waitReflectorInUse UpdateWait = "reflector_in_use"

// UpdateChangelog is the release notes between the running version and
// Target, newest first. Body is the source's unsigned text: render it as
// text. Notes is empty for a mirror or directory source, which publishes
// none; NotesURL then links the release page when there is one.
type UpdateChangelog struct {
	Target   string          `json:"target"`
	Notes    []release.Notes `json:"notes"`
	NotesURL string          `json:"notesUrl,omitempty"`
}

// HealthResponse for health checks.
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Product string `json:"product"`
	Company string `json:"company"`
	Uptime  int64  `json:"uptime"`
}

// TrialStatusResponse for trial queries.
type TrialStatusResponse struct {
	Active        bool `json:"active"`
	DaysRemaining int  `json:"daysRemaining,omitempty"`
}

// TestStartRequest starts an ordered run plan.
type TestStartRequest struct {
	Interface string            `json:"interface,omitempty"`
	Peer      string            `json:"peer,omitempty"`
	PeerPort  uint16            `json:"peerPort,omitempty"`
	Profile   string            `json:"profile,omitempty"` // reflector profile
	Tests     []TestStepRequest `json:"tests"               jsonschema:"required"`

	// Reflector is a reflector run's own filters, which nothing records.
	// Without it the run uses the saved ones.
	Reflector *ReflectorFilters `json:"reflector,omitempty"`
}

// ReflectorFilters narrows what one reflector run answers. An empty field
// uses the profile's default.
type ReflectorFilters struct {
	OUIFilter  string `json:"ouiFilter,omitempty"`
	PortFilter int    `json:"portFilter,omitempty"`
}

// TestStepRequest is one immutable configuration snapshot in a run plan.
type TestStepRequest struct {
	TestType string      `json:"testType"         validate:"required" jsonschema:"required"`
	Config   *TestConfig `json:"config,omitempty"`
}

// TestConfig contains all module-specific configurations.
type TestConfig struct {
	RFC2544    *RFC2544TestConfig    `json:"rfc2544,omitempty"`
	RFC2889    *RFC2889TestConfig    `json:"rfc2889,omitempty"`
	PathCheck  *PathCheckTestConfig  `json:"pathCheck,omitempty"`
	RFC6349    *RFC6349TestConfig    `json:"rfc6349,omitempty"`
	TwoWay     *TwoWayTestConfig     `json:"twoWay,omitempty"`
	Y1564      *Y1564TestConfig      `json:"y1564,omitempty"`
	Probe      *ProbeTestConfig      `json:"probe,omitempty"`
	TSN        *TSNTestConfig        `json:"tsn,omitempty"`
	TrafficGen *TrafficGenTestConfig `json:"trafficGen,omitempty"`
}

// MarkSettings mark a test's frames for the network: with a VLAN tag, a DSCP value, or both.
type MarkSettings struct {
	VLANID       uint16 `json:"vlanId,omitempty"`       // 1 to 4094; 0 sends the frames without a tag
	VLANPriority uint8  `json:"vlanPriority,omitempty"` // 0 to 7
	// VLANSource is this computer's IPv4 address in the VLAN. A port that has an
	// interface on the VLAN needs none.
	VLANSource string `json:"vlanSource,omitempty"`
	// DSCP is the class in the IPv4 header, 0 to 63. Without it the frames carry 0, and
	// nothing is compared.
	DSCP *uint8 `json:"dscp,omitempty"`
}

// RFC2544TestConfig matches frontend RFC2544Config.
type RFC2544TestConfig struct {
	MarkSettings

	Duration   int      `json:"duration,omitzero"`   // seconds
	FrameSizes []uint32 `json:"frameSizes,omitzero"` // frame sizes to test
	// Imix adds one mixed-size stream, measured after FrameSizes as a row
	// labelled IMIX (rfc2544_throughput and rfc2544_latency only).
	Imix       []modtypes.FrameMixEntry `json:"imix,omitempty"`
	Resolution float64                  `json:"resolution,omitzero"` // binary search resolution %
	MaxLoss    float64                  `json:"maxLoss"`             // max acceptable loss %
	Warmup     int                      `json:"warmup"`              // warmup seconds
	Trials     int                      `json:"trials,omitzero"`     // trials per test point
	StepSize   float64                  `json:"stepSize,omitzero"`   // frame loss load step %; 0 is the default, 10
}

// RFC2889TestConfig matches frontend RFC2889Config.
type RFC2889TestConfig struct {
	MarkSettings

	FrameSize      uint32  `json:"frameSize"`
	Duration       uint32  `json:"duration,omitzero"`
	Warmup         uint32  `json:"warmup"`
	AcceptableLoss float64 `json:"acceptableLoss"`
}

// RFC6349TestConfig is the TCP throughput test's settings.
type RFC6349TestConfig struct {
	BottleneckMbps float64 `json:"bottleneckMbps"` // the slowest link on the path; 0 is the line rate
	Streams        uint32  `json:"streams,omitzero"`
	Duration       uint32  `json:"duration,omitzero"` // each way
	WindowBytes    uint32  `json:"windowBytes"`       // 0 leaves it to the operating system
	// Limits. RFC 6349 sets none, and a 0 is not judged.
	MaxTransferTimeRatio float64 `json:"maxTransferTimeRatio"`
	MinEfficiencyPct     float64 `json:"minEfficiencyPct"`
	MaxBufferDelayPct    float64 `json:"maxBufferDelayPct"`
}

// TwoWayTestConfig is the two-way test's settings. Up is from this computer to the reflector.
// The rates are of whole frames, in Mbps. Left out, one is 100, or less on a link that carries less.
type TwoWayTestConfig struct {
	MarkSettings

	UpMbps         float64 `json:"upMbps,omitzero"`
	DownMbps       float64 `json:"downMbps,omitzero"`
	MaxLossUpPct   float64 `json:"maxLossUpPct"`
	MaxLossDownPct float64 `json:"maxLossDownPct"`
	FrameSize      uint32  `json:"frameSize"`
	Duration       uint32  `json:"duration,omitzero"` // seconds, each trial
}

// PathCheckTestConfig matches frontend PathCheckConfig.
type PathCheckTestConfig struct {
	MarkSettings

	// TargetRateMbps counts segment payload. 0 is what the line carries. Left out, it is
	// 100, or less on a link that carries less.
	TargetRateMbps  *float64 `json:"targetRateMbps,omitempty"`
	MinRTTMs        float64  `json:"minRTTMs"`
	MaxRTTMs        float64  `json:"maxRTTMs,omitzero"`
	RWNDSize        uint32   `json:"rwndSize,omitzero"`
	Duration        uint32   `json:"duration,omitzero"`
	ParallelStreams uint32   `json:"parallelStreams,omitzero"`
	MSS             uint32   `json:"mss,omitzero"`
}

// Y1564TestConfig matches frontend Y1564Config.
type Y1564TestConfig struct {
	MarkSettings

	CIR float64 `json:"cir,omitzero"` // Committed Information Rate Mbps
	// EIR and Policing apply to the configuration test: the rates above the CIR
	// (Y.1564 clause 8, B.2 and C.2).
	EIR      float64 `json:"eir,omitempty"` // Excess Information Rate Mbps; 0 for none
	Policing bool    `json:"policing,omitempty"`
	// CBS and EBS are refused when set: no test uses them, and an answer that
	// ignored them would look like one that had (stem#2523).
	CBS        uint32   `json:"cbs,omitempty"`
	EBS        uint32   `json:"ebs,omitempty"`
	FrameSizes []uint32 `json:"frameSizes,omitzero"`
	// Emix adds one mixed-size service stream, measured after FrameSizes as a
	// row labelled EMIX. Every size must be at least 70 bytes.
	Emix               []modtypes.FrameMixEntry `json:"emix,omitempty"`
	ConfigStepDuration uint32                   `json:"configStepDuration,omitzero"` // seconds
	PerfTestDuration   uint32                   `json:"perfTestDuration,omitzero"`   // seconds
	FLRThreshold       float64                  `json:"flrThreshold"`                // Frame Loss Ratio %
	FDThreshold        float64                  `json:"fdThreshold,omitzero"`        // Frame Delay ms
	FDVThreshold       float64                  `json:"fdvThreshold,omitzero"`       // Frame Delay Variation ms
}

// ProbeTestConfig matches frontend ProbeConfig.
type ProbeTestConfig struct {
	MarkSettings

	FrameSize  uint32 `json:"frameSize"`
	Count      uint32 `json:"count,omitzero"`      // frames to send
	IntervalMs uint32 `json:"intervalMs,omitzero"` // one frame every this long
}

// TSNTestConfig matches frontend TSNConfig.
type TSNTestConfig struct {
	MarkSettings

	Duration           uint32  `json:"duration,omitzero"`
	Warmup             uint32  `json:"warmup"`
	FrameSize          uint32  `json:"frameSize"`
	MaxLatencyNs       uint32  `json:"maxLatencyNs,omitzero"`
	MaxMeanDeviationNs uint32  `json:"maxMeanDeviationNs,omitzero"`
	MaxLossPct         float64 `json:"maxLossPct"` // 0, the default, allows no loss
}

// TrafficGenTestConfig matches frontend TrafficGenConfig.
type TrafficGenTestConfig struct {
	MarkSettings

	FrameSize uint32  `json:"frameSize"`
	RatePct   float64 `json:"ratePct,omitzero"`
	Duration  uint32  `json:"duration,omitzero"`
	Warmup    uint32  `json:"warmup"`
	StreamID  uint32  `json:"streamId"`
}

// TestStartResponse confirms that the server accepted a run plan.
type TestStartResponse struct {
	Status  string `json:"status"`
	SuiteID string `json:"suiteId"`
	Message string `json:"message,omitempty"`
}

// AuthLoginRequest captures credentials supplied to /api/auth/login.
type AuthLoginRequest struct {
	Username string `json:"username" validate:"required"`
	Password string `json:"password" validate:"required"`
}

// AuthLoginResponse returns a session's access and refresh tokens.
type AuthLoginResponse struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refreshToken,omitempty"`
	ExpiresAt    int64  `json:"expiresAt"`
}

// AuthRefreshRequest captures the refresh token for /api/auth/refresh.
type AuthRefreshRequest struct {
	RefreshToken string `json:"refreshToken" validate:"required"`
}

// TestResultResponse for completed test results.
// A run of several tests names each test type and module once, comma-separated;
// each test's own verdict, criteria and measurements are in its step.
type TestResultResponse struct {
	Status   string `json:"status"`
	TestType string `json:"testType,omitempty"`
	Module   string `json:"module,omitempty"`
	// Verdict is what the run concluded. It is absent until the run ends, and
	// for a reflector, which concludes nothing; only "pass" is a pass.
	Verdict modtypes.Verdict `json:"verdict,omitempty" jsonschema:"enum=pass,enum=fail,enum=inconclusive,enum=error,enum=notJudged"`
	// Error is why the verdict is fail or error, Message why it is
	// inconclusive. Failure is the Error of a run that never got to a test, by its code.
	Error   string        `json:"error,omitempty"`
	Message string        `json:"message,omitempty"`
	Failure *i18n.Failure `json:"failure,omitempty"`
	// Why is Error or Message by its code, where a judgement or the end of the run gave it.
	Why *i18n.Why `json:"why,omitempty"`
	// Criteria are the limits a test was judged against, by name; absent for a
	// test that has none.
	Criteria modtypes.Criteria `json:"criteria,omitempty"`
	Data     any               `json:"data,omitempty"`
	// VLAN is what became of the VLAN tag on the frames, at every frame size
	// together. Every frame size and rate counts the tag.
	VLAN *modtypes.TagResult `json:"vlan,omitempty"`
	// DSCP is what became of the DSCP value, at every frame size together.
	DSCP    *modtypes.DSCPResult `json:"dscp,omitempty"`
	SuiteID string               `json:"suiteId,omitempty"`
	Steps   []RunPlanStep        `json:"steps,omitempty"`
	// StartedAt, CompletedAt and DurationMs are the daemon's own record of
	// the run. CompletedAt and DurationMs appear together, once the run has
	// ended; DurationMs is milliseconds, and a pointer because a run that
	// took under a millisecond measured 0 ms — it did not fail to measure.
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	DurationMs  *int64     `json:"duration,omitempty"`
	// StemVersion and StemCommit name the build that produced the result.
	StemVersion string `json:"stemVersion,omitempty"`
	StemCommit  string `json:"stemCommit,omitempty"`
	// PacketPath is the packet path the test master measured on (ADR-0014
	// §4), recorded on each step's result.
	PacketPath *packetpath.PacketPath `json:"packetPath,omitempty"`
	// PacketPathsDiffer is that the tests of the run did not all take the same packet
	// path, so that their delays and highest rates cannot be compared. It is on the run.
	PacketPathsDiffer bool `json:"packetPathsDiffer,omitempty"`
	// LinkSpeed is the speed of the link that the run paced against, and whether
	// the driver reported it or the operator entered it. It is on the run, not on
	// its steps.
	LinkSpeed *linkspeed.Speed `json:"linkSpeed,omitempty"`
	// LinkFell is that the link became slower during the step, so that none of its
	// figures can be judged.
	LinkFell bool `json:"linkFell,omitempty"`
	// FarEndUnchecked is that nobody asked how fast the reflector's link is, which only
	// a paired one can say: a slower one there looks like loss on the path.
	FarEndUnchecked bool `json:"farEndUnchecked,omitempty"`
	// DeviceProven is that the paired reflector proved itself with its certificate, over
	// the test interface, just before the test. It does not say who answered during it.
	DeviceProven bool `json:"deviceProven,omitempty"`
}

// ModeRequest for mode POST requests. Valid values are mirrored from
// the modeReflector / modeTestMaster constants above.
type ModeRequest struct {
	Mode string `json:"mode" validate:"required,oneof=reflector test_master"`
}

// ReflectorConfig holds reflector-specific settings.
type ReflectorConfig struct {
	Profile         string   `json:"profile"` // netally, msn, all, custom.
	SignatureFilter []string `json:"signatureFilter"`
	OUIFilter       string   `json:"ouiFilter"`
	PortFilter      int      `json:"portFilter"`

	// Interface is the NIC the reflector binds when the daemon starts it
	// without a request to name one — an autostart at boot.
	Interface string `json:"interface,omitempty"`

	// Autostart brings the reflector up with the daemon. It replaces the
	// hand-written `stem reflect` unit a reflector-only host used to run
	// (#1166); the daemon owns the reflector, so the daemon restores it.
	Autostart bool `json:"autostart,omitempty"`
}

// ReflectorAutostartRequest is the body of POST /api/v1/reflector/autostart.
// Interface and Profile are what the reflector starts with, and are read only
// when Enabled is true.
type ReflectorAutostartRequest struct {
	Enabled   bool   `json:"enabled"`
	Interface string `json:"interface,omitempty"`
	Profile   string `json:"profile,omitempty"`
}

// shouldAutostart reports whether the daemon may bring the reflector up on
// its own. Both an explicit opt-in and a named interface are required: an
// autostart without one would pick a NIC nobody chose.
func (c ReflectorConfig) shouldAutostart() bool {
	return c.Autostart && c.Interface != ""
}

// ReflectorStats holds reflector-specific statistics.
type ReflectorStats struct {
	Running          bool   `json:"running"`
	PacketsReceived  uint64 `json:"packetsReceived"`
	PacketsReflected uint64 `json:"packetsReflected"`
	BytesReceived    uint64 `json:"bytesReceived"`
	BytesReflected   uint64 `json:"bytesReflected"`
	TxErrors         uint64 `json:"txErrors"`
	RxInvalid        uint64 `json:"rxInvalid"`
	// InterfaceReopens counts how often the interface was re-created during
	// the run and the reflector reopened on it.
	InterfaceReopens uint64  `json:"interfaceReopens"`
	RatePPS          float64 `json:"ratePps"`
	RateMbps         float64 `json:"rateMbps"`
	Signatures       struct {
		ProbeOT uint64 `json:"probeot"`
		DataOT  uint64 `json:"dataot"`
		Latency uint64 `json:"latency"`
		RFC2544 uint64 `json:"rfc2544"`
		Y1564   uint64 `json:"y1564"`
		MSN     uint64 `json:"msn"`
	} `json:"signatures"`
	Latency struct {
		MinUs float64 `json:"minUs"`
		AvgUs float64 `json:"avgUs"`
		MaxUs float64 `json:"maxUs"`
		Count uint64  `json:"count"`
	} `json:"latency"`
	Uptime float64 `json:"uptime"`
	// PacketPath is the path the reflector reached (ADR-0014 §4); absent
	// while no reflector runs.
	PacketPath *packetpath.PacketPath `json:"packetPath,omitempty"`
}

// Stats holds runtime statistics.
type Stats struct {
	PacketsReceived uint64        `json:"packetsReceived"`
	PacketsSent     uint64        `json:"packetsSent"`
	BytesReceived   uint64        `json:"bytesReceived"`
	BytesSent       uint64        `json:"bytesSent"`
	CurrentPPS      float64       `json:"currentPps"`
	CurrentMbps     float64       `json:"currentMbps"`
	Uptime          int64         `json:"uptime"`
	TestStatus      string        `json:"testStatus"`
	CurrentTest     *string       `json:"currentTest"`
	SuiteID         string        `json:"suiteId,omitempty"`
	Steps           []RunPlanStep `json:"steps,omitempty"`
	CurrentStep     int           `json:"currentStep,omitempty"`
	StepsComplete   int           `json:"stepsComplete,omitempty"`
	StepsTotal      int           `json:"stepsTotal,omitempty"`
	Phase           string        `json:"phase,omitempty"`
	// WaitingForLink says that the test waits for its port, whose link Stem restarted.
	WaitingForLink bool `json:"waitingForLink,omitempty"`
	// NoLinkSeconds is how much longer the next test waits for its port, which has no link.
	NoLinkSeconds             int    `json:"noLinkSeconds,omitempty"`
	ElapsedSeconds            int64  `json:"elapsedSeconds,omitempty"`
	EstimatedRemainingSeconds *int64 `json:"estimatedRemainingSeconds"`
	// Classified cause of a failed run — the UI headline (#1251) — and the
	// operator's next step. Empty unless TestStatus is "error", and never the
	// raw error: see classifyRunFailure.
	ErrorMessage string `json:"errorMessage,omitempty"`
	ErrorHint    string `json:"errorHint,omitempty"`
	// Failure is that cause by its code, absent for one that has none.
	Failure *i18n.Failure `json:"failure,omitempty"`
	// ReflectorPacketPath is the running reflector's packet path, absent
	// while no reflector runs. The Reflector page reads it from here.
	ReflectorPacketPath *packetpath.PacketPath `json:"reflectorPacketPath,omitempty"`
}

// RunPlanStep is the observable state of one ordered run-plan step.
type RunPlanStep struct {
	TestType string      `json:"testType"`
	Module   string      `json:"module"`
	Status   string      `json:"status"           jsonschema:"enum=pending,enum=running,enum=passed,enum=failed,enum=inconclusive,enum=notJudged,enum=skipped,enum=cancelled"`
	Config   *TestConfig `json:"config,omitempty"`
	Error    string      `json:"error,omitempty"`
	// Failure is why the step came to no result, by its code. It is absent for a cause
	// that has none, and for a test that ran and missed a limit.
	Failure *i18n.Failure `json:"failure,omitempty"`
	// Hint is what to do about a cause that only the operating system knows, and
	// Unreachable that it found no way to the peer.
	Hint        string              `json:"hint,omitempty"`
	Unreachable bool                `json:"unreachable,omitempty"`
	Result      *TestResultResponse `json:"result,omitempty"`
}

// LicenseStatus represents the license status response.
type LicenseStatus struct {
	Activated   bool   `json:"activated"`
	IsTrialMode bool   `json:"isTrialMode"`
	Tier        int    `json:"tier"`
	TierName    string `json:"tierName"`
	// DaysRemaining counts down a trial, or a paid license that has an end.
	DaysRemaining int `json:"daysRemaining"`
	// Term is where a paid license stands in its term. "ending" starts 30 days
	// before the end and "last_days" 7 days before.
	Term string `json:"term,omitempty" jsonschema:"enum=active,enum=ending,enum=last_days,enum=expired"`
	// TrialAvailable is whether to offer the trial: only to a host that
	// has no key or trial saved.
	TrialAvailable bool `json:"trialAvailable"`
	// Features are the ones this host may use now.
	Features   []string `json:"features"`
	DeviceHash string   `json:"deviceHash"`
	// Platform names the host the fingerprint was taken on, which an
	// operator quotes together with the hash when buying a key.
	Platform   string `json:"platform,omitempty"`
	LicenseKey string `json:"licenseKey,omitempty"`
	// ExpiresAt is when the license or the trial ends or ended. Absent for a
	// license without an end and on a host that has neither.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
	Message   string    `json:"message,omitempty"`
	// Hint is the next step when the license is not in force or ends soon.
	Hint string `json:"hint,omitempty"`
	// Reason is why no license or trial is in force, though one is saved or
	// licensing could not start.
	Reason fndlicense.Reason `json:"reason,omitempty"`
	// Saved is whether this host has a license or a trial, in force or not.
	Saved bool `json:"saved"`
}

// LicenseRefused is the failure body of a refused license key or trial.
type LicenseRefused struct {
	apierr.Body

	Reason fndlicense.Reason `json:"reason,omitempty"`
	// ExpiresAt is when the license ended, if that is the reason.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

// LicenseActivateRequest for license activation.
type LicenseActivateRequest struct {
	LicenseKey string `json:"licenseKey" validate:"required"`
}

// LivenessResponse for Kubernetes liveness probe.
type LivenessResponse struct {
	Status string `json:"status"`
}

// ReadinessCheck represents an individual readiness check result.
type ReadinessCheck struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ReadinessResponse for Kubernetes readiness probe.
type ReadinessResponse struct {
	Status string                    `json:"status"`
	Checks map[string]ReadinessCheck `json:"checks"`
}
