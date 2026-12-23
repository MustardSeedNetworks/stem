//go:build cgo && linux

// SPDX-License-Identifier: BUSL-1.1

package dataplane

// informationRates says what a service test's rates count.
const informationRates = "Rates are information rates: frame bits, without preamble or inter-frame gap. "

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

// How each test takes its delay figures, carried in its results: every one is
// a round trip, and "delay variation" is a different statistic in each standard
// (D-STEM-139).
const (
	methodY1564 = informationRates + "Round trip. FDV is the 99.9 % quantile of delay minus the minimum (ITU-T Y.1563 clause 8.1.5.2). " +
		"The usefulness of a round-trip FDV is questionable (ITU-T Y.1564 clause 8.2.2.3)."
	methodMEF = informationRates + "Round trip, approximating the one-way metrics (MEF 48.1 section 10.1.3). MFD is the mean delay and " +
		"FDR is the 99.9th percentile of delay minus the minimum. The FD percentile and IFDV are not measured."
	methodProbe = "UDP frames looped back by the reflector: round-trip time and loss. They are not Ethernet OAM frames " +
		"(ITU-T G.8013/Y.1731). RTTRangeUs is the maximum less the minimum."
	methodRFC2889 = "One pair of switch ports: the test master on one, the reflector on the other. Each frame crosses the " +
		"switch twice, and a loss may be on either pass. Throughput is RFC 2889 section 5.1.4.1; the forwarding rates " +
		"are section 5.1.4.2, each with the load that was offered."
	methodRFC2889Broadcast = "RFC 2889 section 5.10, with one receiving port. Each frame is sent to the broadcast address. The " +
		"paired reflector answers it with a unicast frame, so a loss may be of the broadcast or of its answer. Latency " +
		"is the round trip of single frames with no other load."
	methodPathCheck = "UDP frames the size of a TCP segment, looped back by the reflector. No TCP connection is opened, " +
		"so this is not a measured TCP throughput. The window limit is streams x window x 8 / baseline RTT, a formula " +
		"from RFC 6349 section 3.3.1."
	methodTSN = "Round trip. The mean deviation is the average distance of a frame's latency from the mean latency. " +
		"No standard defines it as a TSN limit."
)
