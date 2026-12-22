//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

// informationRates says what a service test's rates count.
const informationRates = "Rates are information rates: frame bits, without preamble or inter-frame gap."

// What the RFC 2544 tests that need one unbroken stream measure, carried in their
// results.
const (
	methodBackToBack = "The longest burst, at line rate with the smallest gaps, that came back whole, averaged over the " +
		"trials (RFC 2544 section 26.4). Each frame crosses the device twice. The RFC sets no limit."
	methodRecovery = "One unbroken stream: the overload rate for a minute, then half of it. The time runs from the drop " +
		"to the last frame lost after it, by send time (RFC 2544 section 26.5). " +
		"It is good to one gap between frames (ResolutionMs), so a shorter recovery reads as 0. The RFC sets no limit."
	methodReset = "One unbroken stream at the measured throughput. The time is the longest gap between frames that came " +
		"back with others lost between them, by send time (RFC 2544 section 26.6). " +
		"The outage may be up to twice ResolutionMs shorter than it reads. The RFC sets no limit."
)
