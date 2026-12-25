// SPDX-License-Identifier: BUSL-1.1

// Package i18n holds what Stem says in more than one language. The page reads the same
// files.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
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
	RefusedRate        Code = "refused_rate"
	RefusedLink        Code = "refused_link"
	RefusedDuration    Code = "refused_duration"
	RefusedStreams     Code = "refused_streams"
	WindowHere         Code = "window_here"
	WindowReflector    Code = "window_reflector"
	AnswersPort        Code = "answers_port"
	AnswersVendor      Code = "answers_vendor"
	SettingsUnreadable Code = "settings_unreadable"
	AddressTaken       Code = "address_taken"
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
	NoBroadcast        Plain = "no_broadcast"
	NotPromiscuous     Plain = "not_promiscuous"
	LinkDropped        Plain = "link_dropped"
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
	AnswersNetAlly     Plain = "answers_netally"
	AnswersOthers      Plain = "answers_others"
)

// Failure is the failure that p names.
func (p Plain) Failure() Failure { return Failure{Code: Code(p)} }

// Is reports whether f is the failure that p names.
func (f Failure) Is(p Plain) bool { return f.Code == Code(p) }

// Silent reports whether f is a peer that did not answer, on a VLAN or not.
func (f Failure) Silent() bool {
	return f.Is(NoReturn) || f.Is(NoNeighbor) || f.Code == NoReturnVLAN || f.Code == NoNeighborVLAN
}

// OnVLAN is f, with the VLAN as a possible cause if f is one for want of an answer.
func (f Failure) OnVLAN(id uint16) Failure {
	switch {
	case f.Is(NoReturn):
		return Failure{NoReturnVLAN, map[string]any{"vlan": id}}
	case f.Is(NoNeighbor):
		return Failure{NoNeighborVLAN, map[string]any{"vlan": id}}
	default:
		return f
	}
}

// LinkFellTo is a link that went from one speed to another during the run.
func LinkFellTo(from, to float64) Failure {
	return Failure{LinkFell, map[string]any{"from": from, "to": to}}
}

// OtherReflectorAt is a reflector at address that is not the paired one.
func OtherReflectorAt(address string) Failure {
	return Failure{OtherReflector, map[string]any{"address": address}}
}

// NotReachedAt is a paired reflector that did not answer at address, its port included.
func NotReachedAt(address string) Failure {
	return Failure{NotReached, map[string]any{"address": address}}
}

// OverRate is a reflector that allows no more than mbps.
func OverRate(mbps float64) Failure {
	return Failure{RefusedRate, map[string]any{"limit": mbps}}
}

// OverLink is a reflector whose link carries no more than mbps.
func OverLink(mbps float64) Failure {
	return Failure{RefusedLink, map[string]any{"limit": mbps}}
}

// OverTime is a reflector that serves no longer than minutes.
func OverTime(minutes float64) Failure {
	return Failure{RefusedDuration, map[string]any{"limit": minutes}}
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

// AddressTakenBy is an address for this computer on the VLAN that user answered for.
func AddressTakenBy(address, user string) Failure {
	return Failure{AddressTaken, map[string]any{"address": address, "user": user}}
}

// Text is what an operator is told about a failure.
type Text struct {
	Message string `json:"message"`
	Hint    string `json:"hint"` // what to do about it
}

//go:embed locales/*/failures.json
var failureTexts embed.FS

// maxDecimals is how far a number is written out, as the page does.
const maxDecimals = 3

// placeholder is a value in a text: {{name}}, or for a number as the language writes it,
// but without thousands separators, {{name, number(useGrouping: false)}}. That is how the
// page's own library reads it.
var placeholder = regexp.MustCompile(`\{\{(\w+)(, number\(useGrouping: false\))?\}\}`)

// Text is what f says in a language. The error is a code without a text: from a record
// of another version, or a defect in this one.
func (f Failure) Text(in language.Tag) (Text, error) {
	base, _ := in.Base()
	data, err := failureTexts.ReadFile("locales/" + base.String() + "/failures.json")
	if err != nil {
		return Text{}, err
	}
	var texts map[Code]Text
	if err = json.Unmarshal(data, &texts); err != nil {
		return Text{}, fmt.Errorf("read the texts of failures in %s: %w", in, err)
	}
	text, ok := texts[f.Code]
	if !ok {
		return Text{}, fmt.Errorf("the failure %q has no text in %s", f.Code, in)
	}
	return Text{Message: f.fill(text.Message, in), Hint: f.fill(text.Hint, in)}, nil
}

func (f Failure) fill(text string, in language.Tag) string {
	return placeholder.ReplaceAllStringFunc(text, func(found string) string {
		parts := placeholder.FindStringSubmatch(found)
		value, ok := f.Values[parts[1]]
		switch {
		case !ok:
			return found
		case parts[2] != "":
			return message.NewPrinter(in).Sprint(
				number.Decimal(value, number.MaxFractionDigits(maxDecimals), number.NoSeparator()))
		default:
			return fmt.Sprint(value)
		}
	})
}
