// SPDX-License-Identifier: BUSL-1.1

package i18n

import (
	"embed"
	"strconv"

	"golang.org/x/text/language"
)

// Why is the reason that a test that ran did not pass, or that a run ended early. The API
// and the records carry it, and whoever shows it words it: see Text.
type Why struct {
	Code ReasonCode `json:"code"`
	// Values are what the text names, as measured: no number is rounded or written for
	// a language.
	Values map[string]any `json:"values,omitempty"`
	// FrameSize or Mix is what the reason is about, in a test of several frame sizes.
	FrameSize uint32 `json:"frameSize,omitempty"`
	Mix       string `json:"mix,omitempty"`
}

// ReasonCode names a reason. Every code has a text in each reasons.json.
type ReasonCode string

// The reasons whose texts name values. Each has a function that makes it.
const (
	NotAllTimed        ReasonCode = "not_all_timed"
	HostDropped        ReasonCode = "host_dropped"
	HostLossAtRates    ReasonCode = "host_loss_at_rates"
	SentLessAtRates    ReasonCode = "sent_less_at_rates"
	TimedBelowLoad     ReasonCode = "timed_below_load"
	RateNotFound       ReasonCode = "rate_not_found"
	ServiceBelowTarget ReasonCode = "service_below_target"
	ServiceBelowAgain  ReasonCode = "service_below_target_again"
	ServiceStopped     ReasonCode = "service_below_target_stopped"
	ServiceStoppedMore ReasonCode = "service_below_target_stopped_again"
	PathBelowTarget    ReasonCode = "path_below_target"
	LoadBelowTarget    ReasonCode = "load_below_target"
	AboveCIR           ReasonCode = "above_cir"
	BelowCIR           ReasonCode = "below_cir"
	BurstTooSlow       ReasonCode = "burst_too_slow"
	BurstLowerBound    ReasonCode = "burst_lower_bound"
	BurstNearLineRate  ReasonCode = "burst_near_line_rate"
	BurstEarlyLoss     ReasonCode = "burst_early_loss"
	BurstsResent       ReasonCode = "bursts_resent"
	NotRecovered       ReasonCode = "not_recovered"
	RecoveredWithin    ReasonCode = "recovered_within"
	TagRemoved         ReasonCode = "tag_removed"
	TagChanged         ReasonCode = "tag_changed"
	TagChangedService  ReasonCode = "tag_changed_service"
	TagDoubled         ReasonCode = "tag_doubled"
	DSCPChanged        ReasonCode = "dscp_changed"
	DSCPMixed          ReasonCode = "dscp_mixed"
)

// PlainReason is a code whose text names no value.
type PlainReason string

// The reasons without values.
const (
	NoCriteria        PlainReason = "no_criteria"
	BurstLostInClocks PlainReason = "burst_lost_in_clocks"
	ServiceMissed     PlainReason = "criteria_not_met"
	LimitNotJudged    PlainReason = "not_judged"
	NoVerdict         PlainReason = "no_verdict"
	NoTrials          PlainReason = "nothing_sent"
	StepNotSent       PlainReason = "step_not_sent"
	NothingReturned   PlainReason = "no_return"
	BroadcastUnheard  PlainReason = "no_broadcast"
	NoPassingRate     PlainReason = "no_passing_rate"
	LossTooHigh       PlainReason = "loss_too_high"
	HostLostAll       PlainReason = "host_lost_all"
	HostBehind        PlainReason = "host_behind"
	HostTooSlow       PlainReason = "host_too_slow"
	RecoveryPaused    PlainReason = "recovery_paused"
	NoOverload        PlainReason = "no_overload"
	NoReset           PlainReason = "no_reset"
	NotResumed        PlainReason = "not_resumed"
	NoTagCompared     PlainReason = "no_tag_compared"
	NoDSCPCompared    PlainReason = "no_dscp_compared"
	TCPNoData         PlainReason = "tcp_no_data"
	TCPNoLimits       PlainReason = "tcp_no_limits"
	TwoWayUnsteady    PlainReason = "two_way_unsteady"
	TwoWayNoTime      PlainReason = "two_way_no_time"
)

// Why a run or a campaign was ended.
const (
	RunCancelled          PlainReason = "run_cancelled"
	RunRoleChanged        PlainReason = "run_role_changed"
	RunStemStopped        PlainReason = "run_stem_stopped"
	RunProbeGivenUp       PlainReason = "run_probe_given_up"
	RunTokenRevoked       PlainReason = "run_token_revoked"
	RunTokenExpired       PlainReason = "run_token_expired"
	CampaignCancelled     PlainReason = "campaign_cancelled"
	CampaignTestStopped   PlainReason = "campaign_test_stopped"
	CampaignRevoked       PlainReason = "campaign_token_revoked"
	CampaignExpired       PlainReason = "campaign_token_expired"
	CampaignStemStopped   PlainReason = "campaign_stem_stopped"
	CampaignNotQuiet      PlainReason = "campaign_not_quiet"
	CampaignFault         PlainReason = "campaign_fault"
	CampaignStemWasOff    PlainReason = "campaign_stem_was_off"
	CampaignSignInChanged PlainReason = "campaign_sign_in_changed"
	CampaignRecovered     PlainReason = "campaign_account_recovered"
	ResultNotKept         PlainReason = "result_not_kept"
)

// Why is the reason that p names.
func (p PlainReason) Why() Why { return Why{Code: ReasonCode(p)} }

// Is reports whether r is the reason that p names.
func (r Why) Is(p PlainReason) bool { return r.Code == ReasonCode(p) }

func because(code ReasonCode, values map[string]any) Why {
	return Why{Code: code, Values: values}
}

// Untimed is a test in which untimed of the returned frames have no delay.
func Untimed(untimed, returned uint64) Why {
	return because(NotAllTimed, map[string]any{"untimed": untimed, "returned": returned})
}

// DroppedHere is a run of which this computer lost frames that had come back.
func DroppedHere(frames uint64) Why {
	return because(HostDropped, map[string]any{"frames": frames})
}

// LostHere is a loss curve that this computer may have spoiled at some of its rates.
func LostHere(spoiled, rates int) Why {
	return because(HostLossAtRates, map[string]any{"spoiled": spoiled, "rates": rates})
}

// SentLess is a loss curve with rates that this computer did not reach.
func SentLess(short, rates int) Why {
	return because(SentLessAtRates, map[string]any{"short": short, "rates": rates})
}

// TimedAtLess is a latency test with loads that this computer did not reach.
func TimedAtLess(short, loads int) Why {
	return because(TimedBelowLoad, map[string]any{"short": short, "loads": loads})
}

// AtLeast is a search that this computer stopped at rate, in frames a second.
func AtLeast(rate float64) Why {
	return because(RateNotFound, map[string]any{"rate": rate})
}

// ServiceSentBelow is a service that kept its limits at sent instead of target Mbps, also
// when the stream was repeated. stoppedMs is how long something held Stem up, and 0 when
// this computer is too slow throughout.
func ServiceSentBelow(sent, target float64, repeated bool, stoppedMs float64) Why {
	values := map[string]any{"sent": sent, "target": target}
	if stoppedMs > 0 {
		values["stopped"] = stoppedMs
	}
	switch {
	case stoppedMs > 0 && repeated:
		return because(ServiceStoppedMore, values)
	case stoppedMs > 0:
		return because(ServiceStopped, values)
	case repeated:
		return because(ServiceBelowAgain, values)
	}
	return because(ServiceBelowTarget, values)
}

// PathSentBelow is a path that kept its limits at sent instead of target Mbps.
func PathSentBelow(sent, target float64) Why {
	return because(PathBelowTarget, map[string]any{"sent": sent, "target": target})
}

// LoadSentBelow is a path that kept its limits at sent instead of target percent of
// line rate.
func LoadSentBelow(sent, target float64) Why {
	return because(LoadBelowTarget, map[string]any{"sent": sent, "target": target})
}

// LetThrough is a service that carried more than its CIR and EIR allow, in Mbps.
func LetThrough(offered, received, allowed float64) Why {
	return because(AboveCIR, map[string]any{"offered": offered, "received": received, "allowed": allowed})
}

// HeldBack is a service that carried less than its CIR when it was offered more, in Mbps.
func HeldBack(offered, received, guaranteed float64) Why {
	return because(BelowCIR, map[string]any{"offered": offered, "received": received, "guaranteed": guaranteed})
}

// BurstAt is a burst that this computer sent at share percent of line rate.
func BurstAt(share float64) Why {
	return because(BurstTooSlow, map[string]any{"share": share})
}

// BurstAtLeast is a device whose longest burst is frames or more: this computer paused in
// the longer ones. A mean between two whole frames is not rounded up.
func BurstAtLeast(frames float64) Why {
	return because(BurstLowerBound, map[string]any{"frames": uint64(frames)})
}

// BurstHiddenByClocks is a device whose longest burst is frames or more: it forwards so close
// to line rate that the difference between two clocks hides its limit.
func BurstHiddenByClocks(frames float64) Why {
	return because(BurstNearLineRate, map[string]any{"frames": uint64(frames)})
}

// BurstLostEarly is a burst that lost frame number lost, from 1, though one of whole frames
// came back: the buffers were not full yet, so the figure is not their size.
func BurstLostEarly(lost, whole uint64) Why {
	return because(BurstEarlyLoss, map[string]any{"lost": lost, "frames": whole})
}

// BurstsAgain is a measured burst, for which some were sent again.
func BurstsAgain(bursts uint32) Why {
	return because(BurstsResent, map[string]any{"bursts": bursts})
}

// StillLosing is a device that had not recovered seconds after an overload.
func StillLosing(unrecovered, trials, seconds uint32) Why {
	return because(NotRecovered, map[string]any{"unrecovered": unrecovered, "trials": trials, "seconds": seconds})
}

// RecoveredIn is a device that recovered in less time than the test can tell apart.
func RecoveredIn(ms float64) Why {
	// More digits would claim more than two frames can show.
	const digits = 3
	shown, err := strconv.ParseFloat(strconv.FormatFloat(ms, 'g', digits, 64), 64)
	if err != nil {
		shown = ms
	}
	return because(RecoveredWithin, map[string]any{"ms": shown})
}

// Tag is a VLAN tag on a frame that came back.
type Tag struct {
	VLAN     uint16
	Priority uint8
	Service  bool
}

// TagLost is what became of the tag vlan and priority on changed of the compared frames:
// back is what the first of them came back with, nil for nothing, and doubled a second tag.
func TagLost(changed, compared uint64, vlan uint16, priority uint8, back *Tag, doubled bool) Why {
	values := map[string]any{"changed": changed, "compared": compared, "vlan": vlan, "priority": priority}
	switch {
	case back == nil:
		return because(TagRemoved, values)
	case doubled:
		return because(TagDoubled, values)
	}
	values["backVlan"], values["backPriority"] = back.VLAN, back.Priority
	if back.Service {
		return because(TagChangedService, values)
	}
	return because(TagChanged, values)
}

// DSCPLost is changed of the compared frames whose DSCP value sent came back as back, or
// most often as back when there were several.
func DSCPLost(changed, compared uint64, sent, back uint8, several bool) Why {
	code := DSCPChanged
	if several {
		code = DSCPMixed
	}
	return because(code, map[string]any{"changed": changed, "compared": compared, "sent": sent, "back": back})
}

// Way is a direction of a TCP or two-way test. Each of its reasons has a text for either.
type Way string

// The directions.
const (
	Up   Way = "_up"   // from this computer to the reflector
	Down Way = "_down" // from the reflector to this computer
)

// TCPReason is a reason about one direction of a TCP test, without the direction.
type TCPReason string

// The reasons about one direction.
const (
	TCPEfficiency       TCPReason = "tcp_efficiency"
	TCPBufferDelay      TCPReason = "tcp_buffer_delay"
	TCPTransferTime     TCPReason = "tcp_transfer_time"
	TCPSenderUnmeasured TCPReason = "tcp_sender_unmeasured"
	TCPNoRoundTrip      TCPReason = "tcp_no_round_trip"
	TCPSenderIdle       TCPReason = "tcp_sender_idle"
	TCPBufferLimit      TCPReason = "tcp_buffer_limit"
	TCPBufferHeld       TCPReason = "tcp_buffer_held"
	TCPReceiverHeld     TCPReason = "tcp_receiver_held"
)

func (w Way) because(what TCPReason, values map[string]any) *Why {
	return &Why{Code: ReasonCode(string(what) + string(w)), Values: values}
}

// Missed is a direction that measured something past the limit that what names.
func (w Way) Missed(what TCPReason, measured, limit float64) *Why {
	return w.because(what, map[string]any{"measured": measured, "limit": limit})
}

// Unmeasured is a direction in which what kept a limit from being judged.
func (w Way) Unmeasured(what TCPReason) *Why { return w.because(what, nil) }

// SenderIdle is a direction whose sender had data on its way for percent of the time.
func (w Way) SenderIdle(percent float64) *Why {
	return w.because(TCPSenderIdle, map[string]any{"percent": percent})
}

// BufferLimit is a direction whose sender allows a buffer of no more than bytes, where a
// window of needed bytes would do.
func (w Way) BufferLimit(bytes, needed uint64) *Why {
	return w.because(TCPBufferLimit, map[string]any{"bytes": bytes, "needed": needed})
}

// Held is a direction that what, a buffer or a window, held back for percent of the time,
// where a window of needed bytes would do.
func (w Way) Held(what TCPReason, percent float64, needed uint64) *Why {
	return w.because(what, map[string]any{"percent": percent, "needed": needed})
}

// TwoWayReason is a reason about one direction of a two-way test, without the direction.
type TwoWayReason string

// The reasons about one direction.
const (
	TwoWayLoss            TwoWayReason = "two_way_loss"
	TwoWayNothing         TwoWayReason = "two_way_nothing"
	TwoWaySentLess        TwoWayReason = "two_way_sent_less"
	TwoWayBursts          TwoWayReason = "two_way_bursts"
	TwoWayReceiverDropped TwoWayReason = "two_way_receiver_dropped"
	TwoWayDropsUnknown    TwoWayReason = "two_way_drops_unknown"
	TwoWayDelayUnknown    TwoWayReason = "two_way_delay_unknown"
	TwoWayAlone           TwoWayReason = "two_way_alone"
	TwoWaySlowed          TwoWayReason = "two_way_slowed"
)

// TwoWay is a direction of a two-way test for which what is all there is to say.
func (w Way) TwoWay(what TwoWayReason) Why { return because(ReasonCode(string(what)+string(w)), nil) }

// Lost is a direction that lost loss percent of the frames at mbps, more than allowed percent.
func (w Way) Lost(loss, allowed, mbps float64) Why {
	return because(ReasonCode(string(TwoWayLoss)+string(w)),
		map[string]any{"loss": loss, "allowed": allowed, "mbps": mbps})
}

// SentLess is a direction whose sender reached sent of the target Mbps.
func (w Way) SentLess(sent, target float64) Why {
	return because(ReasonCode(string(TwoWaySentLess)+string(w)), map[string]any{"sent": sent, "target": target})
}

// Slowed is a direction that delivered more slowly than the frames were sent at mbps: the last ones
// took growthMs milliseconds longer than the first ones.
func (w Way) Slowed(mbps, growthMs float64) Why {
	return because(ReasonCode(string(TwoWaySlowed)+string(w)), map[string]any{"mbps": mbps, "growth": growthMs})
}

//go:embed locales/*/reasons.json
var reasonTexts embed.FS

// The texts that put what a reason is about before it.
const (
	atFrameSize ReasonCode = "at_frame_size"
	atMix       ReasonCode = "at_mix"
)

// Text is what r says in a language, as the part of a sentence. The error is a code
// without a text: from a record of another version, or a defect in this one.
func (r Why) Text(in language.Tag) (string, error) {
	texts, err := readTexts[ReasonCode, string](reasonTexts, "reasons", in)
	if err != nil {
		return "", err
	}
	text, ok := texts[r.Code]
	if !ok {
		return "", &noTextError{code: string(r.Code), in: in}
	}
	text = fill(text, r.Values, in)
	switch {
	case r.Mix != "":
		return fill(texts[atMix], map[string]any{"mix": r.Mix, "reason": text}, in), nil
	case r.FrameSize != 0:
		return fill(texts[atFrameSize], map[string]any{"frameSize": r.FrameSize, "reason": text}, in), nil
	default:
		return text, nil
	}
}

// String is r in English, for a log, a script and the command line.
func (r Why) String() string {
	text, err := r.Text(language.AmericanEnglish)
	if err != nil {
		return string(r.Code)
	}
	return text
}
