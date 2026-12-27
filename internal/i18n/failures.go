// SPDX-License-Identifier: BUSL-1.1

package i18n

import (
	"embed"

	"golang.org/x/text/language"
)

// Failure is one way in which a run, a step of it, a probe or the reflector failed. The
// API and the records carry it, and whoever shows it words it: see Text.
type Failure struct {
	Code Code `json:"code"`
	// Values are what the texts name, as measured or received: nothing is escaped, and
	// no number is written for a language.
	Values map[string]any `json:"values,omitempty"`
}

// Code names a failure. Every code has a message and a hint in each failures.json.
type Code string

// The failures whose texts name values. Each has a function that makes it.
const (
	NoReturnVLAN       Code = "no_return_vlan"
	NoNeighborVLAN     Code = "no_neighbor_vlan"
	LinkFell           Code = "link_fell"
	OtherReflector     Code = "other_reflector"
	NotReached         Code = "not_reached"
	NotReachedVLAN     Code = "not_reached_vlan"
	NoVLANInterface    Code = "no_vlan_interface"
	RefusedRate        Code = "refused_rate"
	RefusedRateLow     Code = "refused_rate_low"
	RefusedLink        Code = "refused_link"
	RefusedLinkShared  Code = "refused_link_shared"
	RefusedDuration    Code = "refused_duration"
	RefusedStreams     Code = "refused_streams"
	BroadcastTooLong   Code = "broadcast_too_long"
	BroadcastWarmup    Code = "broadcast_warmup"
	WindowHere         Code = "window_here"
	WindowReflector    Code = "window_reflector"
	AnswersPort        Code = "answers_port"
	AnswersVendor      Code = "answers_vendor"
	SettingsUnreadable Code = "settings_unreadable"
	SettingsDamaged    Code = "settings_damaged"
	SettingsNewer      Code = "settings_newer"
	AddressTaken       Code = "address_taken"
	RecordedBefore     Code = "recorded_before"
	NoLink             Code = "no_link"
	SettingOutside     Code = "setting_outside"
	SettingNotWhole    Code = "setting_not_whole"
	TwoWayPortHeld     Code = "two_way_port_held"
	TwoWayNotReached   Code = "two_way_not_reached"
	TwoWayNoneBack     Code = "two_way_none_back"
)

// Plain is a code whose texts name no value.
type Plain string

// The failures without values.
const (
	TestFailed         Plain = "test_failed"
	InternalFault      Plain = "internal_fault"
	CriteriaNotMet     Plain = "criteria_not_met"
	NothingSent        Plain = "nothing_sent"
	NoReturn           Plain = "no_return"
	NoNeighbor         Plain = "no_neighbor"
	NoRoute            Plain = "no_route"
	NoBroadcast        Plain = "no_broadcast"
	NotPromiscuous     Plain = "not_promiscuous"
	LinkDropped        Plain = "link_dropped"
	PortGone           Plain = "port_gone"
	PortOff            Plain = "port_off"
	LinkLost           Plain = "link_lost"
	ProgramRemoved     Plain = "program_removed"
	DeviceChanged      Plain = "device_changed"
	NoIPv4             Plain = "no_ipv4"
	Refused            Plain = "refused"
	RefusedCode        Plain = "refused_code"
	RefusedBusy        Plain = "refused_busy"
	RefusedEnding      Plain = "refused_ending"
	RefusedIdle        Plain = "refused_idle"
	RefusedLinkUnknown Plain = "refused_link_unknown"
	SessionLost        Plain = "session_lost"
	SessionRevoked     Plain = "session_revoked"
	SessionStopped     Plain = "session_stopped"
	SessionExceeded    Plain = "session_exceeded"
	SessionLink        Plain = "session_link"
	SendsNothing       Plain = "two_way_sends_nothing"
	TwoTags            Plain = "two_way_two_tags"
	TrialOverLink      Plain = "two_way_over_link"
	FarEndFailed       Plain = "two_way_far_end_failed"
	AnswersNetAlly     Plain = "answers_netally"
	AnswersOthers      Plain = "answers_others"
)

// Failure is the failure that p names.
func (p Plain) Failure() Failure { return Failure{Code: Code(p)} }

// Is reports whether f is the failure that p names.
func (f Failure) Is(p Plain) bool { return f.Code == Code(p) }

// Silent reports whether f is a peer that did not answer, on a VLAN or not.
func (f Failure) Silent() bool {
	return f.Is(NoReturn) || f.Is(NoNeighbor) || f.Is(NoRoute) || f.Code == NoReturnVLAN || f.Code == NoNeighborVLAN
}

// OnVLAN is f, with the VLAN as a possible cause if f is one for want of an answer.
func (f Failure) OnVLAN(id uint16) Failure {
	switch {
	case f.Is(NoReturn):
		return Failure{NoReturnVLAN, map[string]any{"vlan": id}}
	case f.Is(NoNeighbor), f.Is(NoRoute): // The VLAN not getting there is the likelier cause.
		return Failure{NoNeighborVLAN, map[string]any{"vlan": id}}
	case f.Code == NotReached:
		return Failure{NotReachedVLAN, map[string]any{"vlan": id, "address": f.Values["address"]}}
	default:
		return f
	}
}

// LinkFellTo is a link that went from one speed to another during the run.
func LinkFellTo(from, to float64) Failure {
	return Failure{LinkFell, map[string]any{"from": from, "to": to}}
}

// NoLinkFor is a port that got no link within the seconds that Stem waited between two tests.
func NoLinkFor(seconds int) Failure {
	return Failure{NoLink, map[string]any{"seconds": seconds}}
}

// PortHeldAtReflector is a two-way test whose UDP port another program on the reflector holds.
func PortHeldAtReflector(port int) Failure {
	return Failure{TwoWayPortHeld, map[string]any{"port": port}}
}

// NothingReached is a two-way test of which no frame reached the reflector's UDP port.
func NothingReached(port int) Failure {
	return Failure{TwoWayNotReached, map[string]any{"port": port}}
}

// NothingBackFrom is a two-way test in which no frame came back from the reflector's UDP port.
func NothingBackFrom(port int) Failure {
	return Failure{TwoWayNoneBack, map[string]any{"port": port}}
}

// OtherReflectorAt is a reflector at address that is not the paired one.
func OtherReflectorAt(address string) Failure {
	return Failure{OtherReflector, map[string]any{"address": address}}
}

// NotReachedAt is a paired reflector that did not answer at address, its port included.
func NotReachedAt(address string) Failure {
	return Failure{NotReached, map[string]any{"address": address}}
}

// NoInterfaceOnVLAN is a port without a usable interface on VLAN id.
func NoInterfaceOnVLAN(port string, id uint16) Failure {
	return Failure{NoVLANInterface, map[string]any{"interface": port, "vlan": id}}
}

// OverRate is a reflector that allows no more than mbps.
func OverRate(mbps float64) Failure {
	return Failure{RefusedRate, map[string]any{"limit": mbps}}
}

// UnderRate is a reflector that needs at least mbps.
func UnderRate(mbps float64) Failure {
	return Failure{RefusedRateLow, map[string]any{"limit": mbps}}
}

// OverLink is a reflector whose link carries no more than mbps.
func OverLink(mbps float64) Failure {
	return Failure{RefusedLink, map[string]any{"limit": mbps}}
}

// OverSharedLink is a reflector whose half duplex link carries no more than mbps both ways
// together.
func OverSharedLink(mbps float64) Failure {
	return Failure{RefusedLinkShared, map[string]any{"limit": mbps}}
}

// OverTime is a reflector that serves no longer than minutes.
func OverTime(minutes float64) Failure {
	return Failure{RefusedDuration, map[string]any{"limit": minutes}}
}

// OverBroadcastTrial is a trial of the broadcast test above limit seconds, the longest that
// leaves time to repeat trials after a warm-up of warmup seconds.
func OverBroadcastTrial(limit, warmup float64) Failure {
	return Failure{BroadcastTooLong, map[string]any{"limit": limit, "warmup": warmup}}
}

// OverBroadcastWarmup is a warm-up above limit seconds, which leaves no time for a trial.
func OverBroadcastWarmup(limit float64) Failure {
	return Failure{BroadcastWarmup, map[string]any{"limit": limit}}
}

// OutsideLimit is a test's setting that is not a number, or not a whole number, from
// lowest to highest. The unit may be empty.
func OutsideLimit(setting string, whole bool, lowest, highest float64, unit string) Failure {
	code := SettingOutside
	if whole {
		code = SettingNotWhole
	}
	if unit != "" {
		unit = "\u00a0" + unit
	}
	return Failure{code, map[string]any{"setting": setting, "lowest": lowest, "highest": highest, "unit": unit}}
}

// OverStreams is a reflector that takes no more than streams.
func OverStreams(streams float64) Failure {
	return Failure{RefusedStreams, map[string]any{"limit": streams}}
}

// OverWindow is a TCP window in bytes that this computer or the reflector does not allow.
func OverWindow(reflector bool, allowed, wanted uint32) Failure {
	code := WindowHere
	if reflector {
		code = WindowReflector
	}
	return Failure{code, map[string]any{"allowed": allowed, "wanted": wanted}}
}

// AnswersOnPort is a reflector that answers on another UDP port than the test sends to.
func AnswersOnPort(answers, sent uint16) Failure {
	return Failure{AnswersPort, map[string]any{"answers": answers, "sent": sent}}
}

// AnswersOnlyVendor is a reflector that answers only cards of vendor, which that of
// iface is not.
func AnswersOnlyVendor(vendor, iface string) Failure {
	return Failure{AnswersVendor, map[string]any{"vendor": vendor, "interface": iface}}
}

// CannotReadSettings is a reflector that does not run because its settings at path
// cannot be read. The operating system words cause.
func CannotReadSettings(path, cause string) Failure {
	return Failure{SettingsUnreadable, map[string]any{"path": path, "cause": cause}}
}

// DamagedSettings is a reflector that does not run because its settings at path are damaged.
func DamagedSettings(path string) Failure {
	return Failure{SettingsDamaged, map[string]any{"path": path}}
}

// LaterSettings is a reflector that does not run because a later version of Stem wrote its
// settings at path.
func LaterSettings(path string) Failure {
	return Failure{SettingsNewer, map[string]any{"path": path}}
}

// AddressTakenBy is an address for this computer on the VLAN that user answered for.
func AddressTakenBy(address, user string) Failure {
	return Failure{AddressTaken, map[string]any{"address": address, "user": user}}
}

// RecordedBy is a run that an earlier version judged in its own way, so that its verdict
// is not shown.
func RecordedBy(version string) Failure {
	return Failure{RecordedBefore, map[string]any{"version": version}}
}

// Text is what an operator is told about a failure.
type Text struct {
	Message string `json:"message"`
	Hint    string `json:"hint"` // what to do about it
}

//go:embed locales/*/failures.json
var failureTexts embed.FS

// Text is what f says in a language. The error is a code without a text: from a record
// of another version, or a defect in this one.
func (f Failure) Text(in language.Tag) (Text, error) {
	texts, err := readTexts[Code, Text](failureTexts, "failures", in)
	if err != nil {
		return Text{}, err
	}
	text, ok := texts[f.Code]
	if !ok {
		return Text{}, &noTextError{code: string(f.Code), in: in}
	}
	return Text{Message: fill(text.Message, f.Values, in), Hint: fill(text.Hint, f.Values, in)}, nil
}
